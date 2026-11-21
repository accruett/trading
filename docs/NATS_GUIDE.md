# NATS and JetStream, from basics to live candles

This guide builds up in four parts, each using only what came before:

1. [Core NATS](#part-1-core-nats): sending messages to whoever is listening right now
2. [JetStream](#part-2-jetstream): keeping messages so nobody misses them
3. [Both together](#part-3-core-nats-and-jetstream-together): one server, one publish, two behaviours
4. [Our app](#part-4-our-app-from-websocket-tick-to-timescaledb): a tick from the Kite websocket → 1m candle → TimescaleDB

If you know Redis: Part 1 is Redis pub/sub, Part 2 is Redis Streams.

> Parts 1–3 describe NATS itself and what the repo has today. In Part 4,
> publishing ticks and trader's live-price subscription are built; the candle
> builder, candle writer and trader's candle reading are still the **plan**.
> The real subjects and streams are listed in `docs/architecture/reference.md`.

---

## Part 1: Core NATS

### 1.1 What it is

NATS is a **message server**. Programs connect to it and do two things:

- **publish**: "send this message to subject `X`"
- **subscribe**: "give me every message sent to subject `X`"

The server's only job is to pass each message to everyone subscribed to that
subject **at that moment**. Think of a radio station: whoever has the radio on
hears the song; whoever doesn't, misses it. Nothing is recorded.

```mermaid
flowchart LR
  P[publisher] -->|"publish to<br/>greeting.hello"| N{{NATS server}}
  N --> A[subscriber A<br/>listening to greeting.hello]
  N --> B[subscriber B<br/>listening to greeting.hello]
  N -.->|not delivered| C[subscriber C<br/>listening to other.topic]
```

That is all of core NATS. Everything else is detail.

### 1.2 Subject

A **subject** is just a name for a channel of messages, written with dots:

```text
market.v1.tick.NSE.INFY
```

Read it left to right, general to specific: _market data, version 1, ticks,
NSE, INFY_. The repo convention is `<domain>.v<N>.<type>[.<qualifier>...]`.

Subjects don't need to be created first. Publishing to a new name just works.

### 1.3 Wildcards (when subscribing)

A subscriber can listen to many subjects at once:

| Subscribe to              | Gets                                              | Redis equivalent   |
| ------------------------- | ------------------------------------------------- | ------------------ |
| `market.v1.tick.NSE.INFY` | INFY ticks only                                   | `SUBSCRIBE`        |
| `market.v1.tick.NSE.*`    | every NSE stock (`*` = exactly one word)          | `PSUBSCRIBE ...:*` |
| `market.v1.tick.>`        | every tick, any exchange (`>` = everything after) | `PSUBSCRIBE ...*`  |

### 1.4 The one rule to remember

> **Core NATS does not store anything.** If no one is subscribed when a
> message is published, the message is gone.

This is the same as Redis pub/sub, and it is perfect for data that is only
useful _right now_, like a tick: a 5-second-old price is useless anyway.

### 1.5 In Go

```go
// subscriber
nc.Subscribe("market.v1.tick.NSE.INFY", func(m *nats.Msg) {
	fmt.Println("got", string(m.Data))
})

// publisher
nc.Publish("market.v1.tick.NSE.INFY", []byte(`{"ltp_paise":187450}`))
```

`nc` is a connection to the server (`*nats.Conn`). `Publish` returns
immediately; it does not wait for anyone to receive the message.

### 1.6 Where the NATS server runs in this repo

There is no separate NATS install. The server runs **inside the `marketd`
process** (started by `messaging.StartServer`). `trader` connects to it over
TCP on port 4222.

```mermaid
flowchart LR
  subgraph marketd["marketd process"]
    SRV{{NATS server}}
    MC[marketd code] <-->|in-memory connection| SRV
  end
  subgraph trader["trader process"]
    TC[trader code]
  end
  TC <-->|"TCP 127.0.0.1:4222"| SRV
```

So if marketd restarts, NATS restarts with it. trader notices, keeps retrying
every second and reconnects on its own (already handled in
`internal/messaging`).

---

## Part 2: JetStream

### 2.1 The problem it solves

Core NATS loses messages when nobody is listening. Sometimes that is not OK:

- trader restarts at 10:02 for 30 seconds; it must still get the 10:01 candle.
- the database is down for a minute; the candles must wait, not vanish.

**JetStream** is a feature _inside the same NATS server_ that **records
messages to disk** so they can be read later. Redis equivalent: Redis
Streams (`XADD` / `XREADGROUP` / `XACK`).

It adds three ideas: **stream**, **consumer**, **ack**.

### 2.2 Stream: the recorder

A **stream** is a recorder attached to some subjects. Every message
published to those subjects is written down, in order, with a number
(the **sequence**).

```text
stream MARKET_CANDLES   records subjects: market.v1.candle.>

 seq  subject                         data
 ───  ──────────────────────────────  ─────────────────────
  1   market.v1.candle.1m.NSE.INFY    09:15 candle
  2   market.v1.candle.1m.NSE.TCS     09:15 candle
  3   market.v1.candle.1m.NSE.INFY    09:16 candle
  4   market.v1.candle.1m.NSE.TCS     09:16 candle
  …
```

A stream has limits that decide when old messages are deleted, for example
"keep 7 days" (`MaxAge`). It is stored on disk under `NATS_STORE_DIR`
(`./data/nats`), so it survives a restart.

### 2.3 Consumer: a bookmark for one reader

A **consumer** is a named **bookmark** in a stream. Each reader has its own
bookmark, so two readers move through the same stream at their own pace, and
each gets every message.

```text
 seq:   1    2    3    4    5    6    7    8
       [■]  [■]  [■]  [■]  [■]  [■]  [■]  [■]
                       ▲                   ▲
                       │                   └── bookmark "trader-candles"
                       └── bookmark "candle-writer" (behind: DB was slow)
```

A **durable** consumer's bookmark is kept by the server. If the reader goes
away and comes back, it continues from its bookmark:

```mermaid
sequenceDiagram
  participant S as stream MARKET_CANDLES
  participant T as trader (bookmark "trader-candles")
  S->>T: seq 10 (10:00 candle)
  Note over T: trader restarts 10:00:30 → 10:03:10
  Note over S: seq 11, 12, 13 recorded meanwhile<br/>(10:01, 10:02, 10:03 candles)
  T->>S: I am back, continue bookmark trader-candles
  S->>T: seq 11, 12, 13
  Note over T: nothing missed
```

### 2.4 Ack: "I'm done with this one"

After a reader has processed a message it sends an **ack**. The bookmark
moves forward only for acked messages. If the reader crashes before acking,
the server **sends the message again** (after `AckWait`, 30 s by default).

```mermaid
sequenceDiagram
  participant S as stream
  participant W as reader
  S->>W: seq 5
  W->>W: process OK
  W->>S: ack 5
  S->>W: seq 6
  Note over W: crashes before ack
  Note over S: 30 s, no ack for 6
  S->>W: seq 6 again
  W->>S: ack 6
```

So a message can arrive **twice**, never zero times. Readers must be fine
with a duplicate (for a database: `INSERT … ON CONFLICT DO NOTHING`).

### 2.5 In Go

```go
js, _ := jetstream.New(nc)

// create the recorder (marketd does this once at start)
js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
	Name:     "MARKET_CANDLES",
	Subjects: []string{"market.v1.candle.>"},
	MaxAge:   7 * 24 * time.Hour,
})

// publish and get a receipt: "stored as seq 42"
ack, _ := js.Publish(ctx, "market.v1.candle.1m.NSE.INFY", data)

// read with a durable bookmark
cons, _ := js.CreateOrUpdateConsumer(ctx, "MARKET_CANDLES", jetstream.ConsumerConfig{
	Durable: "trader-candles",
})
cons.Consume(func(m jetstream.Msg) {
	handle(m.Data())
	m.Ack()
})
```

---

## Part 3: Core NATS and JetStream together

### 3.1 It is one server and one publish

JetStream is not a second system. A stream is really **another subscriber
inside the server that writes everything it hears to disk**. So one publish
can do both things at once:

```mermaid
flowchart LR
  P[publisher] -->|"publish<br/>market.v1.candle.1m.NSE.INFY"| N{{NATS server}}
  N -->|"core: live, now"| L[live subscriber<br/>gets it if connected]
  N -->|"JetStream: recorded"| ST[("stream MARKET_CANDLES<br/>on disk")]
  ST -->|"bookmark 'trader-candles'"| R1[reader 1]
  ST -->|"bookmark 'candle-writer'"| R2[reader 2]
```

- Subjects that **no stream records** behave as pure core NATS: live only.
- Subjects that **a stream records** are also kept, and readers with
  bookmarks can catch up later.

### 3.2 How to choose

| Question about the data                                                           | Use           |
| --------------------------------------------------------------------------------- | ------------- |
| Only useful right now, and there is a lot of it (ticks)                           | **core NATS** |
| Must not be missed, someone must process every one (closed candles, order events) | **JetStream** |

Why not record ticks too, "just in case"? Every recorded message is a disk
write. Thousands of ticks per second written to disk, to be read by no one,
is pure waste. A missed tick is harmless; a missed candle is not.

---

## Part 4: Our app, from websocket tick to TimescaleDB

> Plan for the market-data feature, 1m candles only. 3m/5m are added at the
> end (section 4.12).

### 4.1 The players

| Who                | Lives in | Job                                                                                |
| ------------------ | -------- | ---------------------------------------------------------------------------------- |
| **Kite websocket** | Zerodha  | Sends us ticks for the instruments we ask for                                      |
| **ticker**         | marketd  | Reads the websocket, converts each tick, **publishes** it                          |
| **NATS server**    | marketd  | Delivers ticks live; records candles (JetStream)                                   |
| **candle builder** | marketd  | **Subscribes** to ticks, builds 1m candles in memory, **publishes** closed candles |
| **candle writer**  | marketd  | **Reads** closed candles from JetStream, saves them to TimescaleDB in batches      |
| **trader**         | trader   | **Subscribes** to ticks (live price) and **reads** closed candles (to act on them) |
| **TimescaleDB**    | Postgres | Permanent candle history (charts, backtests)                                       |

Everything market-data related lives in marketd, as the repo rules say;
trader only listens.

### 4.2 The whole picture

```mermaid
flowchart LR
  K[Kite websocket] -->|tick| TK[ticker]
  TK -->|"core publish<br/>market.v1.tick.408065"| N{{NATS}}

  N -->|"subscribe<br/>market.v1.tick.>"| CB["candle builder<br/>(1m candles in memory)"]
  N -->|"subscribe<br/>market.v1.tick.408065"| TR1[trader: live price]

  CB -->|"JetStream publish<br/>market.v1.candle.1m.NSE.INFY<br/>(once a minute)"| ST[("stream MARKET_CANDLES")]

  ST -->|"bookmark 'candle-writer'"| CW[candle writer]
  ST -->|"bookmark 'trader-candles'"| TR2[trader: act on closed candle]
  CW -->|"batch INSERT"| DB[(TimescaleDB<br/>candles table)]

  classDef md fill:#e8f0fe,stroke:#4a6fa5
  class TK,CB,CW md
```

Blue boxes run inside marketd. Ticks travel through **core NATS** (live
only). Candles travel through **JetStream** (recorded).

Tick subjects use the instrument token (INFY is 408065), not the symbol:
symbols like `NIFTY 50` contain spaces, which subjects can't, and every
consumer looks instruments up by token anyway.

### 4.3 Step 0: marketd starts (before 09:15)

In `serve()` of `cmd/marketd/main.go`, in this order:

1. Connect to Postgres.
2. Start the NATS server, connect marketd's own client.
3. **Create the stream** `MARKET_CANDLES` (records `market.v1.candle.>`, keep
   7 days). Only marketd creates streams; this is safe to run on every start.
4. Start the **candle writer** (creates its bookmark `candle-writer`).
5. Start the **candle builder**: it subscribes to `market.v1.tick.>`.
6. Start the **ticker**: connect to the Kite websocket and subscribe to the
   instruments we want (from the `instruments` table).

Subscribers start before the ticker, so no early tick is published to an
empty room. trader can start at any time; it connects to NATS and creates
its own bookmark `trader-candles`.

### 4.4 Step 1: a tick arrives from the websocket

Kite sends a tick for INFY (instrument token 408065):

```text
LastPrice 1874.50   VolumeTraded 50600   Timestamp 09:15:00.4 (exchange time)
```

The **ticker** converts it to our own struct, prices in **paise** (integer,
as the repo rules require), and publishes it on core NATS:

```go
type Tick struct {
	Token    uint32    `json:"token"`     // 408065
	LTPPaise int64     `json:"ltp_paise"` // 187450
	Volume   uint32    `json:"volume"`    // 50600, running total for the day
	OI       uint32    `json:"oi"`        // 0 for equity
	At       time.Time `json:"at"`        // exchange timestamp, UTC
}

nc.Publish("market.v1.tick.408065", data) // returns immediately
```

`ticker.RunAlways` does this for every tick; the broker's stream only
converts Kite's tick to `Tick`. The ticker does nothing else. It never waits for a subscriber and never
touches the database, so the websocket is read at full speed.

### 4.5 Step 2: who receives the tick

NATS delivers that one message to **every** current subscriber:

| Subscriber               | Subscribed to                                                                                                            | Why                                                                                          |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------- |
| candle builder (marketd) | `market.v1.tick.>`                                                                                                       | needs every tick of every instrument to build candles                                        |
| trader                   | `market.v1.tick.>` today (all tokens; per-instrument subjects such as `market.v1.tick.408065` once there are watchlists) | live price: `market/quote` cache, `GET /api/v1/market/quotes`; later stop-loss/target checks |

If trader is down, it simply misses ticks. That is fine: when it comes back,
the next tick is the current price again.

Why does the builder subscribe through NATS rather than get ticks directly
from the ticker in Go? It keeps the ticker and builder independent: the
ticker only publishes, and anything (builder, trader, a debug tool) listens
the same way. Inside marketd this connection is in-memory, so it costs almost
nothing.

### 4.6 Step 3: building the 1m candle

The builder keeps **one forming candle per instrument in memory**:
`map[token]*Candle`. A candle is:

```go
type Candle struct {
	Token      int64
	Exchange   string
	Symbol     string
	Timeframe  string    // "1m"
	Start      time.Time // 09:15:00 for the 09:15–09:16 candle
	OpenPaise  int64
	HighPaise  int64
	LowPaise   int64
	ClosePaise int64
	Volume     int64
}
```

For every tick it asks one question: **which minute does this tick belong
to?** `start := tick.Time.Truncate(time.Minute)` (09:15:40 → 09:15:00). Then:

```mermaid
flowchart TD
  T[tick arrives] --> S{"inside market hours?<br/>09:15–15:30, trading day<br/>(calendar package)"}
  S -- no --> I[ignore for candles]
  S -- yes --> Q{"forming candle for<br/>this instrument?"}
  Q -- no --> NEW["start new candle<br/>open = high = low = close = price"]
  Q -- "yes, same minute" --> UPD["update<br/>high = max, low = min,<br/>close = price, volume += traded"]
  Q -- "yes, tick is in a later minute" --> CLOSE["close old candle → publish it<br/>then start new candle"]
  Q -- "yes, tick is in an earlier minute<br/>(arrived late)" --> I
```

**Volume:** Kite sends `VolumeTraded` as the **day's running total**, not
per tick. The volume of one tick = this total − the previous total for the
same instrument. The builder remembers the previous total per instrument
and updates it on **every** tick, even ticks it ignores for candles (such as
pre-open ticks). The very first tick it ever sees for an instrument has no
previous total, so it adds 0.

**Worked example, INFY** (the builder last saw a day volume of 50,000 from
the pre-open):

| #   | Exchange time | Price ₹ | Day volume | What the builder does                                                       | Candle after the tick                                   |
| --- | ------------- | ------- | ---------- | --------------------------------------------------------------------------- | ------------------------------------------------------- |
| 1   | 09:15:00.4    | 1874.50 | 50,600     | no candle yet → **new 09:15 candle**, +600                                  | O 1874.50 H 1874.50 L 1874.50 C 1874.50 V 600           |
| 2   | 09:15:12.1    | 1876.00 | 51,100     | same minute → update, +500                                                  | O 1874.50 **H 1876.00** L 1874.50 **C 1876.00** V 1,100 |
| 3   | 09:15:40.7    | 1872.25 | 52,000     | same minute → update, +900                                                  | O 1874.50 H 1876.00 **L 1872.25** **C 1872.25** V 2,000 |
| 4   | 09:15:59.8    | 1873.00 | 52,300     | same minute → update, +300                                                  | O 1874.50 H 1876.00 L 1872.25 **C 1873.00** V 2,300     |
| 5   | 09:16:00.3    | 1873.50 | 52,450     | **later minute** → close & publish 09:15 candle; **new 09:16 candle**, +150 | 09:16: O 1873.50 H 1873.50 L 1873.50 C 1873.50 V 150    |

The 09:15 candle that gets published at row 5:
`O 1874.50  H 1876.00  L 1872.25  C 1873.00  V 2,300`.

**What if no tick comes?** An illiquid stock may not trade at 09:16 at all,
so "the next tick closes the candle" would leave its 09:15 candle open for
a long time. So the builder also has a **1-second timer**: every second it
closes any candle whose minute ended more than 2 seconds ago (the 2 s is a
grace period for late ticks). If a stock didn't trade during a whole minute,
no candle is made for that minute, the same as Kite's historical data.

**One goroutine owns the map.** The builder subscribes with
`nc.ChanSubscribe("market.v1.tick.>", ticks)`, which drops each tick into a
Go channel instead of calling a function. One goroutine runs a `select` loop
that reads that channel and the 1-second timer, so nothing else touches the
candles and no locks are needed:

```go
for {
	select {
	case <-ctx.Done():
		return
	case m := <-ticks: // a tick from NATS
		b.onTick(m)     // update / close / start candles
	case now := <-timer.C: // every second
		b.closeDue(now) // close candles whose minute ended > 2 s ago
	}
}
```

In Redis you would get this safety from a Lua script; here it comes from
having one owner.

### 4.7 Step 4: where JetStream comes in (candle closed)

When a candle closes (row 5 above, or the timer), the builder publishes it
**with JetStream**, not core NATS:

```go
msgID := fmt.Sprintf("1m.%d.%d", c.Token, c.Start.Unix()) // e.g. 1m.408065.1793762100
js.Publish(ctx, "market.v1.candle.1m.NSE.INFY", data, jetstream.WithMsgID(msgID))
```

- The stream `MARKET_CANDLES` records it on disk, e.g. as seq 1,234.
- `js.Publish` waits for the receipt, so the builder knows it was stored.
- `WithMsgID` gives each candle a unique ID. If the same candle is published
  twice within 2 minutes (e.g. after a restart), the stream keeps one copy.

Now the two readers pick it up from the stream, each with its own bookmark:

| Reader                  | Bookmark                                        | What it does with a closed candle                      |
| ----------------------- | ----------------------------------------------- | ------------------------------------------------------ |
| trader                  | `trader-candles` (only `market.v1.candle.1m.>`) | runs its logic on the finished 09:15 candle, then acks |
| candle writer (marketd) | `candle-writer` (all candles)                   | saves it to TimescaleDB, then acks                     |

This is where JetStream earns its place: if trader was restarting at 09:16,
or the database was down, the candle **waits in the stream** until they come
back. With core NATS it would be lost.

### 4.8 Step 5: when candles reach TimescaleDB

The **candle writer** is a loop in marketd:

1. Ask the stream for up to 500 candles, waiting at most 1 second
   (`cons.Fetch(500, jetstream.FetchMaxWait(time.Second))`).
2. Write the whole batch in **one** insert into the `candles` hypertable,
   with `ON CONFLICT DO NOTHING` (primary key: token, timeframe, start), so a
   duplicate does no harm.
3. Only after the database commit, **ack** the batch. If the insert fails,
   it does not ack, and the stream redelivers those candles later.

At 09:16:00, around 500 instruments close their 09:15 candle at once. The
writer picks them up in one batch and they are in TimescaleDB about **1–2
seconds after the minute ends**.

The builder never writes to the database itself. The tick path stays fast,
and a slow or down database only makes the writer fall behind; candles wait
safely in the stream (up to its 7-day limit).

### 4.9 Where a candle lives during its life

| Time                | State of the 09:15 INFY candle      | Stored where                               |
| ------------------- | ----------------------------------- | ------------------------------------------ |
| 09:15:00 – 09:16:00 | forming, changes on every tick      | marketd **memory** only                    |
| 09:16:00.3          | closed, published                   | **JetStream stream** on disk (kept 7 days) |
| ~09:16:01           | saved by the writer                 | **TimescaleDB**, permanently               |
| after 7 days        | removed from the stream by `MaxAge` | TimescaleDB only                           |

### 4.10 The full timeline

```mermaid
sequenceDiagram
  participant K as Kite WS
  participant TK as ticker
  participant N as NATS
  participant CB as candle builder
  participant TR as trader
  participant ST as stream MARKET_CANDLES
  participant CW as candle writer
  participant DB as TimescaleDB

  K->>TK: INFY 1874.50 @09:15:00.4
  TK->>N: publish market.v1.tick.408065
  N->>CB: tick
  N->>TR: tick (live price)
  Note over CB: new 09:15 candle

  K->>TK: more ticks until 09:15:59.8
  Note over CB: high / low / close / volume updated

  K->>TK: INFY 1873.50 @09:16:00.3
  TK->>N: publish tick
  N->>CB: tick (minute changed)
  CB->>ST: JetStream publish 09:15 candle
  ST-->>CB: stored, seq 1234
  Note over CB: new 09:16 candle

  ST->>TR: seq 1234 (bookmark trader-candles)
  TR->>ST: ack
  CW->>ST: fetch up to 500, wait 1 s
  ST->>CW: seq 1234 + other instruments' 09:15 candles
  CW->>DB: one batch INSERT … ON CONFLICT DO NOTHING
  CW->>ST: ack batch
```

### 4.11 When something goes wrong

| What happens          | Ticks                         | Closed candles                                                                                                       |
| --------------------- | ----------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| trader down for 5 min | missed (fine, they are stale) | waiting in the stream; delivered when trader is back                                                                 |
| TimescaleDB down      | not affected                  | waiting in the stream; written when the DB is back                                                                   |
| marketd restarts      | none while down               | stream is on disk, nothing lost; the **forming** candle in memory is lost, so the current minute's candle is partial |
| Kite websocket drops  | none                          | no new candles; open candles are closed by the timer                                                                 |

The partial candle after a marketd restart is accepted for v1. A later
improvement can rebuild it from Kite historical data.

### 4.12 Adding 3m and 5m later

Only the builder changes:

- its map becomes one forming candle **per instrument per timeframe**;
- each tick updates the 1m, 3m and 5m candles; the start is
  `tick.Time.Truncate(3 * time.Minute)` and so on (IST is UTC+5:30, and 330
  minutes divides by 1, 3, 5 and 15, so these boundaries land on 09:15,
  09:18, 09:20 … as expected. **Hourly would not**: truncating to an hour
  gives :30 boundaries in IST, so 1h needs "minutes since 09:15" maths);
- closed candles go to `market.v1.candle.3m.NSE.INFY`, `…5m…`.

The stream already records `market.v1.candle.>`, so it records them without
any change. trader chooses what it reads by its filter
(`market.v1.candle.5m.>`), and the writer stores them all.

**Not daily.** The builder never makes a 1d candle: the official close is
the weighted average price of the last 30 minutes, which ticks can't give
us. Daily candles are downloaded from the broker after the close into
`candles_1d` (`TIMESCALEDB_GUIDE.md` 4.5).

### 4.13 Subjects at a glance

| Subject                                   | Kind                               | Published by   | Read by                                                    |
| ----------------------------------------- | ---------------------------------- | -------------- | ---------------------------------------------------------- |
| `market.v1.tick.<exchange>.<symbol>`      | core NATS (live only)              | ticker         | candle builder, trader                                     |
| `market.v1.candle.1m.<exchange>.<symbol>` | JetStream, stream `MARKET_CANDLES` | candle builder | trader (`trader-candles`), candle writer (`candle-writer`) |

### 4.14 Watching it yourself

With the `nats` command-line tool
(`go install github.com/nats-io/natscli/nats@latest`) and marketd running:

```bash
nats sub 'market.v1.tick.408065'            # live INFY ticks scrolling by
nats sub 'market.v1.candle.1m.>'            # a burst of candles every minute
nats stream info MARKET_CANDLES             # how many candles are stored
nats consumer info MARKET_CANDLES candle-writer   # is the writer keeping up?
```

---

## Words used in this guide

| Word                | Meaning                                                         |
| ------------------- | --------------------------------------------------------------- |
| Subject             | Name of a message channel, e.g. `market.v1.tick.NSE.INFY`       |
| Publish / subscribe | Send to a subject / receive from a subject                      |
| Core NATS           | Live delivery only; nothing stored                              |
| JetStream           | Feature in the same server that records messages to disk        |
| Stream              | The recorder: stores messages of some subjects, in order        |
| Sequence (seq)      | A message's number in a stream                                  |
| Consumer / bookmark | A reader's position in a stream; durable = kept by the server   |
| Ack                 | "Done with this message"; without it, the message is sent again |

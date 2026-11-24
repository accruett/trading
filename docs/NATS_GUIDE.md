# NATS and JetStream, from basics to our app

This guide builds up in four parts, each using only what came before:

1. [Core NATS](#part-1-core-nats): sending messages to whoever is listening right now
2. [JetStream](#part-2-jetstream): keeping messages so nobody misses them
3. [Both together](#part-3-core-nats-and-jetstream-together): one server, one publish, two behaviours
4. [Our app today](#part-4-our-app-today-live-ticks): live ticks from the Kite websocket to trader

If you know Redis: Part 1 is Redis pub/sub, Part 2 is Redis Streams.

> Parts 1–3 describe NATS itself. Their candle names (`MARKET_CANDLES`,
> `trader-candles`, …) are examples to explain the ideas, not a design.
> Part 4 is what the repo has today.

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

## Part 4: Our app today: live ticks

### 4.1 What is built

```mermaid
flowchart LR
  K[Kite websocket] -->|tick| TK["ticker (marketd)"]
  TK -->|"core publish<br/>market.v1.tick.408065"| N{{NATS}}
  N -->|"subscribe<br/>market.v1.tick.>"| TR["trader: live price<br/>(market/quote)"]
```

- The **ticker** in marketd reads the Kite websocket, converts each tick to
  `ticker.Tick` (prices in paise, time in UTC) and publishes it on core
  NATS. It never waits for a subscriber and never touches the database.
- **trader** subscribes to `market.v1.tick.>` and keeps the latest tick per
  token for `GET /api/v1/market/quotes`. If trader is down it misses ticks,
  which is fine: the next tick is the current price again.
- Tick subjects use the instrument token (INFY is 408065), not the symbol:
  symbols like `NIFTY 50` contain spaces, which subjects can't.

The real subjects and streams are listed in `docs/architecture/reference.md`.

### 4.2 Next

1m candles from live ticks are in progress. This part grows as they are built.

### 4.3 Watching it yourself

With the `nats` command-line tool
(`go install github.com/nats-io/natscli/nats@latest`) and marketd running:

```bash
nats sub 'market.v1.tick.408065'   # live INFY ticks scrolling by
```

---

## Words used in this guide

| Word                | Meaning                                                         |
| ------------------- | --------------------------------------------------------------- |
| Subject             | Name of a message channel, e.g. `market.v1.tick.408065`         |
| Publish / subscribe | Send to a subject / receive from a subject                      |
| Core NATS           | Live delivery only; nothing stored                              |
| JetStream           | Feature in the same server that records messages to disk        |
| Stream              | The recorder: stores messages of some subjects, in order        |
| Sequence (seq)      | A message's number in a stream                                  |
| Consumer / bookmark | A reader's position in a stream; durable = kept by the server   |
| Ack                 | "Done with this message"; without it, the message is sent again |

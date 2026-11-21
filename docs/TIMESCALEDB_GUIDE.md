# TimescaleDB guide

TimescaleDB is **Postgres with extra features for time-series data**. We use
it to store candles. If you know Postgres, you already know 90% of it.

> **Status.** Built: the extension (`00001_init`). In progress: the
> `candles_1m` hypertable (`00008_candles_1m`). Not built yet: `candles_1d`
> ([4.5](#45-daily-candles-candles_1d)), compression, retention, continuous
> aggregates ([Part 5](#part-5-later-compression-retention-continuous-aggregates)).
> How candles reach the database: `docs/NATS_GUIDE.md` Part 4.

## TL;DR: five things to remember

1. A **hypertable** is a normal table that TimescaleDB splits by time into
   small pieces called **chunks**. You still use plain SQL on it.
2. Always filter on the time column (`start_at >= …`). Then only the chunks
   you need are read.
3. Every primary key or `UNIQUE` index must **include the time column**.
4. `time_bucket('5 minutes', start_at)` is how you `GROUP BY` time.
   `first()` / `last()` give a candle's open and close.
5. Intraday candles: store 1m only; 3m/5m/15m/1h are derived from them.
   Daily candles are **not** derived: they come from the broker after the
   close, into `candles_1d` ([4.5](#45-daily-candles-candles_1d)).
   Compression and continuous aggregates come later, as new migrations.

**Contents**

1. [What it is](#part-1-what-it-is)
2. [Hypertables](#part-2-hypertables)
3. [Querying by time](#part-3-querying-by-time)
4. [Our table: `candles_1m`](#part-4-our-table-candles_1m)
5. [Later: compression, retention, continuous aggregates](#part-5-later-compression-retention-continuous-aggregates)
6. [Cheat sheet](#part-6-cheat-sheet)
7. [Appendix: how big is a row?](#appendix-how-big-is-a-row)

---

## Part 1: What it is

**In short:** a plugin inside our normal Postgres server. There is no second
server, port or connection string.

```mermaid
flowchart LR
  M[marketd] -->|pgx| PG[("Postgres 17<br/>port 5432")]
  T[trader] -->|pgx| PG
  PG --> N["normal tables<br/>users, instruments, ..."]
  PG --> TS{{"timescaledb plugin"}}
  TS -->|manages| H["hypertables<br/>candles_1m"]
```

- Docker image: `timescale/timescaledb:2.17.2-pg17` (Postgres 17 with the plugin).
- Turned on once, by our first migration:
  `CREATE EXTENSION IF NOT EXISTS timescaledb;`
- pgx, sqlc, transactions, `EXPLAIN`: all unchanged.

**Why we need it.** Candles pile up fast: ~500 instruments × 375 minutes ×
~250 trading days ≈ **47 million rows a year**. A plain table works, but its
index keeps growing and old data is never smaller. TimescaleDB keeps recent
queries fast and (later) old data small.

**What it adds:**

| Feature               | One-line meaning                                    |
| --------------------- | --------------------------------------------------- |
| Hypertable            | Table auto-split by time into chunks                |
| `time_bucket`         | `GROUP BY` "every 5 minutes", "every day"           |
| `first` / `last`      | Value from the earliest / latest row in a group     |
| Compression           | Old chunks stored ~90% smaller                      |
| Retention             | Delete old chunks instantly                         |
| Continuous aggregates | Auto-updated views, e.g. 5m candles from 1m candles |

---

## Part 2: Hypertables

### 2.1 The idea

**In short:** one table on the outside, many small tables (chunks) inside,
one per time range.

```text
                    candles_1m   ← you only ever use this name
                         │
     ┌───────────────┬───┴───────────┬───────────────┐
     ▼               ▼               ▼               ▼
  chunk 1         chunk 2         chunk 3         chunk 4
  Oct 30–Nov 6    Nov 6–Nov 13    Nov 13–Nov 20   Nov 20–Nov 27  ← new rows go here
```

TimescaleDB creates chunks on its own, sends each inserted row to the right
one, and skips the ones a query doesn't need. You never touch chunks by name.

### 2.2 Creating one

Create a normal table, then convert it, in the same migration:

```sql
CREATE TABLE candles_1m (
  instrument_token bigint      NOT NULL,
  start_at         timestamptz NOT NULL,
  -- … price columns …
  PRIMARY KEY (instrument_token, start_at)
);
SELECT create_hypertable('candles_1m', by_range('start_at', INTERVAL '7 days'));
```

- `start_at` is the **time column**: what the table is split by. Must be `NOT NULL`.
- `7 days` is the **chunk interval**: how much time one chunk holds.
- Convert while the table is **empty** (converting a full table locks it and copies everything).

### 2.3 Rule 1: filter on time

**In short:** put a `start_at` range in `WHERE`, and TimescaleDB reads only the
matching chunks.

```sql
SELECT * FROM candles_1m
WHERE instrument_token = 408065
  AND start_at >= now() - INTERVAL '2 days';
```

```text
  chunk 1     chunk 2     chunk 3      chunk 4
  skipped     skipped     read ✓       read ✓
```

This is called **chunk exclusion**. It works with `now()` and with query
parameters (`$1`), so sqlc queries get it too.

`ORDER BY start_at DESC LIMIT 1` (latest candle) is also fast without a
range: chunks are read newest first.

### 2.4 Rule 2: the time column goes in every unique key

**In short:** each chunk has its own indexes, so uniqueness is only checked
inside one chunk. Including the time column makes that enough.

```sql
PRIMARY KEY (instrument_token, start_at)   -- ✓ what we use
PRIMARY KEY (id)                           -- ✗ error
UNIQUE (instrument_token)                  -- ✗ error
```

That's why candles have no `id` column. The natural key (instrument, minute)
is the primary key, and it's also what `ON CONFLICT DO NOTHING` uses to skip
a duplicate.

Also:

- Foreign keys **to** a hypertable are not supported. You won't need them.
- We don't add a foreign key **from** `candles_1m` to `instruments`:
  `instruments` is replaced daily, and candle history must stay.

### 2.5 Picking the chunk interval

**In short:** the newest chunk should fit easily in memory (rule of thumb:
under 25% of RAM). 7 days is fine for us.

| Instruments | Rows per 7-day chunk | Chunk size |
| ----------- | -------------------- | ---------- |
| 7 (today)   | ~13,000              | ~2 MB      |
| 500         | ~940,000             | ~145 MB    |
| 5,000       | ~9.4 million         | ~1.5 GB    |

(Based on ~155 bytes per row; see the [Appendix](#appendix-how-big-is-a-row).)

You can change it later. It only affects new chunks:

```sql
SELECT set_chunk_time_interval('candles_1m', INTERVAL '1 day');
```

---

## Part 3: Querying by time

### 3.1 `time_bucket` = `GROUP BY` time

**In short:** it rounds a timestamp down to the start of its bucket, like
Go's `t.Truncate(5 * time.Minute)`.

```text
time_bucket('5 minutes', 09:17)  →  09:15
time_bucket('5 minutes', 09:19)  →  09:15
time_bucket('5 minutes', 09:20)  →  09:20
```

5m candles from 1m candles:

```sql
SELECT time_bucket(INTERVAL '5 minutes', start_at) AS bucket,
       first(open_paise, start_at) AS open_paise,   -- open of the earliest minute
       max(high_paise)             AS high_paise,
       min(low_paise)              AS low_paise,
       last(close_paise, start_at) AS close_paise,  -- close of the latest minute
       sum(volume)                 AS volume
FROM candles_1m
WHERE instrument_token = 408065
  AND start_at >= '2026-11-20 09:15+05:30'
  AND start_at <  '2026-11-20 15:30+05:30'
GROUP BY bucket
ORDER BY bucket;
```

Example (₹, to keep it readable):

| 1m             | O                 | H               | L               | C                | V              |
| -------------- | ----------------- | --------------- | --------------- | ---------------- | -------------- |
| 09:15          | 1874.50           | 1876.00         | 1872.25         | 1873.00          | 2,300          |
| 09:16          | 1873.50           | 1875.00         | 1873.00         | 1874.75          | 1,800          |
| 09:17          | 1874.75           | 1879.00         | 1874.50         | 1878.25          | 3,100          |
| 09:18          | 1878.25           | 1878.50         | 1871.00         | 1871.50          | 4,000          |
| 09:19          | 1871.50           | 1873.00         | 1870.25         | 1872.00          | 2,200          |
| **09:15 (5m)** | **1874.50** first | **1879.00** max | **1870.25** min | **1872.00** last | **13,400** sum |

`first(x, start_at)` means "x from the row with the smallest `start_at`".
Always pass the time column as the second argument.

### 3.2 IST boundaries

**In short:** buckets are counted in UTC. Minute buckets line up with IST
by luck; hours and days need a hint.

| Bucket              | Without a hint     | Write this                                                            |
| ------------------- | ------------------ | --------------------------------------------------------------------- |
| 1, 3, 5, 15, 30 min | 09:15, 09:20 … ✓   | `time_bucket('5 minutes', start_at)`                                  |
| 1 hour              | 09:30, 10:30 … ✗   | `time_bucket('1 hour', start_at, origin => '2000-01-03 09:15+05:30')` |

Why minutes work: IST is UTC+5:30 = 330 minutes, and 330 divides by 1, 3, 5,
15 and 30. When you add a new timeframe, check one bucket by hand.

**No daily bucket.** Bucketing a day of 1m candles gives the wrong close:
the exchange's official close is the weighted average price of the last 30
minutes, not the last trade. Daily candles come from the broker instead
([4.5](#45-daily-candles-candles_1d)).

### 3.3 Missing minutes

If a stock didn't trade at 10:42, there is no 10:42 row and no bucket for it.
That's correct for candles (Kite does the same). If a chart ever needs a row
for every minute, use `time_bucket_gapfill` with `locf` ("carry the last
value forward").

### 3.4 sqlc or hand-written pgx?

| Query uses                                                | Write it with                                         |
| --------------------------------------------------------- | ----------------------------------------------------- |
| plain SQL (`WHERE`, `ORDER BY`, `INSERT`)                 | sqlc, as usual                                        |
| `time_bucket`, `first`, `last`, other Timescale functions | hand-written pgx in the feature package (`CLAUDE.md`) |

sqlc doesn't know the types of Timescale functions.

---

## Part 4: Our table: `candles_1m`

### 4.1 The schema

```sql
-- 00008_candles_1m.sql
CREATE TABLE candles_1m (
  instrument_token bigint      NOT NULL,
  start_at         timestamptz NOT NULL,   -- start of the minute
  open_paise       bigint      NOT NULL,
  high_paise       bigint      NOT NULL,
  low_paise        bigint      NOT NULL,
  close_paise      bigint      NOT NULL,
  volume           bigint      NOT NULL,   -- traded in this minute (0 for indices)
  PRIMARY KEY (instrument_token, start_at)
);
SELECT create_hypertable('candles_1m', by_range('start_at', INTERVAL '7 days'));
```

| Choice                                     | Why                                               |
| ------------------------------------------ | ------------------------------------------------- |
| `start_at timestamptz`                     | time column; UTC like every timestamp in the repo |
| `PRIMARY KEY (instrument_token, start_at)` | includes time (Rule 2); blocks duplicates         |
| prices in `bigint` paise                   | repo rule; also compresses well                   |
| 7-day chunks                               | right size today and at 500+ instruments          |
| table per timeframe (`_1m`)                | intraday timeframes come from it (Part 5)         |
| no foreign key to `instruments`            | history must outlive the daily instruments list   |

The primary key index covers the usual queries ("one instrument, a time
range" and "latest candle"). No extra index needed.

### 4.2 Writing: the candle writer

**In short:** one `INSERT` per batch of up to 500 candles, ignoring
duplicates.

JetStream may deliver the same candle twice (`NATS_GUIDE.md` 4.8), so a
duplicate must be skipped, not fail the batch:

```sql
INSERT INTO candles_1m (instrument_token, start_at, open_paise, high_paise,
                        low_paise, close_paise, volume)
SELECT * FROM unnest($1::bigint[], $2::timestamptz[], $3::bigint[], $4::bigint[],
                     $5::bigint[], $6::bigint[], $7::bigint[])
ON CONFLICT DO NOTHING;
```

- `unnest` turns seven Go slices (one per column) into rows: 500 candles,
  one round trip.
- `ON CONFLICT DO NOTHING` skips rows whose primary key already exists.

**Why not `COPY` (`pool.CopyFrom`)?** It's faster, but it has no
`ON CONFLICT`, so a single duplicate fails the whole batch. For a large
historical backfill, `COPY` into a temp table, then
`INSERT … SELECT … ON CONFLICT DO NOTHING`.

### 4.3 Reading

```sql
-- one instrument since a time, oldest first
SELECT start_at, open_paise, high_paise, low_paise, close_paise, volume
FROM candles_1m
WHERE instrument_token = $1 AND start_at >= $2
ORDER BY start_at;

-- latest candle of every instrument
SELECT DISTINCT ON (instrument_token) *
FROM candles_1m
WHERE start_at >= now() - INTERVAL '1 day'
ORDER BY instrument_token, start_at DESC;
```

For "today", work out midnight IST in Go and pass it as a parameter. Don't
do time zones in SQL:

```go
now := time.Now().In(config.IST)
dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, config.IST)
rows, err := pool.Query(ctx, q, token, dayStart) // same instant, sent as UTC
```

### 4.4 A candle's life

| When        | The 09:15 INFY candle is in                    |
| ----------- | ---------------------------------------------- |
| 09:15–09:16 | marketd memory (still forming)                 |
| ~09:16:00   | JetStream `MARKET_CANDLES` (kept 7 days)       |
| ~09:16:01   | `candles_1m`, newest chunk                     |
| after 30 d  | same chunk, compressed (once Part 5 is set up) |
| forever     | `candles_1m` (we don't delete candles)         |

### 4.5 Daily candles: `candles_1d`

> Planned, not built. Its own feature (an end-of-day job in marketd).

**In short:** one row per instrument per trading day, downloaded from the
broker's historical API after the session ends. Not built from `candles_1m`.

**Why not from 1m candles?** The official close is the weighted average
price of the last 30 minutes of trading. The last 1m candle's close is the
last trade, which is usually a different number. Daily indicators and
backtests must use the official close.

```sql
CREATE TABLE candles_1d (
  instrument_token bigint NOT NULL,
  trading_day      date   NOT NULL,   -- calendar day: date, not timestamptz
  open_paise       bigint NOT NULL,
  high_paise       bigint NOT NULL,
  low_paise        bigint NOT NULL,
  close_paise      bigint NOT NULL,   -- official close from the broker
  volume           bigint NOT NULL,
  PRIMARY KEY (instrument_token, trading_day)
);
```

| Choice                           | Why                                                                    |
| -------------------------------- | ---------------------------------------------------------------------- |
| `trading_day date`               | a day has no time of day; `date` can't shift a day between IST and UTC |
| plain table, not hypertable      | ~500 instruments × 250 days ≈ 125k rows a year; nothing to split       |
| upsert (`ON CONFLICT DO UPDATE`) | the broker's value is the truth, so a rerun or late correction wins    |

Before relying on it, compare one day's close from the broker with the NSE
bhavcopy close.

---

## Part 5: Later: compression, retention, continuous aggregates

> None of this is set up yet. Each one is a new migration when we need it.

### 5.1 Compression

**In short:** squeeze old chunks to ~10% of their size. Queries stay the same.

TimescaleDB rewrites an old chunk column by column, grouping each
instrument's values together. Nearby prices are similar, so they pack very
tightly.

```sql
-- +goose Up
ALTER TABLE candles_1m SET (
  timescaledb.compress,
  timescaledb.compress_segmentby = 'instrument_token',  -- group by instrument
  timescaledb.compress_orderby   = 'start_at DESC'      -- sorted by time
);
SELECT add_compression_policy('candles_1m', INTERVAL '30 days');

-- +goose Down
SELECT remove_compression_policy('candles_1m');
SELECT decompress_chunk(c, true) FROM show_chunks('candles_1m') c;
ALTER TABLE candles_1m SET (timescaledb.compress = false);
```

- `segmentby`: the column you filter with `=` (instrument). "INFY in March"
  only unpacks INFY.
- The **policy** is a background job inside TimescaleDB that compresses
  chunks older than 30 days. No Go code.
- Writing into a compressed chunk works but is slow, so only compress chunks
  you've stopped writing to.
- TimescaleDB 2.18+ calls this **columnstore** (`add_columnstore_policy`).
  Same idea; use the names for the installed version.

### 5.2 Retention

**In short:** drop chunks older than a limit, instantly.

```sql
SELECT add_retention_policy('candles_1m', INTERVAL '2 years');
```

Probably **not** for candles: backtests need the history, and compressed
candles are small. Useful for data that really expires (for example, raw
ticks, if we ever stored them).

### 5.3 Continuous aggregates

**In short:** a view like `candles_5m` that TimescaleDB keeps up to date from
`candles_1m`, recalculating only what changed.

```mermaid
flowchart LR
  W[candle writer] -->|INSERT| C1[(candles_1m)]
  C1 -->|"refreshed every minute"| C5[(candles_5m)]
  B[end-of-day job] -->|"upsert from broker"| CD[(candles_1d)]
  Q[charts, backtests] -->|SELECT| C5
  Q -->|SELECT| CD
```

Only intraday timeframes are aggregates. `candles_1d` is a plain table
filled from the broker ([4.5](#45-daily-candles-candles_1d)).

```sql
-- +goose NO TRANSACTION

-- +goose Up
CREATE MATERIALIZED VIEW candles_5m WITH (timescaledb.continuous) AS
SELECT instrument_token,
       time_bucket(INTERVAL '5 minutes', start_at) AS bucket,
       first(open_paise, start_at) AS open_paise,
       max(high_paise)             AS high_paise,
       min(low_paise)              AS low_paise,
       last(close_paise, start_at) AS close_paise,
       sum(volume)                 AS volume
FROM candles_1m
GROUP BY instrument_token, bucket
WITH NO DATA;

SELECT add_continuous_aggregate_policy('candles_5m',
  start_offset      => INTERVAL '3 days',     -- recheck this far back
  end_offset        => INTERVAL '5 minutes',  -- skip the bucket still forming
  schedule_interval => INTERVAL '1 minute');  -- run every minute

-- +goose Down
DROP MATERIALIZED VIEW candles_5m;
```

Things that will bite you:

- **`-- +goose NO TRANSACTION` is required.** This kind of view can't be
  created inside a transaction, and goose wraps each migration in one.
- **Name the bucket `bucket`, not `start_at`.** In `GROUP BY`, Postgres picks
  the table's `start_at` column over your alias, and you'd silently group by
  minute.
- **`WITH NO DATA`** creates it empty; the policy fills it. To fill all
  history at once, run `CALL refresh_continuous_aggregate('candles_5m', NULL, NULL);`
  in `make db-shell`.
- **The newest bucket lags** by up to a minute. To include not-yet-refreshed
  rows: `ALTER MATERIALIZED VIEW candles_5m SET (timescaledb.materialized_only = false);`
- Hourly views need the IST hint from [3.2](#32-ist-boundaries). There is
  no daily view: see [4.5](#45-daily-candles-candles_1d).

**Continuous aggregate or candle builder?** (`NATS_GUIDE.md` 4.12)

| Need                                      | Use                                  |
| ----------------------------------------- | ------------------------------------ |
| trader acts the moment a 5m candle closes | candle builder → JetStream (instant) |
| charts, backtests, a year of 5m candles   | continuous aggregate (no Go code)    |

---

## Part 6: Cheat sheet

### 6.1 Look inside (`make db-shell`)

```sql
\dx                                                  -- extensions and versions
\d candles_1m                                        -- columns and indexes
SELECT * FROM timescaledb_information.hypertables;  -- which tables are hypertables

SELECT chunk_name, range_start, range_end, is_compressed
FROM timescaledb_information.chunks
WHERE hypertable_name = 'candles_1m' ORDER BY range_start;

SELECT pg_size_pretty(hypertable_size('candles_1m')); -- total size
SELECT * FROM timescaledb_information.jobs;           -- background policies
SELECT * FROM timescaledb_information.job_stats;      -- did they run? fail?

EXPLAIN SELECT * FROM candles_1m
WHERE start_at >= now() - INTERVAL '1 day';           -- which chunks are read
```

pgAdmin (`make pgadmin`) shows chunks under the `_timescaledb_internal`
schema. Look, don't touch.

### 6.2 Migrations

- Hypertables, compression and policies are created in goose migrations,
  never by hand on prod.
- Continuous aggregates need `-- +goose NO TRANSACTION`.
- `-- +goose Up` / `-- +goose Down` must start at the beginning of the line.
  Goose rejects indented annotations.
- sqlc reads the `CREATE TABLE` and ignores `SELECT create_hypertable(…)`.

### 6.3 Upgrading TimescaleDB

1. Bump the pinned image in `deploy/docker-compose.yml` (exact version, never `latest`).
2. `make up`
3. Open a fresh session with `psql -X` and run, as the **first** command:
   `ALTER EXTENSION timescaledb UPDATE;`
4. Read the release notes for renamed functions (e.g. compression →
   columnstore in 2.18).

### 6.4 Common errors

| You see                                                      | Fix                                               |
| ------------------------------------------------------------ | ------------------------------------------------- |
| `cannot create a unique index without the column "start_at"` | add `start_at` to the key (Rule 2)                |
| recent-data query is slow                                    | add a `start_at` range to `WHERE` (Rule 1)        |
| `… cannot run inside a transaction block`                    | add `-- +goose NO TRANSACTION`                    |
| hourly candles start at 09:30                                | add `origin => '2000-01-03 09:15+05:30'`          |
| newest 5m bucket missing                                     | refresh lag; set `materialized_only = false`      |
| batch insert fails with `duplicate key`                      | use `INSERT … ON CONFLICT DO NOTHING`, not `COPY` |

---

## Appendix: how big is a row?

**In short:** ~155 bytes per `candles_1m` row, including its two index
entries. This is plain Postgres storage, not TimescaleDB.

### The numbers

| Part                                                                                   | Bytes    |
| -------------------------------------------------------------------------------------- | -------- |
| Row header (23, padded to 24)                                                          | 24       |
| 7 columns × 8 bytes                                                                    | 56       |
| Line pointer                                                                           | 4        |
| **Row**                                                                                | **84**   |
| Primary key index entry (28 bytes, pages ~80% full)                                    | ~35      |
| `start_at` index that `create_hypertable` adds by default (check with `\d candles_1m`) | ~35      |
| **Total**                                                                              | **~155** |

Measure it once there's real data (a few thousand rows or more; tiny tables
look much bigger per row):

```sql
SELECT pg_size_pretty(hypertable_size('candles_1m')) AS total,
       hypertable_size('candles_1m') / NULLIF(count(*), 0) AS bytes_per_row
FROM candles_1m;
```

### What's in a page

Postgres stores data in **8 KB pages**. Each page fills from both ends:

```text
┌───────────────────────────────────────────────┐
│ page header (24 B)                            │
│ line pointers → [1][2][3] …                   │  grow forwards
│                 free space                    │
│               … [row 3][row 2][row 1]         │  grow backwards
└───────────────────────────────────────────────┘
```

**Line pointer (4 bytes).** A slot at the front of the page: "row 3 starts at
byte X and is Y bytes long". A row's address (**ctid**) is
`(page, slot)`, e.g. `(12, 3)`. Indexes store that address. Because they
point at the slot, not the bytes, Postgres can move rows inside a page to
tidy up and only update the slot.

**Row header (24 bytes).** Bookkeeping on every row, mostly so many
transactions can read and write at once without blocking (**MVCC**):

| Field  | What it's for                                             |
| ------ | --------------------------------------------------------- |
| `xmin` | transaction that inserted the row                         |
| `xmax` | transaction that deleted or updated it (0 while alive)    |
| `cid`  | which statement inside that transaction                   |
| `ctid` | the row's address, or its newer version's after an UPDATE |
| flags  | column count, "has NULLs", "insert is committed", …       |
| `hoff` | where the column data starts                              |

A transaction sees a row if `xmin` committed before it started and `xmax`
didn't. An `UPDATE` never edits in place: it marks the old row with `xmax`
and writes a new one. Candles are insert-only, so they never pay for that.

The header is 23 bytes, padded to 24 because the first `bigint` column must
start on an 8-byte boundary. There's no NULL bitmap because every column is
`NOT NULL`.

**Index entry (28 bytes).** 8-byte header (mostly the 6-byte ctid of the
row it points to) + 16-byte key + 4-byte line pointer.

See the hidden fields yourself:

```sql
SELECT ctid, xmin, xmax, instrument_token, start_at FROM candles_1m LIMIT 3;
```

---

## Words used in this guide

| Word                 | Meaning                                                     |
| -------------------- | ----------------------------------------------------------- |
| Hypertable           | Table TimescaleDB splits by time; used like a normal table  |
| Time column          | The column it's split by (`start_at`)                       |
| Chunk                | One internal table holding one time range                   |
| Chunk interval       | Time range per chunk (7 days for us)                        |
| Chunk exclusion      | Skipping chunks outside the query's time range              |
| `time_bucket`        | Rounds a time down to its bucket; for `GROUP BY` time       |
| `first` / `last`     | Value from the earliest / latest row in a group             |
| Compression          | Old chunks stored column-wise, much smaller                 |
| Retention policy     | Job that drops chunks older than a limit                    |
| Continuous aggregate | View kept up to date incrementally (e.g. `candles_5m`)      |
| Policy / job         | Background task TimescaleDB runs on its own                 |
| ctid                 | A row's physical address: (page, slot)                      |
| MVCC                 | How Postgres lets readers and writers work without blocking |

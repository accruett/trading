# Now

Where the work stands. Update it before you stop: a few lines in **In
progress** and **Next** save re-reading the code next time. Project notes only:
no strategy details, no personal or account data (public repo).

## In progress

- 1m candles from live ticks: `market/candle` builder (in memory) →
  JetStream `MARKET_CANDLES` → writer → `candles_1m` hypertable. Plan in
  `NATS_GUIDE.md` Part 4 and `TIMESCALEDB_GUIDE.md` Part 4.

## Next

- Intraday timeframes (3m/5m/15m/1h) as continuous aggregates over
  `candles_1m` (`TIMESCALEDB_GUIDE.md` 5.3).
- Daily candles: `candles_1d`, downloaded from the broker after each session
  (official close = last-30-minute weighted average, so never built from
  1m candles; `TIMESCALEDB_GUIDE.md` 4.5).

## Open questions

- (none)

## Built

| Area                                                                                                                                                                                                                | State       |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------- |
| Infrastructure (config, logging, DB, NATS, scheduler, HTTP, UI embed)                                                                                                                                               | done        |
| Users, login, sessions                                                                                                                                                                                              | done        |
| Per-user broker credentials (encrypted)                                                                                                                                                                             | done        |
| Broker session management (login/callback, encrypted token, status, disconnect; broker-neutral)                                                                                                                     | done        |
| Kite authenticator (`gokiteconnect`) for broker sessions                                                                                                                                                            | done        |
| Instruments sync in `marketd` (NSE/BSE/NFO/BFO, daily + on start)                                                                                                                                                   | done        |
| Trading calendar (`market/calendar`: NSE holidays, session phases; drives the ticker window; 2027 holiday list to add when NSE publishes it in December)                                                            | done        |
| Live ticks in `marketd` (`market/ticker` + `zerodha.Ticker`, one user's session, fixed token list, connected during trading sessions only, published on NATS; `MARKETD_TICKER_SOURCE=sim` for made-up ticks in dev) | done        |
| Ticks to NATS (`market.v1.tick.<token>`, core NATS, JSON)                                                                                                                                                           | done        |
| Live prices in trader (`market/quote`: latest tick per token in memory, `GET /api/v1/market/quotes`)                                                                                                                | done        |
| Ticker status (`ticker_status`, saved every 15 s by marketd; `GET /api/v1/market/ticker`; home page)                                                                                                                | done        |
| 1m candle building (`market/candle`, `candles_1m`)                                                                                                                                                                  | in progress |
| Daily candles from the broker (`candles_1d`)                                                                                                                                                                        | planned     |

# Now

Where the work stands. Update it before you stop: a few lines in **In
progress** and **Next** save re-reading the code next time. Project notes only:
no strategy details, no personal or account data (public repo).

## In progress

- (none)

## Next

- Candle building (see `NATS_GUIDE.md` Part 4 for the plan).

## Open questions

- (none)

## Built

| Area                                                                                                                                                                                                                | State   |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| Infrastructure (config, logging, DB, NATS, scheduler, HTTP, UI embed)                                                                                                                                               | done    |
| Users, login, sessions                                                                                                                                                                                              | done    |
| Per-user broker credentials (encrypted)                                                                                                                                                                             | done    |
| Broker session management (login/callback, encrypted token, status, disconnect; broker-neutral)                                                                                                                     | done    |
| Kite authenticator (`gokiteconnect`) for broker sessions                                                                                                                                                            | done    |
| Instruments sync in `marketd` (NSE/BSE/NFO/BFO, daily + on start)                                                                                                                                                   | done    |
| Trading calendar (`market/calendar`: NSE holidays, session phases; drives the ticker window; 2027 holiday list to add when NSE publishes it in December)                                                            | done    |
| Live ticks in `marketd` (`market/ticker` + `zerodha.Ticker`, one user's session, fixed token list, connected during trading sessions only, published on NATS; `MARKETD_TICKER_SOURCE=sim` for made-up ticks in dev) | done    |
| Ticks to NATS (`market.v1.tick.<token>`, core NATS, JSON)                                                                                                                                                           | done    |
| Live prices in trader (`market/quote`: latest tick per token in memory, `GET /api/v1/market/quotes`)                                                                                                                | done    |
| Ticker status (`ticker_status`, saved every 15 s by marketd; `GET /api/v1/market/ticker`; home page)                                                                                                                | done    |
| Candle building                                                                                                                                                                                                     | planned |

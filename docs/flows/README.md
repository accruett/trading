# Flows

One file per flow: how a request, job or tick moves through the packages, from
trigger to stored data. Grouped by feature. A feature with several flows
(paper trading, backtesting) gets its own folder with a `README.md` (what it
is, status, packages, its flows) and one file per flow.

| Feature | Flow | Trigger | Runs in | Status |
|---|---|---|---|---|
| User | [Login and an authenticated request](login.md) | `POST /api/v1/auth/login` | trader | done |
| Broker | [Saving broker credentials](broker-credentials.md) | `PUT /api/v1/broker-accounts/:broker` | trader | done |
| Broker | [Connecting a broker account](broker-connect.md) | `GET /api/v1/broker-sessions/:broker/login` | trader | done |
| Market data | [Instruments sync](instruments-sync.md) | marketd start + daily 08:30 IST | marketd | done |
| Market data | [Live ticks](live-ticks.md) | trading session window | marketd | done |
| Market data | [Ticker status](ticker-status.md) | every 15 s | marketd → trader | done |
| Market data | [Live prices in trader](live-prices.md) | NATS `market.v1.tick.>` | trader | done |
| System | [Heartbeat and system status](heartbeat.md) | every 15 s | both | done |

## Template for a new flow file

```markdown
# <Flow name>

**Trigger:** route, job schedule or NATS subject. **Runs in:** trader / marketd.

## How it works
One mermaid sequence diagram, then the notes a diagram cannot show.

## Code path
1. `cmd/<binary>/<file>.go` → `<func>`: where it is wired
2. `internal/<domain>/<feature>/<file>.go` → `<func>`
3. ...

## Data
Tables read / written, NATS subjects published / subscribed.

## Config
Env vars it uses.

## Gaps
What is not done yet or known to be rough.
```

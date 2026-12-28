# Development

## Prerequisites

Go 1.27, Node 22.22+/24.15+/26 (see `web/package.json`), Docker, `sqlc`
(the version in the header of `internal/db/db.go`, which CI uses too: with another one
`make sqlc-check`, and so `make check`, fails).
golangci-lint, goose, goreman and Delve run via `go run` at pinned versions, so
they need no install.

## Run it locally

```bash
cp .env.example .env          # adjust PG_PORT / DB_URL if 5432 is taken
make up                       # postgres + timescale, waits until healthy
make migrate-up
make pgadmin                  # optional: pgAdmin on http://localhost:5050, DB pre-registered

make dev                      # natsd, marketd, engine, trader in one terminal → http://localhost:8080
make web-dev                  # optional: Angular hot reload on :4200, /api proxied to :8080
```

`make dev` runs the `Procfile` with goreman: logs are prefixed per binary and
Ctrl-C stops all four. To run one binary on its own (e.g. under
`make debug-trader`), start the rest with `make dev procs="natsd marketd"`;
`make run-natsd`, `run-marketd`, `run-engine` and `run-trader` run each in its
own terminal. Code changes need a restart.

The UI at `:8080` is whatever was last copied into `internal/ui/dist`; run
`make web` once (or use `make web-dev`) to see it. In dev mode Gin prints every
registered route at startup.

All settings are environment variables, documented in [`.env.example`](../.env.example).

## Connect Zerodha

Create your own Kite Connect app (this repo ships no API keys) at
<https://developers.kite.trade> on the paid Connect plan (the free Personal plan
has no live or historical market data), with redirect URL
`http://localhost:8080/api/v1/broker-sessions/zerodha/callback`. Save its API key
and secret under Settings → Brokers, then click Connect. Kite access tokens
expire daily at 06:00 IST.

## The Assistant

Put an Anthropic API key in `CLAUDE_API_KEY` in `.env` (not
`ANTHROPIC_API_KEY`). It uses the same read-only tools as MCP, and API calls
are billed per token.

```bash
go run ./cmd/trader ask "is my feed up?"
```

In the UI, press Ctrl+K (⌘K) or the round button bottom-right to ask from any
page. Every conversation is saved; read them with `make db-shell`.

`make eval` runs the Assistant against the fixed scenarios in
`internal/ai/eval/cases/` and checks which tools it called;
`make eval case=feed-stale-market-hours` runs one. It opens no database
connection, but `.env` still needs `DB_URL` (trader's config requires it). It
calls the model, so each run costs a little. See [the eval flow](flows/ai/eval.md).

## Make targets

`make help` lists every target. The ones you'll use most:

| Target                           | What it does                                                           |
| -------------------------------- | ---------------------------------------------------------------------- |
| `make migration name=add_orders` | new sequential goose migration in `internal/db/migrations`             |
| `make sqlc`                      | regenerate `internal/db` Go code from `internal/db/queries`            |
| `make arch`                      | regenerate the generated sections of [packages.md](packages.md)        |
| `make fmt` / `make lint`         | gofmt + grouped imports / golangci-lint v2                             |
| `make test`                      | Go unit tests with `-race`                                             |
| `make web-test`                  | Angular unit tests (Vitest); `cd web && npm test` for watch mode       |
| `make test-integration`          | DB integration tests (`//go:build integration`)                        |
| `make check`                     | sqlc-check + arch-check + lint + Go and Angular tests                  |
| `make security-check`            | govulncheck + npm audit + gitleaks git-history scan (needs network)    |
| `make build`                     | Angular + all binaries into `bin/` with version info                   |
| `make flowmap`                   | regenerate the flow map SVG after editing `docs/flow-map/flow-map.html` |

GitHub Actions ([ci.yml](../.github/workflows/ci.yml)) runs `make check`, the
production UI build and the integration tests on every pull request and every
push to `main`.

Rules and conventions for changing code are in [CLAUDE.md](../CLAUDE.md).

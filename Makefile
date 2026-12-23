SHELL := /bin/bash
.DEFAULT_GOAL := help

VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
BI         := github.com/accruett/trading/internal/system/buildinfo
LDFLAGS    := -s -w -X $(BI).Version=$(VERSION) -X $(BI).Commit=$(COMMIT) -X $(BI).BuildTime=$(BUILD_TIME)

# Dev tools pinned per project and run via `go run`, so nothing global is
# required (or overwritten). sqlc is the exception: it needs cgo, install it once.
GOLANGCI := go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GOOSE    := go run github.com/pressly/goose/v3/cmd/goose@v3.29.0
DLV      := go run github.com/go-delve/delve/cmd/dlv@v1.27.2
VULNCHECK := go run golang.org/x/vuln/cmd/govulncheck@v1.10.0
GITLEAKS  := go run github.com/zricethezav/gitleaks/v8@v8.30.1
GOREMAN   := go run github.com/mattn/goreman@v0.3.19

COMPOSE   := docker compose --env-file .env -f deploy/docker-compose.yml
WEB_OUT   := web/dist/web/browser
EMBED_DIR := internal/ui/dist

.PHONY: help up down pgadmin db-shell migrate-up migrate-down migrate-status migration \
        sqlc sqlc-check arch arch-check flowmap web web-dev web-test build build-go dev run-natsd run-marketd run-engine run-trader debug-trader eval \
        server-setup deploy server-user fmt lint test test-integration check security-check clean

help: ## list targets
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-17s\033[0m %s\n", $$1, $$2}'

# ---------- local infra ----------
up: ## start postgres/timescale and wait until healthy
	$(COMPOSE) up -d --wait

down: ## stop local infra incl. pgadmin (data volumes are kept)
	$(COMPOSE) --profile tools down

pgadmin: ## start pgAdmin (dev only, localhost:PGADMIN_PORT, default 5050)
	$(COMPOSE) --profile tools up -d --wait pgadmin
	@echo "pgAdmin: http://localhost:$${PGADMIN_PORT:-5050}"

db-shell: ## psql into the local database (times shown in IST)
	docker exec -it -e PGTZ=Asia/Kolkata trading-pg psql -U trading -d trading

# ---------- database ----------
migrate-up: ## apply pending migrations
	go run ./cmd/trader migrate up

migrate-down: ## roll back the last migration (dev only)
	go run ./cmd/trader migrate down

migrate-status: ## show migration status
	go run ./cmd/trader migrate status

migration: ## create a migration: make migration name=add_orders
	@test -n "$(name)" || (echo "usage: make migration name=<snake_case_name>"; exit 1)
	$(GOOSE) -dir internal/db/migrations -s create $(name) sql

sqlc: ## regenerate internal/db query code from internal/db/queries/
	sqlc generate

sqlc-check: ## fail if generated sqlc code is out of date
	sqlc diff

# ---------- docs ----------
arch: ## regenerate the generated sections of docs/packages.md
	go run scripts/archdoc/main.go

arch-check: ## fail if docs/packages.md generated sections are stale
	go run scripts/archdoc/main.go -check

flowmap: ## regenerate docs/flow-map/flow-map.svg from flow-map.html
	@test -d web/node_modules || (cd web && npm ci)
	node docs/flow-map/export.mjs

# ---------- web ----------
web: ## build Angular and copy it into the embed dir
	@test -d web/node_modules || (cd web && npm ci)
	cd web && npm run build
	find $(EMBED_DIR) -mindepth 1 ! -name .gitkeep -delete
	cp -r $(WEB_OUT)/. $(EMBED_DIR)/

web-dev: ## angular dev server on :4200 (proxies /api to :8080)
	cd web && npm start

web-test: ## angular unit tests (vitest, run once)
	@test -d web/node_modules || (cd web && npm ci)
	cd web && npx ng test --watch=false

# ---------- build / run ----------
build: web build-go ## full build: UI + all binaries into bin/

build-go: ## build all binaries (trader embeds whatever UI is in internal/ui/dist)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/natsd ./cmd/natsd
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/marketd ./cmd/marketd
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/engine ./cmd/engine
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/trader ./cmd/trader

dev: up ## postgres + natsd, marketd, engine, trader from source; subset: make dev procs="natsd marketd"
	$(GOREMAN) -set-ports=false start $(procs)

run-natsd: ## run natsd from source
	go run ./cmd/natsd

run-marketd: ## run marketd from source
	go run ./cmd/marketd

run-engine: ## run engine from source
	go run ./cmd/engine

run-trader: ## run trader from source
	go run ./cmd/trader

debug-trader: ## run trader under the Delve debugger (set breakpoints at the (dlv) prompt)
	$(DLV) debug ./cmd/trader

eval: ## run Assistant eval cases; calls the model and costs money: make eval [case=feed-stale-market-hours]
	go run ./cmd/trader eval $(case)

# ---------- deploy ----------
services ?= natsd marketd engine trader

server-setup: ## first-time server setup over SSH: make server-setup host=<ssh-host> domain=<domain>
	@test -n "$(host)" -a -n "$(domain)" || (echo 'usage: make server-setup host=<ssh-host> domain=<domain>'; exit 1)
	rsync -az deploy/setup.sh deploy/trader-cli deploy/docker-compose.yml $(host):trading-setup/
	ssh -t $(host) sudo sh trading-setup/setup.sh $(domain)

deploy: build ## build, ship to a server, migrate, restart: make deploy host=<ssh-host> [services=trader]
	@test -n "$(host)" || (echo 'usage: make deploy host=<ssh-host> [services="natsd marketd engine trader"]'; exit 1)
	rsync -az --delete bin/natsd bin/marketd bin/engine bin/trader deploy/release.sh deploy/systemd $(host):trading-release/
	ssh -t $(host) sudo sh trading-release/release.sh $(services)

server-user: ## create an app user on the server: make server-user host=<ssh-host> email=<email>
	@test -n "$(host)" -a -n "$(email)" || (echo 'usage: make server-user host=<ssh-host> email=<email>'; exit 1)
	ssh -t $(host) sudo trader-cli user create --email $(email)

# ---------- quality ----------
fmt: ## format code (gofmt + goimports grouping)
	$(GOLANGCI) fmt

lint: ## run linters
	$(GOLANGCI) run

test: ## unit tests with the race detector
	go test -race -count=1 ./...

# -p 1: the packages share one database, so they run one at a time
test-integration: ## integration tests against the local DB (needs `make up`)
	set -a; source .env; set +a; go test -tags integration -count=1 -p 1 ./...

check: sqlc-check arch-check lint test web-test ## everything CI should run

# ---------- security ----------
security-check: ## govulncheck + npm audit + gitleaks git-history scan (needs network)
	$(VULNCHECK) ./...
	@test -d web/node_modules || (cd web && npm ci)
	cd web && npm audit --omit=dev
	$(GITLEAKS) git --no-banner -v .

clean: ## remove build output (keeps the DB volume and NATS data)
	rm -rf bin web/dist
	find $(EMBED_DIR) -mindepth 1 ! -name .gitkeep -delete

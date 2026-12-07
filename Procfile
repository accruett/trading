# `make dev` runs these with goreman; Ctrl-C stops all four.
# marketd waits for natsd's /healthz: it creates JetStream streams right after connecting.
# engine waits for the SNAPSHOT stream, which marketd creates on its first start.
natsd:   exec go run ./cmd/natsd
marketd: until curl -sf "http://127.0.0.1:${NATS_HTTP_PORT:-8222}/healthz" >/dev/null; do sleep 0.5; done; exec go run ./cmd/marketd
engine:  until curl -sf "http://127.0.0.1:${NATS_HTTP_PORT:-8222}/jsz?streams=true" | grep -q '"SNAPSHOT"'; do sleep 0.5; done; exec go run ./cmd/engine
trader:  exec go run ./cmd/trader serve

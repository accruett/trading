# Deployment

One Ubuntu 24.04 server runs everything: the four binaries as systemd
services, Postgres in Docker and Caddy in front for HTTPS. Releases are built
on your machine (`make build`: static binaries, UI embedded in trader) and
copied over SSH; the server needs no Go or Node.

```
your machine                         server
make deploy host=… ──rsync──▶ ~/trading-release/ ──release.sh──▶ /opt/trading/bin/
                                                                 /etc/systemd/system/*.service
Caddy :443 ──▶ trader 127.0.0.1:8080        env: /etc/trading/trading.env (mode 600)
Postgres (docker) 127.0.0.1:5432            data: /var/lib/trading (NATS), docker volume (Postgres)
```

Both automated steps run with `make` from your machine: `make server-setup` runs
`deploy/setup.sh` once per server, and `make deploy` runs `deploy/release.sh`
for every release. Each copies its script to the server with `rsync` and runs
it with `sudo` over `ssh`.

`deploy/release.sh` runs on the server as root: it applies migrations with
the new trader (`trader migrate up`), installs the binaries of the services
being restarted and the systemd units, restarts those services and checks
that they stay up.

## First-time server setup

Once per server. `<host>` is the server's SSH name (an entry in your
`~/.ssh/config`, or `user@ip`, with sudo rights); `trade.example.com` stands
for your domain. First:

- **DNS**: point an A record for the domain at the server's IP.
- **Cloud firewall**: most providers also filter traffic before it reaches the
  server (security group, firewall rules), often allowing only SSH. Allow
  inbound TCP 80 and 443 there. Without it the site just keeps loading and
  Caddy cannot get its certificate.

Then use option A, or option B to do the same by hand.

### Option A: make, from your machine

Needs SSH login with your key and a user with sudo rights on the server.
Once, from your machine:

```bash
ls ~/.ssh/id_ed25519.pub || ssh-keygen -t ed25519   # create a key if you have none
ssh-copy-id ubuntu@203.0.113.10                     # adds it to the server's ~/.ssh/authorized_keys
ssh ubuntu@203.0.113.10                             # should log in without the server password
```

`ssh-copy-id` asks for the server password one last time. Then an entry in
`~/.ssh/config` gives the server a short name to use as `host=`:

```
Host trading-test
    HostName 203.0.113.10
    User ubuntu
```

First create the env file on the server: option B step 3. Then:

```bash
make server-setup host=<host> domain=trade.example.com   # steps 1, 2, 4-6 below
make deploy host=<host>                                  # step 7
make server-user host=<host> email=you@example.com       # step 8
```

`server-setup` copies `deploy/setup.sh` (and the files it needs) to the
server and runs it with sudo. It stops if `/etc/trading/trading.env` is
missing, and never writes it: the secrets in it are created on the server and
never leave it. Running it again is safe: everything else is brought back to
the state below. The binaries check the settings when they start.

### Option B: by hand, on the server

1. **Packages and firewall** (if SSH listens on another port, allow that port instead of 22):

   ```bash
   sudo apt update && sudo apt install -y docker.io docker-compose-v2 caddy rsync
   sudo ufw allow 22/tcp && sudo ufw allow 80,443/tcp && sudo ufw enable
   ```

2. **User and directories**:

   ```bash
   sudo useradd --system --home /var/lib/trading --shell /usr/sbin/nologin trading
   sudo mkdir -p /opt/trading/bin /etc/trading
   ```

3. **Config**: from your machine,
   `scp .env.example deploy/docker-compose.yml deploy/trader-cli <host>:`, then on the server:

   ```bash
   sudo install -D -m 600 .env.example /etc/trading/trading.env
   sudo nano /etc/trading/trading.env
   ```

   Change these (the env file overrides the defaults in the systemd units):

   | Setting                  | Server value                                                     |
   | ------------------------ | ---------------------------------------------------------------- |
   | `APP_ENV`                | `prod` (Secure cookies, so login needs HTTPS)                    |
   | `LOG_LEVEL`              | `info`                                                           |
   | `LOG_FORMAT`             | `json`                                                           |
   | `PG_PASSWORD`            | strong password: `openssl rand -hex 24`                          |
   | `PG_PORT`                | `5432`                                                           |
   | `DB_URL`                 | `postgres://trading:<PG_PASSWORD>@localhost:5432/trading?sslmode=disable` |
   | `NATS_STORE_DIR`         | `/var/lib/trading/nats`                                          |
   | `HTTP_ADDR`              | `127.0.0.1:8080` (only Caddy reaches it)                         |
   | `PUBLIC_URL`             | `https://trade.example.com` (your domain, no path; for [Claude](#connect-claude)) |
   | `MARKETD_HEALTH_ADDR`    | `127.0.0.1:8081`                                                 |
   | `ENGINE_HEALTH_ADDR`     | `127.0.0.1:8082`                                                 |
   | `SECRETS_KEY`            | fresh key: `openssl rand -base64 32` (never reuse the dev one)   |
   | `CLAUDE_API_KEY`         | your Anthropic API key, for [the Assistant](#the-assistant)      |

4. **Postgres** (also rerun after `deploy/docker-compose.yml` changes; copy it again first):

   ```bash
   sudo install -m 644 docker-compose.yml /opt/trading/docker-compose.yml
   sudo docker compose --env-file /etc/trading/trading.env -f /opt/trading/docker-compose.yml up -d --wait
   ```

5. **Caddy**: replace `/etc/caddy/Caddyfile` with the lines below, then
   `sudo systemctl reload caddy`. Caddy gets and renews the TLS certificate
   on its own.

   ```
   trade.example.com {
       reverse_proxy 127.0.0.1:8080
   }
   ```

6. **Admin command helper**: `sudo install -m 755 trader-cli /usr/local/bin/`.
   `sudo trader-cli <command>` runs a trader command as the `trading` user
   with the service env (see `deploy/trader-cli`).

7. **First release**: from your machine, `make deploy host=<host>` (see below).
   Each service a release installs is also enabled to start on boot.

8. **App user**: on the server, `sudo trader-cli user create --email you@example.com`
   (asks for the password), then log in at `https://trade.example.com`.

## Every release

From your machine, on a clean checkout of what you want to ship:

```bash
make deploy host=<host>                     # all four services
make deploy host=<host> services=trader     # UI/API only
make deploy host=<host> services="marketd trader"
```

It asks for your sudo password once on the server. Migrations always run
first; if they fail, nothing is installed. Then only the binaries of the
services in `services` are installed and restarted, and each must still be
running 15 s later, or the release reports failure.

During market hours deploy only `services=trader`, and only when the release
has no new migration: a migration changes the schema under the running
marketd. Restart natsd and marketd outside market hours: a natsd restart drops
every client for a moment and a marketd restart pauses ticks (forming candles
are restored from Postgres).

A release that adds, removes or renames a strategy, or changes its params, must
install engine and trader together, outside market hours. Both hold the list of
strategies, and engine leaves out an active run that does not fit its own: its
open trades get no stop checks, exits or square-off meanwhile. If that happens,
the engine log names the run: stop it in the UI, or install the matching engine.

## Start candle building

1. Create a Kite Connect app (paid Connect plan, for live and historical
   data) at <https://developers.kite.trade> with redirect
   URL `https://trade.example.com/api/v1/broker-sessions/zerodha/callback`
   (one app per redirect URL, so use a separate app from your local one).
2. In the UI: Settings → Brokers, save its API key and secret, then Connect.
   The first account saved in the app streams the live ticks (badge "Market
   data"); with several users, "Use for market data" on another user's card
   switches it at the ticker's next reconnect.
3. Kite tokens expire daily at 06:00 IST: click Connect again each trading day
   before 09:10. marketd picks up the new session without a restart.
4. Candle history (up to 10 years of 1d, 60 days of 1m) loads at the daily
   sync (16:00, 18:00 and 20:00 IST), which also replaces the day's tick-built
   candles with Kite's. To load it sooner, run `candle-history` on the Jobs
   page.

Check it during market hours:

```bash
curl -s 127.0.0.1:8081/readyz                     # marketd ready
curl -s 127.0.0.1:8082/readyz                     # engine ready
journalctl -u marketd -f                          # ticker connect, errors
sudo docker exec -it -e PGTZ=Asia/Kolkata trading-pg psql -U trading -d trading \
  -c "select timeframe, count(*), max(start_at) from candles group by 1 order by 1"
```

## Connect Claude

Claude (web or desktop) can ask trader questions through its MCP endpoint,
such as "is my feed up?". The tools only read. Their answers go to Anthropic.

1. `PUBLIC_URL` in `/etc/trading/trading.env` must be your domain (option B
   step 3). On a server set up earlier, with either option, add or change it with
   `sudo nano /etc/trading/trading.env`, then deploy the current release
   (`make deploy host=<host>`, see [Every release](#every-release)). Check it:

   ```bash
   curl -s https://trade.example.com/.well-known/oauth-authorization-server   # JSON with your domain in every URL
   curl -si -X POST https://trade.example.com/api/v1/mcp | head -1            # 401: a token is needed
   ```

2. In Claude's settings, add a custom connector with the URL
   `https://trade.example.com/api/v1/mcp`. Leave the client ID and secret
   empty.
3. Click Connect, log in to trader if asked, and approve.
4. Turn the connector on in a chat and ask "is my feed up?".

To disconnect it: Settings → Connected apps in the UI. On the server,
`sudo trader-cli user set-password --email you@example.com` (or `disable`)
disconnects every app of that user.

## The Assistant

The UI's Assistant (Ctrl+K on any page) needs an Anthropic API key in
`/etc/trading/trading.env`; without it trader logs
`assistant off: CLAUDE_API_KEY not set` at start and the panel answers
"not found". Add `CLAUDE_API_KEY=...` (and `CLAUDE_MODEL=...` for a model
other than the default) with `sudo nano /etc/trading/trading.env`, then
`sudo systemctl restart trader`. API calls are billed per token.

## Operating

```bash
systemctl status natsd marketd engine trader      # running? since when?
journalctl -u trader -f                           # follow logs (also: natsd, marketd, engine)
journalctl -u marketd --since "09:00" -p warning  # warnings and errors only
/opt/trading/bin/trader version                   # deployed version and commit
sudo trader-cli migrate status
sudo docker exec -it -e PGTZ=Asia/Kolkata trading-pg psql -U trading -d trading
```

Rollback: check out the previous commit and `make deploy` it.

Reset the database (development phase, after a migration was edited in place;
`migrate down` is refused when `APP_ENV=prod`). This deletes all data,
including users and broker keys:

```bash
sudo systemctl stop trader engine marketd
sudo docker compose --env-file /etc/trading/trading.env -f /opt/trading/docker-compose.yml down -v
sudo docker compose --env-file /etc/trading/trading.env -f /opt/trading/docker-compose.yml up -d --wait
# then from your machine: make deploy host=<host>, and redo step 8 and "Start candle building"
```

## Before real money

The test server only builds ticks and candles. Before it trades:

- **SSH**: key-only login (`PasswordAuthentication no`), ideally limited to your IP.
- **Backups**: `pg_dump` on a schedule, copied off the server.

#!/bin/sh
# Runs on the server as root (via `make server-setup`): the first-time setup
# from README "First-time server setup", option B steps 1-6. Safe to run again: it never
# overwrites an existing env file, so secrets and data are kept.
# usage: sudo sh setup.sh <domain>
set -eu

[ "$#" -eq 1 ] || { echo "usage: setup.sh <domain>" >&2; exit 1; }
domain=$1
cd "$(dirname "$0")"

echo "==> packages"
apt-get update -q
apt-get install -y -q docker.io docker-compose-v2 caddy rsync ufw openssl

echo "==> firewall: SSH, 80, 443 only"
# allow every port sshd really listens on, so enabling ufw never locks us out:
# sshd_config's Port, plus ssh.socket's ListenStream (Ubuntu 24.04 starts sshd
# through the socket, which can override the port). If none can be read, stop
# before the firewall is enabled.
ssh_ports=$({
  sshd -T | awk '$1 == "port" { print $2 }'
  systemctl show ssh.socket -p Listen --value 2>/dev/null |
    grep -oE ':[0-9]+ \(Stream\)' | grep -oE '[0-9]+'
} | sort -u)
[ -n "$ssh_ports" ] || { echo "cannot read the SSH port; firewall not enabled" >&2; exit 1; }
for port in $ssh_ports; do
  ufw allow "$port/tcp"
done
ufw allow 80,443/tcp
ufw --force enable

echo "==> user and directories"
id trading >/dev/null 2>&1 ||
  useradd --system --home /var/lib/trading --shell /usr/sbin/nologin trading
mkdir -p /opt/trading/bin /etc/trading

echo "==> env file"
env_file=/etc/trading/trading.env
if [ -f "$env_file" ]; then
  echo "$env_file exists, kept"
else
  pg_password=$(openssl rand -hex 24)
  secrets_key=$(openssl rand -base64 32)
  umask 077 # the file holds secrets: root only
  sed -e "s|^APP_ENV=.*|APP_ENV=prod|" \
    -e "s|^LOG_LEVEL=.*|LOG_LEVEL=info|" \
    -e "s|^LOG_FORMAT=.*|LOG_FORMAT=json|" \
    -e "s|^PG_PASSWORD=.*|PG_PASSWORD=$pg_password|" \
    -e "s|^PG_PORT=.*|PG_PORT=5432|" \
    -e "s|^DB_URL=.*|DB_URL=postgres://trading:$pg_password@localhost:5432/trading?sslmode=disable|" \
    -e "s|^NATS_STORE_DIR=.*|NATS_STORE_DIR=/var/lib/trading/nats|" \
    -e "s|^HTTP_ADDR=.*|HTTP_ADDR=127.0.0.1:8080|" \
    -e "s|^MARKETD_HEALTH_ADDR=.*|MARKETD_HEALTH_ADDR=127.0.0.1:8081|" \
    -e "s|^ENGINE_HEALTH_ADDR=.*|ENGINE_HEALTH_ADDR=127.0.0.1:8082|" \
    -e "s|^SECRETS_KEY=.*|SECRETS_KEY=$secrets_key|" \
    .env.example >"$env_file"
  umask 022
  echo "$env_file created with generated secrets"
fi

echo "==> postgres"
install -m 644 docker-compose.yml /opt/trading/docker-compose.yml
docker compose --env-file "$env_file" -f /opt/trading/docker-compose.yml up -d --wait

echo "==> caddy (HTTPS for $domain)"
printf '%s {\n\treverse_proxy 127.0.0.1:8080\n}\n' "$domain" >/etc/caddy/Caddyfile
systemctl reload-or-restart caddy

echo "==> trader-cli"
install -m 755 trader-cli /usr/local/bin/trader-cli

echo "setup done; next: make deploy host=<host>"

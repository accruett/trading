#!/bin/sh
# Runs on the server as root (via `make server-setup`): the first-time setup
# from docs/deployment.md "First-time server setup", option B steps 1, 2 and 4-6. The env
# file (step 3) is made by hand first; this script stops without it and never
# writes it. Safe to run again.
# usage: sudo sh setup.sh <domain>
set -eu

[ "$#" -eq 1 ] || { echo "usage: setup.sh <domain>" >&2; exit 1; }
domain=$1
env_file=/etc/trading/trading.env
[ -f "$env_file" ] || {
  echo "$env_file is missing: create it first (docs/deployment.md, option B step 3)" >&2
  exit 1
}
cd "$(dirname "$0")"

echo "==> packages"
apt-get update -q
apt-get install -y -q docker.io docker-compose-v2 caddy rsync ufw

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

echo "==> postgres"
install -m 644 docker-compose.yml /opt/trading/docker-compose.yml
docker compose --env-file "$env_file" -f /opt/trading/docker-compose.yml up -d --wait

echo "==> caddy (HTTPS for $domain)"
printf '%s {\n\treverse_proxy 127.0.0.1:8080\n}\n' "$domain" >/etc/caddy/Caddyfile
systemctl reload-or-restart caddy

echo "==> trader-cli"
install -m 755 trader-cli /usr/local/bin/trader-cli

echo "setup done; next: make deploy host=<host>"

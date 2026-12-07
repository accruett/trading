#!/bin/sh
# Runs on the server as root (via `make deploy`): applies migrations with the
# shipped trader, then installs the binaries of the given services and the
# systemd units, restarts those services and checks they stay up.
# usage: sudo sh release.sh natsd marketd engine trader
set -eu

[ "$#" -gt 0 ] || { echo "usage: release.sh <service>..." >&2; exit 1; }
cd "$(dirname "$0")"

# Migrate first, with the new trader: if it fails, nothing is installed and
# the services keep their current binaries. It runs from /opt/trading/bin
# because the trading user cannot read this folder (it is in a home dir).
install -m 755 trader /opt/trading/bin/trader-migrate
trap 'rm -f /opt/trading/bin/trader-migrate' EXIT # also when migrating fails
systemd-run --uid=trading --gid=trading -p EnvironmentFile=/etc/trading/trading.env \
  --pipe --wait --quiet /opt/trading/bin/trader-migrate migrate up

# only the restarted services get new binaries, so a service that keeps
# running is never started later (crash, reboot) on code nobody deployed
for service in "$@"; do
  install -m 755 "$service" /opt/trading/bin/
done
install -m 644 systemd/*.service /etc/systemd/system/
systemctl daemon-reload
# start on boot; only these, as another service may have no binary here yet
systemctl enable --quiet "$@"

# reset-failed clears the start limit left by an earlier crash loop (else the
# restart is refused) and zeroes NRestarts for the check below
systemctl reset-failed "$@"
systemctl restart "$@"

# Longer than RestartSec (5 s) plus startup: a service that crashed on start
# shows as failed, activating, or with NRestarts > 0 (automatic restarts since
# our restart).
sleep 15
failed=0
for service in "$@"; do
  state=$(systemctl is-active "$service" || true)
  restarts=$(systemctl show -p NRestarts --value "$service")
  echo "$service: $state, $restarts automatic restarts, $(/opt/trading/bin/"$service" version)"
  if [ "$state" != active ] || [ "${restarts:-unknown}" != 0 ]; then failed=1; fi
done
[ "$failed" -eq 0 ] || { echo "release failed: see journalctl -u <service>" >&2; exit 1; }
echo "released: $*"

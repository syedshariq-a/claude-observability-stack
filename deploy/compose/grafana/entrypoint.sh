#!/bin/sh
# Grafana's admin password is generated at first start and kept in the data volume.
# Read it with: docker compose exec grafana cat /var/lib/grafana/cos-admin-password
set -eu
f=/var/lib/grafana/cos-admin-password
if [ ! -s "$f" ]; then
  (umask 077 && head -c 32 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 24 > "$f")
fi
GF_SECURITY_ADMIN_PASSWORD="$(cat "$f")"
export GF_SECURITY_ADMIN_PASSWORD
exec /run.sh "$@"

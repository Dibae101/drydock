#!/bin/sh
# Approved action, limited to the two reviewed Ubuntu package versions.
set -eu
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$VERSION_ID" = "$1" ] && [ "$(uname -m)" = x86_64 ] || exit 2
if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1 &&
   systemctl is-active --quiet docker &&
   sudo -n docker --host unix:///var/run/docker.sock version --format '{{.Server.Version}}' >/dev/null 2>&1; then
 printf '%s\n' unchanged
 exit 0
fi
export LC_ALL=C
apt-get -s --no-install-recommends --no-remove install "docker.io=$2" "docker-compose-v2=$3" >/dev/null
sudo -n env DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends --no-remove install "docker.io=$2" "docker-compose-v2=$3" >/dev/null
sudo -n systemctl enable --now docker >/dev/null
printf '%s\n' applied

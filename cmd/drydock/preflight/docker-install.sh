#!/bin/sh
# Approved action, limited to the two reviewed Ubuntu package versions.
set -eu
progress() { printf '%s\n' "$1" >&2; }
progress drydock:checking
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$VERSION_ID" = "$1" ] && [ "$(uname -m)" = x86_64 ] || exit 2
if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1 &&
   systemctl is-active --quiet docker &&
   sudo -n docker --host unix:///var/run/docker.sock version --format '{{.Server.Version}}' >/dev/null 2>&1; then
 progress drydock:unchanged
 printf '%s\n' unchanged
 exit 0
fi
export LC_ALL=C
progress drydock:simulating
apt-get -s --no-install-recommends --no-remove install "docker.io=$2" "docker-compose-v2=$3" >/dev/null
progress drydock:installing
sudo -n env DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends --no-remove install "docker.io=$2" "docker-compose-v2=$3" >/dev/null
progress drydock:service
sudo -n systemctl enable --now docker >/dev/null
printf '%s\n' applied

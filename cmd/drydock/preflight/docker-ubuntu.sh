#!/bin/sh
# Read-only preflight: a package simulation on the SSH target, not a local rehearsal.
set -eu
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$(uname -m)" = x86_64 ] || { printf '%s\n' unsupported; exit 0; }
if command -v docker >/dev/null 2>&1 &&
   docker compose version >/dev/null 2>&1 &&
   systemctl is-active --quiet docker &&
   sudo -n docker --host unix:///var/run/docker.sock version --format '{{.Server.Version}}' >/dev/null 2>&1; then
 printf '%s\n' installed
 exit 0
fi
# Simulation only: no update-cache, package download, install, sudo, or daemon restart.
export LC_ALL=C
if plan="$(apt-get -s --no-install-recommends --no-remove install docker.io docker-compose-v2 2>/dev/null)"; then
 printf '%s\n' simulated
 printf '%s\n' "$plan" | awk '/^Inst / {n++} END {printf "%d\n", n+0}'
else
 printf '%s\n' cannot-simulate
fi

#!/bin/sh
# Read-only Ubuntu runner check. No installs, pulls, service starts, or port changes.
set -eu
systemctl is-active --quiet docker
sudo -n docker version --format 'Docker client={{.Client.Version}} server={{.Server.Version}}'
docker compose version
if [ -n "$(ss -H -lnt '( sport = :2375 or sport = :2376 )')" ]; then
    printf '%s\n' 'Unexpected Docker TCP listener' >&2
    exit 1
fi
printf '%s\n' 'Docker daemon and Compose responded; no Docker TCP listener found.'

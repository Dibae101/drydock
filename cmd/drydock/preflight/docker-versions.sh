#!/bin/sh
set -eu
export LC_ALL=C
. /etc/os-release
[ "$ID" = ubuntu ] && [ "$(uname -m)" = x86_64 ] || exit 2
printf '%s\n' "$VERSION_ID"
apt-cache policy docker.io docker-compose-v2 | awk '$1=="Candidate:" { print $2 }'

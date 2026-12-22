#!/bin/bash
set -euo pipefail
export DOCKER_HOST=unix:///run/user/1001/docker.sock
root=/opt/drydock-simple-steps
gitdir=$(mktemp -d)
trap 'rm -rf "$gitdir"' EXIT
cd "$gitdir"
git init -q
git -c credential.helper= fetch --no-tags --depth 1 https://github.com/Dibae101/Simple_Steps.git daae598ace61b2f11003b8bb3d5767693aa5e60e
git -c advice.detachedHead=false checkout --detach FETCH_HEAD
test "$(git rev-parse HEAD)" = daae598ace61b2f11003b8bb3d5767693aa5e60e
cp "$root/Dockerfile" "$root/.dockerignore" .
echo 'Building Simple Steps from the reviewed revision.'
docker build --pull --tag drydock-simple-steps:daae598ace61 .
docker run --rm --network none --cap-drop ALL --cap-add CHOWN --security-opt no-new-privileges --user 0:0 --mount type=volume,source=drydock-simple-steps-data,target=/workspace drydock-simple-steps:daae598ace61 chown 10001:10001 /workspace
docker compose --project-name drydock-simple-steps -f "$root/compose.yaml" up -d --wait --wait-timeout 100
python3 "$root/smoke.py"

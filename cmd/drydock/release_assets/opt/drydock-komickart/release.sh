#!/bin/bash
set -euo pipefail
export DOCKER_HOST=unix:///run/user/1001/docker.sock
root=/opt/drydock-komickart
gitdir="$(mktemp -d)"
trap 'rm -rf "$gitdir"' EXIT
cd "$gitdir"
git init -q
git -c credential.helper= fetch --no-tags --depth 1 https://github.com/Dibae101/KomicKart.git d02dc20268b4fdac9b06152f5d2e31670cee7aac
git -c advice.detachedHead=false checkout --detach FETCH_HEAD
test "$(git rev-parse HEAD)" = d02dc20268b4fdac9b06152f5d2e31670cee7aac
cp "$root"/Dockerfile "$root"/.dockerignore "$root"/drydock_settings.py .
docker build --pull --tag drydock-komickart:d02dc20268b4 .
docker run --rm --network none --cap-drop ALL --cap-add CHOWN --security-opt no-new-privileges --user 0:0 --mount type=volume,source=drydock-komickart-media,target=/app-media drydock-komickart:d02dc20268b4 chown 10001:10001 /app-media
compose=(docker compose --project-name drydock-komickart -f "$root/compose.yaml")
"${compose[@]}" run --rm --no-deps web python manage.py check
"${compose[@]}" run --rm --no-deps web python manage.py migrate --run-syncdb --noinput
"${compose[@]}" up -d --wait --wait-timeout 100
for path in / /store/ /accounts/login/ /static/css/bootstrap.css; do
  curl -fsS --retry 3 --retry-connrefused --max-time 15 -o /dev/null -w "%{http_code} $path\n" "http://127.0.0.1:18080$path"
done

python3 /opt/drydock-komickart/smoke.py

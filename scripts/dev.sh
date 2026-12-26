#!/bin/sh
# Run the browser workspace and restart it when the source changes.
# Stop with Control-C. A failed build keeps the running version.
# Uses port 8765, or 8767 when another Drydock already has it.
set -u
cd "$(dirname "$0")/.." || exit 1
command -v go >/dev/null 2>&1 || PATH="$PATH:/usr/local/go/bin:/opt/homebrew/bin"
command -v go >/dev/null 2>&1 || { echo "Install Go 1.25 or newer first."; exit 1; }
if [ -z "${DRYDOCK_PORT:-}" ]; then
 DRYDOCK_PORT=8765
 if (exec 3<>/dev/tcp/127.0.0.1/8765) 2>/dev/null || nc -z 127.0.0.1 8765 2>/dev/null; then DRYDOCK_PORT=8767; fi
fi
export DRYDOCK_PORT
out=$(mktemp -d "${TMPDIR:-/tmp}/drydock-dev.XXXXXX") || exit 1
pid=""
stop() { if [ -n "$pid" ]; then kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null; fi; pid=""; }
trap 'stop; rm -rf "$out"; exit 0' INT TERM
stamp() { find cmd internal examples/warehouse go.mod -type f -newer "$out/last" 2>/dev/null | head -n 1; }
start() {
 touch "$out/last"
 if go build -o "$out/next" ./cmd/drydock; then
  stop; mv -f "$out/next" "$out/drydock"
  "$out/drydock" serve & pid=$!
  sleep 1
  if kill -0 "$pid" 2>/dev/null; then echo "[$(date +%H:%M:%S)] Drydock is running at http://127.0.0.1:$DRYDOCK_PORT"
  else pid=""; echo "Drydock did not start. Port $DRYDOCK_PORT may be in use. Free it, then save any file or run this again."; fi
 else echo "[$(date +%H:%M:%S)] Build failed. The previous version keeps running."; fi
}
start
while :; do
 sleep 2
 if [ -n "$(stamp)" ]; then sleep 1; start; fi
done

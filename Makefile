.PHONY: test demo desktop-local
test:
	go test ./...
	node --test tests/*.cjs
demo:
	go run ./cmd/drydock demo


desktop-local:
	@set -eu; \
	version=$$(node -p "require('./desktop/package.json').version"); \
	engine=desktop/engine/drydock; \
	case "$$(go env GOOS)" in windows) engine="$$engine.exe";; esac; \
	mkdir -p desktop/engine; \
	go build -ldflags "-X main.localDesktopVersion=$$version" -o "$$engine.next" ./cmd/drydock; \
	mv -f "$$engine.next" "$$engine"

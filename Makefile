.PHONY: test demo
test:
	go test ./...
	node --test tests/*.cjs
demo:
	go run ./cmd/drydock demo

.PHONY: test demo
test:
	go test ./...
demo:
	go run ./cmd/drydock demo

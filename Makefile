.DEFAULT_GOAL := run

.PHONY: fmt vet run

fmt:
	go fmt ./...

vet: fmt
	go vet ./...

test: vet
	go test ./...

run: vet
	go run ./cmd/api

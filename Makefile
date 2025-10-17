APP_NAME=stackscout

.PHONY: build run test lint tidy

build:
	go build ./...

run:
	go run ./cmd/stackscout

test:
	go test ./...

lint:
	go vet ./...

tidy:
	go mod tidy

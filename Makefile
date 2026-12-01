.PHONY: run build test

QUESTION ?= hello

run:
	go run ./cmd/minicall "$(QUESTION)"

build:
	mkdir -p bin
	go build -o bin/minicall ./cmd/minicall

test:
	go test -race ./...
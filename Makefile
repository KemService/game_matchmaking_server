.PHONY: build vet proto lint up down

BIN_DIR := bin

build:
	go build -o $(BIN_DIR)/ ./cmd/...

vet:
	go vet ./...

proto:
	bash scripts/gen-proto.sh

lint:
	go vet ./...

up:
	docker compose up -d --build

down:
	docker compose down

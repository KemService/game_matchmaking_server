.PHONY: build test vet proto lint up down dev e2e

BIN_DIR := bin

build:
	go build -o $(BIN_DIR)/ ./cmd/...

test:
	go test ./...

vet:
	go vet ./...

proto:
	bash scripts/gen-proto.sh

lint:
	go vet ./...

up:
	docker compose up -d --build

down:
	docker compose --profile dev down

dev:
	docker compose --profile dev up -d --build

ifeq ($(OS),Windows_NT)
e2e:
	powershell -NoProfile -ExecutionPolicy Bypass -File scripts/e2e.ps1
else
e2e:
	sh scripts/e2e.sh
endif

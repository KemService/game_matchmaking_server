.PHONY: build test vet proto lint up down dev e2e

BIN_DIR := bin

build:
	go build -o $(BIN_DIR)/ ./cmd/...

test:
	go test ./...

vet:
	go vet ./...

proto:
	@echo "make proto thuoc buoc sau: scripts/gen-proto.sh chua duoc tao."
	@exit 1

lint:
	go vet ./...

ifeq ($(wildcard docker-compose.yml),)
up:
	@echo "make up thuoc buoc sau: docker-compose.yml chua duoc tao."
	@exit 1

down:
	@echo "make down thuoc buoc sau: docker-compose.yml chua duoc tao."
	@exit 1

dev:
	@echo "make dev thuoc buoc sau: docker-compose.yml chua duoc tao."
	@exit 1
else
up:
	docker compose up -d

down:
	docker compose down

dev:
	docker compose --profile dev up -d
endif

e2e:
	@echo "make e2e thuoc buoc sau: scripts/e2e.sh chua duoc tao."
	@exit 1

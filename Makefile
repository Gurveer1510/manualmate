.PHONY: test run build up down
test:
	go test ./...
	go vet ./...
run:
	go run ./cmd/manualmate
build:
	go build -trimpath -o bin/manualmate ./cmd/manualmate
up:
	docker compose up -d --build
down:
	docker compose down

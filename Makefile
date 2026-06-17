.PHONY: setup fmt lint test test-race test-cover fuzz security build run docker-up docker-down

setup:
	go mod download

fmt:
	go fmt ./...

lint:
	golangci-lint run ./...

test:
	go test ./...

test-race:
	go test -race ./...

test-cover:
	go test -coverprofile=coverage.out ./...

fuzz:
	go test ./... -fuzz=. -fuzztime=30s

security:
	govulncheck ./...
	gosec ./...

build:
	go build -o bin/raas ./cmd/raas

run:
	go run ./cmd/raas --help

docker-up:
	docker compose up -d

docker-down:
	docker compose down

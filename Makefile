GOVULNCHECK_VERSION ?= latest
GOSEC_VERSION ?= latest
GOLANGCI_LINT_VERSION ?= latest
RAAS ?= go run ./cmd/raas
TO ?=
AMOUNT_XRP ?=
IDEMPOTENCY_KEY ?=
WAIT ?=
WEBHOOK_URL ?=
POLL_INTERVAL ?= 10s

.PHONY: setup tools fmt lint test test-race test-cover fuzz security build run raas-help wallet-create wallet-show faucet balance send monitor raas-examples docker-up docker-down

setup:
	go mod download

tools:
	go install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)
	go install github.com/securego/gosec/v2/cmd/gosec@$(GOSEC_VERSION)
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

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
	$(RAAS) --help

raas-help:
	$(RAAS) --help

wallet-create:
	$(RAAS) wallet create

wallet-show:
	$(RAAS) wallet show

faucet:
	$(RAAS) faucet

balance:
	$(RAAS) balance

send:
	$(RAAS) send --to "$(TO)" --amount-xrp "$(AMOUNT_XRP)" --idempotency-key "$(IDEMPOTENCY_KEY)" $(WAIT)

monitor:
	$(RAAS) monitor --webhook-url "$(WEBHOOK_URL)" --poll-interval "$(POLL_INTERVAL)"

raas-examples:
	$(info make wallet-create)
	$(info make wallet-show)
	$(info make faucet)
	$(info make balance)
	$(info make send TO=rDESTINO AMOUNT_XRP=1.25 IDEMPOTENCY_KEY=demo-001 WAIT=--wait)
	$(info make monitor WEBHOOK_URL=http://localhost:8080/xrpl/webhook POLL_INTERVAL=10s)

docker-up:
	docker compose up -d

docker-down:
	docker compose down

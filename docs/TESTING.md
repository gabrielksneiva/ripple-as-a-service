# Testing

Run all deterministic unit and local integration tests with:

```bash
go test ./...
go test -coverprofile=coverage.out ./...
```

The XRPL adapter integration tests use a local `httptest` JSON-RPC server. They
must not call public XRPL testnet, devnet, or mainnet endpoints.

Current target: minimum 90% aggregate statement coverage.

## Windows and PowerShell

GNU Make is optional on Windows. The supported PowerShell equivalents are:

| Make target | PowerShell equivalent |
| --- | --- |
| `make setup` | `go mod download` |
| `make fmt` | `go fmt ./...` |
| `make test` | `go test ./...` |
| `make test-cover` | `go test -coverprofile=coverage.out ./...` |
| `make test-race` | `go test -race ./...` |
| `make fuzz` | `go test ./... -fuzz=. -fuzztime=30s` |
| `make lint` | `golangci-lint run ./...` |
| `make security` | `govulncheck ./...` then `gosec ./...` |
| `make docker-up` | `docker compose up -d` |
| `make docker-down` | `docker compose down` |

## RAAS operational targets

These Make targets wrap the CLI without changing behavior:

| Make target | CLI equivalent |
| --- | --- |
| `make raas-help` | `go run ./cmd/raas --help` |
| `make raas-examples` | Prints local examples |
| `make wallet-create` | `go run ./cmd/raas wallet create` |
| `make wallet-show` | `go run ./cmd/raas wallet show` |
| `make faucet` | `go run ./cmd/raas faucet` |
| `make balance` | `go run ./cmd/raas balance` |
| `make send TO=rDESTINO AMOUNT_XRP=1.25 IDEMPOTENCY_KEY=demo-001 WAIT=--wait` | `go run ./cmd/raas send --to rDESTINO --amount-xrp 1.25 --idempotency-key demo-001 --wait` |
| `make monitor WEBHOOK_URL=http://localhost:8080/xrpl/webhook POLL_INTERVAL=10s` | `go run ./cmd/raas monitor --webhook-url http://localhost:8080/xrpl/webhook --poll-interval 10s` |

## Tooling prerequisites

- `go test -race ./...` requires cgo and a C compiler. On Windows, install a GCC toolchain such as MSYS2/MinGW-w64 and ensure `gcc.exe` is in `PATH`.
- `make lint` requires `golangci-lint`.
- `make security` requires `govulncheck` and `gosec`.

Install the optional tools with:

```bash
make tools
```

PowerShell equivalent:

```powershell
go install golang.org/x/vuln/cmd/govulncheck@latest
go install github.com/securego/gosec/v2/cmd/gosec@latest
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
```

Ensure `$(go env GOPATH)\bin` is in `PATH` after installing these tools.

## Environment files

The application does not auto-load `.env`. It reads process environment
variables only. For local PowerShell sessions, either set values manually:

```powershell
$env:RAAS_WALLET_PASSPHRASE="uma-passphrase-local-forte-16plus"
$env:RAAS_WEBHOOK_SECRET="um-segredo-local-para-hmac-com-32plus"
```

Or load a local `.env` file into the current PowerShell process:

```powershell
Copy-Item .env.example .env
.\scripts\load-env.ps1 -Path .\.env
```

Do not commit `.env` or real signing material.

## Security-critical regression focus

- Amount parsing must accept human decimal XRP input with either `.` or `,`, such as `0.05` and `0,05`, and reject mixed separators, scientific notation, negatives, zero, and precision beyond 6 decimal places.
- Amount parser tests and fuzzing must avoid float conversions; accepted values should round-trip through integer drops.
- XRPL `submit` responses must not treat any `engine_result` other than `tesSUCCESS` as a successful transaction submission.
- XRPL `account_tx` monitoring must only emit events for validated transactions whose metadata reports `TransactionResult: tesSUCCESS`.

Focused local commands:

```bash
go test ./internal/amount
go test ./internal/amount -fuzz=FuzzParseXRPToDrops -fuzztime=30s
go test ./internal/xrplclient
```

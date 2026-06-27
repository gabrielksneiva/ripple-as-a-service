# Ripple As A Service

Backend local-first em Go para operar uma carteira XRPL/Ripple em testnet ou devnet, controlado por CLI.

Este projeto nao usa `rippled` local. Ele se conecta aos servidores publicos XRPL de testnet/devnet. Os servidores publicos sao adequados para desenvolvimento e testes, nao para carga sustentada ou uso comercial.

## Seguranca

- Nunca use fundos reais, chaves reais ou mainnet neste MVP.
- A CLI bloqueia mainnet por design e aceita apenas `testnet` ou `devnet`.
- `RAAS_RPC_URL` deve apontar para o endpoint publico da rede escolhida ou para `localhost`/loopback em testes locais; hosts mainnet conhecidos sao rejeitados.
- A seed XRPL e salva em `data/wallet.json` criptografada com passphrase local.
- `data/` e `.env` ficam fora do Git.
- A seed, chave privada, passphrase e segredo de webhook nao sao impressos.
- `RAAS_WALLET_PASSPHRASE` deve ter no minimo 16 caracteres e nao pode usar defaults conhecidos.
- `RAAS_WEBHOOK_SECRET` deve ter no minimo 32 caracteres e nao pode usar defaults conhecidos.
- Valores XRP sao tratados em drops inteiros; a CLI aceita decimal humano e rejeita expoente, zero, negativos e mais de 6 casas.

## Setup

```bash
make setup
copy .env.example .env
```

Equivalente no PowerShell, sem depender de `make`:

```powershell
go mod download
Copy-Item .env.example .env
```

Edite `.env` localmente ou exporte as variaveis no shell. A aplicacao nao carrega `.env` automaticamente; ela le somente variaveis de ambiente do processo. No PowerShell, voce pode definir variaveis manualmente:

```powershell
$env:RAAS_WALLET_PASSPHRASE="uma-passphrase-local-forte-16plus"
$env:RAAS_WEBHOOK_SECRET="um-segredo-local-para-hmac-com-32plus"
```

Deixe `RAAS_RPC_URL` vazio para usar o endpoint publico seguro da rede configurada. Para testes com stub/localnet, use apenas `http://localhost:...`, `http://127.0.0.1:...` ou `http://[::1]:...`.

Ou carregar um arquivo `.env` para a sessao atual:

```powershell
.\scripts\load-env.ps1 -Path .\.env
```

## Pre-requisitos locais

- Go `1.24.3`, conforme `go.mod`.
- Docker Desktop ou Docker Engine com Compose v2, somente para `docker compose`.
- GNU Make, opcional no Windows. Todos os comandos principais tambem tem equivalente PowerShell.
- GCC compativel com Go/cgo para `go test -race` no Windows. Uma opcao comum e MSYS2/MinGW-w64 com `gcc.exe` no `PATH`.
- Ferramentas opcionais de qualidade: `govulncheck`, `gosec` e `golangci-lint`.

Instalar ferramentas opcionais via Makefile:

```bash
make tools
```

Equivalente no PowerShell:

```powershell
go install golang.org/x/vuln/cmd/govulncheck@latest
go install github.com/securego/gosec/v2/cmd/gosec@latest
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
```

O alvo `tools` aceita versoes explicitas quando o time decidir pinar ferramentas:

```powershell
$env:GOVULNCHECK_VERSION="<versao>"
$env:GOSEC_VERSION="<versao>"
$env:GOLANGCI_LINT_VERSION="<versao>"
make tools
```

## Uso

Os comandos abaixo assumem que as variaveis de ambiente ja foram definidas na sessao ou carregadas com `scripts/load-env.ps1`.

Ver comandos disponiveis:

```bash
make raas-help
make raas-examples
```

Criar carteira local:

```bash
make wallet-create
```

Mostrar endereco publico:

```bash
make wallet-show
```

Financiar via faucet da testnet/devnet:

```bash
make faucet
```

Consultar saldo:

```bash
make balance
```

Enviar XRP de teste:

```bash
make send TO=rDESTINO AMOUNT_XRP=1.25 IDEMPOTENCY_KEY=demo-001 WAIT=--wait
```

Monitorar a carteira e enviar webhooks assinados:

```bash
make monitor WEBHOOK_URL=http://localhost:8080/xrpl/webhook POLL_INTERVAL=10s
```

Equivalentes diretos no PowerShell, sem `make`:

```powershell
go run ./cmd/raas wallet create
go run ./cmd/raas wallet show
go run ./cmd/raas faucet
go run ./cmd/raas balance
go run ./cmd/raas send --to rDESTINO --amount-xrp 1.25 --idempotency-key demo-001 --wait
go run ./cmd/raas monitor --webhook-url http://localhost:8080/xrpl/webhook --poll-interval 10s
```

Headers do webhook:

- `X-RAAS-Event-ID`
- `X-RAAS-Timestamp`
- `X-RAAS-Signature`, com `sha256=<hex_hmac>`

## Validacao local

```bash
make fmt
make test
make test-cover
make test-race
```

Equivalente no PowerShell:

```powershell
go fmt ./...
go test ./...
go test -coverprofile=coverage.out ./...
go test -race ./...
```

Ferramentas opcionais:

```bash
make lint
make security
```

Equivalente no PowerShell:

```powershell
golangci-lint run ./...
govulncheck ./...
gosec ./...
```

`docker-compose.yml` fornece PostgreSQL e Redis locais para evolucao do projeto, mas o MVP atual persiste estado em arquivos locais para manter o ciclo de aprendizado simples e reprodutivel.

## Arquitetura

- `cmd/raas`: CLI e composicao da aplicacao.
- `internal/app`: modulo Uber Fx para dependency injection.
- `internal/domain`: tipos de dominio e value objects sensiveis.
- `internal/ports`: interfaces consumidas pelos casos de uso.
- `internal/usecase`: orquestracao de carteira, ledger e monitoramento.
- `internal/walletstore`, `internal/xrplclient`, `internal/webhook`, `internal/txstore`: adaptadores externos.

A regra de dependencia e: dominio e use cases nao dependem de CLI, Fx, SDK XRPL, webhook HTTP ou armazenamento em arquivo. Fx fica somente na borda de composicao.

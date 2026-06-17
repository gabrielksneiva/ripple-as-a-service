# Ripple As A Service

Backend local-first em Go para operar uma carteira XRPL/Ripple em testnet ou devnet, controlado por CLI.

Este projeto nao usa `rippled` local. Ele se conecta aos servidores publicos XRPL de testnet/devnet. Os servidores publicos sao adequados para desenvolvimento e testes, nao para carga sustentada ou uso comercial.

## Seguranca

- Nunca use fundos reais, chaves reais ou mainnet neste MVP.
- A CLI bloqueia mainnet por design e aceita apenas `testnet` ou `devnet`.
- A seed XRPL e salva em `data/wallet.json` criptografada com passphrase local.
- `data/` e `.env` ficam fora do Git.
- A seed, chave privada, passphrase e segredo de webhook nao sao impressos.
- Valores XRP sao tratados em drops inteiros; a CLI aceita decimal humano e rejeita expoente, zero, negativos e mais de 6 casas.

## Setup

```bash
make setup
copy .env.example .env
```

Edite `.env` localmente ou exporte as variaveis no shell. No PowerShell:

```powershell
$env:RAAS_WALLET_PASSPHRASE="uma-passphrase-local-forte"
$env:RAAS_WEBHOOK_SECRET="um-segredo-local-para-hmac"
```

## Uso

Criar carteira local:

```bash
go run ./cmd/raas wallet create
```

Mostrar endereco publico:

```bash
go run ./cmd/raas wallet show
```

Financiar via faucet da testnet/devnet:

```bash
go run ./cmd/raas faucet
```

Consultar saldo:

```bash
go run ./cmd/raas balance
```

Enviar XRP de teste:

```bash
go run ./cmd/raas send --to rDESTINO --amount-xrp 1.25 --idempotency-key demo-001 --wait
```

Monitorar a carteira e enviar webhooks assinados:

```bash
go run ./cmd/raas monitor --webhook-url http://localhost:8080/xrpl/webhook
```

Headers do webhook:

- `X-RAAS-Event-ID`
- `X-RAAS-Timestamp`
- `X-RAAS-Signature`, com `sha256=<hex_hmac>`

## Validacao local

```bash
make fmt
make test
make test-race
```

Ferramentas opcionais:

```bash
make lint
make security
```

`docker-compose.yml` fornece PostgreSQL e Redis locais para evolucao do projeto, mas o MVP atual persiste estado em arquivos locais para manter o ciclo de aprendizado simples e reprodutivel.

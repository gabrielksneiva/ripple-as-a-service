# Testing

Run all deterministic unit and local integration tests with:

```bash
go test ./...
```

The XRPL adapter integration tests use a local `httptest` JSON-RPC server. They
must not call public XRPL testnet, devnet, or mainnet endpoints.

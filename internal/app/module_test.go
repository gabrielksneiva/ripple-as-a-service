package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"ripple-as-a-service/internal/config"
	"ripple-as-a-service/internal/ports"
	"ripple-as-a-service/internal/usecase"

	"go.uber.org/fx"
)

func TestModulePopulatesGraphWithFakeEnvironment(t *testing.T) {
	t.Setenv("RAAS_NETWORK", config.NetworkDevnet)
	t.Setenv("RAAS_RPC_URL", "http://127.0.0.1:1/")
	t.Setenv("RAAS_RPC_TIMEOUT", "1ms")
	t.Setenv("RAAS_WALLET_FILE", filepath.Join(t.TempDir(), "wallet.json"))
	t.Setenv("RAAS_STATE_FILE", filepath.Join(t.TempDir(), "state.json"))

	var cfg config.Config
	var wallets ports.WalletRepository
	var ledger ports.LedgerGateway
	var walletSvc *usecase.WalletService
	var ledgerSvc *usecase.LedgerService
	var monitorSvc *usecase.MonitorService

	fxApp := fx.New(
		Module,
		fx.Populate(&cfg, &wallets, &ledger, &walletSvc, &ledgerSvc, &monitorSvc),
		fx.NopLogger,
	)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := fxApp.Start(ctx); err != nil {
		t.Fatalf("start fx app: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), time.Second)
		defer stopCancel()
		if err := fxApp.Stop(stopCtx); err != nil {
			t.Fatalf("stop fx app: %v", err)
		}
	})

	if cfg.Network != config.NetworkDevnet {
		t.Fatalf("network got %q want %q", cfg.Network, config.NetworkDevnet)
	}
	if cfg.RPCURL != "http://127.0.0.1:1/" {
		t.Fatalf("rpc url got %q", cfg.RPCURL)
	}
	if wallets == nil || ledger == nil || walletSvc == nil || ledgerSvc == nil || monitorSvc == nil {
		t.Fatalf("expected fx graph to populate all services")
	}
}

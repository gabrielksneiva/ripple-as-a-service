package app

import (
	"ripple-as-a-service/internal/config"
	"ripple-as-a-service/internal/ports"
	"ripple-as-a-service/internal/txstore"
	"ripple-as-a-service/internal/usecase"
	"ripple-as-a-service/internal/walletstore"
	"ripple-as-a-service/internal/xrplclient"

	"go.uber.org/fx"
)

var Module = fx.Options(
	fx.Provide(
		config.Load,
		func(cfg config.Config) *txstore.FileStore {
			return txstore.NewFileStore(cfg.StateFile)
		},
		fx.Annotate(
			walletstore.NewRepository,
			fx.As(new(ports.WalletRepository)),
		),
		fx.Annotate(
			xrplclient.NewFromConfig,
			fx.As(new(ports.LedgerGateway)),
		),
		usecase.NewWalletService,
		usecase.NewLedgerService,
		usecase.NewMonitorService,
	),
)

package app

import (
	"ripple-as-a-service/internal/config"
	"ripple-as-a-service/internal/observability"
	"ripple-as-a-service/internal/ports"
	"ripple-as-a-service/internal/txstore"
	"ripple-as-a-service/internal/usecase"
	"ripple-as-a-service/internal/walletstore"
	"ripple-as-a-service/internal/xrplclient"
	"ripple-as-a-service/internal/xrplsigner"

	"go.uber.org/fx"
)

var Module = fx.Options(
	fx.Provide(
		config.Load,
		observability.NewLogger,
		fx.Annotate(
			func(cfg config.Config) *txstore.FileStore {
				return txstore.NewFileStore(cfg.StateFile)
			},
			fx.As(new(ports.StateRepository)),
		),
		fx.Annotate(
			walletstore.NewRepository,
			fx.As(new(ports.WalletRepository)),
		),
		fx.Annotate(
			xrplclient.NewFromConfig,
			fx.As(new(ports.LedgerGateway)),
			fx.As(new(ports.TransactionReader)),
		),
		fx.Annotate(
			xrplsigner.NewLocalSigner,
			fx.As(new(ports.PaymentSigner)),
		),
		usecase.NewWalletService,
		usecase.NewLedgerService,
		usecase.NewMonitorService,
	),
)

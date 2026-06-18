package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"ripple-as-a-service/internal/amount"
	appmodule "ripple-as-a-service/internal/app"
	"ripple-as-a-service/internal/config"
	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/ports"
	"ripple-as-a-service/internal/usecase"
	"ripple-as-a-service/internal/webhook"

	"go.uber.org/fx"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		printHelp()
		return nil
	}
	deps, cleanup, err := resolveDependencies()
	if err != nil {
		return err
	}
	defer cleanup()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch args[0] {
	case "wallet":
		deps.Logger.Info("cli command started", ports.LogField{Key: "command", Value: "wallet"}, ports.LogField{Key: "subcommand", Value: firstArg(args[1:])})
		return runWallet(deps.Config, deps.Wallets, args[1:])
	case "faucet":
		deps.Logger.Info("cli command started", ports.LogField{Key: "command", Value: "faucet"})
		return runFaucet(ctx, deps.Config, deps.Ledger)
	case "balance":
		deps.Logger.Info("cli command started", ports.LogField{Key: "command", Value: "balance"})
		return runBalance(ctx, deps.Config, deps.Ledger)
	case "send":
		deps.Logger.Info("cli command started", ports.LogField{Key: "command", Value: "send"})
		return runSend(ctx, deps.Ledger, args[1:])
	case "monitor":
		deps.Logger.Info("cli command started", ports.LogField{Key: "command", Value: "monitor"})
		return runMonitor(ctx, deps.Config, deps.Wallets, deps.Monitor, args[1:])
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

type dependencies struct {
	fx.In

	Config  config.Config
	Wallets *usecase.WalletService
	Ledger  *usecase.LedgerService
	Monitor *usecase.MonitorService
	Logger  ports.Logger
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func resolveDependencies() (dependencies, func(), error) {
	var deps dependencies
	fxApp := fx.New(
		appmodule.Module,
		fx.Populate(&deps),
		fx.NopLogger,
	)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := fxApp.Start(ctx); err != nil {
		return dependencies{}, func() {}, err
	}
	cleanup := func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer stopCancel()
		_ = fxApp.Stop(stopCtx)
	}
	return deps, cleanup, nil
}

func runWallet(cfg config.Config, wallets *usecase.WalletService, args []string) error {
	if len(args) == 0 {
		return errors.New("wallet subcommand is required: create or show")
	}
	passphrase := os.Getenv("RAAS_WALLET_PASSPHRASE")
	switch args[0] {
	case "create":
		w, err := wallets.Create(passphrase)
		if err != nil {
			return err
		}
		fmt.Printf("wallet_created address=%s file=%s network=%s\n", w.Address, cfg.WalletFile, cfg.Network)
		return nil
	case "show":
		public, err := wallets.Show()
		if err != nil {
			return err
		}
		fmt.Printf("wallet address=%s file=%s version=%d kdf=%s\n", public.Address, cfg.WalletFile, public.Version, public.KDF)
		return nil
	default:
		return fmt.Errorf("unknown wallet subcommand %q", args[0])
	}
}

func runFaucet(ctx context.Context, cfg config.Config, ledger *usecase.LedgerService) error {
	address, err := ledger.Faucet(ctx, os.Getenv("RAAS_WALLET_PASSPHRASE"))
	if err != nil {
		return err
	}
	fmt.Printf("faucet_requested address=%s network=%s\n", address, cfg.Network)
	return nil
}

func runBalance(ctx context.Context, cfg config.Config, ledger *usecase.LedgerService) error {
	address, drops, xrp, err := ledger.Balance(ctx, os.Getenv("RAAS_WALLET_PASSPHRASE"))
	if err != nil {
		return err
	}
	fmt.Printf("balance address=%s drops=%s xrp=%s network=%s\n", address, drops, xrp, cfg.Network)
	return nil
}

func runSend(ctx context.Context, ledger *usecase.LedgerService, args []string) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	to := fs.String("to", "", "destination classic XRPL address")
	amountXRP := fs.String("amount-xrp", "", "amount in XRP, up to 6 decimal places")
	idempotencyKey := fs.String("idempotency-key", "", "unique key for this local send operation")
	wait := fs.Bool("wait", false, "wait until transaction is validated")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *idempotencyKey == "" {
		return errors.New("--idempotency-key is required")
	}
	drops, err := amount.ParseXRPToDrops(*amountXRP)
	if err != nil {
		return err
	}
	result, err := ledger.Send(ctx, os.Getenv("RAAS_WALLET_PASSPHRASE"), domain.PaymentRequest{
		Destination:    *to,
		AmountDrops:    drops,
		IdempotencyKey: *idempotencyKey,
		Wait:           *wait,
	})
	if err != nil {
		return err
	}
	fmt.Printf("send_result idempotency_key=%s state=%s engine_result=%s tx_hash=%s validated=%t\n", result.IdempotencyKey, result.State, result.EngineResult, result.TxHash, result.Validated)
	return nil
}

func runMonitor(ctx context.Context, cfg config.Config, wallets *usecase.WalletService, monitorSvc *usecase.MonitorService, args []string) error {
	fs := flag.NewFlagSet("monitor", flag.ContinueOnError)
	webhookURL := fs.String("webhook-url", "", "webhook receiver URL")
	interval := fs.Duration("poll-interval", 10*time.Second, "poll interval")
	if err := fs.Parse(args); err != nil {
		return err
	}
	wallet, err := wallets.Load(os.Getenv("RAAS_WALLET_PASSPHRASE"))
	if err != nil {
		return err
	}
	return runMonitorWithContext(ctx, cfg, wallet.Address, monitorSvc, *webhookURL, *interval)
}

func runMonitorWithContext(ctx context.Context, cfg config.Config, address string, monitorSvc *usecase.MonitorService, webhookURL string, interval time.Duration) error {
	fmt.Printf("monitor_started address=%s network=%s interval=%s\n", address, cfg.Network, interval.String())
	return monitorSvc.Run(ctx, webhook.Sender{
		URL:    webhookURL,
		Secret: os.Getenv("RAAS_WEBHOOK_SECRET"),
	}, address, interval)
}

func printHelp() {
	fmt.Println(`raas - local-first XRPL testnet/devnet backend CLI

Commands:
  wallet create           create encrypted local wallet
  wallet show             show public wallet metadata
  faucet                  fund wallet through testnet/devnet faucet
  balance                 show wallet XRP balance
  send                    send test XRP
  monitor                 poll account transactions and send signed webhooks

Environment:
  RAAS_NETWORK            testnet or devnet; mainnet is blocked
  RAAS_WALLET_FILE        default data/wallet.json
  RAAS_STATE_FILE         default data/state.json
  RAAS_WALLET_PASSPHRASE  required for wallet create/load
  RAAS_WEBHOOK_SECRET     required for monitor webhook delivery`)
}

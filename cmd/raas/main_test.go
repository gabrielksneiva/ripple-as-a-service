package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ripple-as-a-service/internal/config"
	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/txstore"
	"ripple-as-a-service/internal/usecase"
	"ripple-as-a-service/internal/walletstore"
)

func TestRunPrintsHelpWithoutResolvingDependencies(t *testing.T) {
	out := captureStdout(t, func() {
		if err := run(nil); err != nil {
			t.Fatalf("run help: %v", err)
		}
	})

	if !strings.Contains(out, "raas - local-first XRPL testnet/devnet backend CLI") {
		t.Fatalf("help output missing title: %q", out)
	}
	if !strings.Contains(out, "wallet create") || !strings.Contains(out, "monitor") {
		t.Fatalf("help output missing commands: %q", out)
	}
}

func TestMainPrintsHelp(t *testing.T) {
	oldArgs := os.Args
	os.Args = []string{"raas", "--help"}
	t.Cleanup(func() {
		os.Args = oldArgs
	})

	out := captureStdout(t, main)
	if !strings.Contains(out, "raas - local-first XRPL testnet/devnet backend CLI") {
		t.Fatalf("help output missing title: %q", out)
	}
}

func TestMainReturnsNonZeroForInvalidCommand(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=TestHelperMain", "--", "not-a-command")
	cmd.Env = append(os.Environ(),
		"GO_WANT_HELPER_MAIN=1",
		"RAAS_NETWORK=testnet",
		"RAAS_RPC_URL=http://127.0.0.1:1/",
		"RAAS_RPC_TIMEOUT=1ms",
		"RAAS_WALLET_FILE="+filepath.Join(t.TempDir(), "wallet.json"),
		"RAAS_STATE_FILE="+filepath.Join(t.TempDir(), "state.json"),
	)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected helper main to exit non-zero, output=%s", out)
	}
	if !strings.Contains(string(out), `unknown command "not-a-command"`) {
		t.Fatalf("unexpected output: %s", out)
	}
}

func TestHelperMain(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_MAIN") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{"raas"}, os.Args[i+1:]...)
			main()
			return
		}
	}
	t.Fatalf("missing helper separator")
}

func TestRunReturnsConfigError(t *testing.T) {
	t.Setenv("RAAS_NETWORK", "mainnet")
	err := run([]string{"wallet", "show"})
	if err == nil {
		t.Fatalf("expected config error")
	}
	if !strings.Contains(err.Error(), "mainnet is intentionally blocked") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunUnknownCommandReturnsError(t *testing.T) {
	t.Setenv("RAAS_NETWORK", "testnet")
	t.Setenv("RAAS_RPC_URL", "http://127.0.0.1:1/")
	t.Setenv("RAAS_RPC_TIMEOUT", "1ms")
	t.Setenv("RAAS_WALLET_FILE", filepath.Join(t.TempDir(), "wallet.json"))
	t.Setenv("RAAS_STATE_FILE", filepath.Join(t.TempDir(), "state.json"))

	err := run([]string{"unknown"})
	if err == nil {
		t.Fatalf("expected unknown command error")
	}
	if !strings.Contains(err.Error(), `unknown command "unknown"`) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunDispatchesWalletShowWithLocalConfig(t *testing.T) {
	walletFile := filepath.Join(t.TempDir(), "wallet.json")
	if _, err := walletstore.Create(walletFile, "local test passphrase with entropy"); err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	t.Setenv("RAAS_NETWORK", "testnet")
	t.Setenv("RAAS_RPC_URL", "http://127.0.0.1:1/")
	t.Setenv("RAAS_RPC_TIMEOUT", "1ms")
	t.Setenv("RAAS_WALLET_FILE", walletFile)
	t.Setenv("RAAS_STATE_FILE", filepath.Join(t.TempDir(), "state.json"))

	out := captureStdout(t, func() {
		if err := run([]string{"wallet", "show"}); err != nil {
			t.Fatalf("run wallet show: %v", err)
		}
	})
	if !strings.Contains(out, "wallet address=") || !strings.Contains(out, "kdf=argon2id") {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestRunDispatchesSendValidationBeforeLedgerCall(t *testing.T) {
	t.Setenv("RAAS_NETWORK", "testnet")
	t.Setenv("RAAS_RPC_URL", "http://127.0.0.1:1/")
	t.Setenv("RAAS_RPC_TIMEOUT", "1ms")
	t.Setenv("RAAS_WALLET_FILE", filepath.Join(t.TempDir(), "wallet.json"))
	t.Setenv("RAAS_STATE_FILE", filepath.Join(t.TempDir(), "state.json"))

	err := run([]string{"send", "-amount-xrp", "1"})
	if err == nil {
		t.Fatalf("expected send validation error")
	}
	if !strings.Contains(err.Error(), "--idempotency-key is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunSendRequiresIdempotencyKeyBeforeLedgerCall(t *testing.T) {
	err := runSend(context.Background(), nil, []string{
		"-to", "rHb9CJAWyB4rj91VRWn96DkukG4bwdtyTh",
		"-amount-xrp", "1",
	})
	if err == nil {
		t.Fatalf("expected missing idempotency key error")
	}
	if !strings.Contains(err.Error(), "--idempotency-key is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunSendRejectsInvalidAmountBeforeLedgerCall(t *testing.T) {
	err := runSend(context.Background(), nil, []string{
		"-to", "rHb9CJAWyB4rj91VRWn96DkukG4bwdtyTh",
		"-amount-xrp", "0.0000001",
		"-idempotency-key", "send-1",
	})
	if err == nil {
		t.Fatalf("expected invalid amount error")
	}
	if !strings.Contains(err.Error(), "invalid XRP amount") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunSendReturnsFlagParsingErrors(t *testing.T) {
	err := runSend(context.Background(), nil, []string{"-unknown"})
	if err == nil {
		t.Fatalf("expected flag parsing error")
	}
	if !strings.Contains(err.Error(), "flag provided but not defined") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunWalletCreateAndShowUsePublicMetadataOnly(t *testing.T) {
	repo := &fakeWalletRepository{
		created: domain.WalletCredentials{
			Address: "rCreated",
			Seed:    domain.SensitiveString("seed-secret"),
		},
		public: domain.PublicWallet{
			Address: "rPublic",
			Version: 1,
			KDF:     "argon2id",
		},
	}
	wallets := usecase.NewWalletService(repo)
	cfg := config.Config{WalletFile: "data/test-wallet.json", Network: config.NetworkTestnet}

	createOut := captureStdout(t, func() {
		if err := runWallet(cfg, wallets, []string{"create"}); err != nil {
			t.Fatalf("wallet create: %v", err)
		}
	})
	if !strings.Contains(createOut, "wallet_created address=rCreated") {
		t.Fatalf("unexpected create output: %q", createOut)
	}
	if strings.Contains(createOut, "seed-secret") {
		t.Fatalf("create output leaked seed: %q", createOut)
	}

	showOut := captureStdout(t, func() {
		if err := runWallet(cfg, wallets, []string{"show"}); err != nil {
			t.Fatalf("wallet show: %v", err)
		}
	})
	if !strings.Contains(showOut, "wallet address=rPublic") || !strings.Contains(showOut, "kdf=argon2id") {
		t.Fatalf("unexpected show output: %q", showOut)
	}
	if strings.Contains(showOut, "seed-secret") {
		t.Fatalf("show output leaked seed: %q", showOut)
	}
}

func TestRunWalletRejectsMissingAndUnknownSubcommands(t *testing.T) {
	wallets := usecase.NewWalletService(&fakeWalletRepository{})

	if err := runWallet(config.Config{}, wallets, nil); err == nil || !strings.Contains(err.Error(), "wallet subcommand is required") {
		t.Fatalf("expected missing subcommand error, got %v", err)
	}
	if err := runWallet(config.Config{}, wallets, []string{"delete"}); err == nil || !strings.Contains(err.Error(), `unknown wallet subcommand "delete"`) {
		t.Fatalf("expected unknown subcommand error, got %v", err)
	}
}

func TestRunFaucetAndBalanceUseLedgerService(t *testing.T) {
	repo := &fakeWalletRepository{
		loaded: domain.WalletCredentials{
			Address: "rLoaded",
			Seed:    domain.SensitiveString("seed-secret"),
		},
	}
	gateway := &fakeLedgerGateway{balanceDrops: "1234567"}
	ledger := usecase.NewLedgerService(repo, gateway, &fakePaymentSigner{}, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")))
	cfg := config.Config{Network: config.NetworkDevnet}

	faucetOut := captureStdout(t, func() {
		if err := runFaucet(context.Background(), cfg, ledger); err != nil {
			t.Fatalf("faucet: %v", err)
		}
	})
	if !gateway.funded {
		t.Fatalf("expected faucet to call gateway")
	}
	if !strings.Contains(faucetOut, "faucet_requested address=rLoaded network=devnet") {
		t.Fatalf("unexpected faucet output: %q", faucetOut)
	}

	balanceOut := captureStdout(t, func() {
		if err := runBalance(context.Background(), cfg, ledger); err != nil {
			t.Fatalf("balance: %v", err)
		}
	})
	if gateway.balanceAddress != "rLoaded" {
		t.Fatalf("balance address got %q want rLoaded", gateway.balanceAddress)
	}
	if !strings.Contains(balanceOut, "drops=1234567 xrp=1.234567") {
		t.Fatalf("unexpected balance output: %q", balanceOut)
	}
}

func TestRunFaucetPropagatesGatewayError(t *testing.T) {
	wantErr := errors.New("fund failed")
	repo := &fakeWalletRepository{loaded: domain.WalletCredentials{Address: "rLoaded"}}
	gateway := &fakeLedgerGateway{fundErr: wantErr}
	ledger := usecase.NewLedgerService(repo, gateway, &fakePaymentSigner{}, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")))

	if err := runFaucet(context.Background(), config.Config{}, ledger); !errors.Is(err, wantErr) {
		t.Fatalf("error got %v want %v", err, wantErr)
	}
}

func TestRunBalancePropagatesGatewayError(t *testing.T) {
	wantErr := errors.New("balance failed")
	repo := &fakeWalletRepository{loaded: domain.WalletCredentials{Address: "rLoaded"}}
	gateway := &fakeLedgerGateway{balanceErr: wantErr}
	ledger := usecase.NewLedgerService(repo, gateway, &fakePaymentSigner{}, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")))

	if err := runBalance(context.Background(), config.Config{}, ledger); !errors.Is(err, wantErr) {
		t.Fatalf("error got %v want %v", err, wantErr)
	}
}

func TestRunSendSubmitsParsedDropsWithIdempotencyKey(t *testing.T) {
	repo := &fakeWalletRepository{
		loaded: domain.WalletCredentials{
			Address: "rSender",
			Seed:    domain.SensitiveString("seed-secret"),
		},
	}
	gateway := &fakeLedgerGateway{
		sendResult: domain.PaymentResult{
			TxHash:       "ABC",
			State:        domain.TransactionSubmitted,
			EngineResult: "tesSUCCESS",
		},
	}
	ledger := usecase.NewLedgerService(repo, gateway, &fakePaymentSigner{}, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")))

	out := captureStdout(t, func() {
		if err := runSend(context.Background(), ledger, []string{
			"-to", "rDestination",
			"-amount-xrp", "1.5",
			"-idempotency-key", "send-1",
			"-wait",
		}); err != nil {
			t.Fatalf("send: %v", err)
		}
	})

	if gateway.sentDestination != "rDestination" {
		t.Fatalf("destination got %q want rDestination", gateway.sentDestination)
	}
	if gateway.sentAmountDrops != "1500000" {
		t.Fatalf("amount drops got %q want 1500000", gateway.sentAmountDrops)
	}
	if !gateway.sentWait {
		t.Fatalf("expected wait flag to be forwarded")
	}
	if !strings.Contains(out, "send_result idempotency_key=send-1 state=submitted engine_result=tesSUCCESS tx_hash=ABC") {
		t.Fatalf("unexpected send output: %q", out)
	}
}

func TestRunMonitorRejectsInvalidFlagsBeforeWalletLoad(t *testing.T) {
	err := runMonitor(context.Background(), config.Config{}, nil, nil, []string{"-unknown"})
	if err == nil {
		t.Fatalf("expected flag parsing error")
	}
	if !strings.Contains(err.Error(), "flag provided but not defined") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunMonitorPropagatesWalletLoadError(t *testing.T) {
	wantErr := errors.New("load wallet")
	wallets := usecase.NewWalletService(&fakeWalletRepository{loadErr: wantErr})

	err := runMonitor(context.Background(), config.Config{}, wallets, nil, nil)
	if !errors.Is(err, wantErr) {
		t.Fatalf("error got %v want %v", err, wantErr)
	}
}

func TestRunMonitorWithContextStopsOnCancellation(t *testing.T) {
	gateway := &fakeLedgerGateway{}
	monitorSvc := usecase.NewMonitorService(gateway, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := runMonitorWithContext(ctx, config.Config{Network: config.NetworkTestnet}, "rLoaded", monitorSvc, "http://127.0.0.1:1", time.Hour)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("runMonitorWithContext error got %v want %v", err, context.Canceled)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	old := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe stdout: %v", err)
	}
	os.Stdout = writer

	var buf bytes.Buffer
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(&buf, reader)
		done <- err
	}()

	fn()

	if err := writer.Close(); err != nil {
		t.Fatalf("close stdout writer: %v", err)
	}
	os.Stdout = old
	if err := <-done; err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	return buf.String()
}

type fakeWalletRepository struct {
	created domain.WalletCredentials
	loaded  domain.WalletCredentials
	public  domain.PublicWallet
	loadErr error
}

func (r *fakeWalletRepository) Create(string) (domain.WalletCredentials, error) {
	return r.created, nil
}

func (r *fakeWalletRepository) Load(string) (domain.WalletCredentials, error) {
	if r.loadErr != nil {
		return domain.WalletCredentials{}, r.loadErr
	}
	return r.loaded, nil
}

func (r *fakeWalletRepository) ReadPublic() (domain.PublicWallet, error) {
	return r.public, nil
}

type fakeLedgerGateway struct {
	funded          bool
	fundErr         error
	balanceDrops    string
	balanceAddress  string
	balanceErr      error
	sentDestination string
	sentAmountDrops string
	sentWait        bool
	sendResult      domain.PaymentResult
	txCalls         int
}

func (g *fakeLedgerGateway) Fund(context.Context, string) error {
	g.funded = true
	return g.fundErr
}

func (g *fakeLedgerGateway) BalanceDrops(_ context.Context, address string) (string, error) {
	g.balanceAddress = address
	if g.balanceErr != nil {
		return "", g.balanceErr
	}
	return g.balanceDrops, nil
}

func (g *fakeLedgerGateway) BuildXRPPayment(_ context.Context, _ string, destination, amountDrops string) (domain.UnsignedPayment, error) {
	g.sentDestination = destination
	g.sentAmountDrops = amountDrops
	return domain.UnsignedPayment{Fields: map[string]any{"Destination": destination, "Amount": amountDrops}}, nil
}

func (g *fakeLedgerGateway) SubmitSignedXRP(_ context.Context, _ domain.SignedPayment, wait bool) (domain.PaymentResult, error) {
	g.sentWait = wait
	return g.sendResult, nil
}

func (g *fakeLedgerGateway) AccountTransactions(context.Context, string, uint64, int, any) ([]domain.TransactionEvent, uint64, any, error) {
	g.txCalls++
	return nil, 0, nil, nil
}

type fakePaymentSigner struct{}

func (fakePaymentSigner) SignPayment(context.Context, domain.WalletCredentials, domain.UnsignedPayment) (domain.SignedPayment, error) {
	return domain.SignedPayment{Blob: "signed-blob", Hash: "ABC"}, nil
}

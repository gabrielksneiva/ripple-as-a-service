package usecase

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/ports"
	"ripple-as-a-service/internal/txstore"
)

func TestLedgerServiceSendIsIdempotent(t *testing.T) {
	wallets := &fakeWalletRepository{
		wallet: domain.WalletCredentials{Address: "rSender", Seed: domain.SensitiveString("s-local-test")},
	}
	ledger := &fakeLedgerGateway{
		sendResult: domain.PaymentResult{
			TxHash:       "ABC123",
			State:        domain.TransactionConfirmed,
			EngineResult: "tesSUCCESS",
			Validated:    true,
		},
	}
	state := txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	service := newTestLedgerService(wallets, ledger, state)
	req := domain.PaymentRequest{
		Destination:    "rDestination",
		AmountDrops:    "1000000",
		IdempotencyKey: "send-1",
		Wait:           true,
	}

	first, err := service.Send(context.Background(), "passphrase", req)
	if err != nil {
		t.Fatalf("first send: %v", err)
	}
	second, err := service.Send(context.Background(), "passphrase", req)
	if err != nil {
		t.Fatalf("second send: %v", err)
	}

	if ledger.sendCalls != 1 {
		t.Fatalf("send calls got %d want 1", ledger.sendCalls)
	}
	if wallets.loadCalls != 1 {
		t.Fatalf("wallet loads got %d want 1", wallets.loadCalls)
	}
	if first.TxHash != second.TxHash {
		t.Fatalf("idempotent tx hash got %q want %q", second.TxHash, first.TxHash)
	}
	if second.IdempotencyKey != req.IdempotencyKey {
		t.Fatalf("idempotency key got %q want %q", second.IdempotencyKey, req.IdempotencyKey)
	}
	if second.State != domain.TransactionConfirmed || !second.Validated {
		t.Fatalf("second result state=%q validated=%v", second.State, second.Validated)
	}
}

func TestLedgerServiceSendRejectsIdempotencyPayloadConflict(t *testing.T) {
	wallets := &fakeWalletRepository{
		wallet: domain.WalletCredentials{Address: "rSender", Seed: domain.SensitiveString("s-local-test")},
	}
	ledger := &fakeLedgerGateway{
		sendResult: domain.PaymentResult{
			TxHash:       "ABC123",
			State:        domain.TransactionSubmitted,
			EngineResult: "tesSUCCESS",
		},
	}
	service := newTestLedgerService(wallets, ledger, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")))
	req := domain.PaymentRequest{
		Destination:    "rDestination",
		AmountDrops:    "1000000",
		IdempotencyKey: "send-conflict",
	}
	if _, err := service.Send(context.Background(), "passphrase", req); err != nil {
		t.Fatalf("first send: %v", err)
	}
	req.AmountDrops = "2000000"

	_, err := service.Send(context.Background(), "passphrase", req)
	if err == nil || !strings.Contains(err.Error(), "idempotency key conflict") {
		t.Fatalf("expected idempotency conflict, got %v", err)
	}
	if ledger.sendCalls != 1 {
		t.Fatalf("send calls got %d want 1", ledger.sendCalls)
	}
}

func TestLedgerServiceSendRejectsCreatedRecordWithoutHash(t *testing.T) {
	state := txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	if err := state.Save(&domain.State{
		Sends: map[string]domain.PaymentRecord{
			"send-created": {
				IdempotencyKey: "send-created",
				Destination:    "rDestination",
				AmountDrops:    "1000000",
				State:          string(domain.TransactionCreated),
			},
		},
		Events: map[string]domain.DeliveredEvent{},
	}); err != nil {
		t.Fatalf("seed state: %v", err)
	}
	service := newTestLedgerService(&fakeWalletRepository{}, &fakeLedgerGateway{}, state)

	_, err := service.Send(context.Background(), "passphrase", domain.PaymentRequest{
		Destination:    "rDestination",
		AmountDrops:    "1000000",
		IdempotencyKey: "send-created",
	})
	if err == nil || !strings.Contains(err.Error(), "created state without tx hash") {
		t.Fatalf("expected created state error, got %v", err)
	}
}

func TestLedgerServiceSendSerializesConcurrentSameKey(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	wallets := &fakeWalletRepository{
		wallet: domain.WalletCredentials{Address: "rSender", Seed: domain.SensitiveString("s-local-test")},
	}
	ledger := &fakeLedgerGateway{
		sendResult: domain.PaymentResult{
			TxHash:       "ABC123",
			State:        domain.TransactionSubmitted,
			EngineResult: "tesSUCCESS",
		},
		sendStarted: started,
		sendRelease: release,
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	first := newTestLedgerService(wallets, ledger, txstore.NewFileStore(statePath))
	second := newTestLedgerService(wallets, ledger, txstore.NewFileStore(statePath))
	req := domain.PaymentRequest{
		Destination:    "rDestination",
		AmountDrops:    "1000000",
		IdempotencyKey: "send-concurrent",
	}

	errs := make(chan error, 2)
	go func() {
		_, err := first.Send(context.Background(), "passphrase", req)
		errs <- err
	}()
	<-started
	go func() {
		_, err := second.Send(context.Background(), "passphrase", req)
		errs <- err
	}()
	close(release)

	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("send %d returned error: %v", i, err)
		}
	}
	if ledger.sendCalls != 1 {
		t.Fatalf("send calls got %d want 1", ledger.sendCalls)
	}
	if wallets.loadCalls != 1 {
		t.Fatalf("wallet loads got %d want 1", wallets.loadCalls)
	}
}

func TestLedgerServiceSendFailureMarksFailed(t *testing.T) {
	wantErr := errors.New("submit transaction")
	wallets := &fakeWalletRepository{
		wallet: domain.WalletCredentials{Address: "rSender", Seed: domain.SensitiveString("s-local-test")},
	}
	ledger := &fakeLedgerGateway{sendErr: wantErr}
	state := txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	service := newTestLedgerService(wallets, ledger, state)
	req := domain.PaymentRequest{
		Destination:    "rDestination",
		AmountDrops:    "1000000",
		IdempotencyKey: "send-fails",
	}

	if _, err := service.Send(context.Background(), "passphrase", req); !errors.Is(err, wantErr) {
		t.Fatalf("send error got %v want %v", err, wantErr)
	}

	saved, err := state.Load()
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	record, ok := saved.Sends[req.IdempotencyKey]
	if !ok {
		t.Fatalf("send record was not persisted")
	}
	if record.State != string(domain.TransactionFailed) {
		t.Fatalf("record state got %q want %q", record.State, domain.TransactionFailed)
	}
	if record.TxHash != "" {
		t.Fatalf("failed record tx hash got %q want empty", record.TxHash)
	}
}

func TestLedgerServiceSendRequiresIdempotencyKey(t *testing.T) {
	service := newTestLedgerService(
		&fakeWalletRepository{},
		&fakeLedgerGateway{},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	if _, err := service.Send(context.Background(), "passphrase", domain.PaymentRequest{}); err == nil {
		t.Fatalf("expected missing idempotency key error")
	}
}

func TestLedgerServiceSendReturnsStateLoadError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := writeTestFile(path, []byte(`{invalid json`)); err != nil {
		t.Fatalf("write state: %v", err)
	}
	service := newTestLedgerService(
		&fakeWalletRepository{},
		&fakeLedgerGateway{},
		txstore.NewFileStore(path),
	)

	_, err := service.Send(context.Background(), "passphrase", domain.PaymentRequest{IdempotencyKey: "send-1"})
	if err == nil {
		t.Fatalf("expected state load error")
	}
}

func TestLedgerServiceSendReturnsWalletLoadError(t *testing.T) {
	wantErr := errors.New("load wallet")
	service := newTestLedgerService(
		&fakeWalletRepository{loadErr: wantErr},
		&fakeLedgerGateway{},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	_, err := service.Send(context.Background(), "passphrase", domain.PaymentRequest{IdempotencyKey: "send-1"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("send error got %v want %v", err, wantErr)
	}
}

func TestLedgerServiceBalanceConvertsDrops(t *testing.T) {
	wallets := &fakeWalletRepository{
		wallet: domain.WalletCredentials{Address: "rSender", Seed: domain.SensitiveString("s-local-test")},
	}
	ledger := &fakeLedgerGateway{balanceDrops: "1234567"}
	service := newTestLedgerService(wallets, ledger, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")))

	address, drops, xrp, err := service.Balance(context.Background(), "passphrase")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}

	if address != "rSender" {
		t.Fatalf("address got %q want rSender", address)
	}
	if drops != "1234567" {
		t.Fatalf("drops got %q want 1234567", drops)
	}
	if xrp != "1.234567" {
		t.Fatalf("xrp got %q want 1.234567", xrp)
	}
	if ledger.balanceAddress != "rSender" {
		t.Fatalf("balance address got %q want rSender", ledger.balanceAddress)
	}
}

func TestLedgerServiceBalanceReturnsLedgerError(t *testing.T) {
	wantErr := errors.New("balance unavailable")
	service := newTestLedgerService(
		&fakeWalletRepository{wallet: domain.WalletCredentials{Address: "rSender"}},
		&fakeLedgerGateway{balanceErr: wantErr},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	_, _, _, err := service.Balance(context.Background(), "passphrase")
	if !errors.Is(err, wantErr) {
		t.Fatalf("balance error got %v want %v", err, wantErr)
	}
}

func TestLedgerServiceBalanceReturnsWalletError(t *testing.T) {
	wantErr := errors.New("load wallet")
	service := newTestLedgerService(
		&fakeWalletRepository{loadErr: wantErr},
		&fakeLedgerGateway{},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	_, _, _, err := service.Balance(context.Background(), "passphrase")
	if !errors.Is(err, wantErr) {
		t.Fatalf("balance error got %v want %v", err, wantErr)
	}
}

func TestLedgerServiceBalanceReturnsConversionError(t *testing.T) {
	service := newTestLedgerService(
		&fakeWalletRepository{wallet: domain.WalletCredentials{Address: "rSender"}},
		&fakeLedgerGateway{balanceDrops: "not-drops"},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	if _, _, _, err := service.Balance(context.Background(), "passphrase"); err == nil {
		t.Fatalf("expected conversion error")
	}
}

func TestLedgerServiceFaucetUsesLoadedWallet(t *testing.T) {
	wallet := domain.WalletCredentials{Address: "rFundMe", Seed: domain.SensitiveString("s-local-test")}
	wallets := &fakeWalletRepository{wallet: wallet}
	ledger := &fakeLedgerGateway{}
	service := newTestLedgerService(wallets, ledger, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")))

	address, err := service.Faucet(context.Background(), "passphrase")
	if err != nil {
		t.Fatalf("faucet: %v", err)
	}

	if address != wallet.Address {
		t.Fatalf("address got %q want %q", address, wallet.Address)
	}
	if ledger.fundedAddress != wallet.Address {
		t.Fatalf("funded address got %q want %q", ledger.fundedAddress, wallet.Address)
	}
}

func TestLedgerServiceFaucetReturnsFundError(t *testing.T) {
	wantErr := errors.New("fund wallet")
	service := newTestLedgerService(
		&fakeWalletRepository{wallet: domain.WalletCredentials{Address: "rFundMe"}},
		&fakeLedgerGateway{fundErr: wantErr},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	if _, err := service.Faucet(context.Background(), "passphrase"); !errors.Is(err, wantErr) {
		t.Fatalf("faucet error got %v want %v", err, wantErr)
	}
}

func TestLedgerServiceFaucetReturnsWalletError(t *testing.T) {
	wantErr := errors.New("load wallet")
	service := newTestLedgerService(
		&fakeWalletRepository{loadErr: wantErr},
		&fakeLedgerGateway{},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	if _, err := service.Faucet(context.Background(), "passphrase"); !errors.Is(err, wantErr) {
		t.Fatalf("faucet error got %v want %v", err, wantErr)
	}
}

func writeTestFile(path string, data []byte) error {
	store := txstore.Store{Sends: map[string]txstore.SendRecord{}, Events: map[string]txstore.EventRecord{}}
	if err := store.Save(path); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

type fakeWalletRepository struct {
	wallet    domain.WalletCredentials
	public    domain.PublicWallet
	createErr error
	loadErr   error
	publicErr error
	loadCalls int
}

func (f *fakeWalletRepository) Create(string) (domain.WalletCredentials, error) {
	if f.createErr != nil {
		return domain.WalletCredentials{}, f.createErr
	}
	return f.wallet, nil
}

func (f *fakeWalletRepository) Load(string) (domain.WalletCredentials, error) {
	f.loadCalls++
	if f.loadErr != nil {
		return domain.WalletCredentials{}, f.loadErr
	}
	return f.wallet, nil
}

func (f *fakeWalletRepository) ReadPublic() (domain.PublicWallet, error) {
	if f.publicErr != nil {
		return domain.PublicWallet{}, f.publicErr
	}
	return f.public, nil
}

func newTestLedgerService(wallets *fakeWalletRepository, ledger *fakeLedgerGateway, state *txstore.FileStore, loggers ...ports.Logger) *LedgerService {
	return NewLedgerService(wallets, ledger, &fakePaymentSigner{}, state, loggers...)
}

type fakeLedgerGateway struct {
	mu             sync.Mutex
	fundErr        error
	fundedAddress  string
	balanceDrops   string
	balanceErr     error
	balanceAddress string
	sendResult     domain.PaymentResult
	sendErr        error
	sendCalls      int
	sendStarted    chan struct{}
	sendRelease    chan struct{}
	txPages        []fakeTxPage
	txCalls        int
}

func (f *fakeLedgerGateway) Fund(_ context.Context, address string) error {
	f.fundedAddress = address
	return f.fundErr
}

func (f *fakeLedgerGateway) BalanceDrops(_ context.Context, address string) (string, error) {
	f.balanceAddress = address
	if f.balanceErr != nil {
		return "", f.balanceErr
	}
	return f.balanceDrops, nil
}

func (f *fakeLedgerGateway) BuildXRPPayment(_ context.Context, sourceAddress, destination, amountDrops string) (domain.UnsignedPayment, error) {
	return domain.UnsignedPayment{Fields: map[string]any{
		"Account":     sourceAddress,
		"Destination": destination,
		"Amount":      amountDrops,
	}}, nil
}

func (f *fakeLedgerGateway) SubmitSignedXRP(_ context.Context, _ domain.SignedPayment, _ bool) (domain.PaymentResult, error) {
	f.mu.Lock()
	f.sendCalls++
	sendCalls := f.sendCalls
	f.mu.Unlock()
	if sendCalls == 1 && f.sendStarted != nil {
		close(f.sendStarted)
	}
	if sendCalls == 1 && f.sendRelease != nil {
		<-f.sendRelease
	}
	if f.sendErr != nil {
		return domain.PaymentResult{}, f.sendErr
	}
	return f.sendResult, nil
}

type fakePaymentSigner struct{}

func (fakePaymentSigner) SignPayment(_ context.Context, _ domain.WalletCredentials, _ domain.UnsignedPayment) (domain.SignedPayment, error) {
	return domain.SignedPayment{Blob: "signed-blob", Hash: "ABC123"}, nil
}

func (f *fakeLedgerGateway) AccountTransactions(_ context.Context, _ string, _ uint64, _ int, _ any) ([]domain.TransactionEvent, uint64, any, error) {
	if f.txCalls >= len(f.txPages) {
		return nil, 0, nil, nil
	}
	page := f.txPages[f.txCalls]
	f.txCalls++
	return page.events, page.maxLedger, page.next, page.err
}

type fakeTxPage struct {
	events    []domain.TransactionEvent
	maxLedger uint64
	next      any
	err       error
}

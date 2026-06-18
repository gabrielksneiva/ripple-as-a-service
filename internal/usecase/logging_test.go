package usecase

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/ports"
	"ripple-as-a-service/internal/txstore"
)

func TestLedgerServiceLogsStateTransitionsWithoutSecrets(t *testing.T) {
	logger := &recordingLogger{}
	wallets := &fakeWalletRepository{
		wallet: domain.WalletCredentials{Address: "rSender", Seed: domain.SensitiveString("seed-secret")},
	}
	ledger := &fakeLedgerGateway{
		sendResult: domain.PaymentResult{
			TxHash:       "ABC123",
			State:        domain.TransactionSubmitted,
			EngineResult: "tesSUCCESS",
		},
	}
	service := newTestLedgerService(wallets, ledger, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")), logger)
	req := domain.PaymentRequest{
		Destination:    "rDestination",
		AmountDrops:    "1000000",
		IdempotencyKey: "send-logs",
	}

	if _, err := service.Faucet(context.Background(), "passphrase"); err != nil {
		t.Fatalf("faucet: %v", err)
	}
	if _, err := service.Send(context.Background(), "passphrase", req); err != nil {
		t.Fatalf("send: %v", err)
	}
	if _, err := service.Send(context.Background(), "passphrase", req); err != nil {
		t.Fatalf("idempotent send: %v", err)
	}

	logger.assertHasMessage(t, "faucet funding requested")
	logger.assertHasMessage(t, "xrp payment state updated")
	logger.assertHasMessage(t, "send idempotency hit")
	logger.assertNoFieldValue(t, "seed-secret")
}

func TestLedgerServiceLogsFailuresWithoutSecrets(t *testing.T) {
	logger := &recordingLogger{}
	wantErr := errors.New("rpc unavailable")
	service := newTestLedgerService(
		&fakeWalletRepository{wallet: domain.WalletCredentials{Address: "rSender", Seed: domain.SensitiveString("seed-secret")}},
		&fakeLedgerGateway{balanceErr: wantErr, fundErr: wantErr, sendErr: wantErr},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
		logger,
	)

	if _, err := service.Faucet(context.Background(), "passphrase"); !errors.Is(err, wantErr) {
		t.Fatalf("faucet error got %v want %v", err, wantErr)
	}
	if _, _, _, err := service.Balance(context.Background(), "passphrase"); !errors.Is(err, wantErr) {
		t.Fatalf("balance error got %v want %v", err, wantErr)
	}
	_, err := service.Send(context.Background(), "passphrase", domain.PaymentRequest{
		Destination:    "rDestination",
		AmountDrops:    "1000000",
		IdempotencyKey: "send-failure-logs",
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("send error got %v want %v", err, wantErr)
	}

	logger.assertHasMessage(t, "faucet funding failed")
	logger.assertHasMessage(t, "balance lookup failed")
	logger.assertHasMessage(t, "xrp payment submission failed")
	logger.assertNoFieldValue(t, "seed-secret")
}

func TestMonitorServiceLogsLifecycleAndEvents(t *testing.T) {
	logger := &recordingLogger{}
	event := domain.TransactionEvent{
		EventID:     "10:ABC",
		TxHash:      "ABC",
		LedgerIndex: 10,
		Validated:   true,
	}
	service := NewMonitorService(
		&fakeLedgerGateway{txPages: []fakeTxPage{
			{events: []domain.TransactionEvent{event, event}, maxLedger: 10},
			{},
		}},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
		logger,
	)
	ctx, cancel := context.WithCancel(context.Background())

	if err := service.poll(ctx, &fakeEventSender{}, "rAccount"); err != nil {
		t.Fatalf("poll: %v", err)
	}
	cancel()
	if err := service.Run(ctx, &fakeEventSender{}, "rAccount", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("run error got %v want %v", err, context.Canceled)
	}

	logger.assertHasMessage(t, "monitor delivered event")
	logger.assertHasMessage(t, "monitor skipped duplicate event")
	logger.assertHasMessage(t, "monitor started")
	logger.assertHasMessage(t, "monitor stopped")
}

func TestMonitorServiceLogsInitialPollFailure(t *testing.T) {
	logger := &recordingLogger{}
	wantErr := errors.New("account_tx failed")
	service := NewMonitorService(
		&fakeLedgerGateway{txPages: []fakeTxPage{{err: wantErr}}},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
		logger,
	)

	if err := service.Run(context.Background(), &fakeEventSender{}, "rAccount", time.Hour); !errors.Is(err, wantErr) {
		t.Fatalf("run error got %v want %v", err, wantErr)
	}

	logger.assertHasMessage(t, "monitor started")
	logger.assertHasMessage(t, "monitor initial poll failed")
}

type recordingLogger struct {
	entries []recordedLogEntry
}

type recordedLogEntry struct {
	level   string
	message string
	fields  []ports.LogField
}

func (l *recordingLogger) Info(message string, fields ...ports.LogField) {
	l.entries = append(l.entries, recordedLogEntry{level: "info", message: message, fields: append([]ports.LogField(nil), fields...)})
}

func (l *recordingLogger) Warn(message string, fields ...ports.LogField) {
	l.entries = append(l.entries, recordedLogEntry{level: "warn", message: message, fields: append([]ports.LogField(nil), fields...)})
}

func (l *recordingLogger) Error(message string, fields ...ports.LogField) {
	l.entries = append(l.entries, recordedLogEntry{level: "error", message: message, fields: append([]ports.LogField(nil), fields...)})
}

func (l *recordingLogger) assertHasMessage(t *testing.T, message string) {
	t.Helper()
	for _, entry := range l.entries {
		if entry.message == message {
			return
		}
	}
	t.Fatalf("log message %q not found in %#v", message, l.entries)
}

func (l *recordingLogger) assertNoFieldValue(t *testing.T, forbidden string) {
	t.Helper()
	for _, entry := range l.entries {
		for _, field := range entry.fields {
			if field.Value == forbidden {
				t.Fatalf("secret value %q leaked in log entry %#v", forbidden, entry)
			}
		}
	}
}

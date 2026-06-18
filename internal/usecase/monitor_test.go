package usecase

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/txstore"
)

func TestMonitorServicePollDeduplicatesEvents(t *testing.T) {
	event := domain.TransactionEvent{
		EventID:     "10:ABC",
		TxHash:      "ABC",
		Account:     "rAccount",
		Destination: "rDestination",
		AmountDrops: "1000000",
		Direction:   "outgoing",
		LedgerIndex: 10,
		Validated:   true,
	}
	ledger := &fakeLedgerGateway{
		txPages: []fakeTxPage{
			{
				events:    []domain.TransactionEvent{event, event},
				maxLedger: 10,
			},
			{
				events:    []domain.TransactionEvent{event},
				maxLedger: 10,
			},
		},
	}
	state := txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	sender := &fakeEventSender{}
	service := NewMonitorService(ledger, state)

	if err := service.poll(context.Background(), sender, "rAccount"); err != nil {
		t.Fatalf("first poll: %v", err)
	}
	if err := service.poll(context.Background(), sender, "rAccount"); err != nil {
		t.Fatalf("second poll: %v", err)
	}

	if sender.calls != 1 {
		t.Fatalf("sender calls got %d want 1", sender.calls)
	}
	if sender.eventID != event.EventID {
		t.Fatalf("event id got %q want %q", sender.eventID, event.EventID)
	}
	saved, err := state.Load()
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	if !saved.SeenEvent(event.EventID) {
		t.Fatalf("event was not marked as seen")
	}
	if saved.LastLedger != event.LedgerIndex {
		t.Fatalf("last ledger got %d want %d", saved.LastLedger, event.LedgerIndex)
	}
}

func TestMonitorServiceRunStopsOnCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service := NewMonitorService(
		&fakeLedgerGateway{txPages: []fakeTxPage{{}}},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	err := service.Run(ctx, &fakeEventSender{}, "rAccount", 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("run error got %v want %v", err, context.Canceled)
	}
}

func TestNormalizePollInterval(t *testing.T) {
	tests := []struct {
		name     string
		interval time.Duration
		want     time.Duration
	}{
		{name: "default", interval: 0, want: defaultPollInterval},
		{name: "minimum", interval: time.Millisecond, want: minPollInterval},
		{name: "configured", interval: 5 * time.Second, want: 5 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizePollInterval(tt.interval); got != tt.want {
				t.Fatalf("interval got %s want %s", got, tt.want)
			}
		})
	}
}

func TestMonitorServiceRunReturnsTickerPollError(t *testing.T) {
	wantErr := errors.New("account transactions")
	service := NewMonitorService(
		&fakeLedgerGateway{txPages: []fakeTxPage{{}, {err: wantErr}}},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	err := service.Run(context.Background(), &fakeEventSender{}, "rAccount", time.Nanosecond)
	if !errors.Is(err, wantErr) {
		t.Fatalf("run error got %v want %v", err, wantErr)
	}
}

func TestMonitorServicePollReturnsLedgerError(t *testing.T) {
	wantErr := errors.New("account transactions")
	service := NewMonitorService(
		&fakeLedgerGateway{txPages: []fakeTxPage{{err: wantErr}}},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	err := service.poll(context.Background(), &fakeEventSender{}, "rAccount")
	if !errors.Is(err, wantErr) {
		t.Fatalf("poll error got %v want %v", err, wantErr)
	}
}

func TestMonitorServicePollReturnsSenderError(t *testing.T) {
	wantErr := errors.New("send event")
	service := NewMonitorService(
		&fakeLedgerGateway{txPages: []fakeTxPage{{
			events: []domain.TransactionEvent{{
				EventID:     "10:ABC",
				TxHash:      "ABC",
				LedgerIndex: 10,
			}},
			maxLedger: 10,
		}}},
		txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")),
	)

	err := service.poll(context.Background(), &fakeEventSender{err: wantErr}, "rAccount")
	if !errors.Is(err, wantErr) {
		t.Fatalf("poll error got %v want %v", err, wantErr)
	}
}

func TestMonitorServicePollReturnsStateLoadError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := writeTestFile(path, []byte(`{invalid json`)); err != nil {
		t.Fatalf("write invalid state: %v", err)
	}
	service := NewMonitorService(
		&fakeLedgerGateway{},
		txstore.NewFileStore(path),
	)

	if err := service.poll(context.Background(), &fakeEventSender{}, "rAccount"); err == nil {
		t.Fatalf("expected state load error")
	}
}

func TestMonitorServicePollHandlesPagination(t *testing.T) {
	ledger := &fakeLedgerGateway{txPages: []fakeTxPage{
		{
			events: []domain.TransactionEvent{{
				EventID:     "10:ABC",
				TxHash:      "ABC",
				LedgerIndex: 10,
			}},
			maxLedger: 10,
			next:      "next-page",
		},
		{
			events: []domain.TransactionEvent{{
				EventID:     "11:DEF",
				TxHash:      "DEF",
				LedgerIndex: 11,
			}},
			maxLedger: 11,
		},
	}}
	service := NewMonitorService(ledger, txstore.NewFileStore(filepath.Join(t.TempDir(), "state.json")))
	sender := &fakeEventSender{}

	if err := service.poll(context.Background(), sender, "rAccount"); err != nil {
		t.Fatalf("poll: %v", err)
	}

	if sender.calls != 2 {
		t.Fatalf("sender calls got %d want 2", sender.calls)
	}
	if ledger.txCalls != 2 {
		t.Fatalf("ledger calls got %d want 2", ledger.txCalls)
	}
}

type fakeEventSender struct {
	calls   int
	eventID string
	err     error
}

func (f *fakeEventSender) Send(_ context.Context, _ domain.TransactionEvent, eventID string) error {
	f.calls++
	f.eventID = eventID
	return f.err
}

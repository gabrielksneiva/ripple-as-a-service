package domain

import (
	"testing"
	"time"
)

func TestSensitiveStringRedactsStringer(t *testing.T) {
	secret := SensitiveString("s████")
	if secret.Reveal() != "s████" {
		t.Fatalf("Reveal returned unexpected value")
	}
	if secret.String() != "[redacted]" {
		t.Fatalf("String must redact sensitive material")
	}
}

func TestStateInitializesAndTracksEvents(t *testing.T) {
	state := NewState()
	if state.Sends == nil {
		t.Fatalf("sends map was not initialized")
	}
	if state.Events == nil {
		t.Fatalf("events map was not initialized")
	}

	state.Sends = nil
	state.Events = nil
	state.EnsureMaps()
	if state.Sends == nil || state.Events == nil {
		t.Fatalf("EnsureMaps did not initialize nil maps")
	}

	event := DeliveredEvent{
		EventID:     "10:ABC",
		TxHash:      "ABC",
		LedgerIndex: 10,
		DeliveredAt: time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC),
	}
	if state.SeenEvent(event.EventID) {
		t.Fatalf("event should not be seen before marking")
	}
	state.MarkEvent(event)
	state.MarkEvent(DeliveredEvent{EventID: "9:DEF", TxHash: "DEF", LedgerIndex: 9})

	if !state.SeenEvent(event.EventID) {
		t.Fatalf("event should be seen after marking")
	}
	if state.LastLedger != 10 {
		t.Fatalf("last ledger got %d want 10", state.LastLedger)
	}
}

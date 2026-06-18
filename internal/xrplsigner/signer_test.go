package xrplsigner

import (
	"context"
	"strings"
	"testing"

	"ripple-as-a-service/internal/domain"
)

func TestLocalSignerRespectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := NewLocalSigner().SignPayment(ctx, domain.WalletCredentials{}, domain.UnsignedPayment{Fields: map[string]any{"Account": "r"}})
	if err == nil {
		t.Fatalf("expected canceled context error")
	}
}

func TestLocalSignerRejectsEmptyPayment(t *testing.T) {
	_, err := NewLocalSigner().SignPayment(context.Background(), domain.WalletCredentials{}, domain.UnsignedPayment{})
	if err == nil || !strings.Contains(err.Error(), "unsigned XRPL payment is required") {
		t.Fatalf("expected empty payment error, got %v", err)
	}
}

func TestLocalSignerRejectsInvalidSeed(t *testing.T) {
	_, err := NewLocalSigner().SignPayment(context.Background(), domain.WalletCredentials{
		Address: "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59",
		Seed:    domain.SensitiveString("not-a-seed"),
	}, domain.UnsignedPayment{Fields: map[string]any{"Account": "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59"}})
	if err == nil || !strings.Contains(err.Error(), "derive XRPL wallet") {
		t.Fatalf("expected derive wallet error, got %v", err)
	}
}

package xrplclient

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Peersyst/xrpl-go/xrpl/queries/account"
	"github.com/Peersyst/xrpl-go/xrpl/queries/common"
	"github.com/Peersyst/xrpl-go/xrpl/transaction"

	"ripple-as-a-service/internal/domain"
)

func TestNewRejectsUnsupportedNetwork(t *testing.T) {
	if _, err := New("mainnet", "https://s1.ripple.com:51234/", time.Second); err == nil {
		t.Fatalf("expected mainnet to be rejected")
	}
}

func TestFaucetProviderSelection(t *testing.T) {
	for _, network := range []string{"testnet", "devnet"} {
		t.Run(network, func(t *testing.T) {
			provider, err := faucetProvider(network)
			if err != nil {
				t.Fatalf("faucet provider: %v", err)
			}
			if provider == nil {
				t.Fatalf("expected faucet provider")
			}
		})
	}
	if _, err := faucetProvider("sidechain"); err == nil || !strings.Contains(err.Error(), "unsupported network") {
		t.Fatalf("expected unsupported network error, got %v", err)
	}
}

func TestClientMethodsRespectCanceledContext(t *testing.T) {
	client := &Client{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := client.Fund(ctx, "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59"); err == nil {
		t.Fatalf("Fund should return canceled context")
	}
	if _, err := client.BalanceDrops(ctx, "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59"); err == nil {
		t.Fatalf("BalanceDrops should return canceled context")
	}
	if _, err := client.BuildXRPPayment(ctx, "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59", "rU6K7V3Po4snVhBBaU29sesqs2qTQJWDw1", "1"); err == nil {
		t.Fatalf("BuildXRPPayment should return canceled context")
	}
	if _, err := client.SubmitSignedXRP(ctx, domain.SignedPayment{Blob: "signed"}, false); err == nil {
		t.Fatalf("SubmitSignedXRP should return canceled context")
	}
	if _, _, _, err := client.AccountTransactions(ctx, "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59", 0, 1, nil); err == nil {
		t.Fatalf("AccountTransactions should return canceled context")
	}
}

func TestFundRejectsInvalidSeedBeforeFaucet(t *testing.T) {
	client := &Client{}
	err := client.Fund(context.Background(), "not-an-address")
	if err == nil || !strings.Contains(err.Error(), "invalid classic") {
		t.Fatalf("expected invalid address error, got %v", err)
	}
}

func TestLocalValidationRejectsInvalidInputsBeforeRPC(t *testing.T) {
	client := &Client{}
	if _, err := client.BalanceDrops(context.Background(), "not-an-address"); err == nil || !strings.Contains(err.Error(), "invalid classic") {
		t.Fatalf("expected invalid balance address error, got %v", err)
	}
	if _, err := client.BuildXRPPayment(context.Background(), "not-an-address", "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59", "1"); err == nil || !strings.Contains(err.Error(), "invalid source") {
		t.Fatalf("expected invalid source error, got %v", err)
	}
	if _, err := client.buildXRPPayment("rU6K7V3Po4snVhBBaU29sesqs2qTQJWDw1", "not-an-address", "1"); err == nil || !strings.Contains(err.Error(), "invalid destination") {
		t.Fatalf("expected invalid destination error, got %v", err)
	}
	if _, err := client.buildXRPPayment("rU6K7V3Po4snVhBBaU29sesqs2qTQJWDw1", "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59", "0"); err == nil || !strings.Contains(err.Error(), "invalid amount") {
		t.Fatalf("expected invalid amount error, got %v", err)
	}
	if _, err := client.SubmitSignedXRP(context.Background(), domain.SignedPayment{}, false); err == nil || !strings.Contains(err.Error(), "blob is required") {
		t.Fatalf("expected missing signed blob error, got %v", err)
	}
	if _, _, _, err := client.AccountTransactions(context.Background(), "not-an-address", 0, 20, nil); err == nil || !strings.Contains(err.Error(), "invalid classic") {
		t.Fatalf("expected invalid account_tx address error, got %v", err)
	}
}

func TestEventFromAccountTxClassifiesPaymentDirection(t *testing.T) {
	const accountAddress = "rSender"
	tx := account.Transaction{
		Hash:        common.LedgerHash("ABC"),
		LedgerIndex: 123,
		Validated:   true,
		Tx: transaction.FlatTransaction{
			"TransactionType": "Payment",
			"Account":         accountAddress,
			"Destination":     "rReceiver",
			"Amount":          "1000",
		},
	}
	event := eventFromAccountTx(accountAddress, tx)
	if event.EventID != "123:ABC" {
		t.Fatalf("event id got %q", event.EventID)
	}
	if event.Direction != "outgoing" {
		t.Fatalf("direction got %q", event.Direction)
	}
	if event.AmountDrops != "1000" {
		t.Fatalf("amount got %q", event.AmountDrops)
	}
}

func TestEventFromAccountTxHandlesIncomingAndNonPayment(t *testing.T) {
	incoming := eventFromAccountTx("rReceiver", account.Transaction{
		Hash:        common.LedgerHash("DEF"),
		LedgerIndex: 124,
		Validated:   true,
		Tx: transaction.FlatTransaction{
			"TransactionType": "Payment",
			"Account":         "rSender",
			"Destination":     "rReceiver",
			"Amount":          "2000",
		},
	})
	if incoming.Direction != "incoming" {
		t.Fatalf("incoming direction got %q", incoming.Direction)
	}
	if incoming.AmountDrops != "2000" {
		t.Fatalf("incoming amount got %q", incoming.AmountDrops)
	}

	issuedCurrency := eventFromAccountTx("rReceiver", account.Transaction{
		Hash:        common.LedgerHash("JKL"),
		LedgerIndex: 126,
		Validated:   true,
		Tx: transaction.FlatTransaction{
			"TransactionType": "Payment",
			"Account":         "rSender",
			"Destination":     "rReceiver",
			"Amount": map[string]any{
				"currency": "USD",
				"issuer":   "rIssuer",
				"value":    "1",
			},
		},
	})
	if issuedCurrency.TxHash != "" {
		t.Fatalf("issued currency payment should be ignored, got %#v", issuedCurrency)
	}

	nonPayment := eventFromAccountTx("rReceiver", account.Transaction{
		Hash:        common.LedgerHash("GHI"),
		LedgerIndex: 125,
		Validated:   true,
		Tx: transaction.FlatTransaction{
			"TransactionType": "AccountSet",
		},
	})
	if nonPayment.TxHash != "" {
		t.Fatalf("non-payment should be ignored, got %#v", nonPayment)
	}
}

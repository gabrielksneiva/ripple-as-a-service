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

func TestClientMethodsRespectCanceledContext(t *testing.T) {
	client := &Client{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := client.Fund(ctx, domain.WalletCredentials{}); err == nil {
		t.Fatalf("Fund should return canceled context")
	}
	if _, err := client.BalanceDrops(ctx, "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59"); err == nil {
		t.Fatalf("BalanceDrops should return canceled context")
	}
	if _, err := client.SendXRP(ctx, domain.WalletCredentials{}, "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59", "1", false); err == nil {
		t.Fatalf("SendXRP should return canceled context")
	}
	if _, _, _, err := client.AccountTransactions(ctx, "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59", 0, 1, nil); err == nil {
		t.Fatalf("AccountTransactions should return canceled context")
	}
}

func TestFundRejectsInvalidSeedBeforeFaucet(t *testing.T) {
	client := &Client{}
	err := client.Fund(context.Background(), domain.WalletCredentials{
		Address: "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59",
		Seed:    domain.SensitiveString("not-a-seed"),
	})
	if err == nil || !strings.Contains(err.Error(), "derive XRPL wallet") {
		t.Fatalf("expected derive wallet error, got %v", err)
	}
}

func TestLocalValidationRejectsInvalidInputsBeforeRPC(t *testing.T) {
	client := &Client{}
	if _, err := client.BalanceDrops(context.Background(), "not-an-address"); err == nil || !strings.Contains(err.Error(), "invalid classic") {
		t.Fatalf("expected invalid balance address error, got %v", err)
	}
	if _, err := client.SendXRP(context.Background(), domain.WalletCredentials{}, "not-an-address", "1", false); err == nil || !strings.Contains(err.Error(), "derive XRPL wallet") {
		t.Fatalf("expected invalid wallet error before destination validation, got %v", err)
	}
	if _, err := client.sendXRP(nil, "not-an-address", "1", false); err == nil || !strings.Contains(err.Error(), "invalid destination") {
		t.Fatalf("expected invalid destination error, got %v", err)
	}
	if _, err := client.sendXRP(nil, "r9cZA1mLK5R5Am25ArfXFmqgNwjZgnfk59", "0", false); err == nil || !strings.Contains(err.Error(), "invalid amount") {
		t.Fatalf("expected invalid amount error, got %v", err)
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
			"Amount":          uint64(2000),
		},
	})
	if incoming.Direction != "incoming" {
		t.Fatalf("incoming direction got %q", incoming.Direction)
	}
	if incoming.AmountDrops != "2000" {
		t.Fatalf("incoming amount got %q", incoming.AmountDrops)
	}

	nonPayment := eventFromAccountTx("rReceiver", account.Transaction{
		Hash:        common.LedgerHash("GHI"),
		LedgerIndex: 125,
		Validated:   true,
		Tx: transaction.FlatTransaction{
			"TransactionType": "AccountSet",
		},
	})
	if nonPayment.Direction != "unknown" {
		t.Fatalf("non-payment direction got %q", nonPayment.Direction)
	}
}

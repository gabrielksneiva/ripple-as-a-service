package ports

import (
	"context"

	"ripple-as-a-service/internal/domain"
)

type WalletRepository interface {
	Create(passphrase string) (domain.WalletCredentials, error)
	Load(passphrase string) (domain.WalletCredentials, error)
	ReadPublic() (domain.PublicWallet, error)
}

type LedgerGateway interface {
	Fund(ctx context.Context, wallet domain.WalletCredentials) error
	BalanceDrops(ctx context.Context, address string) (string, error)
	SendXRP(ctx context.Context, wallet domain.WalletCredentials, destination, amountDrops string, wait bool) (domain.PaymentResult, error)
	AccountTransactions(ctx context.Context, address string, minLedger uint64, limit int, marker any) ([]domain.TransactionEvent, uint64, any, error)
}

type EventSender interface {
	Send(ctx context.Context, event any, eventID string) error
}

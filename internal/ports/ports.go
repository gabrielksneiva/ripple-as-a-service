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
	Fund(ctx context.Context, address string) error
	BalanceDrops(ctx context.Context, address string) (string, error)
	BuildXRPPayment(ctx context.Context, sourceAddress, destination, amountDrops string) (domain.UnsignedPayment, error)
	SubmitSignedXRP(ctx context.Context, payment domain.SignedPayment, wait bool) (domain.PaymentResult, error)
}

type PaymentSigner interface {
	SignPayment(ctx context.Context, wallet domain.WalletCredentials, payment domain.UnsignedPayment) (domain.SignedPayment, error)
}

type TransactionReader interface {
	AccountTransactions(ctx context.Context, address string, minLedger uint64, limit int, marker any) ([]domain.TransactionEvent, uint64, any, error)
}

type EventSender interface {
	Send(ctx context.Context, event domain.TransactionEvent, eventID string) error
}

type StateRepository interface {
	Load() (*domain.State, error)
	Save(state *domain.State) error
	Update(func(state *domain.State) error) error
}

type LogField struct {
	Key   string
	Value any
}

type Logger interface {
	Info(message string, fields ...LogField)
	Warn(message string, fields ...LogField)
	Error(message string, fields ...LogField)
}

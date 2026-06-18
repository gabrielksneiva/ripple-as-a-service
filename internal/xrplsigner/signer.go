package xrplsigner

import (
	"context"
	"fmt"

	"github.com/Peersyst/xrpl-go/xrpl/transaction"
	"github.com/Peersyst/xrpl-go/xrpl/wallet"

	"ripple-as-a-service/internal/domain"
)

type LocalSigner struct{}

func NewLocalSigner() *LocalSigner {
	return &LocalSigner{}
}

func (LocalSigner) SignPayment(ctx context.Context, credentials domain.WalletCredentials, payment domain.UnsignedPayment) (domain.SignedPayment, error) {
	if err := ctx.Err(); err != nil {
		return domain.SignedPayment{}, err
	}
	if len(payment.Fields) == 0 {
		return domain.SignedPayment{}, fmt.Errorf("unsigned XRPL payment is required")
	}
	w, err := wallet.FromSeed(credentials.Seed.Reveal(), credentials.Address)
	if err != nil {
		return domain.SignedPayment{}, fmt.Errorf("derive XRPL wallet: %w", err)
	}
	flat := make(transaction.FlatTransaction, len(payment.Fields))
	for key, value := range payment.Fields {
		flat[key] = value
	}
	blob, hash, err := w.Sign(flat)
	if err != nil {
		return domain.SignedPayment{}, fmt.Errorf("sign XRPL payment locally: %w", err)
	}
	return domain.SignedPayment{Blob: blob, Hash: hash}, nil
}

package usecase

import (
	"context"
	"errors"
	"time"

	"ripple-as-a-service/internal/amount"
	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/ports"
	"ripple-as-a-service/internal/txstore"
)

type LedgerService struct {
	wallets ports.WalletRepository
	ledger  ports.LedgerGateway
	state   *txstore.FileStore
}

func NewLedgerService(wallets ports.WalletRepository, ledger ports.LedgerGateway, state *txstore.FileStore) *LedgerService {
	return &LedgerService{wallets: wallets, ledger: ledger, state: state}
}

func (s *LedgerService) Faucet(ctx context.Context, passphrase string) (string, error) {
	wallet, err := s.wallets.Load(passphrase)
	if err != nil {
		return "", err
	}
	if err := s.ledger.Fund(ctx, wallet); err != nil {
		return "", err
	}
	return wallet.Address, nil
}

func (s *LedgerService) Balance(ctx context.Context, passphrase string) (address, drops, xrp string, err error) {
	wallet, err := s.wallets.Load(passphrase)
	if err != nil {
		return "", "", "", err
	}
	drops, err = s.ledger.BalanceDrops(ctx, wallet.Address)
	if err != nil {
		return "", "", "", err
	}
	xrp, err = amount.DropsToXRP(drops)
	if err != nil {
		return "", "", "", err
	}
	return wallet.Address, drops, xrp, nil
}

func (s *LedgerService) Send(ctx context.Context, passphrase string, req domain.PaymentRequest) (domain.PaymentResult, error) {
	if req.IdempotencyKey == "" {
		return domain.PaymentResult{}, errors.New("idempotency key is required")
	}
	state, err := s.state.Load()
	if err != nil {
		return domain.PaymentResult{}, err
	}
	if existing, ok := state.Sends[req.IdempotencyKey]; ok {
		return domain.PaymentResult{
			IdempotencyKey: existing.IdempotencyKey,
			TxHash:         existing.TxHash,
			State:          domain.TransactionState(existing.State),
			EngineResult:   existing.EngineResult,
			Validated:      existing.State == string(domain.TransactionConfirmed),
		}, nil
	}
	wallet, err := s.wallets.Load(passphrase)
	if err != nil {
		return domain.PaymentResult{}, err
	}
	now := time.Now().UTC()
	state.Sends[req.IdempotencyKey] = txstore.SendRecord{
		IdempotencyKey: req.IdempotencyKey,
		Destination:    req.Destination,
		AmountDrops:    req.AmountDrops,
		State:          string(domain.TransactionCreated),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.state.Save(state); err != nil {
		return domain.PaymentResult{}, err
	}
	result, err := s.ledger.SendXRP(ctx, wallet, req.Destination, req.AmountDrops, req.Wait)
	record := state.Sends[req.IdempotencyKey]
	record.UpdatedAt = time.Now().UTC()
	if err != nil {
		record.State = string(domain.TransactionFailed)
		state.Sends[req.IdempotencyKey] = record
		_ = s.state.Save(state)
		return domain.PaymentResult{}, err
	}
	record.TxHash = result.TxHash
	record.EngineResult = result.EngineResult
	record.State = string(result.State)
	state.Sends[req.IdempotencyKey] = record
	if err := s.state.Save(state); err != nil {
		return domain.PaymentResult{}, err
	}
	result.IdempotencyKey = req.IdempotencyKey
	return result, nil
}

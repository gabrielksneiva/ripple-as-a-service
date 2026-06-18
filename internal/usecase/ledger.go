package usecase

import (
	"context"
	"errors"
	"fmt"
	"time"

	"ripple-as-a-service/internal/amount"
	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/ports"
)

type LedgerService struct {
	wallets ports.WalletRepository
	ledger  ports.LedgerGateway
	signer  ports.PaymentSigner
	state   ports.StateRepository
	logger  ports.Logger
}

func NewLedgerService(wallets ports.WalletRepository, ledger ports.LedgerGateway, signer ports.PaymentSigner, state ports.StateRepository, loggers ...ports.Logger) *LedgerService {
	var logger ports.Logger
	if len(loggers) > 0 {
		logger = loggers[0]
	}
	return &LedgerService{wallets: wallets, ledger: ledger, signer: signer, state: state, logger: logger}
}

func (s *LedgerService) Faucet(ctx context.Context, passphrase string) (string, error) {
	wallet, err := s.wallets.Load(passphrase)
	if err != nil {
		return "", err
	}
	if err := s.ledger.Fund(ctx, wallet.Address); err != nil {
		s.logError("faucet funding failed", err, ports.LogField{Key: "address", Value: wallet.Address})
		return "", err
	}
	s.logInfo("faucet funding requested", ports.LogField{Key: "address", Value: wallet.Address})
	return wallet.Address, nil
}

func (s *LedgerService) Balance(ctx context.Context, passphrase string) (address, drops, xrp string, err error) {
	wallet, err := s.wallets.Load(passphrase)
	if err != nil {
		return "", "", "", err
	}
	drops, err = s.ledger.BalanceDrops(ctx, wallet.Address)
	if err != nil {
		s.logError("balance lookup failed", err, ports.LogField{Key: "address", Value: wallet.Address})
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
	var result domain.PaymentResult
	var sendErr error
	var stateUpdated bool
	err := s.state.Update(func(state *domain.State) error {
		state.EnsureMaps()
		if existing, ok := state.Sends[req.IdempotencyKey]; ok {
			if existing.Destination != req.Destination || existing.AmountDrops != req.AmountDrops || existing.Wait != req.Wait {
				return fmt.Errorf("idempotency key conflict: request payload does not match previous send")
			}
			if existing.State == string(domain.TransactionCreated) && existing.TxHash == "" {
				return fmt.Errorf("idempotency key %q is in created state without tx hash; reconcile local state before retrying", req.IdempotencyKey)
			}
			s.logInfo("send idempotency hit",
				ports.LogField{Key: "idempotency_key", Value: existing.IdempotencyKey},
				ports.LogField{Key: "state", Value: existing.State},
				ports.LogField{Key: "tx_hash", Value: existing.TxHash},
			)
			result = domain.PaymentResult{
				IdempotencyKey: existing.IdempotencyKey,
				TxHash:         existing.TxHash,
				State:          domain.TransactionState(existing.State),
				EngineResult:   existing.EngineResult,
				Validated:      existing.State == string(domain.TransactionConfirmed),
			}
			return nil
		}
		wallet, err := s.wallets.Load(passphrase)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		state.Sends[req.IdempotencyKey] = domain.PaymentRecord{
			IdempotencyKey: req.IdempotencyKey,
			Destination:    req.Destination,
			AmountDrops:    req.AmountDrops,
			Wait:           req.Wait,
			State:          string(domain.TransactionCreated),
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		var unsigned domain.UnsignedPayment
		unsigned, sendErr = s.ledger.BuildXRPPayment(ctx, wallet.Address, req.Destination, req.AmountDrops)
		if sendErr == nil {
			if s.signer == nil {
				sendErr = errors.New("payment signer is required")
			}
		}
		if sendErr == nil {
			var signed domain.SignedPayment
			signed, sendErr = s.signer.SignPayment(ctx, wallet, unsigned)
			if sendErr == nil {
				result, sendErr = s.ledger.SubmitSignedXRP(ctx, signed, req.Wait)
			}
		}
		record := state.Sends[req.IdempotencyKey]
		record.UpdatedAt = time.Now().UTC()
		record.TxHash = result.TxHash
		record.EngineResult = result.EngineResult
		if sendErr != nil {
			record.State = string(domain.TransactionFailed)
			state.Sends[req.IdempotencyKey] = record
			stateUpdated = true
			s.logError("xrp payment submission failed", sendErr,
				ports.LogField{Key: "idempotency_key", Value: req.IdempotencyKey},
				ports.LogField{Key: "destination", Value: req.Destination},
				ports.LogField{Key: "amount_drops", Value: req.AmountDrops},
			)
			return nil
		}
		record.State = string(result.State)
		state.Sends[req.IdempotencyKey] = record
		result.IdempotencyKey = req.IdempotencyKey
		stateUpdated = true
		return nil
	})
	if err != nil {
		return domain.PaymentResult{}, err
	}
	if result.IdempotencyKey == "" {
		result.IdempotencyKey = req.IdempotencyKey
	}
	if sendErr != nil {
		return result, sendErr
	}
	if stateUpdated {
		s.logInfo("xrp payment state updated",
			ports.LogField{Key: "idempotency_key", Value: req.IdempotencyKey},
			ports.LogField{Key: "state", Value: result.State},
			ports.LogField{Key: "tx_hash", Value: result.TxHash},
			ports.LogField{Key: "engine_result", Value: result.EngineResult},
			ports.LogField{Key: "validated", Value: result.Validated},
		)
	}
	return result, nil
}

func (s *LedgerService) logInfo(message string, fields ...ports.LogField) {
	if s.logger != nil {
		s.logger.Info(message, fields...)
	}
}

func (s *LedgerService) logError(message string, err error, fields ...ports.LogField) {
	if s.logger != nil {
		s.logger.Error(message, append(fields, ports.LogField{Key: "error", Value: err.Error()})...)
	}
}

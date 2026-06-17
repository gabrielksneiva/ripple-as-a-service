package usecase

import (
	"context"
	"time"

	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/ports"
	"ripple-as-a-service/internal/txstore"
)

type MonitorService struct {
	ledger ports.LedgerGateway
	state  *txstore.FileStore
}

func NewMonitorService(ledger ports.LedgerGateway, state *txstore.FileStore) *MonitorService {
	return &MonitorService{ledger: ledger, state: state}
}

func (s *MonitorService) Run(ctx context.Context, sender ports.EventSender, address string, interval time.Duration) error {
	if interval <= 0 {
		interval = 10 * time.Second
	}
	if err := s.poll(ctx, sender, address); err != nil {
		return err
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := s.poll(ctx, sender, address); err != nil {
				return err
			}
		}
	}
}

func (s *MonitorService) poll(ctx context.Context, sender ports.EventSender, address string) error {
	state, err := s.state.Load()
	if err != nil {
		return err
	}
	minLedger := state.LastLedger
	var marker any
	for {
		events, maxLedger, next, err := s.ledger.AccountTransactions(ctx, address, minLedger, 20, marker)
		if err != nil {
			return err
		}
		for _, event := range events {
			if state.SeenEvent(event.EventID) {
				continue
			}
			if err := sender.Send(ctx, event, event.EventID); err != nil {
				return err
			}
			state.MarkEvent(txstore.EventRecord{
				EventID:     event.EventID,
				TxHash:      event.TxHash,
				LedgerIndex: event.LedgerIndex,
				DeliveredAt: time.Now().UTC(),
			})
			if err := s.state.Save(state); err != nil {
				return err
			}
		}
		if maxLedger > state.LastLedger {
			state.LastLedger = maxLedger
			if err := s.state.Save(state); err != nil {
				return err
			}
		}
		if next == nil {
			return nil
		}
		marker = next
	}
}

type MonitorLedgerGateway interface {
	AccountTransactions(ctx context.Context, address string, minLedger uint64, limit int, marker any) ([]domain.TransactionEvent, uint64, any, error)
}

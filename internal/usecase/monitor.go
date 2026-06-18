package usecase

import (
	"context"
	"time"

	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/ports"
)

const (
	defaultPollInterval = 10 * time.Second
	minPollInterval     = time.Second
)

type MonitorService struct {
	ledger ports.TransactionReader
	state  ports.StateRepository
	logger ports.Logger
}

func NewMonitorService(ledger ports.TransactionReader, state ports.StateRepository, loggers ...ports.Logger) *MonitorService {
	var logger ports.Logger
	if len(loggers) > 0 {
		logger = loggers[0]
	}
	return &MonitorService{ledger: ledger, state: state, logger: logger}
}

func (s *MonitorService) Run(ctx context.Context, sender ports.EventSender, address string, interval time.Duration) error {
	interval = normalizePollInterval(interval)
	s.logInfo("monitor started",
		ports.LogField{Key: "address", Value: address},
		ports.LogField{Key: "interval", Value: interval.String()},
	)
	if err := s.poll(ctx, sender, address); err != nil {
		s.logError("monitor initial poll failed", err, ports.LogField{Key: "address", Value: address})
		return err
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.logInfo("monitor stopped", ports.LogField{Key: "address", Value: address})
			return ctx.Err()
		case <-ticker.C:
			if err := s.poll(ctx, sender, address); err != nil {
				s.logError("monitor poll failed", err, ports.LogField{Key: "address", Value: address})
				return err
			}
		}
	}
}

func normalizePollInterval(interval time.Duration) time.Duration {
	if interval <= 0 {
		return defaultPollInterval
	}
	if interval < minPollInterval {
		return minPollInterval
	}
	return interval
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
				s.logInfo("monitor skipped duplicate event",
					ports.LogField{Key: "event_id", Value: event.EventID},
					ports.LogField{Key: "tx_hash", Value: event.TxHash},
				)
				continue
			}
			if err := sender.Send(ctx, event, event.EventID); err != nil {
				return err
			}
			state.MarkEvent(domain.DeliveredEvent{
				EventID:     event.EventID,
				TxHash:      event.TxHash,
				LedgerIndex: event.LedgerIndex,
				DeliveredAt: time.Now().UTC(),
			})
			if err := s.state.Save(state); err != nil {
				return err
			}
			s.logInfo("monitor delivered event",
				ports.LogField{Key: "event_id", Value: event.EventID},
				ports.LogField{Key: "tx_hash", Value: event.TxHash},
				ports.LogField{Key: "ledger_index", Value: event.LedgerIndex},
			)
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

func (s *MonitorService) logInfo(message string, fields ...ports.LogField) {
	if s.logger != nil {
		s.logger.Info(message, fields...)
	}
}

func (s *MonitorService) logError(message string, err error, fields ...ports.LogField) {
	if s.logger != nil {
		s.logger.Error(message, append(fields, ports.LogField{Key: "error", Value: err.Error()})...)
	}
}

type MonitorLedgerGateway interface {
	AccountTransactions(ctx context.Context, address string, minLedger uint64, limit int, marker any) ([]domain.TransactionEvent, uint64, any, error)
}

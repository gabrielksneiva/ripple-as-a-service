package domain

import "time"

type SensitiveString string

func (s SensitiveString) Reveal() string {
	return string(s)
}

func (SensitiveString) String() string {
	return "[redacted]"
}

type WalletCredentials struct {
	Address string
	Seed    SensitiveString
}

type PublicWallet struct {
	Address string
	File    string
	Version int
	KDF     string
}

type PaymentRequest struct {
	Destination    string
	AmountDrops    string
	IdempotencyKey string
	Wait           bool
}

type UnsignedPayment struct {
	Fields map[string]any
}

type SignedPayment struct {
	Blob string
	Hash string
}

type TransactionState string

const (
	TransactionCreated   TransactionState = "created"
	TransactionSubmitted TransactionState = "submitted"
	TransactionConfirmed TransactionState = "confirmed"
	TransactionFailed    TransactionState = "failed"
)

type PaymentResult struct {
	IdempotencyKey string
	TxHash         string
	State          TransactionState
	EngineResult   string
	Validated      bool
}

type PaymentRecord struct {
	IdempotencyKey string
	TxHash         string
	Destination    string
	AmountDrops    string
	Wait           bool
	State          string
	EngineResult   string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type TransactionEvent struct {
	EventID     string
	TxHash      string
	Account     string
	Destination string
	AmountDrops string
	Direction   string
	LedgerIndex uint64
	Validated   bool
}

type DeliveredEvent struct {
	EventID     string
	TxHash      string
	LedgerIndex uint64
	DeliveredAt time.Time
}

type State struct {
	LastLedger uint64
	Sends      map[string]PaymentRecord
	Events     map[string]DeliveredEvent
}

func NewState() *State {
	return &State{
		Sends:  make(map[string]PaymentRecord),
		Events: make(map[string]DeliveredEvent),
	}
}

func (s *State) EnsureMaps() {
	if s.Sends == nil {
		s.Sends = make(map[string]PaymentRecord)
	}
	if s.Events == nil {
		s.Events = make(map[string]DeliveredEvent)
	}
}

func (s *State) SeenEvent(eventID string) bool {
	_, ok := s.Events[eventID]
	return ok
}

func (s *State) MarkEvent(event DeliveredEvent) {
	s.EnsureMaps()
	s.Events[event.EventID] = event
	if event.LedgerIndex > s.LastLedger {
		s.LastLedger = event.LedgerIndex
	}
}

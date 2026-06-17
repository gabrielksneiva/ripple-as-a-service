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

type TransactionEvent struct {
	EventID     string `json:"event_id"`
	TxHash      string `json:"tx_hash"`
	Account     string `json:"account"`
	Destination string `json:"destination,omitempty"`
	AmountDrops string `json:"amount_drops,omitempty"`
	Direction   string `json:"direction"`
	LedgerIndex uint64 `json:"ledger_index"`
	Validated   bool   `json:"validated"`
}

type DeliveredEvent struct {
	EventID     string
	TxHash      string
	LedgerIndex uint64
	DeliveredAt time.Time
}

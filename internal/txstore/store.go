package txstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type SendRecord struct {
	IdempotencyKey string    `json:"idempotency_key"`
	TxHash         string    `json:"tx_hash"`
	Destination    string    `json:"destination"`
	AmountDrops    string    `json:"amount_drops"`
	State          string    `json:"state"`
	EngineResult   string    `json:"engine_result"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type EventRecord struct {
	EventID     string    `json:"event_id"`
	TxHash      string    `json:"tx_hash"`
	LedgerIndex uint64    `json:"ledger_index"`
	DeliveredAt time.Time `json:"delivered_at"`
}

type Store struct {
	LastLedger uint64                 `json:"last_ledger"`
	Sends      map[string]SendRecord  `json:"sends"`
	Events     map[string]EventRecord `json:"events"`
}

type FileStore struct {
	Path string
}

func NewFileStore(path string) *FileStore {
	return &FileStore{Path: path}
}

func (s *FileStore) Load() (*Store, error) {
	return Load(s.Path)
}

func (s *FileStore) Save(store *Store) error {
	return store.Save(s.Path)
}

func Load(path string) (*Store, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Store{
			Sends:  make(map[string]SendRecord),
			Events: make(map[string]EventRecord),
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state file: %w", err)
	}
	var s Store
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse state file: %w", err)
	}
	if s.Sends == nil {
		s.Sends = make(map[string]SendRecord)
	}
	if s.Events == nil {
		s.Events = make(map[string]EventRecord)
	}
	return &s, nil
}

func (s *Store) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write state file: %w", err)
	}
	return nil
}

func (s *Store) SeenEvent(eventID string) bool {
	_, ok := s.Events[eventID]
	return ok
}

func (s *Store) MarkEvent(event EventRecord) {
	s.Events[event.EventID] = event
	if event.LedgerIndex > s.LastLedger {
		s.LastLedger = event.LedgerIndex
	}
}

package txstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ripple-as-a-service/internal/domain"
)

type SendRecord struct {
	IdempotencyKey string    `json:"idempotency_key"`
	TxHash         string    `json:"tx_hash"`
	Destination    string    `json:"destination"`
	AmountDrops    string    `json:"amount_drops"`
	Wait           bool      `json:"wait"`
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

var stateLocks sync.Map

func NewFileStore(path string) *FileStore {
	return &FileStore{Path: path}
}

func (s *FileStore) Load() (*domain.State, error) {
	unlock := lockStatePath(s.Path)
	defer unlock()

	return Load(s.Path)
}

func (s *FileStore) Save(store *domain.State) error {
	unlock := lockStatePath(s.Path)
	defer unlock()

	return Save(s.Path, store)
}

func (s *FileStore) Update(fn func(state *domain.State) error) error {
	unlock := lockStatePath(s.Path)
	defer unlock()

	state, err := Load(s.Path)
	if err != nil {
		return err
	}
	if err := fn(state); err != nil {
		return err
	}
	return Save(s.Path, state)
}

func Load(path string) (*domain.State, error) {
	data, err := readFileInRoot(path)
	if errors.Is(err, os.ErrNotExist) {
		return domain.NewState(), nil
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
	return s.domainState(), nil
}

func (s *Store) Save(path string) error {
	return Save(path, s.domainState())
}

func Save(path string, state *domain.State) error {
	stored := storeFromDomain(state)
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	if err := atomicWriteFile(path, data); err != nil {
		return err
	}
	return nil
}

func (s *Store) domainState() *domain.State {
	state := &domain.State{
		LastLedger: s.LastLedger,
		Sends:      make(map[string]domain.PaymentRecord, len(s.Sends)),
		Events:     make(map[string]domain.DeliveredEvent, len(s.Events)),
	}
	for key, record := range s.Sends {
		state.Sends[key] = domain.PaymentRecord(record)
	}
	for key, event := range s.Events {
		state.Events[key] = domain.DeliveredEvent(event)
	}
	state.EnsureMaps()
	return state
}

func storeFromDomain(state *domain.State) Store {
	state.EnsureMaps()
	store := Store{
		LastLedger: state.LastLedger,
		Sends:      make(map[string]SendRecord, len(state.Sends)),
		Events:     make(map[string]EventRecord, len(state.Events)),
	}
	for key, record := range state.Sends {
		store.Sends[key] = SendRecord(record)
	}
	for key, event := range state.Events {
		store.Events[key] = EventRecord(event)
	}
	return store
}

func atomicWriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- state directory needs execute bit; state files are 0600.
		return fmt.Errorf("secure state directory: %w", err)
	}

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp state file: %w", err)
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("secure temp state file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp state file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp state file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace state file: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("secure state file: %w", err)
	}
	committed = true
	return nil
}

func readFileInRoot(path string) ([]byte, error) {
	cleanPath := filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(cleanPath))
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = root.Close()
	}()
	file, err := root.Open(filepath.Base(cleanPath))
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = file.Close()
	}()
	return io.ReadAll(file)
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

func lockStatePath(path string) func() {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	value, _ := stateLocks.LoadOrStore(abs, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

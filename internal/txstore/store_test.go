package txstore

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"ripple-as-a-service/internal/domain"
)

func TestLoadMissingFileInitializesStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")

	store, err := Load(path)
	if err != nil {
		t.Fatalf("load missing store: %v", err)
	}

	if store.LastLedger != 0 {
		t.Fatalf("last ledger got %d want 0", store.LastLedger)
	}
	if store.Sends == nil {
		t.Fatalf("sends map was not initialized")
	}
	if store.Events == nil {
		t.Fatalf("events map was not initialized")
	}
}

func TestStoreSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	deliveredAt := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	createdAt := time.Date(2026, 6, 16, 12, 1, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 6, 16, 12, 2, 0, 0, time.UTC)
	store := &Store{
		LastLedger: 10,
		Sends: map[string]SendRecord{
			"send-1": {
				IdempotencyKey: "send-1",
				TxHash:         "ABC",
				Destination:    "rDestination",
				AmountDrops:    "1000000",
				State:          "confirmed",
				EngineResult:   "tesSUCCESS",
				CreatedAt:      createdAt,
				UpdatedAt:      updatedAt,
			},
		},
		Events: map[string]EventRecord{
			"10:ABC": {
				EventID:     "10:ABC",
				TxHash:      "ABC",
				LedgerIndex: 10,
				DeliveredAt: deliveredAt,
			},
		},
	}

	if err := store.Save(path); err != nil {
		t.Fatalf("save store: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("load store: %v", err)
	}

	if loaded.LastLedger != store.LastLedger {
		t.Fatalf("last ledger got %d want %d", loaded.LastLedger, store.LastLedger)
	}
	if loaded.Sends["send-1"].TxHash != "ABC" {
		t.Fatalf("send tx hash got %q want ABC", loaded.Sends["send-1"].TxHash)
	}
	if loaded.Events["10:ABC"].DeliveredAt.IsZero() {
		t.Fatalf("delivered timestamp was not restored")
	}
}

func TestFileStoreLoadSaveRoundTrip(t *testing.T) {
	fileStore := NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	store := &domain.State{
		LastLedger: 3,
		Sends:      map[string]domain.PaymentRecord{},
		Events: map[string]domain.DeliveredEvent{
			"3:ABC": {EventID: "3:ABC", TxHash: "ABC", LedgerIndex: 3},
		},
	}

	if err := fileStore.Save(store); err != nil {
		t.Fatalf("save file store: %v", err)
	}
	loaded, err := fileStore.Load()
	if err != nil {
		t.Fatalf("load file store: %v", err)
	}

	if loaded.LastLedger != 3 {
		t.Fatalf("last ledger got %d want 3", loaded.LastLedger)
	}
	if !loaded.SeenEvent("3:ABC") {
		t.Fatalf("event was not restored")
	}
}

func TestFileStoreUpdatePersistsMutation(t *testing.T) {
	fileStore := NewFileStore(filepath.Join(t.TempDir(), "state.json"))

	if err := fileStore.Update(func(state *domain.State) error {
		state.LastLedger = 12
		state.Sends["send-1"] = domain.PaymentRecord{
			IdempotencyKey: "send-1",
			Destination:    "rDestination",
			AmountDrops:    "1000000",
			State:          "submitted",
		}
		state.MarkEvent(domain.DeliveredEvent{EventID: "12:ABC", TxHash: "ABC", LedgerIndex: 12})
		return nil
	}); err != nil {
		t.Fatalf("update state: %v", err)
	}

	loaded, err := fileStore.Load()
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	if loaded.LastLedger != 12 {
		t.Fatalf("last ledger got %d want 12", loaded.LastLedger)
	}
	if loaded.Sends["send-1"].Destination != "rDestination" {
		t.Fatalf("send was not persisted: %#v", loaded.Sends["send-1"])
	}
	if !loaded.SeenEvent("12:ABC") {
		t.Fatalf("event was not persisted")
	}
}

func TestFileStoreUpdateDoesNotPersistFailedMutation(t *testing.T) {
	fileStore := NewFileStore(filepath.Join(t.TempDir(), "state.json"))
	wantErr := errors.New("mutation failed")

	err := fileStore.Update(func(state *domain.State) error {
		state.LastLedger = 99
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("update error got %v want %v", err, wantErr)
	}

	loaded, err := fileStore.Load()
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	if loaded.LastLedger != 0 {
		t.Fatalf("failed mutation was persisted, last ledger=%d", loaded.LastLedger)
	}
}

func TestStoreSaveUsesPrivateAtomicFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	store := &Store{
		LastLedger: 1,
		Sends:      map[string]SendRecord{},
		Events:     map[string]EventRecord{},
	}

	if err := store.Save(path); err != nil {
		t.Fatalf("save store: %v", err)
	}

	dir := filepath.Dir(path)
	temps, err := filepath.Glob(filepath.Join(dir, ".state.json.tmp-*"))
	if err != nil {
		t.Fatalf("glob temps: %v", err)
	}
	if len(temps) != 0 {
		t.Fatalf("temp state files were not cleaned up: %v", temps)
	}
	if runtime.GOOS == "windows" {
		return
	}
	assertFileMode(t, path, 0o600)
	assertFileMode(t, dir, 0o700)
}

func TestLoadInitializesNilMapsFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"last_ledger":7}`), 0o600); err != nil {
		t.Fatalf("write state: %v", err)
	}

	store, err := Load(path)
	if err != nil {
		t.Fatalf("load store: %v", err)
	}

	if store.LastLedger != 7 {
		t.Fatalf("last ledger got %d want 7", store.LastLedger)
	}
	if store.Sends == nil {
		t.Fatalf("sends map was not initialized")
	}
	if store.Events == nil {
		t.Fatalf("events map was not initialized")
	}
}

func TestLoadRejectsInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{invalid json`), 0o600); err != nil {
		t.Fatalf("write state: %v", err)
	}

	if _, err := Load(path); err == nil {
		t.Fatalf("expected invalid json error")
	}
}

func TestLoadReturnsReadError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state-dir")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	if _, err := Load(path); err == nil {
		t.Fatalf("expected read error")
	}
}

func TestSaveReturnsWriteError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state-dir")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	store := &Store{Sends: map[string]SendRecord{}, Events: map[string]EventRecord{}}

	if err := store.Save(path); err == nil {
		t.Fatalf("expected write error")
	}
}

func TestStoreMarkEventDeduplicatesAndAdvancesLedger(t *testing.T) {
	store := &Store{
		Sends:  map[string]SendRecord{},
		Events: map[string]EventRecord{},
	}
	first := EventRecord{EventID: "10:ABC", TxHash: "ABC", LedgerIndex: 10}
	older := EventRecord{EventID: "9:DEF", TxHash: "DEF", LedgerIndex: 9}

	if store.SeenEvent(first.EventID) {
		t.Fatalf("event should not be seen before marking")
	}
	store.MarkEvent(first)
	store.MarkEvent(older)

	if !store.SeenEvent(first.EventID) {
		t.Fatalf("event should be seen after marking")
	}
	if !store.SeenEvent(older.EventID) {
		t.Fatalf("older event should be seen after marking")
	}
	if store.LastLedger != 10 {
		t.Fatalf("last ledger got %d want 10", store.LastLedger)
	}
}

func assertFileMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode got %o want %o", path, got, want)
	}
}

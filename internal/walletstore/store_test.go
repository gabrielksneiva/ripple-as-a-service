package walletstore

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"ripple-as-a-service/internal/config"

	"github.com/Peersyst/xrpl-go/xrpl/wallet"
)

const testWalletPassphrase = "local test passphrase with entropy"

func TestCreateLoadEncryptedWallet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	passphrase := testWalletPassphrase

	created, err := Create(path, passphrase)
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read wallet: %v", err)
	}
	if strings.Contains(string(data), created.Seed) {
		t.Fatalf("wallet file contains seed in cleartext")
	}
	if strings.Contains(string(data), created.PrivateKey) {
		t.Fatalf("wallet file contains private key in cleartext")
	}
	loaded, err := Load(path, passphrase)
	if err != nil {
		t.Fatalf("load wallet: %v", err)
	}
	if loaded.ClassicAddress != created.ClassicAddress {
		t.Fatalf("loaded address %s differs from created %s", loaded.ClassicAddress, created.ClassicAddress)
	}
	if _, err := Create(path, passphrase); err == nil {
		t.Fatalf("expected create to reject overwrite")
	}
}

func TestCreateUsesPrivateAtomicWalletFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "wallet.json")

	if _, err := Create(path, testWalletPassphrase); err != nil {
		t.Fatalf("create wallet: %v", err)
	}

	dir := filepath.Dir(path)
	temps, err := filepath.Glob(filepath.Join(dir, ".wallet.json.tmp-*"))
	if err != nil {
		t.Fatalf("glob temps: %v", err)
	}
	if len(temps) != 0 {
		t.Fatalf("temp wallet files were not cleaned up: %v", temps)
	}
	if runtime.GOOS == "windows" {
		return
	}
	assertFileMode(t, path, 0o600)
	assertFileMode(t, dir, 0o700)
}

func TestConcurrentCreateOnlyWritesOneWallet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	const attempts = 8

	var successes atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := Create(path, testWalletPassphrase)
			if err == nil {
				successes.Add(1)
				return
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	if successes.Load() != 1 {
		t.Fatalf("successful creates got %d want 1", successes.Load())
	}
	for err := range errs {
		if !strings.Contains(err.Error(), "wallet file already exists") {
			t.Fatalf("expected already exists error, got %v", err)
		}
	}
	if _, err := Load(path, testWalletPassphrase); err != nil {
		t.Fatalf("load concurrently created wallet: %v", err)
	}
}

func TestLoadRejectsWrongPassphrase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	if _, err := Create(path, "correct local passphrase"); err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	if _, err := Load(path, "wrong local passphrase"); err == nil {
		t.Fatalf("expected wrong passphrase to fail")
	}
}

func TestRepositoryCreateLoadAndReadPublic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	repo := NewRepository(config.Config{WalletFile: path})

	created, err := repo.Create(testWalletPassphrase)
	if err != nil {
		t.Fatalf("repository create: %v", err)
	}
	loaded, err := repo.Load(testWalletPassphrase)
	if err != nil {
		t.Fatalf("repository load: %v", err)
	}
	if loaded.Address != created.Address {
		t.Fatalf("loaded address %q differs from created %q", loaded.Address, created.Address)
	}
	if loaded.Seed.String() != "[redacted]" {
		t.Fatalf("sensitive string should redact, got %q", loaded.Seed.String())
	}

	public, err := repo.ReadPublic()
	if err != nil {
		t.Fatalf("repository read public: %v", err)
	}
	if public.Address != created.Address || public.File != path {
		t.Fatalf("unexpected public metadata: %+v", public)
	}
}

func TestRepositoryPropagatesOperationErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	repo := NewRepository(config.Config{WalletFile: path})

	if _, err := repo.Create(""); err == nil || !strings.Contains(err.Error(), "wallet passphrase is required") {
		t.Fatalf("expected create passphrase error, got %v", err)
	}
	if _, err := repo.Load(testWalletPassphrase); err == nil || !strings.Contains(err.Error(), "read wallet file") {
		t.Fatalf("expected load read error, got %v", err)
	}
	if _, err := repo.ReadPublic(); err == nil || !strings.Contains(err.Error(), "read wallet file") {
		t.Fatalf("expected read public error, got %v", err)
	}
}

func TestWalletOperationsRequirePassphrase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	if _, err := Create(path, ""); err == nil {
		t.Fatalf("expected create to require passphrase")
	}
	if err := Save(path, "", mustCreateWallet(t)); err == nil {
		t.Fatalf("expected save to require passphrase")
	}
	if _, err := Load(path, ""); err == nil {
		t.Fatalf("expected load to require passphrase")
	}
}

func TestWalletOperationsRejectWeakPassphrase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	if _, err := Create(path, "change-this-local-passphrase"); err == nil || !strings.Contains(err.Error(), "known weak default") {
		t.Fatalf("expected weak create passphrase error, got %v", err)
	}
	if err := Save(path, "short", mustCreateWallet(t)); err == nil || !strings.Contains(err.Error(), "at least") {
		t.Fatalf("expected weak save passphrase error, got %v", err)
	}
	if _, err := Load(path, "short"); err == nil || !strings.Contains(err.Error(), "at least") {
		t.Fatalf("expected weak load passphrase error, got %v", err)
	}
}

func TestCreateRejectsInvalidPath(t *testing.T) {
	if _, err := Create("bad\x00path", testWalletPassphrase); err == nil || !strings.Contains(err.Error(), "wallet file") {
		t.Fatalf("expected wallet file path error, got %v", err)
	}
}

func TestLoadRejectsUnsupportedWalletFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	writeWalletFile(t, path, File{Version: 99, KDF: "argon2id"})

	if _, err := Load(path, testWalletPassphrase); err == nil || !strings.Contains(err.Error(), "unsupported wallet file format") {
		t.Fatalf("expected unsupported format error, got %v", err)
	}
}

func TestLoadRejectsInvalidEncodedFields(t *testing.T) {
	tests := map[string]File{
		"salt": {
			Version: fileVersion,
			KDF:     "argon2id",
			Salt:    "not-base64!",
		},
		"nonce": {
			Version: fileVersion,
			KDF:     "argon2id",
			Salt:    "AAAAAAAAAAAAAAAAAAAAAA==",
			Nonce:   "not-base64!",
		},
		"ciphertext": {
			Version:    fileVersion,
			KDF:        "argon2id",
			Salt:       "AAAAAAAAAAAAAAAAAAAAAA==",
			Nonce:      "AAAAAAAAAAAAAAAA",
			Ciphertext: "not-base64!",
		},
	}

	for name, file := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wallet.json")
			writeWalletFile(t, path, file)
			if _, err := Load(path, testWalletPassphrase); err == nil || !strings.Contains(err.Error(), "decode wallet "+name) {
				t.Fatalf("expected decode %s error, got %v", name, err)
			}
		})
	}
}

func TestLoadRejectsInvalidEncryptedFieldSizes(t *testing.T) {
	tests := map[string]struct {
		file File
		want string
	}{
		"salt": {
			file: File{
				Version:    fileVersion,
				KDF:        "argon2id",
				Salt:       base64Encode([]byte("short")),
				Nonce:      base64Encode([]byte("123456789012")),
				Ciphertext: base64Encode(make([]byte, gcmTagSize)),
			},
			want: "invalid wallet salt size",
		},
		"nonce": {
			file: File{
				Version:    fileVersion,
				KDF:        "argon2id",
				Salt:       base64Encode([]byte("1234567890123456")),
				Nonce:      base64Encode([]byte("short")),
				Ciphertext: base64Encode(make([]byte, gcmTagSize)),
			},
			want: "invalid wallet nonce size",
		},
		"ciphertext": {
			file: File{
				Version:    fileVersion,
				KDF:        "argon2id",
				Salt:       base64Encode([]byte("1234567890123456")),
				Nonce:      base64Encode([]byte("123456789012")),
				Ciphertext: base64Encode([]byte("short")),
			},
			want: "invalid wallet ciphertext size",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "wallet.json")
			writeWalletFile(t, path, tt.file)
			if _, err := Load(path, testWalletPassphrase); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q error, got %v", tt.want, err)
			}
		})
	}
}

func TestLoadRejectsInvalidEncryptedPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	writeEncryptedWalletFile(t, path, secretPayload{Seed: "not-a-seed"}, testWalletPassphrase, "rInvalidAddress")

	if _, err := Load(path, testWalletPassphrase); err == nil || !strings.Contains(err.Error(), "derive wallet from seed") {
		t.Fatalf("expected derive wallet error, got %v", err)
	}
}

func TestLoadRejectsMalformedEncryptedPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	writeEncryptedWalletBytes(t, path, []byte("{"), testWalletPassphrase, "rInvalidAddress")

	if _, err := Load(path, testWalletPassphrase); err == nil || !strings.Contains(err.Error(), "parse wallet payload") {
		t.Fatalf("expected parse wallet payload error, got %v", err)
	}
}

func TestLoadRejectsMissingAndInvalidJSONFiles(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.json"), testWalletPassphrase); err == nil || !strings.Contains(err.Error(), "read wallet file") {
		t.Fatalf("expected read wallet file error, got %v", err)
	}

	path := filepath.Join(t.TempDir(), "wallet.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatalf("write wallet file: %v", err)
	}
	if _, err := Load(path, testWalletPassphrase); err == nil || !strings.Contains(err.Error(), "parse wallet file") {
		t.Fatalf("expected parse wallet file error, got %v", err)
	}
}

func TestReadPublicRejectsInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatalf("write wallet file: %v", err)
	}

	if _, err := ReadPublic(path); err == nil || !strings.Contains(err.Error(), "parse wallet file") {
		t.Fatalf("expected parse wallet file error, got %v", err)
	}
}

func TestReadPublicRejectsMissingFile(t *testing.T) {
	if _, err := ReadPublic(filepath.Join(t.TempDir(), "missing.json")); err == nil || !strings.Contains(err.Error(), "read wallet file") {
		t.Fatalf("expected read wallet file error, got %v", err)
	}
}

func TestSaveRejectsDirectoryPath(t *testing.T) {
	if err := Save(t.TempDir(), testWalletPassphrase, mustCreateWallet(t)); err == nil || !strings.Contains(err.Error(), "write wallet file") {
		t.Fatalf("expected write wallet file error, got %v", err)
	}
}

func TestSaveRejectsPathWithFileParent(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "parent")
	if err := os.WriteFile(parent, []byte("not a dir"), 0o600); err != nil {
		t.Fatalf("write parent file: %v", err)
	}
	path := filepath.Join(parent, "wallet.json")

	if err := Save(path, testWalletPassphrase, mustCreateWallet(t)); err == nil || !strings.Contains(err.Error(), "create wallet directory") {
		t.Fatalf("expected create wallet directory error, got %v", err)
	}
}

func TestReadPublicReturnsMetadataWithoutSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	created, err := Create(path, testWalletPassphrase)
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}

	public, err := ReadPublic(path)
	if err != nil {
		t.Fatalf("read public wallet: %v", err)
	}

	if public.Address != created.ClassicAddress.String() {
		t.Fatalf("address got %q want %q", public.Address, created.ClassicAddress.String())
	}
	if public.Version != fileVersion {
		t.Fatalf("version got %d want %d", public.Version, fileVersion)
	}
	if public.KDF != "argon2id" {
		t.Fatalf("kdf got %q want argon2id", public.KDF)
	}
	if public.Ciphertext != "" || public.Salt != "" || public.Nonce != "" {
		t.Fatalf("public metadata exposed secret encryption fields: %+v", public)
	}
}

func TestRepositoryReadPublicIncludesWalletFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	created, err := Create(path, testWalletPassphrase)
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	repo := NewRepository(config.Config{WalletFile: path})

	public, err := repo.ReadPublic()
	if err != nil {
		t.Fatalf("repository read public: %v", err)
	}

	if public.Address != created.ClassicAddress.String() {
		t.Fatalf("address got %q want %q", public.Address, created.ClassicAddress.String())
	}
	if public.File != path {
		t.Fatalf("file got %q want %q", public.File, path)
	}
	if public.Version != fileVersion || public.KDF != "argon2id" {
		t.Fatalf("unexpected metadata: %+v", public)
	}
}

func mustCreateWallet(t *testing.T) wallet.Wallet {
	t.Helper()
	w, err := Create(filepath.Join(t.TempDir(), "wallet.json"), testWalletPassphrase)
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	return w
}

func writeWalletFile(t *testing.T, path string, file File) {
	t.Helper()
	data, err := json.Marshal(file)
	if err != nil {
		t.Fatalf("marshal wallet file: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write wallet file: %v", err)
	}
}

func writeEncryptedWalletFile(t *testing.T, path string, payload secretPayload, passphrase, address string) {
	t.Helper()
	plain, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	writeEncryptedWalletBytes(t, path, plain, passphrase, address)
}

func writeEncryptedWalletBytes(t *testing.T, path string, plain []byte, passphrase, address string) {
	t.Helper()
	salt := []byte("1234567890123456")
	nonce := []byte("123456789012")
	key := deriveKey(passphrase, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("create cipher: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("create gcm: %v", err)
	}
	file := File{
		Version:    fileVersion,
		Address:    address,
		KDF:        "argon2id",
		Salt:       "MTIzNDU2Nzg5MDEyMzQ1Ng==",
		Nonce:      "MTIzNDU2Nzg5MDEy",
		Ciphertext: base64Encode(gcm.Seal(nil, nonce, plain, []byte(address))),
	}
	writeWalletFile(t, path, file)
}

func base64Encode(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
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

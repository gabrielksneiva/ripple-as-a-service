package walletstore

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ripple-as-a-service/internal/config"

	"github.com/Peersyst/xrpl-go/xrpl/wallet"
)

func TestCreateLoadEncryptedWallet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	passphrase := "local test passphrase"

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

func TestLoadRejectsWrongPassphrase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	if _, err := Create(path, "correct"); err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	if _, err := Load(path, "wrong"); err == nil {
		t.Fatalf("expected wrong passphrase to fail")
	}
}

func TestRepositoryCreateLoadAndReadPublic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	repo := NewRepository(config.Config{WalletFile: path})

	created, err := repo.Create("local test passphrase")
	if err != nil {
		t.Fatalf("repository create: %v", err)
	}
	loaded, err := repo.Load("local test passphrase")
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
	if _, err := repo.Load("passphrase"); err == nil || !strings.Contains(err.Error(), "read wallet file") {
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

func TestCreateRejectsInvalidPath(t *testing.T) {
	if _, err := Create("bad\x00path", "passphrase"); err == nil || !strings.Contains(err.Error(), "stat wallet file") {
		t.Fatalf("expected stat wallet file error, got %v", err)
	}
}

func TestLoadRejectsUnsupportedWalletFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	writeWalletFile(t, path, File{Version: 99, KDF: "argon2id"})

	if _, err := Load(path, "passphrase"); err == nil || !strings.Contains(err.Error(), "unsupported wallet file format") {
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
			if _, err := Load(path, "passphrase"); err == nil || !strings.Contains(err.Error(), "decode wallet "+name) {
				t.Fatalf("expected decode %s error, got %v", name, err)
			}
		})
	}
}

func TestLoadRejectsInvalidEncryptedPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	writeEncryptedWalletFile(t, path, secretPayload{Seed: "not-a-seed"}, "passphrase", "rInvalidAddress")

	if _, err := Load(path, "passphrase"); err == nil || !strings.Contains(err.Error(), "derive wallet from seed") {
		t.Fatalf("expected derive wallet error, got %v", err)
	}
}

func TestLoadRejectsMalformedEncryptedPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	writeEncryptedWalletBytes(t, path, []byte("{"), "passphrase", "rInvalidAddress")

	if _, err := Load(path, "passphrase"); err == nil || !strings.Contains(err.Error(), "parse wallet payload") {
		t.Fatalf("expected parse wallet payload error, got %v", err)
	}
}

func TestLoadRejectsMissingAndInvalidJSONFiles(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing.json"), "passphrase"); err == nil || !strings.Contains(err.Error(), "read wallet file") {
		t.Fatalf("expected read wallet file error, got %v", err)
	}

	path := filepath.Join(t.TempDir(), "wallet.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatalf("write wallet file: %v", err)
	}
	if _, err := Load(path, "passphrase"); err == nil || !strings.Contains(err.Error(), "parse wallet file") {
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
	if err := Save(t.TempDir(), "passphrase", mustCreateWallet(t)); err == nil || !strings.Contains(err.Error(), "write wallet file") {
		t.Fatalf("expected write wallet file error, got %v", err)
	}
}

func TestSaveRejectsPathWithFileParent(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "parent")
	if err := os.WriteFile(parent, []byte("not a dir"), 0o600); err != nil {
		t.Fatalf("write parent file: %v", err)
	}
	path := filepath.Join(parent, "wallet.json")

	if err := Save(path, "passphrase", mustCreateWallet(t)); err == nil || !strings.Contains(err.Error(), "create wallet directory") {
		t.Fatalf("expected create wallet directory error, got %v", err)
	}
}

func TestReadPublicReturnsMetadataWithoutSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallet.json")
	created, err := Create(path, "local test passphrase")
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
	created, err := Create(path, "local test passphrase")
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
	w, err := Create(filepath.Join(t.TempDir(), "wallet.json"), "passphrase")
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

package walletstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Peersyst/xrpl-go/pkg/crypto"
	"github.com/Peersyst/xrpl-go/xrpl/wallet"
	"golang.org/x/crypto/argon2"

	"ripple-as-a-service/internal/config"
	"ripple-as-a-service/internal/domain"
)

const (
	fileVersion = 1
	saltSize    = 16
	nonceSize   = 12
	gcmTagSize  = 16
	keySize     = 32
)

type File struct {
	Version    int    `json:"version"`
	Address    string `json:"address"`
	KDF        string `json:"kdf"`
	Time       uint32 `json:"time"`
	MemoryKiB  uint32 `json:"memory_kib"`
	Threads    uint8  `json:"threads"`
	Salt       string `json:"salt"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

type secretPayload struct {
	Seed string `json:"seed"`
}

type Repository struct {
	path string
}

func NewRepository(cfg config.Config) *Repository {
	return &Repository{path: cfg.WalletFile}
}

func (r *Repository) Create(passphrase string) (domain.WalletCredentials, error) {
	w, err := Create(r.path, passphrase)
	if err != nil {
		return domain.WalletCredentials{}, err
	}
	return domain.WalletCredentials{Address: w.ClassicAddress.String(), Seed: domain.SensitiveString(w.Seed)}, nil
}

func (r *Repository) Load(passphrase string) (domain.WalletCredentials, error) {
	w, err := Load(r.path, passphrase)
	if err != nil {
		return domain.WalletCredentials{}, err
	}
	return domain.WalletCredentials{Address: w.ClassicAddress.String(), Seed: domain.SensitiveString(w.Seed)}, nil
}

func (r *Repository) ReadPublic() (domain.PublicWallet, error) {
	public, err := ReadPublic(r.path)
	if err != nil {
		return domain.PublicWallet{}, err
	}
	return domain.PublicWallet{
		Address: public.Address,
		File:    r.path,
		Version: public.Version,
		KDF:     public.KDF,
	}, nil
}

func Create(path, passphrase string) (wallet.Wallet, error) {
	if err := validatePassphrase(passphrase); err != nil {
		return wallet.Wallet{}, err
	}
	w, err := wallet.New(crypto.ED25519())
	if err != nil {
		return wallet.Wallet{}, fmt.Errorf("create XRPL wallet: %w", err)
	}
	if err := save(path, passphrase, w, false); err != nil {
		return wallet.Wallet{}, err
	}
	return w, nil
}

func Save(path, passphrase string, w wallet.Wallet) error {
	return save(path, passphrase, w, true)
}

func save(path, passphrase string, w wallet.Wallet, overwrite bool) error {
	if err := validatePassphrase(passphrase); err != nil {
		return err
	}
	salt, err := randomBytes(saltSize)
	if err != nil {
		return fmt.Errorf("generate salt: %w", err)
	}
	nonce, err := randomBytes(nonceSize)
	if err != nil {
		return fmt.Errorf("generate nonce: %w", err)
	}
	key := deriveKey(passphrase, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return fmt.Errorf("create gcm: %w", err)
	}
	payload, err := json.Marshal(secretPayload{Seed: w.Seed})
	if err != nil {
		return fmt.Errorf("marshal wallet payload: %w", err)
	}
	address := w.ClassicAddress.String()
	ciphertext := gcm.Seal(nil, nonce, payload, []byte(address))
	file := File{
		Version:    fileVersion,
		Address:    address,
		KDF:        "argon2id",
		Time:       3,
		MemoryKiB:  64 * 1024,
		Threads:    4,
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal wallet file: %w", err)
	}
	if err := atomicWriteFile(path, data, overwrite); err != nil {
		return err
	}
	return nil
}

func Load(path, passphrase string) (wallet.Wallet, error) {
	if err := validatePassphrase(passphrase); err != nil {
		return wallet.Wallet{}, err
	}
	data, err := readFileInRoot(path)
	if err != nil {
		return wallet.Wallet{}, fmt.Errorf("read wallet file: %w", err)
	}
	var file File
	if err := json.Unmarshal(data, &file); err != nil {
		return wallet.Wallet{}, fmt.Errorf("parse wallet file: %w", err)
	}
	if file.Version != fileVersion || file.KDF != "argon2id" {
		return wallet.Wallet{}, errors.New("unsupported wallet file format")
	}
	salt, err := base64.StdEncoding.DecodeString(file.Salt)
	if err != nil {
		return wallet.Wallet{}, fmt.Errorf("decode wallet salt: %w", err)
	}
	nonce, err := base64.StdEncoding.DecodeString(file.Nonce)
	if err != nil {
		return wallet.Wallet{}, fmt.Errorf("decode wallet nonce: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(file.Ciphertext)
	if err != nil {
		return wallet.Wallet{}, fmt.Errorf("decode wallet ciphertext: %w", err)
	}
	if len(salt) != saltSize {
		return wallet.Wallet{}, fmt.Errorf("invalid wallet salt size: got %d want %d", len(salt), saltSize)
	}
	if len(nonce) != nonceSize {
		return wallet.Wallet{}, fmt.Errorf("invalid wallet nonce size: got %d want %d", len(nonce), nonceSize)
	}
	if len(ciphertext) < gcmTagSize {
		return wallet.Wallet{}, fmt.Errorf("invalid wallet ciphertext size: got %d want at least %d", len(ciphertext), gcmTagSize)
	}
	key := deriveKey(passphrase, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return wallet.Wallet{}, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return wallet.Wallet{}, fmt.Errorf("create gcm: %w", err)
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(file.Address))
	if err != nil {
		return wallet.Wallet{}, errors.New("decrypt wallet: invalid passphrase or corrupted wallet")
	}
	var payload secretPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return wallet.Wallet{}, fmt.Errorf("parse wallet payload: %w", err)
	}
	w, err := wallet.FromSeed(payload.Seed, file.Address)
	if err != nil {
		return wallet.Wallet{}, fmt.Errorf("derive wallet from seed: %w", err)
	}
	return w, nil
}

func validatePassphrase(passphrase string) error {
	if passphrase == "" {
		return errors.New("wallet passphrase is required")
	}
	if err := config.ValidateSecretValue("wallet passphrase", passphrase); err != nil {
		return err
	}
	return nil
}

func ReadPublic(path string) (File, error) {
	data, err := readFileInRoot(path)
	if err != nil {
		return File{}, fmt.Errorf("read wallet file: %w", err)
	}
	var file File
	if err := json.Unmarshal(data, &file); err != nil {
		return File{}, fmt.Errorf("parse wallet file: %w", err)
	}
	file.Ciphertext = ""
	file.Salt = ""
	file.Nonce = ""
	return file, nil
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

func atomicWriteFile(path string, data []byte, overwrite bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create wallet directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- wallet directory needs execute bit; wallet files are 0600.
		return fmt.Errorf("secure wallet directory: %w", err)
	}

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp wallet file: %w", err)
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
		return fmt.Errorf("secure temp wallet file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp wallet file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp wallet file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp wallet file: %w", err)
	}

	if overwrite {
		if err := os.Rename(tmpPath, path); err != nil {
			return fmt.Errorf("write wallet file: %w", err)
		}
	} else {
		if err := os.Link(tmpPath, path); err != nil {
			if errors.Is(err, os.ErrExist) {
				return fmt.Errorf("wallet file already exists: %s", path)
			}
			return fmt.Errorf("create wallet file: %w", err)
		}
		_ = os.Remove(tmpPath)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("secure wallet file: %w", err)
	}
	committed = true
	return nil
}

func deriveKey(passphrase string, salt []byte) []byte {
	return argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, keySize)
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

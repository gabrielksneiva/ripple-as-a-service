package usecase

import (
	"errors"
	"testing"

	"ripple-as-a-service/internal/domain"
)

func TestWalletServiceDelegatesToRepository(t *testing.T) {
	wallet := domain.WalletCredentials{Address: "rWallet", Seed: domain.SensitiveString("s-local-test")}
	public := domain.PublicWallet{Address: "rWallet", File: "wallet.json", Version: 1, KDF: "scrypt"}
	service := NewWalletService(&fakeWalletRepository{wallet: wallet, public: public})

	created, err := service.Create("passphrase")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	loaded, err := service.Load("passphrase")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	shown, err := service.Show()
	if err != nil {
		t.Fatalf("show: %v", err)
	}

	if created.Address != wallet.Address {
		t.Fatalf("created address got %q want %q", created.Address, wallet.Address)
	}
	if loaded.Seed.Reveal() != wallet.Seed.Reveal() {
		t.Fatalf("loaded seed was not returned")
	}
	if shown.File != public.File {
		t.Fatalf("public file got %q want %q", shown.File, public.File)
	}
}

func TestWalletServicePropagatesRepositoryErrors(t *testing.T) {
	createErr := errors.New("create wallet")
	loadErr := errors.New("load wallet")
	publicErr := errors.New("read wallet")
	service := NewWalletService(&fakeWalletRepository{
		createErr: createErr,
		loadErr:   loadErr,
		publicErr: publicErr,
	})

	if _, err := service.Create("passphrase"); !errors.Is(err, createErr) {
		t.Fatalf("create error got %v want %v", err, createErr)
	}
	if _, err := service.Load("passphrase"); !errors.Is(err, loadErr) {
		t.Fatalf("load error got %v want %v", err, loadErr)
	}
	if _, err := service.Show(); !errors.Is(err, publicErr) {
		t.Fatalf("show error got %v want %v", err, publicErr)
	}
}

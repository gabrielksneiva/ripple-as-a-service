package usecase

import (
	"ripple-as-a-service/internal/domain"
	"ripple-as-a-service/internal/ports"
)

type WalletService struct {
	repo ports.WalletRepository
}

func NewWalletService(repo ports.WalletRepository) *WalletService {
	return &WalletService{repo: repo}
}

func (s *WalletService) Create(passphrase string) (domain.WalletCredentials, error) {
	return s.repo.Create(passphrase)
}

func (s *WalletService) Show() (domain.PublicWallet, error) {
	return s.repo.ReadPublic()
}

func (s *WalletService) Load(passphrase string) (domain.WalletCredentials, error) {
	return s.repo.Load(passphrase)
}

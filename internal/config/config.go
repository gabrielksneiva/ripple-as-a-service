package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	common "github.com/Peersyst/xrpl-go/xrpl/common"
	"github.com/Peersyst/xrpl-go/xrpl/faucet"
)

const (
	NetworkTestnet = "testnet"
	NetworkDevnet  = "devnet"
)

type Config struct {
	Network    string
	RPCURL     string
	WalletFile string
	StateFile  string
	RPCTimeout time.Duration
}

func Load() (Config, error) {
	network := envDefault("RAAS_NETWORK", NetworkTestnet)
	rpcURL, err := DefaultRPCURL(network)
	if err != nil {
		return Config{}, err
	}
	timeout, err := time.ParseDuration(envDefault("RAAS_RPC_TIMEOUT", "15s"))
	if err != nil {
		return Config{}, fmt.Errorf("parse RAAS_RPC_TIMEOUT: %w", err)
	}
	return Config{
		Network:    network,
		RPCURL:     envDefault("RAAS_RPC_URL", rpcURL),
		WalletFile: envDefault("RAAS_WALLET_FILE", "data/wallet.json"),
		StateFile:  envDefault("RAAS_STATE_FILE", "data/state.json"),
		RPCTimeout: timeout,
	}, nil
}

func DefaultRPCURL(network string) (string, error) {
	switch strings.ToLower(network) {
	case NetworkTestnet:
		return "https://s.altnet.rippletest.net:51234/", nil
	case NetworkDevnet:
		return "https://s.devnet.rippletest.net:51234/", nil
	case "mainnet", "xrpl", "production", "prod":
		return "", errors.New("mainnet is intentionally blocked; use testnet or devnet")
	default:
		return "", fmt.Errorf("unsupported network %q; use testnet or devnet", network)
	}
}

func FaucetProvider(network string) (common.FaucetProvider, error) {
	switch strings.ToLower(network) {
	case NetworkTestnet:
		return faucet.NewTestnetFaucetProvider(), nil
	case NetworkDevnet:
		return faucet.NewDevnetFaucetProvider(), nil
	case "mainnet", "xrpl", "production", "prod":
		return nil, errors.New("mainnet faucet is not supported")
	default:
		return nil, fmt.Errorf("unsupported network %q", network)
	}
}

func envDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

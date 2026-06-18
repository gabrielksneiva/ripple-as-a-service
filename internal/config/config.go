package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	NetworkTestnet = "testnet"
	NetworkDevnet  = "devnet"

	minSecretLength = 16
)

var (
	publicRPCURLHostsByNetwork = map[string]map[string]struct{}{
		NetworkTestnet: {
			"s.altnet.rippletest.net": {},
		},
		NetworkDevnet: {
			"s.devnet.rippletest.net": {},
		},
	}

	knownMainnetRPCHosts = map[string]struct{}{
		"s1.ripple.com":   {},
		"s2.ripple.com":   {},
		"xrplcluster.com": {},
		"xrpl.ws":         {},
	}

	knownWeakSecretValues = map[string]struct{}{
		"change-this-local-passphrase":     {},
		"change-this-local-webhook-secret": {},
		"changeme":                         {},
		"change-me":                        {},
		"default":                          {},
		"password":                         {},
		"secret":                           {},
	}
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
	defaultRPCURL, err := DefaultRPCURL(network)
	if err != nil {
		return Config{}, err
	}
	rpcURL := envDefault("RAAS_RPC_URL", defaultRPCURL)
	if err := ValidateRPCURL(network, rpcURL); err != nil {
		return Config{}, err
	}
	if err := validateOptionalSecretEnv("RAAS_WALLET_PASSPHRASE"); err != nil {
		return Config{}, err
	}
	if err := validateOptionalSecretEnv("RAAS_WEBHOOK_SECRET"); err != nil {
		return Config{}, err
	}
	timeout, err := time.ParseDuration(envDefault("RAAS_RPC_TIMEOUT", "15s"))
	if err != nil {
		return Config{}, fmt.Errorf("parse RAAS_RPC_TIMEOUT: %w", err)
	}
	return Config{
		Network:    network,
		RPCURL:     rpcURL,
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

func ValidateRPCURL(network, rawURL string) error {
	network = strings.ToLower(strings.TrimSpace(network))
	if _, err := DefaultRPCURL(network); err != nil {
		return err
	}

	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("parse RAAS_RPC_URL: %w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return errors.New("RAAS_RPC_URL must be an absolute URL with scheme and host")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "ws", "wss":
	default:
		return fmt.Errorf("RAAS_RPC_URL scheme %q is not supported", parsed.Scheme)
	}

	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return errors.New("RAAS_RPC_URL must include a host")
	}
	if isLoopbackHost(host) {
		return nil
	}
	if _, blocked := knownMainnetRPCHosts[host]; blocked {
		return fmt.Errorf("RAAS_RPC_URL host %q is a known mainnet endpoint and cannot be used with %s", host, network)
	}
	if allowedHosts, ok := publicRPCURLHostsByNetwork[network]; ok {
		if _, allowed := allowedHosts[host]; allowed {
			return nil
		}
	}
	return fmt.Errorf("RAAS_RPC_URL host %q is not allowed for %s; use the public %s endpoint or localhost/loopback", host, network, network)
}

func ValidateSecretValue(name, value string) error {
	secret := strings.TrimSpace(value)
	if len(secret) < minSecretLength {
		return fmt.Errorf("%s must be at least %d characters", name, minSecretLength)
	}
	if _, weak := knownWeakSecretValues[strings.ToLower(secret)]; weak {
		return fmt.Errorf("%s uses a known weak default value", name)
	}
	return nil
}

func envDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func validateOptionalSecretEnv(key string) error {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return nil
	}
	if err := ValidateSecretValue(key, value); err != nil {
		return err
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

package config

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultRPCURLBlocksMainnet(t *testing.T) {
	for _, network := range []string{"mainnet", "xrpl", "production", "prod"} {
		t.Run(network, func(t *testing.T) {
			if _, err := DefaultRPCURL(network); err == nil {
				t.Fatalf("expected %s to be blocked", network)
			}
		})
	}
}

func TestDefaultRPCURLAllowsPublicTestNetworks(t *testing.T) {
	tests := map[string]string{
		NetworkTestnet: "https://s.altnet.rippletest.net:51234/",
		NetworkDevnet:  "https://s.devnet.rippletest.net:51234/",
	}
	for network, want := range tests {
		got, err := DefaultRPCURL(network)
		if err != nil {
			t.Fatalf("unexpected error for %s: %v", network, err)
		}
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}

func TestLoadUsesEnvironmentOverrides(t *testing.T) {
	walletFile := filepath.Join(t.TempDir(), "wallet.json")
	stateFile := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("RAAS_NETWORK", NetworkDevnet)
	t.Setenv("RAAS_RPC_URL", "http://127.0.0.1:1/")
	t.Setenv("RAAS_WALLET_FILE", walletFile)
	t.Setenv("RAAS_STATE_FILE", stateFile)
	t.Setenv("RAAS_RPC_TIMEOUT", "250ms")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	if cfg.Network != NetworkDevnet {
		t.Fatalf("network got %q want %q", cfg.Network, NetworkDevnet)
	}
	if cfg.RPCURL != "http://127.0.0.1:1/" {
		t.Fatalf("rpc url got %q", cfg.RPCURL)
	}
	if cfg.WalletFile != walletFile {
		t.Fatalf("wallet file got %q want %q", cfg.WalletFile, walletFile)
	}
	if cfg.StateFile != stateFile {
		t.Fatalf("state file got %q want %q", cfg.StateFile, stateFile)
	}
	if cfg.RPCTimeout != 250*time.Millisecond {
		t.Fatalf("timeout got %s want 250ms", cfg.RPCTimeout)
	}
}

func TestLoadRejectsMainnetRPCOverrideOnTestNetworks(t *testing.T) {
	tests := []struct {
		name    string
		network string
		rpcURL  string
	}{
		{
			name:    "testnet s1 mainnet",
			network: NetworkTestnet,
			rpcURL:  "https://s1.ripple.com:51234/",
		},
		{
			name:    "devnet s2 mainnet",
			network: NetworkDevnet,
			rpcURL:  "wss://s2.ripple.com/",
		},
		{
			name:    "testnet cluster mainnet",
			network: NetworkTestnet,
			rpcURL:  "https://xrplcluster.com/",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("RAAS_NETWORK", tt.network)
			t.Setenv("RAAS_RPC_URL", tt.rpcURL)

			if _, err := Load(); err == nil || !strings.Contains(err.Error(), "known mainnet endpoint") {
				t.Fatalf("expected known mainnet endpoint error, got %v", err)
			}
		})
	}
}

func TestValidateRPCURLAllowsNetworkPublicHosts(t *testing.T) {
	tests := []struct {
		name    string
		network string
		rpcURL  string
	}{
		{
			name:    "testnet public host",
			network: NetworkTestnet,
			rpcURL:  "https://s.altnet.rippletest.net:51234/",
		},
		{
			name:    "devnet public host",
			network: NetworkDevnet,
			rpcURL:  "wss://s.devnet.rippletest.net/",
		},
		{
			name:    "localhost",
			network: NetworkTestnet,
			rpcURL:  "http://localhost:51234/",
		},
		{
			name:    "ipv4 loopback",
			network: NetworkDevnet,
			rpcURL:  "http://127.0.0.1:51234/",
		},
		{
			name:    "ipv6 loopback",
			network: NetworkDevnet,
			rpcURL:  "http://[::1]:51234/",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ValidateRPCURL(tt.network, tt.rpcURL); err != nil {
				t.Fatalf("validate rpc url: %v", err)
			}
		})
	}
}

func TestValidateRPCURLRejectsNetworkMismatchesAndInvalidURLs(t *testing.T) {
	tests := []struct {
		name    string
		network string
		rpcURL  string
		wantErr string
	}{
		{
			name:    "devnet host on testnet",
			network: NetworkTestnet,
			rpcURL:  "https://s.devnet.rippletest.net:51234/",
			wantErr: "not allowed for testnet",
		},
		{
			name:    "testnet host on devnet",
			network: NetworkDevnet,
			rpcURL:  "https://s.altnet.rippletest.net:51234/",
			wantErr: "not allowed for devnet",
		},
		{
			name:    "unknown public host",
			network: NetworkTestnet,
			rpcURL:  "https://example.com/",
			wantErr: "not allowed for testnet",
		},
		{
			name:    "unsupported scheme",
			network: NetworkTestnet,
			rpcURL:  "file://localhost/tmp/rpc",
			wantErr: "scheme",
		},
		{
			name:    "relative URL",
			network: NetworkTestnet,
			rpcURL:  "s.altnet.rippletest.net:51234",
			wantErr: "absolute URL",
		},
		{
			name:    "localhost lookalike",
			network: NetworkTestnet,
			rpcURL:  "http://localhost.example.com:51234/",
			wantErr: "not allowed for testnet",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateRPCURL(tt.network, tt.rpcURL)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestLoadUsesSafeDefaults(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	if cfg.Network != NetworkTestnet {
		t.Fatalf("network got %q want %q", cfg.Network, NetworkTestnet)
	}
	if cfg.RPCURL != "https://s.altnet.rippletest.net:51234/" {
		t.Fatalf("rpc url got %q", cfg.RPCURL)
	}
	if cfg.WalletFile != "data/wallet.json" {
		t.Fatalf("wallet file got %q", cfg.WalletFile)
	}
	if cfg.StateFile != "data/state.json" {
		t.Fatalf("state file got %q", cfg.StateFile)
	}
	if cfg.RPCTimeout != 15*time.Second {
		t.Fatalf("timeout got %s want 15s", cfg.RPCTimeout)
	}
}

func TestLoadRejectsInvalidTimeout(t *testing.T) {
	t.Setenv("RAAS_NETWORK", NetworkTestnet)
	t.Setenv("RAAS_RPC_TIMEOUT", "soon")

	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "parse RAAS_RPC_TIMEOUT") {
		t.Fatalf("expected timeout parse error, got %v", err)
	}
}

func TestLoadRejectsWeakSecretEnvironmentValues(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{
			name:  "wallet passphrase default",
			key:   "RAAS_WALLET_PASSPHRASE",
			value: "change-this-local-passphrase",
		},
		{
			name:  "webhook secret default",
			key:   "RAAS_WEBHOOK_SECRET",
			value: "change-this-local-webhook-secret",
		},
		{
			name:  "short wallet passphrase",
			key:   "RAAS_WALLET_PASSPHRASE",
			value: "short",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(tt.key, tt.value)

			if _, err := Load(); err == nil || !strings.Contains(err.Error(), tt.key) {
				t.Fatalf("expected %s validation error, got %v", tt.key, err)
			}
		})
	}
}

func TestLoadAcceptsReasonableSecretEnvironmentValues(t *testing.T) {
	t.Setenv("RAAS_WALLET_PASSPHRASE", "local-wallet-passphrase-with-enough-length")
	t.Setenv("RAAS_WEBHOOK_SECRET", "local-webhook-secret-with-enough-length")

	if _, err := Load(); err != nil {
		t.Fatalf("load config with reasonable secrets: %v", err)
	}
}

func TestDefaultRPCURLRejectsUnsupportedNetwork(t *testing.T) {
	if _, err := DefaultRPCURL("sidechain"); err == nil || !strings.Contains(err.Error(), "unsupported network") {
		t.Fatalf("expected unsupported network error, got %v", err)
	}
}

func TestValidateSecretValueRejectsWeakSecrets(t *testing.T) {
	tests := []string{
		"",
		"short",
		"change-this-local-passphrase",
		"change-this-local-webhook-secret",
		"password",
	}

	for _, secret := range tests {
		t.Run(secret, func(t *testing.T) {
			if err := ValidateSecretValue("RAAS_WEBHOOK_SECRET", secret); err == nil {
				t.Fatalf("expected weak secret to be rejected")
			}
		})
	}
}

func TestValidateSecretValueAllowsReasonableLocalSecrets(t *testing.T) {
	if err := ValidateSecretValue("RAAS_WEBHOOK_SECRET", "local-dev-secret-with-enough-length"); err != nil {
		t.Fatalf("expected secret to be accepted, got %v", err)
	}
}

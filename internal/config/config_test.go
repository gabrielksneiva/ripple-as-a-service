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

func TestDefaultRPCURLRejectsUnsupportedNetwork(t *testing.T) {
	if _, err := DefaultRPCURL("sidechain"); err == nil || !strings.Contains(err.Error(), "unsupported network") {
		t.Fatalf("expected unsupported network error, got %v", err)
	}
}

func TestFaucetProviderAllowsPublicTestNetworks(t *testing.T) {
	for _, network := range []string{NetworkTestnet, NetworkDevnet} {
		t.Run(network, func(t *testing.T) {
			provider, err := FaucetProvider(network)
			if err != nil {
				t.Fatalf("faucet provider: %v", err)
			}
			if provider == nil {
				t.Fatalf("expected provider")
			}
		})
	}
}

func TestFaucetProviderRejectsMainnet(t *testing.T) {
	if _, err := FaucetProvider("mainnet"); err == nil {
		t.Fatalf("expected mainnet faucet to be rejected")
	}
}

func TestFaucetProviderRejectsUnsupportedNetwork(t *testing.T) {
	if _, err := FaucetProvider("sidechain"); err == nil || !strings.Contains(err.Error(), "unsupported network") {
		t.Fatalf("expected unsupported network error, got %v", err)
	}
}

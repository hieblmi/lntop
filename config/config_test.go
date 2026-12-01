package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfigFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".lntop")
	name, err := defaultConfigFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "lntop.log")
	if err := os.WriteFile(log, []byte("existing log"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LND_ADDRESS", "new-address:10009")
	t.Run("race to recreate", func(t *testing.T) {
		for range 8 {
			t.Run("concurrent startup", func(t *testing.T) {
				t.Parallel()
				got, err := defaultConfigFile(dir)
				if err != nil {
					t.Fatal(err)
				}
				cfg, err := Load(got)
				if err != nil || cfg.Network.Address != "new-address:10009" {
					t.Fatalf("regenerated config: %v, %v", cfg, err)
				}
			})
		}
	})
	t.Setenv("LND_ADDRESS", "another-address:10009")
	if _, err := defaultConfigFile(dir); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(name)
	if err != nil || cfg.Network.Address != "new-address:10009" {
		t.Fatalf("existing config changed: %v, %v", cfg, err)
	}
	data, err := os.ReadFile(log)
	if err != nil || string(data) != "existing log" {
		t.Fatalf("log changed: %q, %v", data, err)
	}
}

func TestGeneratedConfigPreservesWindowsPaths(t *testing.T) {
	cert := `C:\Users\Renée\Lightning Node\tls.cert`
	macaroon := `\\server\share\macaroons\readonly.macaroon`
	t.Setenv("CERT_PATH", cert)
	t.Setenv("MACAROON_PATH", macaroon)
	name, err := defaultConfigFile(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(name)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Network.Cert != cert || cfg.Network.Macaroon != macaroon || cfg.Logger.Dest != NewDefault().Logger.Dest {
		t.Fatalf("generated paths changed: cert %q, macaroon %q, log %q", cfg.Network.Cert, cfg.Network.Macaroon, cfg.Logger.Dest)
	}
}

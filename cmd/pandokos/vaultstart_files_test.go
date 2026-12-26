package main

import (
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/egress"
)

// The provider reads the files of its login itself, so it is told what the installation refuses.
func TestKeyProviderRefusesFilesOpenToOthers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not checked on Windows")
	}
	path := filepath.Join(t.TempDir(), "login")
	if err := os.WriteFile(path, []byte("synthetic\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	guard, err := egress.New(egress.Options{ConnectTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Security.StrictSecretFiles = true
	cfg.Vault.KEK.Provider = "transit"
	tr := &cfg.Vault.KEK.Transit
	tr.Address, tr.Mount, tr.KeyName = "http://127.0.0.1:1", "transit", "pandokos"
	tr.URL = &url.URL{Scheme: "http", Host: "127.0.0.1:1"}
	tr.Auth.Method, tr.Auth.TokenFile = "token", path
	kp, err := buildKeyProviders(cfg, guard, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := kp.Transit.Start(t.Context()); err == nil || err.Error() != "vault: key service: lookup: open_to_others" {
		t.Errorf("Start = %v", err)
	}
}

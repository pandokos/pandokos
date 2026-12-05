package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRunWritesTheAuthorityAndTheClients(t *testing.T) {
	dir := t.TempDir()
	if err := run(dir, "one", []string{"bound-a", "bound-b"}, time.Hour); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{"one-ca.pem": 0o644, "bound-a.pem": 0o600, "bound-a.key": 0o600, "bound-b.pem": 0o600, "bound-b.key": 0o600} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != mode {
			t.Errorf("%s has mode %o, want %o", name, fi.Mode().Perm(), mode)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "one-ca.key")); err == nil {
		t.Error("the key of the authority was written")
	}
}

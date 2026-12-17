package move_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pandokos/pandokos/internal/config"
)

// config is the configuration of the cell, as the commands load it.
func (c *cell) config(t *testing.T) *config.Config {
	t.Helper()
	cfg, _, err := config.Load(config.Source{File: c.w.ConfigFile(), Environ: c.w.Env(), Purpose: config.PurposeServe})
	if err != nil {
		t.Fatalf("the cell's configuration: %v", err)
	}
	return cfg
}

func bundleBytes(files map[string]string) [][]byte {
	var out [][]byte
	for _, b := range files {
		out = append(out, []byte(b))
	}
	return out
}

func copyDir(t *testing.T, from string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), "bundle")
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return to
}

// holds is the number of rows any table of the destination holds for the tenant.

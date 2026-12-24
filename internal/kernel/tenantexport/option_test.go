package tenantexport_test

// The kinds that are written only on request: T-2078.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

var vaultFiles = []string{"pseudonymization_settings.json", "pseudonymization_scopes.ndjson", "pseudonymization_values.ndjson"}

func exportWith(t *testing.T, f *fakeAPI, c *adminapi.Client, dir string, with ...string) (tenantexport.Manifest, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return tenantexport.Write(ctx, c, tenantID, dir, tenantexport.Options{Now: func() time.Time { return fixedNow },
		UsageFrom: fixedNow.AddDate(0, 0, -1), Kinds: allKinds(), With: with})
}

func TestKindsOnRequest(t *testing.T) {
	t.Parallel()
	t.Run("without the option they are not written and not asked", func(t *testing.T) {
		t.Parallel()
		f := newFakeAPI(t)
		dir := filepath.Join(t.TempDir(), "export")
		m, err := exportWith(t, f, f.client(), dir, "another")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range vaultFiles {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				t.Errorf("%s is written", name)
			}
			if slices.ContainsFunc(m.Files, func(x tenantexport.ManifestFile) bool { return x.Name == name }) {
				t.Errorf("the manifest lists %s", name)
			}
		}
		if n := f.countRequests("pseudonymization/values") + f.countRequests("pseudonymization/scopes") + f.countRequests("pseudonymization/settings"); n != 0 {
			t.Errorf("%d requests for the vault", n)
		}
	})
	t.Run("with the option they are written, for their owner alone", func(t *testing.T) {
		t.Parallel()
		f := newFakeAPI(t)
		dir := filepath.Join(t.TempDir(), "export")
		m, err := exportWith(t, f, f.client(), dir, "vault")
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range vaultFiles {
			st, err := os.Stat(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if st.Mode().Perm() != 0o600 {
				t.Errorf("%s has mode %v", name, st.Mode().Perm())
			}
			if !slices.ContainsFunc(m.Files, func(x tenantexport.ManifestFile) bool { return x.Name == name }) {
				t.Errorf("the manifest does not list %s", name)
			}
		}
		if got := lines(t, filepath.Join(dir, "pseudonymization_values.ndjson")); strings.Join(got, "\n") != strings.Join(f.items["exportVaultValues"], "\n") {
			t.Errorf("the values are %v", got)
		}
		if got := lines(t, filepath.Join(dir, "pseudonymization_settings.json")); len(got) != 1 {
			t.Errorf("%d lines of settings", len(got))
		}
	})
	t.Run("a stream that breaks leaves no manifest", func(t *testing.T) {
		t.Parallel()
		f := newFakeAPI(t)
		f.cut["exportVaultValues"] = 2
		dir := filepath.Join(t.TempDir(), "export")
		if _, err := exportWith(t, f, f.client(), dir, "vault"); err == nil {
			t.Fatal("the export ends well")
		}
		if _, err := os.Stat(dir); err == nil {
			t.Error("the directory of the export exists")
		}
		if _, err := os.Stat(filepath.Join(dir+".partial", "manifest.json")); err == nil {
			t.Error("a manifest was written")
		}
		st, err := os.Stat(filepath.Join(dir+".partial", "pseudonymization_values.ndjson"))
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("the file of the broken stream: %v", err)
		}
	})
	t.Run("the values may take longer than the time of one request", func(t *testing.T) {
		t.Parallel()
		f := newFakeAPI(t)
		f.pause = 600 * time.Millisecond
		c := f.client()
		c.HTTP = &http.Client{Timeout: 300 * time.Millisecond, Transport: f.srv.Client().Transport}
		if _, err := exportWith(t, f, c, filepath.Join(t.TempDir(), "export"), "vault"); err != nil {
			t.Fatal(err)
		}
		if c.HTTP.Timeout != 300*time.Millisecond {
			t.Error("the client of the caller was changed")
		}
	})
}

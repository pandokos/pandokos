package tenantexport_test

// The kinds that are written only on request: T-2078.

import (
	"context"
	"encoding/json"
	"fmt"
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

func exportWith(t *testing.T, _ *fakeAPI, c *adminapi.Client, dir string, with ...string) (tenantexport.Manifest, error) {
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
		// The fake gives the same lines to each request, one for each page of its scopes.
		if got := lines(t, filepath.Join(dir, "pseudonymization_values.ndjson")); len(f.asked) != 3 ||
			!slices.Equal(got, slices.Repeat(f.items["exportVaultValues"], 3)) {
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
	t.Run("the values are asked by at most 100 scopes of the list at a time", func(t *testing.T) {
		t.Parallel()
		f := newFakeAPI(t)
		f.honor = true
		f.items["listScopes"] = nil
		var want []string
		for i := range 250 {
			name := fmt.Sprintf("scope-%03d", i)
			want = append(want, name)
			f.items["listScopes"] = append(f.items["listScopes"], fmt.Sprintf(`{"id":"%d","name":%q}`, i, name))
		}
		// A scope that was erased whole has no name and is not asked.
		f.items["listScopes"] = append(f.items["listScopes"], `{"id":"erased"}`)
		dir := filepath.Join(t.TempDir(), "export")
		if _, err := exportWith(t, f, f.client(), dir, "vault"); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, body := range f.asked {
			var in adminapi.VaultValuesRequest
			if err := json.Unmarshal([]byte(body), &in); err != nil {
				t.Fatal(err)
			}
			if len(in.Scopes) == 0 || len(in.Scopes) > 100 {
				t.Errorf("a request of %d scopes", len(in.Scopes))
			}
			got = append(got, in.Scopes...)
		}
		if len(f.asked) != 3 || !slices.Equal(got, want) {
			t.Errorf("%d requests for %d scopes", len(f.asked), len(got))
		}
		if n := len(lines(t, filepath.Join(dir, "pseudonymization_values.ndjson"))); n != 3*len(f.items["exportVaultValues"]) {
			t.Errorf("%d lines of values", n)
		}
	})
	t.Run("a tenant with no scope is still asked once, so that the permission is checked", func(t *testing.T) {
		t.Parallel()
		f := newFakeAPI(t)
		f.items["listScopes"] = nil
		f.forbid["exportVaultValues"] = "403"
		_, err := exportWith(t, f, f.client(), filepath.Join(t.TempDir(), "export"), "vault")
		if err == nil || !strings.Contains(err.Error(), "pseudonymization:export") {
			t.Errorf("the export: %v", err)
		}
	})
}

// A stream that goes silent ends, however long the whole of it may take.
func TestCopyStreamIdleLimit(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, pause, idle time.Duration, open func(context.Context, *adminapi.Client) (*adminapi.StreamBody, error)) error {
		t.Helper()
		f := newFakeAPI(t)
		f.pause = pause
		kind := tenantexport.Kind{Name: "quiet", File: "quiet.ndjson", Def: "quiet", Order: 1000, Stream: "exportVaultValues",
			Write: func(ctx context.Context, c *adminapi.Client, _ string, w *tenantexport.File, _ *tenantexport.Manifest, _ tenantexport.Window) error {
				return tenantexport.CopyStream(ctx, w, "exportVaultValues", idle, func(ctx context.Context) (*adminapi.StreamBody, error) {
					return open(ctx, c)
				})
			}}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := tenantexport.Write(ctx, f.client(), tenantID, filepath.Join(t.TempDir(), "export"),
			tenantexport.Options{Kinds: append(always(), kind), UsageFrom: time.Now().Add(-time.Hour)})
		return err
	}
	values := func(ctx context.Context, c *adminapi.Client) (*adminapi.StreamBody, error) {
		return c.ExportVaultValues(ctx, adminapi.ExportVaultValuesInput{Tenant: tenantID})
	}
	t.Run("lines that keep coming", func(t *testing.T) {
		t.Parallel()
		// Three lines, two pauses: longer in all than the limit, never silent for as long.
		if err := run(t, 300*time.Millisecond, 500*time.Millisecond, values); err != nil {
			t.Error(err)
		}
	})
	t.Run("silence between two lines", func(t *testing.T) {
		t.Parallel()
		err := run(t, 2*time.Second, 200*time.Millisecond, values)
		if err == nil || !strings.Contains(err.Error(), "nothing was received for") {
			t.Errorf("the export: %v", err)
		}
	})
	t.Run("no answer at all", func(t *testing.T) {
		t.Parallel()
		err := run(t, 0, 200*time.Millisecond, func(ctx context.Context, _ *adminapi.Client) (*adminapi.StreamBody, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
		if err == nil || !strings.Contains(err.Error(), "nothing was received for") {
			t.Errorf("the export: %v", err)
		}
	})
}

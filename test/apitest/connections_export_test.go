package apitest_test

// The connections and the records of calls in a tenant export (sprint 15.4, section 5.1): T-1841.

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/test/apitest"
)

func TestTenantExportOfConnections(t *testing.T) {
	t.Parallel()
	api := apitest.New(t)
	api.DB.CompleteUpgrade(t)
	tn, key := api.Tenant(t, apitest.UniqueName("export"))
	base := "/v1/tenants/" + tn.ID
	post := func(method, path string, body any) {
		t.Helper()
		if r := api.Do(t, method, base+path, key, body, nil); r.Status >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, r.Status, r.Body)
		}
	}
	const value = "a-value-of-the-export-of-connections"
	post("POST", "/connections", map[string]any{"name": "static", "base_url": "https://api.example.test", "scheme": map[string]any{"type": "bearer"}})
	post("PUT", "/connections/static/credential", map[string]any{"secret": value})
	post("POST", "/connections", map[string]any{"name": "machine", "base_url": "https://api.example.test", "scheme": map[string]any{
		"type": "oauth2_client_credentials", "token_url": "https://auth.example.test/token", "client_id": "client-1", "scopes": []string{"read"}}})
	post("PUT", "/connections/machine/credential", map[string]any{"secret": value})
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	super := api.Super(t)
	if _, err := super.Exec(ctx, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, key_version, access_id, access_sealed, access_obtained_at, access_expires_at)
		SELECT tenant_id, id, settings_version, 1, pandokos.uuid_v7(), decode(repeat('5a', 61), 'hex'), now(), now() + interval '1 hour'
		FROM pandokos.connection WHERE tenant_id = $1::uuid AND name = 'machine'`, tn.ID); err != nil {
		t.Fatal(err)
	}
	const records = 230 // more than a page
	if _, err := super.Exec(ctx, `INSERT INTO pandokos.connection_call (tenant_id, started_at, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
		SELECT $1::uuid, now() - make_interval(secs => n), lpad(n::text, 32, '0'), pandokos.uuid_v7(), 'static', 'account', 'caller', 'key-1', 'GET' FROM generate_series(1, $2::int) n`,
		tn.ID, records); err != nil {
		t.Fatal(err)
	}

	kinds := slices.Clone(tenantexport.Kinds)
	for _, m := range composition.Declared() {
		kinds = append(kinds, m.ExportKinds()...)
	}
	export := func(key, dir string) (tenantexport.Manifest, error) {
		return tenantexport.Write(ctx, api.Client(key), tn.ID, dir, tenantexport.Options{PandokosVersion: "test", Kinds: kinds})
	}
	dir := filepath.Join(t.TempDir(), "export")
	manifest, err := export(key, dir)
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) (lines []string) {
		t.Helper()
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		s := bufio.NewScanner(f)
		for s.Scan() {
			lines = append(lines, s.Text())
		}
		return lines
	}
	connections, calls := read("connections.ndjson"), read("connection_calls.ndjson")
	text := strings.Join(connections, "\n")
	if len(connections) != 2 || len(calls) != records {
		t.Errorf("%d connections and %d records, want 2 and %d", len(connections), len(calls), records)
	}
	for _, member := range []string{`"credential":{`, `"grant":{`, `"name":"static"`, `"name":"machine"`} {
		if !strings.Contains(text, member) {
			t.Errorf("no %s in the connections", member)
		}
	}
	counts := map[string]string{}
	for _, f := range manifest.Files {
		counts[f.Name] = strconv.FormatInt(f.Records, 10)
	}
	if counts["connections.ndjson"] != "2" || counts["connection_calls.ndjson"] != strconv.Itoa(records) {
		t.Errorf("the manifest counts %v", counts)
	}

	stored := api.DB.StoredBytes(t, "connection_credential", "connection_grant", "tenant_data_key")
	if len(stored) == 0 {
		t.Fatal("no stored value to search for")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		content, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(content), value) {
			t.Errorf("%s holds the value", e.Name())
		}
		for i, s := range stored {
			if strings.Contains(string(content), s) {
				t.Errorf("%s holds a stored value (%d)", e.Name(), i)
			}
		}
	}

	// A caller that reads everything of the tenant but the records of calls gets no export.
	var reads []string
	for _, p := range authz.Catalogue() {
		if p.Scope == authz.ScopeTenant && (strings.HasSuffix(p.Name, ":read") || p.Name == authz.IdentityRead) && p.Name != "connection_call:read" {
			reads = append(reads, p.Name)
		}
	}
	post("POST", "/roles", map[string]any{"name": "reader-without-records", "permissions": reads})
	other := api.AsRole(t, tn.ID, "reader-without-records").Key
	refusedDir := filepath.Join(t.TempDir(), "refused")
	if _, err := export(other, refusedDir); err == nil || !strings.Contains(err.Error(), "connection") {
		t.Errorf("without connection_call:read: %v", err)
	}
	if _, err := os.Lstat(refusedDir); err == nil {
		t.Error("the refused export left its directory")
	}
}

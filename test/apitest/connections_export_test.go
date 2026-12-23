package apitest_test

// The connections and the records of calls in a tenant export (sprint 15.4, section 5.1): T-1841.

import (
	"bufio"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker"
	"github.com/pandokos/pandokos/test/apitest"
)

func TestTenantExportOfConnections(t *testing.T) {
	t.Parallel()
	api := apitest.NewPeople(t, apitest.PeopleConfig{Admin: apitest.WithBroker(credentialbroker.Options{RedirectURI: "https://broker.example.test/-/oauth/callback"})})
	api.DB.CompleteUpgrade(t)
	org := api.Organization(t, apitest.UniqueName("export"), 10)
	tid, key := org.Tenant(t, apitest.UniqueName("export"))
	base := "/v1/tenants/" + tid
	post := func(method, path string, body any) {
		t.Helper()
		if r := api.Do(t, method, base+path, key, body, nil); r.Status >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, r.Status, r.Body)
		}
	}
	// One canary for each credential a connection can hold.
	var canaries []string
	canary := func(of string) string {
		v := "a-canary-of-the-export-" + of
		canaries = append(canaries, v)
		return v
	}
	for name, scheme := range map[string]map[string]any{
		"static": {"type": "bearer"},
		"header": {"type": "api_key_header", "header_name": "x-api-key"},
		"basic":  {"type": "basic", "username": "alice"},
		"machine": {"type": "oauth2_client_credentials", "token_url": "https://auth.example.test/token", "client_id": "client-1",
			"scopes": []string{"read"}},
	} {
		value := canary(name)
		post("POST", "/connections", map[string]any{"name": name, "base_url": "https://api.example.test", "scheme": scheme})
		post("PUT", "/connections/"+name+"/credential", map[string]any{"secret": value})
		if name == "basic" {
			canaries = append(canaries, base64.StdEncoding.EncodeToString([]byte("alice:"+value)))
		}
	}
	if r := org.Do(t, "PUT", "/oauth-applications/app", map[string]any{"base_url": "https://api.example.test/v1",
		"authorization_url": "https://auth.example.test/authorize", "token_url": "https://auth.example.test/token",
		"revocation_url": "https://auth.example.test/revoke", "client_id": "client-1", "client_secret": canary("application"),
		"scopes": []string{"read"}, "enabled": true}, nil); r.Status >= 300 {
		t.Fatalf("the application: %d %s", r.Status, r.Body)
	}
	for _, name := range []string{"consented", "started", "revoked"} {
		post("POST", "/connections", map[string]any{"name": name, "scheme": map[string]any{"type": "oauth2_authorization_code", "application": "app"}})
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	super := api.Super(t)
	// The tokens of the three connections that hold one, sealed as the gateway seals them.
	domain, err := vault.NewDomain("credential-broker", "connection-credentials")
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := vault.NewSealer(api.Keyring, domain)
	if err != nil {
		t.Fatal(err)
	}
	id, err := tenant.ParseID(tid)
	if err != nil {
		t.Fatal(err)
	}
	seal := func(value string) (record string, sealed vault.Sealed) {
		t.Helper()
		if err := super.QueryRow(ctx, `SELECT pandokos.uuid_v7()::text`).Scan(&record); err != nil {
			t.Fatal(err)
		}
		if err := api.Admin.WithTenant(ctx, id, func(ctx context.Context, tx store.Tx) (err error) {
			sealed, err = sealer.Seal(ctx, tx, id, record, secret.New(value))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return record, sealed
	}
	for _, name := range []string{"machine", "consented", "revoked"} {
		accessID, access := seal(canary("access-token-" + name))
		refreshID, refresh := seal(canary("refresh-token-" + name))
		if name == "machine" { // the client-credentials grant has no refresh token
			if _, err := super.Exec(ctx, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, key_version, access_id, access_sealed, access_obtained_at, access_expires_at)
				SELECT tenant_id, id, settings_version, $3, $4::uuid, $5, now(), now() + interval '1 hour'
				FROM pandokos.connection WHERE tenant_id = $1::uuid AND name = $2`, tid, name, access.KeyVersion, accessID, access.Secret); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if _, err := super.Exec(ctx, `INSERT INTO pandokos.connection_grant (tenant_id, connection_id, settings_version, application_version, key_version,
			refresh_id, refresh_sealed, access_id, access_sealed, access_obtained_at, access_expires_at, consented_at)
			SELECT c.tenant_id, c.id, c.settings_version, a.version, $3, $4::uuid, $5, $6::uuid, $7, now(), now() + interval '1 hour', now()
			FROM pandokos.connection c JOIN pandokos.organization_oauth_application a ON a.id = c.application_id
			WHERE c.tenant_id = $1::uuid AND c.name = $2`, tid, name, access.KeyVersion, refreshID, refresh.Secret, accessID, access.Secret); err != nil {
			t.Fatal(err)
		}
	}
	post("POST", "/connections/started/consent", nil)
	post("DELETE", "/connections/revoked/consent", nil) // after the start, which drops the queued revocations of the application
	const records = 230                                 // more than a page
	if _, err := super.Exec(ctx, `INSERT INTO pandokos.connection_call (tenant_id, started_at, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
		SELECT $1::uuid, now() - make_interval(secs => n), lpad(n::text, 32, '0'), pandokos.uuid_v7(), 'static', 'account', 'caller', 'key-1', 'GET' FROM generate_series(1, $2::int) n`,
		tid, records); err != nil {
		t.Fatal(err)
	}
	sealedTables := []string{"connection_credential", "connection_grant", "connection_consent", "connection_revocation"}
	for _, table := range sealedTables {
		var n int
		if err := super.QueryRow(ctx, `SELECT count(*)::int FROM pandokos.`+table).Scan(&n); err != nil || n == 0 {
			t.Fatalf("%s holds nothing to search for: %v", table, err)
		}
	}

	kinds := slices.Clone(tenantexport.Kinds)
	for _, m := range composition.Declared() {
		kinds = append(kinds, m.ExportKinds()...)
	}
	export := func(key, dir string) (tenantexport.Manifest, error) {
		return tenantexport.Write(ctx, api.Client(key), tid, dir, tenantexport.Options{PandokosVersion: "test", Kinds: kinds})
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
	if len(connections) != 7 || len(calls) != records {
		t.Errorf("%d connections and %d records, want 7 and %d", len(connections), len(calls), records)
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
	if counts["connections.ndjson"] != "7" || counts["connection_calls.ndjson"] != strconv.Itoa(records) {
		t.Errorf("the manifest counts %v", counts)
	}

	stored := api.DB.StoredBytes(t, append(sealedTables, "organization_oauth_application", "tenant_data_key")...)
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
		for _, c := range canaries {
			if strings.Contains(string(content), c) {
				t.Errorf("%s holds the canary %s", e.Name(), c)
			}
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
	other := api.AsRole(t, tid, "reader-without-records").Key
	refusedDir := filepath.Join(t.TempDir(), "refused")
	if _, err := export(other, refusedDir); err == nil || !strings.Contains(err.Error(), "connection") {
		t.Errorf("without connection_call:read: %v", err)
	}
	if _, err := os.Lstat(refusedDir); err == nil {
		t.Error("the refused export left its directory")
	}
}

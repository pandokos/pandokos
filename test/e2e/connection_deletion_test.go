package e2e

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	connectiondomain "github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// TestDeletionOfATenantWithConnections is T-1859: a tenant with a connection of every type, what the broker
// obtained for them, a consent that waits, a revocation in its queue and more records of calls than one batch is
// deleted by the binary; no row of the module and no data key stays, the record completes, the other tenant of the
// organization still calls, and the application is unchanged.
func TestDeletionOfATenantWithConnections(t *testing.T) {
	t.Parallel()
	const origin = "https://broker.example.test"
	idp := fakeidp.Start(t, fakeidp.Options{})
	idp.RegisterRedirectURI(origin + "/-/oauth/callback")
	ca, err := testcert.NewCA(2 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cert, key, err := ca.Issue([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "external") }))
	api.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	api.StartTLS()
	t.Cleanup(api.Close)
	apiURL := strings.Replace(api.URL, "127.0.0.1", "localhost", 1) // the proxy dials the name
	idpCA, err := os.ReadFile(idp.CAFile())
	if err != nil {
		t.Fatal(err)
	}
	authorities := append(idpCA, ca.CertPEM()...)
	caFile := testutil.WriteSecret(t, "upstream.pem", string(authorities))
	proxy, _ := testutil.ConnectProxy(t)
	p := startBinary(t, opts{level: "info", gracePeriod: "0s", deletionInterval: "10s", env: append(instance.BrokerEnv(),
		"PANDOKOS_CREDENTIAL_BROKER_OAUTH_PUBLIC_ORIGIN="+origin, "PANDOKOS_UPSTREAM_PROXY_URL="+proxy.String(), "PANDOKOS_UPSTREAM_TLS_CA_FILE="+caFile)})
	p.db.CompleteUpgrade(t)
	boot := p.bootstrap(t)
	doomed, doomedAdmin := p.newTenant(t, boot, "doomed")
	org, orgKey := orgOf(t, doomed)
	otherAdmin := filepath.Join(t.TempDir(), "other.key")
	out := p.mustCLI(t, orgKey, "tenant", "create", "--organization", org, "--admin-key-out", otherAdmin, "bystander")
	found := reID.FindStringSubmatch(out)
	if found == nil {
		t.Fatalf("no tenant ID in %s", out)
	}
	other := found[1]

	const value = "synthetic-deletion-connection-7a20"
	valueFile := testutil.WriteSecret(t, "value", value)
	clientFile := testutil.WriteSecret(t, "client", idp.ClientSecret())
	p.mustCLI(t, orgKey, "organization", "oauth-application", "set", "--base-url", apiURL, "--authorization-url", idp.AuthorizeURL(),
		"--token-url", idp.TokenURL(), "--revocation-url", idp.RevocationURL(), "--client-id", idp.ClientID(), "--scope", "read",
		"--client-secret-file", clientFile, org, "crm-app")
	connection := func(tenantID, admin, name, credential string, flags ...string) {
		t.Helper()
		p.mustCLI(t, admin, append(append([]string{"connection", "create", "--tenant", tenantID, "--all-service-accounts"}, flags...), name)...)
		if credential != "" {
			p.mustCLI(t, admin, "connection", "set-credential", "--tenant", tenantID, "--secret-file", credential, name)
		}
	}
	caller := func(tenantID, admin string) string {
		t.Helper()
		created := cliJSON(t, p, admin, "service-account", "create", "--tenant", tenantID, "--role", "connection-user", "adapter")
		account, _ := created["id"].(string)
		keyFile := filepath.Join(t.TempDir(), "adapter.key")
		p.mustCLI(t, admin, "key", "create", "--tenant", tenantID, "--service-account", account, "--key-out", keyFile)
		return readKeyFile(t, keyFile)
	}
	call := func(key, name string) int {
		t.Helper()
		status, _ := exchangeWith(t, p.client, http.MethodGet, p.url("/-/connections/"+name+"/x"), authHeader(key), nil)
		return status
	}
	doomedKey := caller(doomed, doomedAdmin) // the service account "adapter", which the static connection names
	p.mustCLI(t, doomedAdmin, "connection", "create", "--tenant", doomed, "--service-account", "adapter", "--base-url", apiURL, "--scheme", "bearer", "static")
	p.mustCLI(t, doomedAdmin, "connection", "set-credential", "--tenant", doomed, "--secret-file", valueFile, "static")
	connection(doomed, doomedAdmin, "machine", clientFile, "--base-url", apiURL, "--scheme", "oauth2_client_credentials",
		"--token-url", idp.TokenURL(), "--client-id", idp.ClientID(), "--scope", "read")
	connection(doomed, doomedAdmin, "person", "", "--scheme", "oauth2_authorization_code", "--application", "crm-app")
	connection(doomed, doomedAdmin, "waiting", "", "--scheme", "oauth2_authorization_code", "--application", "crm-app")
	connection(other, otherAdmin, "static", valueFile, "--base-url", apiURL, "--scheme", "bearer")
	otherKey := caller(other, otherAdmin)

	// The consent of the person.
	address, _ := cliJSON(t, p, doomedAdmin, "connection", "consent", "--tenant", doomed, "person")["authorization_url"].(string)
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(authorities)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	browser := &http.Client{Transport: transport, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	idp.SignInAs("person")
	r, err := browser.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	back, err := url.Parse(r.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(back.String(), origin+"/-/oauth/callback?") {
		t.Fatalf("the provider answered %d %q, %v", r.StatusCode, r.Header.Get("Location"), err)
	}
	if status, text := exchangeWith(t, p.client, http.MethodGet, p.url(back.RequestURI()), nil, nil); status != http.StatusOK || !strings.Contains(text, `"connected"`) {
		t.Fatalf("the return: %d\n%s", status, text)
	}
	for _, name := range []string{"static", "machine", "person"} {
		if status := call(doomedKey, name); status != http.StatusOK {
			t.Fatalf("%s before the deletion: %d", name, status)
		}
	}
	p.mustCLI(t, doomedAdmin, "connection", "consent", "--tenant", doomed, "waiting")
	p.db.Tamper(t, `INSERT INTO pandokos.connection_revocation (tenant_id, id, connection_id, connection_name, application_id, application_version, key_version, token_id, token_sealed, refresh, next_at)
		SELECT c.tenant_id, pandokos.uuid_v7(), c.id, c.name, c.application_id, 1, 1, pandokos.uuid_v7(), decode(repeat('00', 61), 'hex'), true, now() + interval '1 day'
		FROM pandokos.connection c WHERE c.tenant_id = $1::uuid AND c.name = 'person'`, doomed)
	// More records than one batch of the erasure takes.
	p.db.Tamper(t, `INSERT INTO pandokos.connection_call (tenant_id, request_id, connection_id, connection_name, actor_id, actor_name, key_id, method)
		SELECT $1::uuid, lpad(n::text, 32, '0'), pandokos.uuid_v7(), 'static', 'account', 'caller', 'key-1', 'GET' FROM generate_series(1, 5500) n`, doomed)
	tables := []string{"connection", "connection_call", "connection_consent", "connection_credential", "connection_grant", "connection_revocation", "connection_service_account"}
	rows := func(table, tenantID string) int {
		return p.db.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, tenantID)
	}
	for _, table := range tables {
		if rows(table, doomed) == 0 {
			t.Fatalf("no row of %s before the deletion", table)
		}
	}
	application := func() map[string]any {
		t.Helper()
		return cliJSON(t, p, orgKey, "organization", "oauth-application", "get", org, "crm-app")
	}
	before := application()

	// The tenant exports its records before it asks.
	export := filepath.Join(t.TempDir(), "export")
	p.mustCLI(t, doomedAdmin, "tenant-export", "--tenant", doomed, "--out", export)
	records, err := os.ReadFile(filepath.Join(export, "connection_calls.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(records), "\n"); n != 5503 {
		t.Errorf("%d records exported, want 5503", n)
	}
	// A copy of the sealed credential of the static connection, as somebody who read the database would hold it. It
	// opens now, and must not once the tenant's data key is gone.
	var record string
	var keyVersion int
	var sealed []byte
	if err := p.db.Super(t).QueryRow(t.Context(), `SELECT k.id::text, k.key_version, k.sealed FROM pandokos.connection_credential k
		JOIN pandokos.connection c ON c.tenant_id = k.tenant_id AND c.id = k.connection_id
		WHERE k.tenant_id = $1::uuid AND c.name = 'static'`, doomed).Scan(&record, &keyVersion, &sealed); err != nil {
		t.Fatal(err)
	}
	unseal := func() (string, error) {
		db := p.db.Open(t, store.RoleGateway)
		// The tenant is in an organization: its data key is wrapped with the organization's key, which the keyring reads.
		keys, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, p.db), DB: db})
		if err != nil {
			t.Fatal(err)
		}
		u, err := vault.NewUnsealer(vault.UnsealerOptions{DB: db, Keyring: keys,
			Logger: slog.New(slog.DiscardHandler), DataKeyTTL: time.Minute, Domain: connectiondomain.CredentialDomain()})
		if err != nil {
			t.Fatal(err)
		}
		tid, err := tenant.ParseID(doomed)
		if err != nil {
			t.Fatal(err)
		}
		v, err := u.Unseal(t.Context(), tid, record, int32(keyVersion), sealed) //nolint:gosec // a version is small
		if err != nil {
			return "", err
		}
		return v.Reveal(), nil
	}
	if got, err := unseal(); err != nil || got != value {
		t.Fatalf("the copied credential before the deletion: %v", err)
	}
	name := cliJSON(t, p, boot, "tenant", "get", doomed)["name"].(string)
	p.mustCLI(t, boot, "tenant", "delete", doomed, "--reason", "end of contract", "--confirm-name", name)
	id, err := tenant.ParseID(doomed)
	if err != nil {
		t.Fatal(err)
	}
	waitDeleted(t, p.db, id)

	for _, table := range append(tables, "tenant_data_key") {
		if n := rows(table, doomed); n != 0 {
			t.Errorf("%d rows of %s stay after the deletion", n, table)
		}
	}
	if _, err := unseal(); err == nil {
		t.Error("the copied credential still opens after the deletion")
	}
	d := cliJSON(t, p, boot, "tenant", "deletion", "get", doomed)
	if d["state"] != "completed" || d["step"] != "done" {
		t.Errorf("tenant deletion get: %v", d)
	}
	if verified := p.mustCLI(t, boot, "tenant", "deletion", "verify", doomed); !regexp.MustCompile(`verified: record at seq \d+`).MatchString(verified) {
		t.Errorf("tenant deletion verify: %s", verified)
	}
	if status := call(doomedKey, "static"); status != http.StatusUnauthorized {
		t.Errorf("a call of the deleted tenant: %d, want 401", status)
	}
	if status := call(otherKey, "static"); status != http.StatusOK {
		t.Errorf("a call of the other tenant of the organization: %d", status)
	}
	after := application()
	for _, member := range []string{"version", "updated_at", "client_id", "base_url", "secret_updated_at"} {
		if before[member] != after[member] {
			t.Errorf("the application's %s changed with the deletion: %v, then %v", member, before[member], after[member])
		}
	}
	if code := p.stop(t); code != 0 {
		t.Fatalf("exit code %d", code)
	}
}

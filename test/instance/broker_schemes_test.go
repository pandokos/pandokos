package instance_test

// The broker's lifecycle and proofs at the binary (sprint 15.4): every static scheme against a service that enforces
// it (T-1852), administering is not calling (T-1853), the canaries through records, oversight, exports and the move
// (T-1861), and a stop and a revocation that reach the other instance (T-1863).

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/testutil"
)

// enforcer is an external API that answers 401 unless the request carries exactly the credential it expects.
type enforcer struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen []string // every request, as one text
}

func newEnforcer(t *testing.T, header, value string) *enforcer {
	t.Helper()
	e := &enforcer{}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		e.seen = append(e.seen, r.Method+" "+r.RequestURI+" "+headerText(r.Header))
		e.mu.Unlock()
		if got := r.Header.Values(header); len(got) != 1 || got[0] != value {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-Of-The-Service", "kept")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "the answer of the service")
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func headerText(h http.Header) string {
	var out strings.Builder
	for k, v := range h {
		out.WriteString(k + "=" + strings.Join(v, ",") + ";")
	}
	return out.String()
}

func TestBrokerStaticSchemesAreEnforced(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	for name, c := range map[string]struct {
		flags  []string
		header string
		sent   func(value string) string
	}{
		"header": {[]string{"--scheme", "api_key_header", "--header-name", "x-api-key"}, "X-Api-Key", func(v string) string { return v }},
		"bearer": {[]string{"--scheme", "bearer"}, "Authorization", func(v string) string { return "Bearer " + v }},
		"basic": {[]string{"--scheme", "basic", "--username", "alice"}, "Authorization",
			func(v string) string { return "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:"+v)) }},
	} {
		value := "enforced-" + name + "-" + random()
		b.inst.Canaries.Add(value)
		e := newEnforcer(t, c.header, c.sent(value))
		b.connection(o, name, value, append([]string{"--base-url", e.srv.URL, "--private", "--all-service-accounts"}, c.flags...)...)
		a := b.get("/-/connections/"+name+"/x", key)
		expect(t, name, a, 200, "")
		if a.body != "the answer of the service" || a.header.Get("X-Of-The-Service") != "kept" {
			t.Errorf("%s: the answer changed: %q %v", name, a.body, a.header)
		}
		// The same request with the caller's own key in the place of the credential.
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, e.srv.URL+"/x", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(c.header, c.sent(key))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: the service takes the caller's key: %d", name, resp.StatusCode)
		}
		e.mu.Lock()
		if len(e.seen) != 2 || strings.Contains(e.seen[0], key) || strings.Contains(e.seen[0], base64.StdEncoding.EncodeToString([]byte("alice:"+key))) {
			t.Errorf("%s: what the service received: %d requests", name, len(e.seen))
		}
		e.mu.Unlock()
	}
}

// T-1853: the service accounts of the platform and of an organization administer and never call, with a key and
// with a token.
func TestBrokerAdministratorsDoNotCall(t *testing.T) {
	t.Parallel()
	platformIDP := fakeidp.Start(t, fakeidp.Options{})
	b := newBench(t)
	o := b.organization("a")
	account, key := b.account(o, "adapter", "connection-user")
	_ = account
	value := "upstream-" + random()
	b.inst.Canaries.Add(value)
	b.connection(o, "crm", value, "--base-url", b.api.srv.URL, "--private", "--scheme", "bearer", "--all-service-accounts")

	keyOf := func(adminKey string, create []string, issue []string) (id, secret string) {
		t.Helper()
		id = b.id(b.cli(adminKey, create...))
		file := filepath.Join(t.TempDir(), "made.key")
		b.cli(adminKey, append(issue, id, "--key-out", file)...)
		return id, b.secretOf(file)
	}
	platformAccount, platformKey := keyOf(b.admin, []string{"platform-service-account", "create", "--role", "platform-admin", "robot"},
		[]string{"platform-key", "create", "--description", "robot", "--service-account"})
	orgAccount, orgKey := keyOf(o.orgKey, []string{"organization-service-account", "create", "--organization", o.name, "--role", "organization-admin", "robot"},
		[]string{"organization", "key", "create", "--organization", o.name, "--service-account"})

	both := append([]byte(nil), b.ca.CertPEM()...)
	for _, idp := range []*fakeidp.Server{b.idp, platformIDP} {
		ca, err := os.ReadFile(idp.CAFile())
		if err != nil {
			t.Fatal(err)
		}
		both = append(both, ca...)
	}
	authorities := writeFile(t, "issuers.pem", both)
	// The keys of both issuers are fetched from servers of different authorities.
	b.proc.Stop(t)
	b.proc = b.serve("PANDOKOS_UPSTREAM_TLS_CA_FILE=" + authorities)
	orgIssuer := b.id(b.cli(o.orgKey, "organization-issuer", "create", "--organization", o.name, "--name", "idp", "--issuer", b.idp.Issuer(),
		"--audience", audience, "--client-ca-file", authorities))
	b.cli(o.orgKey, "organization-subject-mapping", "create", "--organization", o.name, "--issuer", orgIssuer, "--subject", "organization-robot", "--service-account", orgAccount)
	platformIssuer := b.id(b.cli(b.admin, "platform-issuer", "create", "--name", "platform-idp", "--issuer", platformIDP.Issuer(), "--audience", audience,
		"--client-ca-file", authorities))
	b.cli(b.admin, "platform-subject-mapping", "create", "--issuer", platformIssuer, "--subject", "platform-robot", "--service-account", platformAccount)

	orgToken := b.idp.Sign("ES256", b.idp.Standard("organization-robot", audience, 10*time.Minute))
	platformToken := platformIDP.Sign("ES256", platformIDP.Standard("platform-robot", audience, 10*time.Minute))
	b.inst.Canaries.Add(orgToken)
	b.inst.Canaries.Add(platformToken)

	before := b.api.count()
	for who, presented := range map[string]string{
		"a platform key": b.secretOf(b.admin), "an organization key": b.secretOf(o.orgKey),
		"the key of a platform service account": platformKey, "the key of an organization service account": orgKey,
		"the token of a platform service account": platformToken, "the token of an organization service account": orgToken,
	} {
		expect(t, who, b.get("/-/connections/crm/a", presented), 401, "unauthenticated")
	}
	if b.api.count() != before {
		t.Error("a refused call reached the external API")
	}
	if n := b.db.Count(t, `SELECT count(*)::int FROM pandokos.connection_call`); n != 0 {
		t.Errorf("%d records of refused calls", n)
	}
	expect(t, "the program of the tenant", b.get("/-/connections/crm/a", key), 200, "")
}

// files are the contents of every file under dir, as one text.
func files(t *testing.T, dir string) string {
	t.Helper()
	var out strings.Builder
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		out.WriteString(path + "\n" + string(content) + "\n")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// T-1861: the canaries of a credential of each type are in nothing the records, the oversight, the export, the
// organization's document, the bundle of a move or the retention write.
func TestBrokerLifecycleCanary(t *testing.T) {
	t.Parallel()
	b := newConsentBench(t, "PANDOKOS_CREDENTIAL_BROKER_CALL_RECORD_RETENTION=24h")
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	var values []string
	canary := func(v string) string { b.inst.Canaries.Add(v); values = append(values, v); return v }
	for name, flags := range map[string][]string{
		"header": {"--scheme", "api_key_header", "--header-name", "x-api-key"},
		"bearer": {"--scheme", "bearer"},
		"basic":  {"--scheme", "basic", "--username", "alice"},
	} {
		value := canary("canary-" + name + "-" + random())
		if name == "basic" {
			canary(base64.StdEncoding.EncodeToString([]byte("alice:" + value)))
		}
		b.connection(o, name, value, append([]string{"--base-url", b.api.srv.URL, "--private", "--all-service-accounts"}, flags...)...)
		expect(t, name, b.get("/-/connections/"+name+"/x", key), 200, "")
	}
	b.application(o, "crm-app", b.idp.ClientID(), "read")
	b.idp.SetRotateRefresh(true)
	b.clientCredentials(o, "machine", b.idp.LoopbackTokenURL(), true, b.api.srv.URL, "read")
	b.connect(o, "person", "crm-app")
	b.consent(o, "person")
	for _, name := range []string{"machine", "person"} {
		expect(t, name, b.get("/-/connections/"+name+"/x", key), 200, "")
	}
	canary(b.idp.ClientSecret())
	for _, v := range append(b.idp.Issued(), b.idp.IssuedRefresh()...) {
		canary(v)
	}

	// The sealed bytes of every value stored now, before the revocations destroy them.
	sealedTables := []string{"connection_credential", "connection_grant", "connection_consent", "connection_revocation"}
	stored := b.db.StoredBytes(t, sealedTables...)
	if len(stored) == 0 {
		t.Fatal("no sealed value is stored")
	}

	outputs := map[string]string{}
	run := func(keyFile string, args ...string) {
		t.Helper()
		outputs[strings.Join(args, " ")] = b.cli(keyFile, args...)
	}
	export := filepath.Join(t.TempDir(), "export")
	run(o.admin, "tenant-export", "--tenant", o.tenant, "--out", export)
	outputs["the files of the tenant's export"] = files(t, export)
	for _, name := range []string{"connections.ndjson", "connection_calls.ndjson"} {
		if content, err := os.ReadFile(filepath.Join(export, name)); err != nil || len(content) == 0 {
			t.Errorf("the export has no %s: %v", name, err)
		}
	}
	run(o.admin, "connection", "calls", "--tenant", o.tenant, "-o", "json")
	run(o.orgKey, "export", "--organization", o.name)
	run(o.orgKey, "organization", "oauth-application", "connections", "--organization", o.name, "crm-app")
	for _, level := range []struct {
		key  string
		args []string
		name string
	}{
		{b.admin, []string{"tenant-connection"}, "header"},
		{o.orgKey, []string{"organization-connection", "--organization", o.name}, "bearer"},
	} {
		command := func(action string, rest ...string) {
			t.Helper()
			args := append([]string{level.args[0], action}, level.args[1:]...)
			run(level.key, append(append(args, "--tenant", o.tenant, "-o", "json"), rest...)...)
		}
		command("list")
		command("get", level.name)
		command("disable", "--reason", "canary", level.name)
		command("revoke", "--reason", "canary", level.name)
		command("revoke", "--reason", "canary", "person")
	}
	run(o.admin, "audit", "export", "--tenant", o.tenant)

	// The retention: records older than the key are removed by the pass of a start.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := b.db.Super(t).Exec(ctx, `UPDATE pandokos.connection_call SET started_at = now() - interval '48 hours'`); err != nil {
		t.Fatal(err)
	}
	b.proc.Stop(t)
	b.proc = b.serve(b.extra...)
	testutil.Eventually(t, 30*time.Second, "the retention", func() bool { return len(b.proc.Stdout.Find(t, "connection call retention applied")) > 0 })

	// The bundle of a move, of the organization suspended.
	var organizationID string
	b.db.QueryRow(t, `SELECT organization_id::text FROM pandokos.organization_tenant WHERE tenant_id = $1::uuid`, &organizationID, o.tenant)
	b.cli(b.admin, "tenant", "suspend", "--reason", "move", o.tenant)
	b.cli(b.admin, "organization", "suspend", "--reason", "move", o.name)
	if code := b.proc.Stop(t); code != 0 {
		t.Errorf("serve exited %d", code)
	}
	outputs["the log"] = b.proc.Stdout.String() + b.proc.Stderr.String()
	user, password := dbtest.TransferUser(t, b.db)
	bundle := filepath.Join(t.TempDir(), "bundle")
	code, out, errs := b.inst.Run(t, nil, "organization-move", "export", "--user", user, "--password-file", password, "--organization", organizationID, "--out", bundle)
	if code != 0 {
		t.Fatalf("organization-move export: %d\n%s%s", code, out, errs)
	}
	outputs["the outputs of the move"], outputs["the bundle"] = out+errs, files(t, bundle)

	for place, text := range outputs {
		// A sealed value is in the bundle, as it must be, and in no other output.
		if place != "the bundle" {
			for i, v := range stored {
				if strings.Contains(text, v) {
					t.Errorf("%s holds the stored sealed value %d", place, i)
				}
			}
		}
		for i, v := range values {
			// A sealed value is in the bundle, as it must be; no plaintext is, in any spelling.
			for _, form := range []string{v, hex.EncodeToString([]byte(v)), base64.StdEncoding.EncodeToString([]byte(v))} {
				if strings.Contains(text, form) {
					t.Errorf("%s holds the canary %d", place, i)
				}
			}
		}
		if strings.Contains(text, key) {
			t.Errorf("%s holds a Pandokos key", place)
		}
	}
}

// T-1863: a disable and a revocation by the platform reach a second instance, which never serves the cached value.
func TestBrokerOversightReachesEveryInstance(t *testing.T) {
	t.Parallel()
	b := newConsentBench(t, "PANDOKOS_CACHE_CREDENTIAL_TTL=60s")
	o := b.organization("a")
	_, key := b.account(o, "adapter", "connection-user")
	value := "upstream-" + random()
	b.inst.Canaries.Add(value)
	b.connection(o, "static", value, "--base-url", b.api.srv.URL, "--private", "--scheme", "bearer", "--all-service-accounts")
	b.application(o, "crm-app", b.idp.ClientID(), "read")
	b.connect(o, "person", "crm-app")
	b.consent(o, "person")
	second := b.serve(b.extra...)

	at := func(name string) answer {
		return b.call(second.Client, second, http.MethodGet, "/-/connections/"+name+"/x", key, "")
	}
	becomes := func(what, name string, status int, code string) {
		t.Helper()
		var a answer
		testutil.Eventually(t, 15*time.Second, what, func() bool {
			a = at(name)
			return a.status == status && a.header.Get("X-Pandokos-Error") == code
		})
	}
	for name, after := range map[string]string{"static": "no_credential", "person": "consent_required"} {
		expect(t, name+" at the second instance", at(name), 200, "")
		b.cli(b.admin, "tenant-connection", "disable", "--tenant", o.tenant, "--reason", "test", name)
		becomes("disabled", name, 409, "connection_disabled")
		b.cli(o.admin, "connection", "update", "--tenant", o.tenant, "--disabled=false", name)
		becomes("enabled again", name, 200, "")
		b.cli(b.admin, "tenant-connection", "revoke", "--tenant", o.tenant, "--reason", "test", name)
		becomes("revoked", name, 409, "connection_disabled")
		b.cli(o.admin, "connection", "update", "--tenant", o.tenant, "--disabled=false", name)
		becomes("enabled after the revocation", name, 409, after)
		for range 5 {
			if a := at(name); a.status == 200 {
				t.Errorf("%s: a revoked connection is served", name)
			}
		}
	}
}

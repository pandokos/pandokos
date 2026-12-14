//go:build idp

package idp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tenantid "github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// The settings of the rig of sprint 8.4 (step D2 of the plan): Keycloak asks for client certificates and binds
// the tokens of two clients. up.sh writes two client authorities and four client certificates with their keys into
// local/idp/clients/ (testclient: one-ca.pem and two-ca.pem; authority one: bound-a, bound-b, workload-x509;
// authority two: bound-x; each as NAME.pem and NAME.key) and local/idp/env carries the directory, the client IDs and
// the secret of the client workload-bound. Until the rig has them these tests skip, saying so; they never run
// against a rig that cannot bind. After step D2 a missing setting fails TestMain.
var boundSettings = []string{
	"PANDOKOS_TEST_IDP_CLIENTS_DIR",
	"PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_BOUND", "PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_BOUND",
	"PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_X509",
}

// needBinding skips the test, with the reason, while the rig of sprint 8.4 is not there.
func needBinding(t *testing.T) {
	t.Helper()
	for _, k := range boundSettings {
		if os.Getenv(k) == "" {
			t.Skipf("%s is not set: the rig of sprint 8.4 (Keycloak with client certificates, step D2) is not up; run \"make idp-up\" with it", k)
		}
	}
}

// authorityFile is the PEM file of the client authority of the rig ("one" or "two").
func authorityFile(name string) string {
	return filepath.Join(os.Getenv("PANDOKOS_TEST_IDP_CLIENTS_DIR"), name+"-ca.pem")
}

// clientCert is a client certificate of the rig, with its key and its thumbprint.
type clientCert struct {
	pair       tls.Certificate
	thumbprint string
}

func loadClient(t *testing.T, name string) *clientCert {
	t.Helper()
	dir := os.Getenv("PANDOKOS_TEST_IDP_CLIENTS_DIR")
	certFile, keyFile := filepath.Join(dir, name+".pem"), filepath.Join(dir, name+".key")
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatalf("the client certificate %s: %v", name, err)
	}
	pem, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := testcert.Thumbprint(pem)
	if err != nil {
		t.Fatal(err)
	}
	return &clientCert{pair: pair, thumbprint: tp}
}

// mtlsClient is an HTTP client that trusts the authority of the providers and presents cert (nil: none).
func mtlsClient(t *testing.T, roots *x509.CertPool, cert *clientCert) *http.Client {
	t.Helper()
	cfg := &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{cert.pair}
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{TLSClientConfig: cfg}}
}

func providerRoots(t *testing.T) *x509.CertPool {
	t.Helper()
	pem, err := os.ReadFile(caFile)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatalf("%s holds no certificate", caFile)
	}
	return pool
}

// keycloakBoundToken asks Keycloak for a token of the client by the client-credentials grant, over a connection
// that presents cert (nil: none). secret "" sends none (the client authenticates with its certificate).
func keycloakBoundToken(t *testing.T, client, secret string, cert *clientCert) string {
	t.Helper()
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {client}}
	if secret != "" {
		form.Set("client_secret", secret)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, env["PANDOKOS_TEST_IDP_KEYCLOAK_TOKEN_URL"], strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := mtlsClient(t, providerRoots(t), cert).Do(req)
	if err != nil {
		t.Fatalf("the token endpoint of Keycloak for %s: %v", client, err)
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || resp.StatusCode != 200 || out.AccessToken == "" {
		t.Fatalf("client %s did not get a token (status %d)", client, resp.StatusCode)
	}
	return out.AccessToken
}

// boundGateway is the binary with the inference listener over TLS and the key set, and the client that reaches it.
type boundGateway struct {
	*gw
	roots *x509.CertPool
}

func startBound(t *testing.T) *boundGateway {
	t.Helper()
	serverCA, serverCert, serverKey := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	g := start(t, nil, nil,
		"PANDOKOS_LISTENERS_INFERENCE_TLS_CERT_FILE="+serverCert, "PANDOKOS_LISTENERS_INFERENCE_TLS_KEY_FILE="+serverKey,
		"PANDOKOS_LISTENERS_INFERENCE_TLS_REQUEST_CLIENT_CERTIFICATE=true")
	g.upstream()
	pem, err := os.ReadFile(serverCA)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)
	return &boundGateway{gw: g, roots: roots}
}

// callWith sends a chat completion with the token over a connection that presents cert (nil: none).
func (g *boundGateway) callWith(token string, cert *clientCert) int {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	body := `{"model":"` + fakeprovider.ModelBasic + `","messages":[{"role":"user","content":"hello"}]}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+g.addr+chatPath, strings.NewReader(body))
	if err != nil {
		g.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := mtlsClient(g.t, g.roots, cert).Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// refusedFor reports whether the process logged an authentication failure with the reason, and the tenant's audit
// log holds a row of the failure with it.
func (g *boundGateway) refusedFor(tn tenant, reason string) bool {
	g.t.Helper()
	logged := false
	for _, l := range g.stdout.Find(g.t, "authentication failed") {
		logged = logged || l["reason"] == reason
	}
	id, err := parseTenant(tn.id)
	if err != nil {
		g.t.Fatal(err)
	}
	audited := false
	for _, r := range g.d.FailureRows(g.t, id) {
		audited = audited || r.Detail["reason"] == reason
	}
	return logged && audited
}

func parseTenant(s string) (tenantid.ID, error) { return tenantid.ParseID(s) }

// registerKeycloak registers Keycloak for the tenant's organization with the subject claim azp, the authorities of the files and
// the flag, and maps the clients (by client ID) to the tenant's service account.
func (g *boundGateway) registerKeycloak(tn tenant, name string, authorities []string, require bool, clients ...string) string {
	g.t.Helper()
	args := []string{"organization-issuer", "create", "--organization", tn.org, "--name", name, "--issuer", env["PANDOKOS_TEST_IDP_KEYCLOAK_ISSUER"],
		"--audience", keycloakAudience, "--subject-claim", "azp"}
	for _, f := range authorities {
		args = append(args, "--client-ca-file", f)
	}
	if require {
		args = append(args, "--require-certificate-binding")
	}
	reg := g.id(g.cli(g.organizationKey(tn.org), args...))
	for _, c := range clients {
		g.mapIdentity(tn, reg, c)
	}
	return reg
}

// TestKeycloakCertificateBoundToken is T-1363: workload-bound with bound-a gets a token with cnf.x5t#S256 equal to
// the thumbprint of the certificate, and a chat through Pandokos succeeds, with the registration's authority one
// and the flag set. The same token with bound-b (same authority) is refused. A token obtained with bound-x
// (authority two) and presented with bound-x is refused. The token without a certificate is refused.
// workload-x509 (tls_client_auth) is accepted with its certificate. Each refusal is a 401 with its reason in the
// log and in the audit row.
func TestKeycloakCertificateBoundToken(t *testing.T) {
	needBinding(t)
	g := startBound(t)
	tn := g.tenant("kc-bound")
	bound, x509Client := os.Getenv("PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_BOUND"), os.Getenv("PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_X509")
	// workload-a is mapped too: Keycloak never issues a token to a client that binds without a certificate
	// (invalid_request), so the unbound token of the last case below comes from a client that does not bind.
	g.registerKeycloak(tn, "keycloak-bound", []string{authorityFile("one")}, true, bound, x509Client, "workload-a")
	boundA, boundB, boundX, x509c := loadClient(t, "bound-a"), loadClient(t, "bound-b"), loadClient(t, "bound-x"), loadClient(t, "workload-x509")
	secret := os.Getenv("PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_BOUND")

	tok := keycloakBoundToken(t, bound, secret, boundA)
	_, claims := segments(t, tok)
	cnf, _ := claims["cnf"].(map[string]any)
	if cnf["x5t#S256"] != boundA.thumbprint {
		t.Fatalf("the token carries cnf %v, want x5t#S256 = the thumbprint of bound-a", cnf)
	}
	if s := g.callWith(tok, boundA); s != 200 {
		t.Fatalf("the bound token with its certificate: %d", s)
	}
	row := g.waitUsage(tn.id, 1)[0]
	wantToken(t, row, tn)
	if row["certificate_bound"] != true {
		t.Errorf("the usage record of the bound token: certificate_bound = %v", row["certificate_bound"])
	}

	for _, c := range []struct {
		name, reason string
		token        string
		cert         *clientCert
	}{
		{"the same token with another certificate of the same authority", "certificate_mismatch", tok, boundB},
		{"the same token without a certificate", "certificate_missing", tok, nil},
		{"a token of bound-x presented with bound-x (authority two)", "certificate_untrusted", keycloakBoundToken(t, bound, secret, boundX), boundX},
		{"an unbound token of the same issuer", "certificate_binding_required", keycloakToken(t, "PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_A", "PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_A"), boundA},
	} {
		if s := g.callWith(c.token, c.cert); s != 401 {
			t.Errorf("%s: %d, want 401", c.name, s)
			continue
		}
		testutil.Eventually(t, 5*time.Second, c.name+": the reason "+c.reason+" in the log and the audit row", func() bool { return g.refusedFor(tn, c.reason) })
	}

	// tls_client_auth: the client has no secret, it proves itself by its certificate, and the token is bound to it.
	xtok := keycloakBoundToken(t, x509Client, "", x509c)
	if _, cl := segments(t, xtok); func() any { m, _ := cl["cnf"].(map[string]any); return m["x5t#S256"] }() != x509c.thumbprint {
		t.Errorf("the token of workload-x509 is not bound to its certificate: %v", cl["cnf"])
	}
	if s := g.callWith(xtok, x509c); s != 200 {
		t.Errorf("a token of workload-x509 with its certificate: %d", s)
	}
}

// TestKeycloakBoundTokenOnAdministrationListener is the administration half of T-1529: an organization account that an
// issuer requiring certificate binding maps reads on the administration listener with a bound token and the
// certificate it is bound to, and not with another certificate of the authority or with none.
func TestKeycloakBoundTokenOnAdministrationListener(t *testing.T) {
	needBinding(t)
	serverCA, serverCert, serverKey := testcert.Files(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	g := start(t, nil, nil, "PANDOKOS_TOKENS_ADMIN_LISTENER=true",
		"PANDOKOS_LISTENERS_ADMIN_TLS_CERT_FILE="+serverCert, "PANDOKOS_LISTENERS_ADMIN_TLS_KEY_FILE="+serverKey,
		"PANDOKOS_LISTENERS_ADMIN_TLS_REQUEST_CLIENT_CERTIFICATE=true")
	g.adminCA = serverCA
	pem, err := os.ReadFile(serverCA)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(pem)

	g.upstream()
	org := "kc-bound-admin-org"
	g.tenantIn(org, "kc-bound-admin")
	bound := os.Getenv("PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_BOUND")
	issuer := g.organizationIssuer(org, "keycloak-bound", env["PANDOKOS_TEST_IDP_KEYCLOAK_ISSUER"], keycloakAudience,
		"--subject-claim", "azp", "--client-ca-file", authorityFile("one"), "--require-certificate-binding")
	orgKey := g.organizationKey(org)
	account := g.id(g.cli(orgKey, "organization-service-account", "create", "--organization", org, "--role", "organization-admin", "bound-reader"))
	g.cli(orgKey, "organization-subject-mapping", "create", "--organization", org, "--issuer", issuer, "--subject", bound, "--service-account", account)

	boundA, boundB := loadClient(t, "bound-a"), loadClient(t, "bound-b")
	tok := keycloakBoundToken(t, bound, os.Getenv("PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_BOUND"), boundA)
	read := func(cert *clientCert) int {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+g.admin+"/v1/organizations/"+org+"/tenants", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := mtlsClient(t, roots, cert).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	if s := read(boundA); s != 200 {
		t.Fatalf("the bound token with its certificate on the administration listener: %d", s)
	}
	if s := read(boundB); s != 401 {
		t.Errorf("the bound token with another certificate of the authority: %d, want 401", s)
	}
	if s := read(nil); s != 401 {
		t.Errorf("the bound token with no certificate: %d, want 401", s)
	}
}

// TestUnboundIssuersAndTheFlag is T-1364: the tokens of Hydra, of authentik and of Keycloak's workload-a are
// accepted as before on the listener with the key set; with the flag set on their registration (and an authority)
// each is refused with certificate_binding_required; with it cleared, accepted again.
func TestUnboundIssuersAndTheFlag(t *testing.T) {
	needBinding(t)
	g := startBound(t)
	authority := authorityFile("one")
	cert := loadClient(t, "bound-a")

	type provider struct {
		name  string
		token func() string
		reg   string
		tn    tenant
	}
	hydra := g.tenant("unbound-hydra")
	authentik := g.tenant("unbound-authentik")
	keycloak := g.tenant("unbound-keycloak")
	providers := []*provider{
		{name: "Hydra", tn: hydra, token: func() string {
			return hydraToken(t, "PANDOKOS_TEST_IDP_HYDRA_CLIENT_TENANT", "PANDOKOS_TEST_IDP_HYDRA_SECRET_TENANT", hydraAudience)
		}},
		{name: "authentik", tn: authentik, token: func() string {
			return authentikToken(t, "PANDOKOS_TEST_IDP_AUTHENTIK_USER_A", "PANDOKOS_TEST_IDP_AUTHENTIK_SECRET_A")
		}},
		{name: "Keycloak workload-a", tn: keycloak, token: func() string {
			return keycloakToken(t, "PANDOKOS_TEST_IDP_KEYCLOAK_CLIENT_A", "PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_A")
		}},
	}
	register := func(p *provider, name, issuer, audience, subject string, extra ...string) {
		args := append([]string{"organization-issuer", "create", "--organization", p.tn.org, "--name", name, "--issuer", issuer, "--audience", audience}, extra...)
		p.reg = g.id(g.cli(g.organizationKey(p.tn.org), args...))
		g.mapIdentity(p.tn, p.reg, subject)
	}
	register(providers[0], "hydra", env["PANDOKOS_TEST_IDP_HYDRA_ISSUER"], hydraAudience, env["PANDOKOS_TEST_IDP_HYDRA_CLIENT_TENANT"])
	register(providers[1], "authentik", env["PANDOKOS_TEST_IDP_AUTHENTIK_ISSUER"], authentikAudience, env["PANDOKOS_TEST_IDP_AUTHENTIK_USER_A"])
	register(providers[2], "keycloak", env["PANDOKOS_TEST_IDP_KEYCLOAK_ISSUER"], keycloakAudience, "workload-a", "--subject-claim", "azp")

	for _, p := range providers {
		tok := p.token()
		for _, c := range []*clientCert{nil, cert} {
			if s := g.callWith(tok, c); s != 200 {
				t.Errorf("%s, as before (certificate %v): %d, want 200", p.name, c != nil, s)
			}
		}
		g.cli(g.organizationKey(p.tn.org), "organization-issuer", "update", "--organization", p.tn.org, "--client-ca-file", authority, "--require-certificate-binding", p.reg)
		testutil.Eventually(t, 10*time.Second, p.name+" refused under the flag", func() bool { return g.callWith(tok, cert) == 401 })
		if s := g.callWith(tok, nil); s != 401 {
			t.Errorf("%s under the flag without a certificate: %d, want 401", p.name, s)
		}
		testutil.Eventually(t, 5*time.Second, p.name+": certificate_binding_required in the log and the audit row", func() bool { return g.refusedFor(p.tn, "certificate_binding_required") })
		g.cli(g.organizationKey(p.tn.org), "organization-issuer", "update", "--organization", p.tn.org, "--no-require-certificate-binding", p.reg)
		testutil.Eventually(t, 10*time.Second, p.name+" accepted again with the flag cleared", func() bool { return g.callWith(tok, cert) == 200 })
	}
}

// TestBindingInDiscovery is T-1365: the discovery document of Keycloak has tls_client_certificate_bound_access_tokens
// true and tls_client_auth among the token endpoint authentication methods; those of Hydra and of authentik have
// neither. A change of a provider fails this test, and with it the table of the guide.
func TestBindingInDiscovery(t *testing.T) {
	fetch := func(issuer string) map[string]any {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(issuer, "/")+"/.well-known/openid-configuration", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := providerClient(t).Do(req)
		if err != nil {
			t.Fatalf("the discovery document of %s: %v", issuer, err)
		}
		defer resp.Body.Close()
		var doc map[string]any
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&doc); err != nil || resp.StatusCode != 200 {
			t.Fatalf("the discovery document of %s: status %d, %v", issuer, resp.StatusCode, err)
		}
		return doc
	}
	methods := func(doc map[string]any) []string {
		var out []string
		list, _ := doc["token_endpoint_auth_methods_supported"].([]any)
		for _, m := range list {
			if s, ok := m.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	has := func(list []string, want string) bool {
		for _, m := range list {
			if m == want {
				return true
			}
		}
		return false
	}

	kc := fetch(env["PANDOKOS_TEST_IDP_KEYCLOAK_ISSUER"])
	if kc["tls_client_certificate_bound_access_tokens"] != true {
		t.Errorf("Keycloak: tls_client_certificate_bound_access_tokens = %v, want true", kc["tls_client_certificate_bound_access_tokens"])
	}
	if !has(methods(kc), "tls_client_auth") {
		t.Errorf("Keycloak: tls_client_auth is not among %v", methods(kc))
	}
	for name, issuer := range map[string]string{"Hydra": env["PANDOKOS_TEST_IDP_HYDRA_ISSUER"], "authentik": env["PANDOKOS_TEST_IDP_AUTHENTIK_ISSUER"]} {
		doc := fetch(issuer)
		if v, ok := doc["tls_client_certificate_bound_access_tokens"]; ok && v != false {
			t.Errorf("%s advertises tls_client_certificate_bound_access_tokens = %v: the guide's table says it does not bind", name, v)
		}
		if has(methods(doc), "tls_client_auth") || has(methods(doc), "self_signed_tls_client_auth") {
			t.Errorf("%s advertises a mutual TLS client authentication method: %v", name, methods(doc))
		}
	}
}

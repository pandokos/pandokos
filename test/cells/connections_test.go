package cells

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/test/fakeidp"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/topology"
)

const connectionsOrigin = "https://broker.example.test"

// connectionsSetup is the external API and the provider that both cells reach, through one proxy, and the
// environment of the processes that reach them.
type connectionsSetup struct {
	idp    *fakeidp.Server
	apiURL string
	ca     []byte
	env    []string

	mu   sync.Mutex
	seen []string // the path and the Authorization header of every request of the external API
}

func newConnectionsSetup(t *testing.T) *connectionsSetup {
	t.Helper()
	s := &connectionsSetup{idp: fakeidp.Start(t, fakeidp.Options{})}
	s.idp.RegisterRedirectURI(connectionsOrigin + "/-/oauth/callback")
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
	api := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen = append(s.seen, r.URL.Path+" "+r.Header.Get("Authorization"))
		s.mu.Unlock()
		_, _ = io.WriteString(w, "external")
	}))
	api.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	api.StartTLS()
	t.Cleanup(api.Close)
	s.apiURL = strings.Replace(api.URL, "127.0.0.1", "localhost", 1) // the proxy dials the name
	idpCA, err := os.ReadFile(s.idp.CAFile())
	if err != nil {
		t.Fatal(err)
	}
	s.ca = append(idpCA, ca.CertPEM()...)
	caFile := filepath.Join(t.TempDir(), "upstream.pem")
	if err := os.WriteFile(caFile, s.ca, 0o600); err != nil {
		t.Fatal(err)
	}
	proxy, _ := testutil.ConnectProxy(t)
	s.env = append(instance.BrokerEnv(), "PANDOKOS_CREDENTIAL_BROKER_OAUTH_PUBLIC_ORIGIN="+connectionsOrigin,
		"PANDOKOS_UPSTREAM_PROXY_URL="+proxy.String(), "PANDOKOS_UPSTREAM_TLS_CA_FILE="+caFile, "PANDOKOS_CACHE_CREDENTIAL_TTL=1s")
	return s
}

// received is what the external API got since the last read.
func (s *connectionsSetup) received() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.seen
	s.seen = nil
	return out
}

func invokeConnection(t *testing.T, p *instance.Process, key, name string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "http://"+p.Inference+"/-/connections/"+name+"/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// consent plays the person: the address of the authorization, the provider's redirect, the return on the listener.
func (s *connectionsSetup) consent(t *testing.T, w *topology.World, tn *topology.Tenant, name string) {
	t.Helper()
	out := w.CLI(tn.Admin, "connection", "consent", "--tenant", tn.ID, "-o", "json", name)
	address := regexp.MustCompile(`"authorization_url":\s*"([^"]+)"`).FindStringSubmatch(out)
	if address == nil {
		t.Fatalf("no address in %s", out)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(s.ca)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	s.idp.SignInAs("person")
	r, err := client.Get(strings.ReplaceAll(address[1], `\u0026`, "&"))
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	back, err := url.Parse(r.Header.Get("Location"))
	if err != nil || !strings.HasPrefix(back.String(), connectionsOrigin+"/-/oauth/callback?") {
		t.Fatalf("the provider answered %d %q, %v", r.StatusCode, r.Header.Get("Location"), err)
	}
	resp, err := http.Get("http://" + w.Admin().Inference + back.RequestURI())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"connected"`) {
		t.Fatalf("the return: %d %s", resp.StatusCode, body)
	}
}

// TestOrganizationMoveWithConnections is T-1860: the connections of an organization of every type, with what the
// broker obtained for them and the records of the calls, move between cells and work at the destination with no
// write there; a started consent and a queued revocation stay; the source holds nothing.
func TestOrganizationMoveWithConnections(t *testing.T) {
	setup := newConnectionsSetup(t)
	p := NewPair(t, setup.env...)
	p.Pool.DB.CompleteUpgrade(t)
	p.Silo.DB.CompleteUpgrade(t)
	alpha := p.Pool.AddTenant("alpha")
	beta := p.Pool.AddTenantIn(alpha, "beta")
	p.accept(alpha, beta)
	orgID := organizationOf(t, p.Pool, alpha)

	secretFile := func(name, value string) string {
		p.Pool.Inst.Canaries.Add(value)
		return testutil.WriteSecret(t, name, value)
	}
	const alphaValue, betaValue = "synthetic-cells-connection-4d1a", "synthetic-cells-connection-9e7b"
	clientFile := secretFile("client", setup.idp.ClientSecret())
	p.Pool.CLI(alpha.OrgKey, "organization", "oauth-application", "set", "--base-url", setup.apiURL,
		"--authorization-url", setup.idp.AuthorizeURL(), "--token-url", setup.idp.TokenURL(), "--revocation-url", setup.idp.RevocationURL(),
		"--client-id", setup.idp.ClientID(), "--scope", "read", "--client-secret-file", clientFile, alpha.Organization, "crm-app")
	connection := func(tn *topology.Tenant, name, credential string, flags ...string) {
		t.Helper()
		p.Pool.CLI(tn.Admin, append(append([]string{"connection", "create", "--tenant", tn.ID, "--all-service-accounts"}, flags...), name)...)
		if credential != "" {
			p.Pool.CLI(tn.Admin, "connection", "set-credential", "--tenant", tn.ID, "--secret-file", credential, name)
		}
	}
	connection(alpha, "static", secretFile("alpha", alphaValue), "--base-url", setup.apiURL, "--scheme", "bearer")
	connection(alpha, "machine", clientFile, "--base-url", setup.apiURL, "--scheme", "oauth2_client_credentials",
		"--token-url", setup.idp.TokenURL(), "--client-id", setup.idp.ClientID(), "--scope", "read")
	connection(beta, "static", secretFile("beta", betaValue), "--base-url", setup.apiURL, "--scheme", "bearer")
	connection(beta, "person", "", "--scheme", "oauth2_authorization_code", "--application", "crm-app")
	connection(beta, "waiting", "", "--scheme", "oauth2_authorization_code", "--application", "crm-app")
	setup.consent(t, p.Pool, beta, "person")

	callers := map[*topology.Tenant]string{}
	for _, tn := range []*topology.Tenant{alpha, beta} {
		id := strings.Fields(p.Pool.CLI(tn.Admin, "service-account", "create", "--tenant", tn.ID, "--role", "connection-user", "-o", "json", "adapter"))
		account := regexp.MustCompile(`"id":\s*"([^"]+)"`).FindStringSubmatch(strings.Join(id, " "))
		if account == nil {
			t.Fatalf("no id of the service account in %v", id)
		}
		keyFile := filepath.Join(t.TempDir(), tn.Name+".connections.key")
		p.Pool.CLI(tn.Admin, "key", "create", "--tenant", tn.ID, "--service-account", account[1], "--key-out", keyFile)
		callers[tn] = fixture.ReadTrim(keyFile)
		p.Pool.Inst.Canaries.Add(callers[tn])
		p.Silo.Inst.Canaries.Add(callers[tn])
	}
	calls := []struct {
		tn   *topology.Tenant
		name string
	}{{alpha, "static"}, {alpha, "machine"}, {beta, "static"}, {beta, "person"}}
	for _, c := range calls {
		if code, body := invokeConnection(t, p.Pool.Admin(), callers[c.tn], c.name); code != http.StatusOK {
			t.Fatalf("%s of %s before the move: %d %s", c.name, c.tn.Name, code, body)
		}
	}
	setup.received()
	p.Pool.CLI(beta.Admin, "connection", "consent", "--tenant", beta.ID, "waiting")
	p.Pool.DB.Tamper(t, `INSERT INTO pandokos.connection_revocation (tenant_id, id, connection_id, connection_name, application_id, application_version, key_version, token_id, token_sealed, refresh, next_at)
		SELECT c.tenant_id, pandokos.uuid_v7(), c.id, c.name, c.application_id, 1, 1, pandokos.uuid_v7(), decode(repeat('00', 61), 'hex'), true, now() + interval '1 day'
		FROM pandokos.connection c WHERE c.tenant_id = $1::uuid AND c.name = 'person'`, beta.ID)
	p.Pool.DB.Tamper(t, `UPDATE pandokos.connection_grant SET access_expires_at = now() - interval '1 minute' WHERE tenant_id IN ($1::uuid, $2::uuid)`, alpha.ID, beta.ID)

	const records = `SELECT count(*)::int FROM pandokos.connection_call WHERE tenant_id IN ($1::uuid, $2::uuid)`
	waitLedger()
	recorded := p.Pool.DB.Count(t, records, alpha.ID, beta.ID)
	if recorded != len(calls) {
		t.Fatalf("%d records, want %d", recorded, len(calls))
	}

	suspendOrganization(p.Pool, alpha, alpha, beta)
	waitLedger()
	p.shareCatalogue(false)
	pin := topology.OrganizationPinEnv(orgID, "silo")
	m := newOrganizationMove(t, p.Pool, p.Silo, pin)
	m.export(orgID)
	// The module's values are opened again with the destination's key: the static credentials, the client secret,
	// the access tokens and the refresh token, besides the credentials of the providers.
	out := m.rewrap()
	opened := regexp.MustCompile(`(\d+) secrets opened`).FindStringSubmatch(out)
	if opened == nil {
		t.Fatalf("rewrap printed %q", out)
	}
	if n, _ := strconv.Atoi(opened[1]); n < 8 {
		t.Errorf("rewrap opened %d values, want at least 8: the module's are checked", n)
	}
	canaries := append(append([]string{alphaValue, betaValue, setup.idp.ClientSecret()}, setup.idp.Issued()...), setup.idp.IssuedRefresh()...)
	for _, content := range bundleFiles(t, m.bundle) {
		for _, canary := range canaries {
			if strings.Contains(string(content), canary) {
				t.Error("the bundle holds a value in the clear")
			}
		}
	}
	if code, out, errs := m.importIn(); code != 0 {
		t.Fatalf("import: exit %d\n%s%s", code, out, errs)
	}
	m.release(alpha.Organization)

	for _, table := range []string{"connection", "connection_call", "connection_credential", "connection_grant"} {
		if n := p.Pool.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id IN ($1::uuid, $2::uuid)`, alpha.ID, beta.ID); n != 0 {
			t.Errorf("the source holds %d rows of %s", n, table)
		}
	}
	if n := p.Silo.DB.Count(t, records, alpha.ID, beta.ID); n != recorded {
		t.Errorf("%d records at the destination, want %d", n, recorded)
	}
	for _, table := range []string{"connection_consent", "connection_revocation"} {
		if n := p.Silo.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table); n != 0 {
			t.Errorf("%d rows of %s moved", n, table)
		}
	}
	for _, c := range calls {
		if code, _ := invokeConnection(t, p.Pool.Admin(), callers[c.tn], c.name); code == http.StatusOK {
			t.Errorf("%s of %s still answers at the source", c.name, c.tn.Name)
		}
	}
	setup.received()

	silo := p.StartSilo(organization.ID{}, append(append(jobEnv, pin...), setup.env...)...)
	resumeOrganization(p.Silo, alpha, alpha, beta)
	before := len(setup.idp.TokenRequestLog())
	issued := setup.idp.IssuedRefresh()
	if len(issued) != 1 {
		t.Fatalf("%d refresh tokens issued at the source, want one", len(issued))
	}
	for _, c := range calls {
		if code, body := invokeConnection(t, silo, callers[c.tn], c.name); code != http.StatusOK {
			t.Fatalf("%s of %s at the destination: %d %s", c.name, c.tn.Name, code, body)
		}
	}
	grants := map[string]int{}
	for _, r := range setup.idp.TokenRequestLog()[before:] {
		grant := r.Form.Get("grant_type")
		grants[grant]++
		secret := r.BasicSecret + r.Form.Get("client_secret")
		if secret != setup.idp.ClientSecret() {
			t.Errorf("a %s request without the client secret", grant)
		}
		if grant == "refresh_token" && r.Form.Get("refresh_token") != issued[0] {
			t.Error("the refresh request does not hold the token issued at the source")
		}
	}
	if grants["client_credentials"] != 1 || grants["refresh_token"] != 1 || len(grants) != 2 {
		t.Errorf("token requests of the destination: %v, want one of each of the two grants", grants)
	}
	got := strings.Join(setup.received(), "\n")
	if strings.Count(got, "\n") != len(calls)-1 || !strings.Contains(got, "Bearer "+alphaValue) || !strings.Contains(got, "Bearer "+betaValue) {
		t.Errorf("the external API did not get the four calls with their values")
	}
}

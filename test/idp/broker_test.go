//go:build idp

package idp

// The credential broker against a real authorization server, Keycloak (sprint 15.4): a client-credentials
// connection (T-1854), a consent (T-1855), renewals and the replacement of renewal tokens (T-1856), a consent ended
// at the provider (T-1857) and the revocations Pandokos tells the provider (T-1858). The external API behind the
// connections asks Keycloak whether the token it is given is active.

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// introspection is what Keycloak says of a token.
type introspection struct {
	Active   bool   `json:"active"`
	ClientID string `json:"client_id"`
	Username string `json:"username"`
}

// kc is an endpoint of the broker's realm.
func kc(path string) string {
	return env["PANDOKOS_TEST_IDP_BROKER_ISSUER"] + "/protocol/openid-connect/" + path
}

func kcPost(t *testing.T, path, client, proof string, form url.Values) (status int, body []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, kc(path), strings.NewReader(form.Encode()))
	if err != nil {
		t.Error(err)
		return 0, nil
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(client), url.QueryEscape(proof))
	resp, err := providerClient(t).Do(req)
	if err != nil {
		t.Error(err)
		return 0, nil
	}
	defer resp.Body.Close()
	body, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body
}

func introspect(t *testing.T, token string) (got introspection) {
	t.Helper()
	status, body := kcPost(t, "token/introspect", env["PANDOKOS_TEST_IDP_BROKER_RESOURCE_ID"], env["PANDOKOS_TEST_IDP_BROKER_RESOURCE_PROOF"], url.Values{"token": {token}})
	if status != 200 || json.Unmarshal(body, &got) != nil {
		t.Errorf("introspection: %d", status)
	}
	return got
}

// broker is a gateway with the broker on, the external API and a tenant with a program that may call.
type broker struct {
	*gw
	tn    tenant
	key   string // the program's
	api   *httptest.Server
	mu    sync.Mutex
	asked []introspection // what Keycloak said of the token of each call
	sent  []string        // the token of each call
	// renewals records the renewal tokens a token address in front of Keycloak was answered with.
	recorder *httptest.Server
	renewals []string
}

func newBroker(t *testing.T) *broker {
	t.Helper()
	ca, err := testcert.NewCA(2 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	cert, private, err := ca.Issue([]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")}, time.Now().Add(-time.Minute), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(cert, private)
	if err != nil {
		t.Fatal(err)
	}
	b := &broker{}
	listen := func(h http.HandlerFunc) *httptest.Server {
		s := httptest.NewUnstartedServer(h)
		s.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
		s.StartTLS()
		t.Cleanup(s.Close)
		return s
	}
	b.api = listen(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		said := introspect(t, token)
		b.mu.Lock()
		b.asked, b.sent = append(b.asked, said), append(b.sent, token)
		b.mu.Unlock()
		if !said.Active {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, "external")
	})
	b.recorder = listen(func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body)
		req, err := http.NewRequestWithContext(r.Context(), r.Method, kc("token"), strings.NewReader(string(sent)))
		if err != nil {
			t.Error(err)
			return
		}
		req.Header = r.Header.Clone()
		resp, err := providerClient(t).Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		var said struct {
			Renewal string `json:"refresh_token"`
		}
		if json.Unmarshal(body, &said) == nil && said.Renewal != "" {
			b.mu.Lock()
			b.renewals = append(b.renewals, said.Renewal)
			b.mu.Unlock()
		}
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(body)
	})

	authorities, err := os.ReadFile(caFile)
	if err != nil {
		t.Fatal(err)
	}
	both := filepath.Join(t.TempDir(), "authorities.pem")
	if err := os.WriteFile(both, append(authorities, ca.CertPEM()...), 0o600); err != nil {
		t.Fatal(err)
	}
	proxy, _ := testutil.ConnectProxy(t)
	b.gw = start(t, nil, nil, "PANDOKOS_CREDENTIAL_BROKER_CALL_ENABLED=true", "PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS=127.0.0.0/8",
		"PANDOKOS_CREDENTIAL_BROKER_OAUTH_PUBLIC_ORIGIN="+env["PANDOKOS_TEST_IDP_ORIGIN"], "PANDOKOS_UPSTREAM_PROXY_URL="+proxy.String(),
		"PANDOKOS_UPSTREAM_TLS_CA_FILE="+both, "PANDOKOS_CACHE_CREDENTIAL_TTL=1s")
	b.d.CompleteUpgrade(t)
	b.tn = b.tenant("broker")
	account := b.id(b.cli(b.tn.admin, "service-account", "create", "--tenant", b.tn.id, "--role", "connection-user", "adapter"))
	file := filepath.Join(t.TempDir(), "adapter.key")
	b.cli(b.tn.admin, "key", "create", "--tenant", b.tn.id, "--service-account", account, "--key-out", file)
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	b.key = strings.TrimSpace(string(content))
	return b
}

// public is the address of a server as an application names it: the proxy dials the name.
func public(s *httptest.Server) string { return strings.Replace(s.URL, "127.0.0.1", "localhost", 1) }

func (b *broker) secretFile(name, value string) string {
	return testutil.WriteSecret(b.t, name, value)
}

// invoke calls through a connection and returns the status and the broker's error code.
func (b *broker) invoke(name string) (status int, code string) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+b.addr+"/-/connections/"+name+"/x", nil)
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+b.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Error(err)
		return 0, ""
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, resp.Header.Get("X-Pandokos-Error")
}

func (b *broker) last() (token string, said introspection) {
	b.t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.sent) == 0 {
		b.t.Fatal("no call reached the external API")
	}
	return b.sent[len(b.sent)-1], b.asked[len(b.asked)-1]
}

// expire moves the end of the stored access token of the connection into the past, and waits out the time the
// gateway keeps what it read (cache.credential_ttl, a second here).
func (b *broker) expire(name string) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tag, err := b.d.Super(b.t).Exec(ctx, `UPDATE pandokos.connection_grant g SET access_expires_at = now() - interval '1 minute'
		FROM pandokos.connection c WHERE c.id = g.connection_id AND c.tenant_id = g.tenant_id AND c.name = $1 AND c.tenant_id = $2::uuid`, name, b.tn.id)
	if err != nil || tag.RowsAffected() != 1 {
		b.t.Fatalf("expire %s: %v %v", name, tag, err)
	}
	time.Sleep(1500 * time.Millisecond)
}

type connectionState struct {
	Status string `json:"status"`
	Grant  struct {
		Failure struct {
			Class string `json:"class"`
		} `json:"failure"`
	} `json:"grant"`
}

func (b *broker) state(name string) (s connectionState) {
	b.t.Helper()
	out := b.cli(b.tn.admin, "connection", "get", "--tenant", b.tn.id, "-o", "json", name)
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		b.t.Fatalf("%v\n%s", err, out)
	}
	return s
}

// application registers an application of the tenant's organization at Keycloak and a connection of it.
func (b *broker) application(app, connectionName, tokenURL string) {
	b.t.Helper()
	org := b.organizationKey(b.tn.org)
	b.cli(org, "organization", "oauth-application", "set", "--base-url", public(b.api), "--authorization-url", kc("auth"),
		"--token-url", tokenURL, "--revocation-url", kc("revoke"), "--client-id", env["PANDOKOS_TEST_IDP_BROKER_WEB_ID"], "--scope", "profile",
		"--client-secret-file", b.secretFile("client", env["PANDOKOS_TEST_IDP_BROKER_WEB_PROOF"]), b.tn.org, app)
	b.cli(b.tn.admin, "connection", "create", "--tenant", b.tn.id, "--scheme", "oauth2_authorization_code", "--application", app, "--all-service-accounts", connectionName)
}

// consent starts a consent, lets the person sign in at Keycloak and follows the return.
func (b *broker) consent(name string) {
	b.t.Helper()
	out := b.cli(b.tn.admin, "connection", "consent", "--tenant", b.tn.id, "-o", "json", name)
	var s struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil || s.AuthorizationURL == "" {
		b.t.Fatalf("%v", err)
	}
	back := kcLogin(b.t, s.AuthorizationURL, kcPerson{env["PANDOKOS_TEST_IDP_BROKER_PERSON"], env["PANDOKOS_TEST_IDP_BROKER_PERSON_PROOF"]})
	if back == "" {
		b.t.Fatal("Keycloak refused the person")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+b.addr+back, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"connected"`) {
		b.t.Fatalf("the return: %d %s", resp.StatusCode, body)
	}
}

// auditRows counts the rows of the tenant's log that are of the action and hold the text.
func (b *broker) auditRows(action, text string) (n int) {
	b.t.Helper()
	for line := range strings.SplitSeq(b.cli(b.tn.admin, "audit", "export", "--tenant", b.tn.id), "\n") {
		if strings.Contains(line, `"`+action+`"`) && strings.Contains(line, text) {
			n++
		}
	}
	return n
}

// T-1854.
func TestKeycloakClientCredentialsConnection(t *testing.T) {
	b := newBroker(t)
	proof := env["PANDOKOS_TEST_IDP_BROKER_SERVICE_PROOF"]
	b.cli(b.tn.admin, "connection", "create", "--tenant", b.tn.id, "--base-url", public(b.api), "--private", "--scheme", "oauth2_client_credentials",
		"--token-url", kc("token"), "--client-id", env["PANDOKOS_TEST_IDP_BROKER_SERVICE_ID"], "--all-service-accounts", "machine")
	write := func(value string) {
		t.Helper()
		b.cli(b.tn.admin, "connection", "set-credential", "--tenant", b.tn.id, "--secret-file", b.secretFile("client", value), "machine")
	}
	write(proof)
	if status, code := b.invoke("machine"); status != 200 {
		t.Fatalf("the first call: %d %s", status, code)
	}
	first, said := b.last()
	if !said.Active || said.ClientID != env["PANDOKOS_TEST_IDP_BROKER_SERVICE_ID"] {
		t.Fatalf("the token: %+v", said)
	}
	b.expire("machine")
	if status, code := b.invoke("machine"); status != 200 {
		t.Fatalf("after the expiry: %d %s", status, code)
	}
	if second, _ := b.last(); second == first {
		t.Error("the token was not renewed")
	}

	write("not-the-one")
	b.expire("machine")
	testutil.Eventually(t, 30*time.Second, "502 renewal_failed", func() bool {
		status, code := b.invoke("machine")
		return status == 502 && code == "renewal_failed"
	})
	if s := b.state("machine"); s.Status != "renewal_failing" || s.Grant.Failure.Class != "invalid_client" {
		t.Errorf("status %q, class %q", s.Status, s.Grant.Failure.Class)
	}
	if out := b.cli(b.tn.admin, "event", "export", "--tenant", b.tn.id); !strings.Contains(out, "io.pandokos.connection.renewal_failed.v1") {
		t.Error("no event of the refused renewal")
	}
	write(proof)
	testutil.Eventually(t, 30*time.Second, "the repair", func() bool { status, _ := b.invoke("machine"); return status == 200 })
}

// T-1855.
func TestKeycloakConsent(t *testing.T) {
	b := newBroker(t)
	b.application("keycloak", "person", kc("token"))
	if status, code := b.invoke("person"); status != 409 || code != "consent_required" {
		t.Errorf("before the consent: %d %s", status, code)
	}
	b.consent("person")
	if status, code := b.invoke("person"); status != 200 {
		t.Fatalf("after the consent: %d %s", status, code)
	}
	if _, said := b.last(); !said.Active || said.Username != env["PANDOKOS_TEST_IDP_BROKER_PERSON"] {
		t.Errorf("the token is not the person's: %+v", said)
	}
}

// T-1856: forced renewals and concurrent calls over Keycloak's replacement of renewal tokens; the first one of the
// consent is refused when it is presented again, which also ends the session, so it is the last thing asked.
func TestKeycloakRenewals(t *testing.T) {
	b := newBroker(t)
	b.application("keycloak", "person", public(b.recorder)+"/token")
	b.consent("person")
	if status, code := b.invoke("person"); status != 200 {
		t.Fatalf("after the consent: %d %s", status, code)
	}
	for round := range 3 {
		b.expire("person")
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				if status, code := b.invoke("person"); status != 200 {
					t.Errorf("round %d: %d %s", round, status, code)
				}
			})
		}
		wg.Wait()
	}
	b.mu.Lock()
	renewals := append([]string(nil), b.renewals...)
	b.mu.Unlock()
	if len(renewals) != 4 {
		t.Fatalf("%d renewal tokens issued, want 4 (the consent's and three renewals)", len(renewals))
	}
	status, _ := kcPost(t, "token", env["PANDOKOS_TEST_IDP_BROKER_WEB_ID"], env["PANDOKOS_TEST_IDP_BROKER_WEB_PROOF"],
		url.Values{"grant_type": {"refresh_token"}, "refresh_token": {renewals[0]}})
	if status != http.StatusBadRequest {
		t.Errorf("the first renewal token presented again: %d, want 400", status)
	}
}

// endSessions ends the sessions of a person of the broker's realm, as its administrator does.
func endSessions(t *testing.T, username string) {
	t.Helper()
	k := newKeycloakAdmin(t)
	admin := func(method, path string) ([]byte, int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, method, k.base+"/admin/realms/pandokos-broker"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+k.token)
		resp, err := k.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return body, resp.StatusCode
	}
	body, status := admin(http.MethodGet, "/users?exact=true&username="+url.QueryEscape(username))
	var users []struct {
		ID string `json:"id"`
	}
	if status != 200 || json.Unmarshal(body, &users) != nil || len(users) != 1 {
		t.Fatalf("users: %d", status)
	}
	if _, status := admin(http.MethodPost, "/users/"+users[0].ID+"/logout"); status != http.StatusNoContent {
		t.Fatalf("logout: %d", status)
	}
}

// T-1857.
func TestKeycloakConsentEndedAtTheProvider(t *testing.T) {
	b := newBroker(t)
	b.application("keycloak", "person", kc("token"))
	b.consent("person")
	if status, code := b.invoke("person"); status != 200 {
		t.Fatalf("after the consent: %d %s", status, code)
	}
	endSessions(t, env["PANDOKOS_TEST_IDP_BROKER_PERSON"])
	b.expire("person")
	testutil.Eventually(t, 30*time.Second, "409 consent_required", func() bool {
		status, code := b.invoke("person")
		return status == 409 && code == "consent_required"
	})
	if s := b.state("person"); s.Status != "consent_required" {
		t.Errorf("status %q", s.Status)
	}
	events := b.cli(b.tn.admin, "event", "export", "--tenant", b.tn.id)
	if !strings.Contains(events, "io.pandokos.connection.renewal_failed.v1") || !strings.Contains(events, `"consent_required": true`) {
		t.Errorf("the events: %s", events)
	}
	b.consent("person")
	testutil.Eventually(t, 30*time.Second, "the new consent", func() bool { status, _ := b.invoke("person"); return status == 200 })
}

// T-1858: the three ways a consent is ended by Pandokos tell Keycloak, which then refuses the token.
func TestKeycloakRevocationIsTold(t *testing.T) {
	b := newBroker(t)
	org := b.organizationKey(b.tn.org)
	for _, c := range []struct {
		name string
		end  func(name string)
	}{
		{"revoked", func(name string) {
			out := b.cli(b.tn.admin, "connection", "revoke-consent", "--tenant", b.tn.id, "-o", "json", name)
			if !strings.Contains(out, "queued") {
				t.Errorf("revoke-consent: %s", out)
			}
		}},
		{"deleted", func(name string) { b.cli(b.tn.admin, "connection", "delete", "--tenant", b.tn.id, name) }},
		{"overseen", func(name string) {
			b.cli(org, "organization-connection", "revoke", "--organization", b.tn.org, "--tenant", b.tn.id, "--reason", "test", name)
		}},
	} {
		b.application("app-"+c.name, c.name, kc("token"))
		b.consent(c.name)
		if status, code := b.invoke(c.name); status != 200 {
			t.Fatalf("%s: %d %s", c.name, status, code)
		}
		token, _ := b.last()
		if !introspect(t, token).Active {
			t.Fatalf("%s: the token is not active before", c.name)
		}
		// The rows of the ways before this one do not count for it.
		before := b.auditRows("connection_consent.revoke_service", `"revoked"`)
		c.end(c.name)
		testutil.Eventually(t, 60*time.Second, c.name+": the revocation in the log", func() bool {
			return b.auditRows("connection_consent.revoke_service", `"revoked"`) > before
		})
		testutil.Eventually(t, 60*time.Second, c.name+": the token is inactive", func() bool { return !introspect(t, token).Active })
	}
}

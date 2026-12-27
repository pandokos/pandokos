//go:build drill

package drill

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/brokerstub"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// This file is what the module credential-broker holds in the worlds of the drill (finding F-41): every tenant has
// a connection with a static credential, one whose access token Pandokos obtains with client credentials, and one
// that a person consented to through an OAuth application of the tenant's organization. Their first calls are made
// before the first backup, so every backup holds the credential, both access tokens, the refresh token, the
// application's client secret and the records of the calls.

// The connections of every tenant, by the kind of credential.
const (
	connStatic  = "static"
	connMachine = "machine"
	connPerson  = "person"

	drillApp = "drill-app"
)

var drillConnections = []string{connStatic, connMachine, connPerson}

// startBroker starts what the connections of the world call (test/brokerstub).
func (w *World) startBroker() {
	w.T.Helper()
	w.broker = brokerstub.Start(w.T, filepath.Join(w.dir, "secrets"))
	w.reg(w.broker.IdP.ClientSecret())
}

// registerTokens registers every token issued so far as a secret: none may be in a log, an output or a backup.
func (w *World) registerTokens() {
	issued, refresh := w.broker.IdP.Issued(), w.broker.IdP.IssuedRefresh()
	for _, token := range issued[w.tokens[0]:] {
		w.reg(token)
	}
	for _, token := range refresh[w.tokens[1]:] {
		w.reg(token)
	}
	w.tokens = [2]int{len(issued), len(refresh)}
}

// addConnections makes the connections of a tenant with the command line, plays the consent of the person, and makes
// the first call of each.
func (w *World) addConnections(name string) {
	t := w.T
	t.Helper()
	tn, b := w.Tenants[name], w.broker
	account := idOf(t, w.mustCLI(tn.AdminKeyFile, "service-account", "create", "--tenant", tn.ID, "--role", "connection-user", "adapter"))
	keyFile := filepath.Join(w.dir, "secrets", name+"-adapter.key")
	w.mustCLI(tn.AdminKeyFile, "key", "create", "--tenant", tn.ID, "--service-account", account, "--key-out", keyFile)
	tn.ConnectionKey = w.reg(readTrim(keyFile))
	tn.tokens = map[string]string{}

	create := func(connection string, flags ...string) {
		w.mustCLI(tn.AdminKeyFile, append(append([]string{"connection", "create", "--tenant", tn.ID, "--all-service-accounts"}, flags...), connection)...)
	}
	create(connStatic, "--base-url", b.Private, "--private", "--scheme", "bearer")
	w.setCredential(w.proc, name, connStatic, w.reg("synthetic-drill-connection-"+name+"-"+randomHex(t, 6)))
	create(connMachine, "--base-url", b.Private, "--private", "--scheme", "oauth2_client_credentials",
		"--token-url", b.IdP.LoopbackTokenURL(), "--client-id", b.IdP.ClientID(), "--scope", "read")
	w.setCredential(w.proc, name, connMachine, b.IdP.ClientSecret())
	w.setApplication(w.proc, name)
	create(connPerson, "--scheme", "oauth2_authorization_code", "--application", drillApp)
	w.consent(w.proc, name)

	for _, connection := range drillConnections {
		status, code, seen := w.connectionCall(w.proc, name, connection)
		if status != 200 {
			t.Fatalf("tenant %s: the first call through %s: %d %s", name, connection, status, code)
		}
		if connection != connStatic {
			tn.tokens[connection] = seen
		}
	}
	w.registerTokens()
	testutil.Eventually(t, 30*time.Second, "the calls through the connections of tenant "+name+" to be recorded", func() bool {
		return w.connectionCalls(Source, tn.ID) == int64(len(drillConnections))
	})
}

// setCredential writes the credential of a connection, as the tenant's administrator.
func (w *World) setCredential(p *instance.Process, tenant, connection, secret string) {
	w.T.Helper()
	tn := w.Tenants[tenant]
	file := filepath.Join(w.dir, "secrets", tenant+"-"+connection+"-connection")
	if err := os.WriteFile(file, []byte(secret), 0o600); err != nil {
		w.T.Fatal(err)
	}
	w.mustCLIOn(p, tn.AdminKeyFile, "connection", "set-credential", "--tenant", tn.ID, "--secret-file", file, connection)
	if connection == connStatic {
		tn.staticCredential = secret
	}
}

// setApplication writes the OAuth application of the tenant's organization with its client secret, as the
// organization's administrator.
func (w *World) setApplication(p *instance.Process, tenant string) {
	w.T.Helper()
	tn, b := w.Tenants[tenant], w.broker
	file := filepath.Join(w.dir, "secrets", tenant+"-application")
	if err := os.WriteFile(file, []byte(b.IdP.ClientSecret()), 0o600); err != nil {
		w.T.Fatal(err)
	}
	w.mustCLIOn(p, tn.OrgKeyFile, b.ApplicationArgs(tn.Organization, drillApp, file)...)
}

// consent starts a consent as the tenant's administrator and plays the person at the provider and the return to
// Pandokos.
func (w *World) consent(p *instance.Process, tenant string) {
	w.T.Helper()
	tn := w.Tenants[tenant]
	var s struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	out := w.mustCLIOn(p, tn.AdminKeyFile, "connection", "consent", "--tenant", tn.ID, "-o", "json", connPerson)
	if err := json.Unmarshal([]byte(out), &s); err != nil || s.AuthorizationURL == "" {
		w.T.Fatalf("connection consent of tenant %s returned no address: %v", tenant, err)
	}
	back := w.broker.Consent(w.T, s.AuthorizationURL)
	if status, _, body := w.brokerGet(p, back, ""); status != 200 || !strings.Contains(body, `"connected"`) {
		w.T.Fatalf("the return of the consent of tenant %s: %d %s", tenant, status, w.redact(body))
	}
	w.registerTokens()
}

// brokerGet sends a GET to the inference listener and returns the status, the error code and the body.
func (w *World) brokerGet(p *instance.Process, path, key string) (int, string, string) {
	w.T.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, p.Scheme+"://"+p.Inference+path, nil)
	if err != nil {
		w.T.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		w.T.Fatalf("a request to the inference listener: %v", err)
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(resp.Body)
	w.Canaries.Scan(w.T, "an answer to a brokered call", text)
	return resp.StatusCode, resp.Header.Get("X-Pandokos-Error"), string(text)
}

// connectionCall sends one call through a connection of the tenant and returns the status, the error code of Pandokos
// and the fingerprint of the credential that the external API received (empty when it never got the call).
func (w *World) connectionCall(p *instance.Process, tenant, connection string) (status int, code, seen string) {
	w.T.Helper()
	path := fmt.Sprintf("/drill-call-%d", callSeq.Add(1))
	status, code, _ = w.brokerGet(p, "/-/connections/"+connection+path, w.Tenants[tenant].ConnectionKey)
	if got, ok := w.broker.Received(path); ok {
		seen = Fingerprint(got)
	}
	return status, code, seen
}

// connectionCalls is the number of records of brokered calls of a tenant.
func (w *World) connectionCalls(service, tenantID string) int64 {
	return w.count(service, w.db, fmt.Sprintf(`SELECT count(*) FROM pandokos.connection_call WHERE tenant_id = '%s'::uuid`, tenantID))
}

// expireToken makes the stored access token of a connection due and has the instance forget the one it holds in
// memory: disabling and enabling the connection does the second and keeps the consent.
func (w *World) expireToken(p *instance.Process, service, tenant, connection string) {
	w.T.Helper()
	tn := w.Tenants[tenant]
	if n := w.count(service, w.db, fmt.Sprintf(`WITH due AS (UPDATE pandokos.connection_grant g SET access_expires_at = now() FROM pandokos.connection c
		WHERE c.tenant_id = g.tenant_id AND c.id = g.connection_id AND g.tenant_id = '%s'::uuid AND c.name = '%s' RETURNING 1) SELECT count(*) FROM due`, tn.ID, connection)); n != 1 {
		w.T.Fatalf("tenant %s: %d stored tokens of %s, want 1", tenant, n, connection)
	}
	for _, flag := range []string{"--disabled", "--disabled=false"} {
		w.mustCLIOn(p, tn.AdminKeyFile, "connection", "update", "--tenant", tn.ID, flag, connection)
	}
}

// awaitConnection calls until the answer is the wanted one, for as long as an instance may take to hear of a change,
// and returns the fingerprint of what the external API received.
func (w *World) awaitConnection(p *instance.Process, tenant, connection, what string, status int, code string) string {
	w.T.Helper()
	var gotStatus int
	var gotCode, seen string
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		gotStatus, gotCode, seen = w.connectionCall(p, tenant, connection)
		if gotStatus == status && gotCode == code {
			break
		}
		if time.Now().After(deadline) {
			w.T.Errorf("tenant %s: a call through %s %s: %d %q, want %d %q", tenant, connection, what, gotStatus, gotCode, status, code)
			return ""
		}
	}
	w.registerTokens()
	return seen
}

// issuedNow is the fingerprint of the newest access token of the provider.
func (w *World) issuedNow() string {
	issued := w.broker.IdP.Issued()
	return Fingerprint(issued[len(issued)-1])
}

// ConnectionStatus is the status of a connection as the administration shows it.
func (r *Restored) ConnectionStatus(tenant, connection string) string {
	r.W.T.Helper()
	tn := r.W.Tenants[tenant]
	var c struct {
		Status string `json:"status"`
	}
	out := r.W.mustCLIOn(r.mustProc(), tn.AdminKeyFile, "connection", "get", "--tenant", tn.ID, "-o", "json", connection)
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		r.W.T.Fatalf("connection get: %v", err)
	}
	return c.Status
}

// assertBrokered is what is asserted of the connections after every restore: the records of the calls are those of
// the backup; a call through each connection reaches the external API with this tenant's own credential, the stored
// tokens of the backup included; and a renewal works, with the stored client secret and the stored refresh token.
func assertBrokered(t *testing.T, r *Restored, b *Backup, working ...string) {
	t.Helper()
	w := r.W
	for _, name := range working {
		tn := w.Tenants[name]
		if got, want := w.connectionCalls(r.service, tn.ID), b.ConnectionCalls[name]; got != want {
			t.Errorf("tenant %s: %d records of brokered calls after the restore, the backup held %d", name, got, want)
		}
		for _, connection := range drillConnections {
			want := tn.tokens[connection]
			if connection == connStatic {
				want = Fingerprint(tn.staticCredential)
			}
			if status, code, seen := w.connectionCall(r.mustProc(), name, connection); status != 200 || seen != want {
				t.Errorf("tenant %s: a call through %s gives %d %q and arrives with credential %q, want 200 and this tenant's own, as it was in the backup", name, connection, status, code, seen)
			}
		}
		for _, connection := range []string{connMachine, connPerson} {
			w.expireToken(r.mustProc(), r.service, name, connection)
			if seen := w.awaitConnection(r.mustProc(), name, connection, "after its token was due", 200, ""); seen == tn.tokens[connection] || seen != w.issuedNow() {
				t.Errorf("tenant %s: %s did not arrive with a renewed token", name, connection)
			}
		}
	}
}

// scriptCount is a number that the recovery script printed, by its label.
func scriptCount(t *testing.T, out, what string) int {
	t.Helper()
	m := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(what) + `\s*\|\s*(\d+)\s*$`).FindStringSubmatch(out)
	if m == nil {
		t.Errorf("the recovery script prints no number of %q:\n%s", what, out)
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// assertBrokerRecovered is what a tenant and its organization do about the connections after the recovery script, and
// that it is enough (F-40): every connection says what it misses; the credential written again brings back the
// static one and the one with client credentials; the application's secret written again and a new consent bring back
// the third.
func assertBrokerRecovered(t *testing.T, r *Restored, name string) {
	t.Helper()
	w, proc := r.W, r.mustProc()
	for _, connection := range drillConnections {
		if status, code, _ := w.connectionCall(proc, name, connection); status != 409 || code != "no_credential" {
			t.Errorf("tenant %s: a call through %s after the script: %d %q, want 409 no_credential", name, connection, status, code)
		}
		if got := r.ConnectionStatus(name, connection); got != "no_credential" {
			t.Errorf("tenant %s: the status of %s after the script is %q, want no_credential", name, connection, got)
		}
	}
	fresh := w.reg("synthetic-drill-connection-" + name + "-again-" + randomHex(w.T, 6))
	w.setCredential(proc, name, connStatic, fresh)
	if seen := w.awaitConnection(proc, name, connStatic, "after its credential was written again", 200, ""); seen != Fingerprint(fresh) {
		t.Errorf("tenant %s: the call through %s did not arrive with the credential written again", name, connStatic)
	}
	w.setCredential(proc, name, connMachine, w.broker.IdP.ClientSecret())
	if seen := w.awaitConnection(proc, name, connMachine, "after its client secret was written again", 200, ""); seen != w.issuedNow() {
		t.Errorf("tenant %s: the call through %s did not arrive with a new token", name, connMachine)
	}
	w.setApplication(proc, name)
	w.awaitConnection(proc, name, connPerson, "after the application's secret was written again", 409, "consent_required")
	w.consent(proc, name)
	if seen := w.awaitConnection(proc, name, connPerson, "after a new consent", 200, ""); seen != w.issuedNow() {
		t.Errorf("tenant %s: the call through %s did not arrive with the token of the new consent", name, connPerson)
	}
}

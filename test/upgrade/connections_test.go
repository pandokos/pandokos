//go:build upgrade

package upgrade

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/examples/webhook-receiver/receiver"
	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/test/brokerstub"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// The world of this test is that of an installation that uses brokered calls and keeps its key-encryption key in a
// key service with a key for each organization: two organizations, each with a provider credential, a connection
// with a static credential, one whose token is obtained with client credentials, one that a person consented to,
// and an event destination with its signing secret. All of it is made by the previous binary's commands. The key
// service is the double of internal/kernel/vault/transittest; the provider of the tokens and the API are those of
// the restore drill (test/brokerstub).

const (
	orgKeyPrefix = "pandokos-org-"
	application  = "upgrade-app"
	onlyOfA      = "only-a" // a connection that tenant a has and tenant b does not
)

var connectionNames = []string{"static", "machine", "person"}

// connected is what the test keeps of a tenant.
type connected struct {
	orgID         string
	connectionKey string            // the key of the account that calls through the connections
	static        string            // the credential of the connection "static", a canary
	before        map[string]string // the token each connection with a token arrived with under the previous release
	destination   string
	signing       *delivered
}

// delivered is a receiver of events that verifies every delivery with the destination's signing secret.
type delivered struct {
	url     string
	handler atomic.Pointer[receiver.Handler]
	mu      sync.Mutex
	ids     []string
}

func (d *delivered) Put(id string, _ receiver.Event) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	seen := slices.Contains(d.ids, id)
	d.ids = append(d.ids, id)
	return !seen, nil
}

func (d *delivered) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.ids)
}

func newDelivered(t *testing.T) *delivered {
	d := &delivered{}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if h := d.handler.Load(); h != nil {
			h.ServeHTTP(rw, r)
			return
		}
		http.Error(rw, "no secret yet", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	d.url = "http://localhost:" + srv.URL[strings.LastIndexByte(srv.URL, ':')+1:]
	return d
}

type connectionWorld struct {
	*world
	stub    *brokerstub.Stub
	service *transittest.Server
	extra   []string // the configuration beyond the database, the same for both versions
	of      map[string]*connected
	calls   atomic.Int64
}

func newConnectionWorld(t *testing.T) *connectionWorld {
	t.Helper()
	stub := brokerstub.Start(t, t.TempDir())
	service := transittest.New(t)
	files := vaulttest.Transit(t, service, vaulttest.TransitSetup{OrganizationKeys: orgKeyPrefix})
	extra := append(stub.Env(),
		"PANDOKOS_VAULT_KEK_LOCAL_KEY_FILE=", // the database of the test gives one, which a key service refuses
		"PANDOKOS_VAULT_KEK_PROVIDER=transit",
		"PANDOKOS_VAULT_KEK_TRANSIT_ADDRESS="+service.URL(),
		"PANDOKOS_VAULT_KEK_TRANSIT_KEY_NAME="+files.Key,
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_METHOD=token",
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_TOKEN_FILE="+files.TokenFile,
		"PANDOKOS_VAULT_KEK_TRANSIT_ORGANIZATION_KEYS_ENABLED=true",
		"PANDOKOS_EVENTS_RELAY_INTERVAL=100ms",
		"PANDOKOS_EVENTS_WEBHOOK_PRIVATE_HOSTS=localhost",
		"PANDOKOS_TELEMETRY_METRICS_PROMETHEUS=true",
	)
	w := &connectionWorld{stub: stub, service: service, extra: extra, of: map[string]*connected{}}
	w.world = newWorldOf(t, []string{"a", "b"}, extra...)
	w.inst.Canaries.Add(files.Token)
	w.inst.Canaries.Add(stub.IdP.ClientSecret())

	// The first tokens live one second, so that the stored ones are due after the upgrade and the next call has to
	// renew them with what the database holds.
	stub.IdP.SetExpiresIn(1)
	for _, name := range []string{"a", "b"} {
		w.connect(t, name)
	}
	return w
}

// connect makes the connections and the event destination of a tenant, plays the consent of the person and makes a
// first call through each.
func (w *connectionWorld) connect(t *testing.T, name string) {
	t.Helper()
	tn := w.tenants[name]
	c := &connected{before: map[string]string{}, signing: newDelivered(t)}
	w.of[name] = c
	c.orgID = idOf(t, w.cli(w.admin, "organization", "get", tn.Organization))

	account := idOf(t, w.cli(tn.Admin, "service-account", "create", "--tenant", tn.ID, "--role", "connection-user", "adapter"))
	keyFile := testutil.WriteSecret(t, "adapter-"+name, "")
	if err := os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	w.cli(tn.Admin, "key", "create", "--tenant", tn.ID, "--service-account", account, "--key-out", keyFile)
	c.connectionKey = readFile(t, keyFile)
	w.inst.Canaries.Add(c.connectionKey)

	create := func(connection string, flags ...string) {
		w.cli(tn.Admin, append(append([]string{"connection", "create", "--tenant", tn.ID, "--all-service-accounts"}, flags...), connection)...)
	}
	set := func(connection, value string) {
		w.cli(tn.Admin, "connection", "set-credential", "--tenant", tn.ID, "--secret-file", testutil.WriteSecret(t, name+"-"+connection, value), connection)
	}
	c.static = "synthetic-upgrade-connection-" + name + "-9d27a4c1"
	w.inst.Canaries.Add(c.static)
	create("static", "--base-url", w.stub.Private, "--private", "--scheme", "bearer")
	set("static", c.static)
	create("machine", "--base-url", w.stub.Private, "--private", "--scheme", "oauth2_client_credentials",
		"--token-url", w.stub.IdP.LoopbackTokenURL(), "--client-id", w.stub.IdP.ClientID(), "--scope", "read")
	set("machine", w.stub.IdP.ClientSecret())
	w.cli(tn.OrgKey, w.stub.ApplicationArgs(tn.Organization, application, testutil.WriteSecret(t, name+"-application", w.stub.IdP.ClientSecret()))...)
	create("person", "--scheme", "oauth2_authorization_code", "--application", application)
	var consent struct {
		AuthorizationURL string `json:"authorization_url"`
	}
	out := w.cli(tn.Admin, "connection", "consent", "--tenant", tn.ID, "-o", "json", "person")
	if err := json.Unmarshal([]byte(out), &consent); err != nil || consent.AuthorizationURL == "" {
		t.Fatalf("connection consent of tenant %s returned no address: %v", name, err)
	}
	if status, _, body := w.get(t, w.proc, w.stub.Consent(t, consent.AuthorizationURL), ""); status != 200 || !strings.Contains(body, `"connected"`) {
		t.Fatalf("the return of the consent of tenant %s: %d", name, status)
	}
	if name == "a" {
		create(onlyOfA, "--base-url", w.stub.Private, "--private", "--scheme", "bearer")
		set(onlyOfA, c.static)
	}
	for _, connection := range connectionNames {
		status, code, seen := w.through(t, w.proc, c.connectionKey, connection)
		if status != 200 || seen == "" {
			t.Fatalf("tenant %s: the first call through %s: %d %s", name, connection, status, code)
		}
		if connection != "static" {
			c.before[connection] = seen
		}
	}
	w.registerTokens()

	out = w.cli(tn.Admin, "event-destination", "create", "--tenant", tn.ID, "--url", c.signing.url+"/"+name, "-o", "json", "hook")
	var dest struct {
		Destination struct {
			ID string `json:"id"`
		} `json:"destination"`
		Signing string `json:"secret"`
	}
	if err := json.Unmarshal([]byte(out), &dest); err != nil || dest.Destination.ID == "" || dest.Signing == "" {
		t.Fatalf("event-destination create printed no destination and signing secret: %v", err)
	}
	c.destination = dest.Destination.ID
	w.inst.Canaries.Add(dest.Signing)
	c.signing.handler.Store(&receiver.Handler{Store: c.signing, Secrets: []string{dest.Signing}})
}

func (w *connectionWorld) registerTokens() {
	for _, token := range append(w.stub.IdP.Issued(), w.stub.IdP.IssuedRefresh()...) {
		w.inst.Canaries.Add(token)
	}
}

// get sends a GET to the inference listener and returns the status, the error code of Pandokos and the body.
func (w *connectionWorld) get(t *testing.T, p *instance.Process, path, key string) (int, string, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+p.Inference+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	w.inst.Canaries.Scan(t, "an answer of the inference listener", body)
	return resp.StatusCode, resp.Header.Get("X-Pandokos-Error"), string(body)
}

// through sends one call through a connection and returns the status, the error code and the credential that the
// API received with it (empty when it did not get the call).
func (w *connectionWorld) through(t *testing.T, p *instance.Process, key, connection string) (int, string, string) {
	t.Helper()
	path := fmt.Sprintf("/call-%d", w.calls.Add(1))
	status, code, _ := w.get(t, p, "/-/connections/"+connection+path, key)
	seen, _ := w.stub.Received(path)
	return status, code, seen
}

// serves asserts that an installation does for each tenant what it did before the upgrade: a model call arrives at
// the provider with that tenant's credential; each connection reaches the API with that tenant's own credential,
// the stored tokens renewed with what the database holds; an event delivered to its destination verifies with its
// signing secret.
func (w *connectionWorld) serves(t *testing.T, p *instance.Process) {
	t.Helper()
	w.stub.IdP.SetExpiresIn(3600)
	for _, name := range []string{"a", "b"} {
		tn, c := w.tenants[name], w.of[name]
		before := len(w.up.Requests())
		if status, text := p.Call(t, tn.InferenceKey, fakeprovider.ModelBasic); status != 200 {
			t.Errorf("tenant %s: a model call: %d\n%s", name, status, text)
		} else if reqs := w.up.Requests(); len(reqs) != before+1 || reqs[len(reqs)-1].Header.Get("Authorization") != "Bearer "+tn.Credential {
			t.Errorf("tenant %s: the provider did not receive this tenant's credential", name)
		}
		if status, code, seen := w.through(t, p, c.connectionKey, "static"); status != 200 || seen != c.static {
			t.Errorf("tenant %s: the call through static: %d %q, with this tenant's credential: %v", name, status, code, seen == c.static)
		}
		for _, connection := range []string{"machine", "person"} {
			issued := len(w.stub.IdP.Issued())
			status, code, seen := w.through(t, p, c.connectionKey, connection)
			now := w.stub.IdP.Issued()
			w.registerTokens()
			if status != 200 || len(now) != issued+1 || seen != now[len(now)-1] || seen == c.before[connection] {
				t.Errorf("tenant %s: the call through %s: %d %q, %d new tokens; want 200 with one renewed token", name, connection, status, code, len(now)-issued)
			}
		}
		n := c.signing.count()
		w.cliOn(t, p, tn.Admin, "event-destination", "test", "--tenant", tn.ID, c.destination)
		testutil.Eventually(t, 30*time.Second, "a delivery to tenant "+name+" that verifies with its signing secret", func() bool { return c.signing.count() > n })
	}
}

func (w *connectionWorld) cliOn(t *testing.T, p *instance.Process, keyFile string, args ...string) string {
	t.Helper()
	code, out, errs := p.CLI(t, keyFile, args...)
	if code != 0 {
		t.Fatalf("%s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, out, errs)
	}
	return out
}

// unwrapped are the organization keys of the service under which something was decrypted since the last Reset.
func (w *connectionWorld) unwrapped() map[string]bool {
	out := map[string]bool{}
	for _, r := range w.service.Requests() {
		if name, ok := strings.CutPrefix(r.Path, "/v1/transit/decrypt/"+orgKeyPrefix); ok {
			out[name] = true
		}
	}
	return out
}

// TestUpgradeWithConnectionsAndOrganizationKeys upgrades that world by the procedure of the guide (stop, migrate,
// start, upgrade complete), and then goes back by the backup taken before migrate.
func TestUpgradeWithConnectionsAndOrganizationKeys(t *testing.T) {
	t.Parallel()
	w := newConnectionWorld(t)
	for _, name := range []string{"a", "b"} {
		if !w.service.Namespace("").HasKey("transit", orgKeyPrefix+w.of[name].orgID) {
			t.Fatalf("the previous release made no key in the key service for organization %s", name)
		}
	}

	p := &Procedure{Old: w.inst.Bin, New: instance.Build(t), DB: w.db, Env: w.env, Canaries: w.inst.Canaries}
	p.Check(t)
	p.Prepare(t)
	dump := p.Backup(t)
	p.Stop(t, w.proc)
	w.service.Reset() // what follows is what the new release asks of the key service
	p.Migrate(t)
	proc := p.Start(t)
	p.Complete(t)

	t.Run("each tenant is served with its own credentials", func(t *testing.T) {
		w.serves(t, proc)
	})
	t.Run("each organization key opens under its own key of the service", func(t *testing.T) {
		got := w.unwrapped()
		for _, name := range []string{"a", "b"} {
			if !got[w.of[name].orgID] {
				t.Errorf("nothing was decrypted under the key of organization %s", name)
			}
		}
		platform := readFile(t, w.admin)
		testutil.Eventually(t, 90*time.Second, "organization_keys_pending to be 0", func() bool {
			req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+proc.Admin+"/metrics", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+platform)
			resp, err := proc.Client.Do(req)
			if err != nil {
				return false
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			for _, line := range strings.Split(string(body), "\n") {
				if strings.HasPrefix(line, "pandokos_vault_organization_keys_pending") {
					f := strings.Fields(line)
					return f[len(f)-1] == "0"
				}
			}
			return false
		})
		for _, name := range []string{"a", "b"} {
			out := w.cliOn(t, proc, w.admin, "kek", "list", "--organization", w.tenants[name].Organization)
			if !strings.Contains(out, orgKeyPrefix+w.of[name].orgID) || !strings.Contains(out, "in use") {
				t.Errorf("kek list does not show the key of organization %s in use:\n%s", name, out)
			}
		}
	})
	t.Run("a connection of one organization is not usable by the other", func(t *testing.T) {
		a, b := w.tenants["a"], w.tenants["b"]
		if status, code, seen := w.through(t, proc, w.of["a"].connectionKey, onlyOfA); status != 200 || seen != w.of["a"].static {
			t.Fatalf("tenant a's own call through %s: %d %q", onlyOfA, status, code)
		}
		if status, code, seen := w.through(t, proc, w.of["b"].connectionKey, onlyOfA); status != 404 || seen != "" {
			t.Errorf("tenant b's call through a connection of tenant a: %d %q, the API received it: %v; want 404 and no call", status, code, seen != "")
		}
		// The same commands succeed for who owns the object, so that a refusal is one of tenancy.
		for what, c := range map[string]struct {
			owner, other string
			args         []string
		}{
			"read a connection": {a.Admin, b.Admin, []string{"connection", "get", "--tenant", a.ID, onlyOfA}},
			"write a connection's credential": {a.Admin, b.Admin, []string{"connection", "set-credential", "--tenant", a.ID,
				"--secret-file", testutil.WriteSecret(t, "rewritten", w.of["a"].static), onlyOfA}},
			"read the application of the organization": {a.OrgKey, b.OrgKey, []string{"organization", "oauth-application", "get", a.Organization, application}},
		} {
			w.cliOn(t, proc, c.owner, c.args...)
			if code, _, _ := proc.CLI(t, c.other, c.args...); code == 0 {
				t.Errorf("tenant b's side could %s of tenant a", what)
			}
		}
	})
	t.Run("a provider credential belongs to the address of the migration", func(t *testing.T) {
		other := fakeprovider.New(t)
		a := w.tenants["a"]
		other.Accept(a.Credential)
		w.cliOn(t, proc, w.admin, "endpoint", "update", "--base-url", other.URL(), "--private", "openai", "default")
		var status int
		var text string
		testutil.Eventually(t, 30*time.Second, "a call to be refused at the new address", func() bool {
			status, text = proc.Call(t, a.InferenceKey, fakeprovider.ModelBasic)
			return status != 200
		})
		if !strings.Contains(text, "entered for another address") {
			t.Errorf("a call after the endpoint moved: %d\n%s\nwant the refusal of a credential of another address", status, text)
		}
		if n := len(other.Requests()); n != 0 {
			t.Errorf("the new address received %d calls", n)
		}
		w.cliOn(t, proc, w.admin, "endpoint", "update", "--base-url", w.up.URL(), "--private", "openai", "default")
		testutil.Eventually(t, 30*time.Second, "the calls to be served at the address of the migration again", func() bool {
			status, _ = proc.Call(t, a.InferenceKey, fakeprovider.ModelBasic)
			return status == 200
		})
	})
	if code := proc.Stop(t); code != 0 {
		t.Errorf("the upgraded instance exited %d", code)
	}

	t.Run("going back: the dump taken before migrate under the previous release", func(t *testing.T) {
		upgraded := fingerprint(t, w.db)
		back := dbtest.New(t)
		Restore(t, dump, back)
		env := append(back.Env(t), "PANDOKOS_LIMITS_TIME_ZONE="+w.zone, "PANDOKOS_TOKENS_PRIVATE_HOSTS=localhost")
		env = append(append(env, instance.VerboseEnv()...), w.extra...)
		old := w.inst.Bin.Serve(t, env)
		old.Ready(t)
		w.service.Reset()
		w.serves(t, old)
		got := w.unwrapped()
		for _, name := range []string{"a", "b"} {
			if !got[w.of[name].orgID] {
				t.Errorf("nothing was decrypted under the key of organization %s", name)
			}
		}
		if code := old.Stop(t); code != 0 {
			t.Errorf("the previous binary exited %d", code)
		}
		if fingerprint(t, w.db) != upgraded {
			t.Errorf("the upgraded database changed while the restored one was served")
		}
		w.inst.Canaries.Scan(t, "the log of the previous release on the restored database", []byte(old.Stdout.String()), []byte(old.Stderr.String()))
	})

	// The tokens are registered as they are issued: the complete logs are searched again at the end.
	for what, pr := range map[string]*instance.Process{"the previous release": w.proc, "this release": proc} {
		w.inst.Canaries.Scan(t, "the complete log of "+what, []byte(pr.Stdout.String()), []byte(pr.Stderr.String()))
	}
}

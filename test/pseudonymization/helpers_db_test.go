package pseudonymization_test

// What the database tests of the vault share: a database with the migrations of every module of the binary, the
// administration API with the routes and jobs that the module registers, a recognizer of the test, and the direct API
// over raw HTTP and SQL, so that the tests see what a caller and an operator see.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/testutil"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/idem"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psadmin"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/vaulttest"
)

type obj = map[string]any

// withIdempotency gives the handler the store of idempotency keys, which apitest.New leaves out.
func withIdempotency(o *admin.Options) {
	o.Idempotency = idem.NewStore(idem.Options{DB: apitest.BaseOptionsOf(o).DB, Retention: time.Hour})
}

const moduleName = "pseudonymization"

// vaultTables are the six tables of the module, in the order of the move.
var vaultTables = []string{"pseudonymization_settings", "pseudonymization_scope", "pseudonymization_counter",
	"pseudonymization_entry", "pseudonymization_person", "pseudonymization_person_entry"}

// movedTableNames are every table of the module that a move carries, in the order of the move.
var movedTableNames = append(slices.Clone(vaultTables), "pseudonymization_policy", "pseudonymization_binding")

func newDB(t testing.TB) *dbtest.Database {
	t.Helper()
	return dbtest.NewMigrated(t, dbtest.WithModules(composition.Declared()...))
}

// fakeRecognizer is the fake recognizer of the tests behind a server that a test can stop in the middle of a
// request or make fail. before, when set, runs once, while the next request waits for its answer: the moment between
// the two phases of a protect.
type fakeRecognizer struct {
	*personal.Recognizer
	catalogue *apitest.RecognizerCatalogue // what the administration API is told it finds
	srv       *httptest.Server
	inner     *httputil.ReverseProxy
	count     atomic.Int64 // requests to analyze
	mu        sync.Mutex
	before    func()
	status    int // not zero: every request is answered with it, echoing the body
	texts     []string
	// transport is that of the client; the default one when nil.
	transport http.RoundTripper
}

func newRecognizer(t testing.TB) *fakeRecognizer {
	t.Helper()
	f := &fakeRecognizer{Recognizer: personal.NewRecognizer(t), catalogue: apitest.NewRecognizerCatalogue()}
	_, address, _ := strings.Cut(f.Env()[0], "=")
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	f.inner = httputil.NewSingleHostReverseProxy(u)
	f.inner.ErrorLog = log.New(io.Discard, "", 0)
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(func() { f.srv.CloseClientConnections(); f.srv.Close() })
	return f
}

func (f *fakeRecognizer) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		f.inner.ServeHTTP(w, r)
		return
	}
	f.count.Add(1)
	body, _ := io.ReadAll(r.Body)
	var req struct{ Texts []string }
	_ = json.Unmarshal(body, &req)
	f.mu.Lock()
	before, status := f.before, f.status
	f.before = nil
	f.texts = req.Texts
	f.mu.Unlock()
	if before != nil {
		before()
	}
	if status != 0 {
		w.WriteHeader(status)
		_, _ = w.Write(body)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	f.inner.ServeHTTP(w, r)
}

// people tells it the names of persons, each word of the role name.
func (f *fakeRecognizer) people(names ...string) {
	for _, n := range names {
		f.Person(n)
	}
}

func (f *fakeRecognizer) addresses(all ...string) {
	for _, a := range all {
		f.Address(a)
	}
}

// emails tells it the e-mail addresses, which no rule of it verified.
func (f *fakeRecognizer) emails(all ...string) {
	for _, a := range all {
		f.Value("email", a)
	}
}

func (f *fakeRecognizer) once(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before = fn
}

func (f *fakeRecognizer) fail(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

func (f *fakeRecognizer) client(t testing.TB) *recognizer.Client {
	t.Helper()
	u, err := url.Parse(f.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := f.transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	return recognizer.New(recognizer.Options{Transport: transport, Address: u, RequestTimeout: 3 * time.Second, MaxRequestBytes: 1 << 20})
}

// countingKeys counts the calls of the key service and can look at what holds while one is made.
type countingKeys struct {
	vault.KeyProvider
	calls atomic.Int64
	mu    sync.Mutex
	seen  func()
	fails bool
}

func (c *countingKeys) Unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	c.note()
	c.mu.Lock()
	fails := c.fails
	c.mu.Unlock()
	if fails {
		return nil, vault.ErrUnwrap
	}
	return c.KeyProvider.Unwrap(ctx, version, wrapped, aad)
}

func (c *countingKeys) Wrap(ctx context.Context, plaintext, aad []byte) (string, []byte, error) {
	c.note()
	return c.KeyProvider.Wrap(ctx, plaintext, aad)
}

func (c *countingKeys) note() {
	c.calls.Add(1)
	c.mu.Lock()
	seen := c.seen
	c.mu.Unlock()
	if seen != nil {
		seen()
	}
}

// registry is the registrar the module registers with.
type registry struct {
	mu    sync.Mutex
	parts []admin.Part
	jobs  map[string]func(context.Context)
}

func (r *registry) Admin(p admin.Part) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.parts = append(r.parts, p)
}

func (r *registry) Job(_ module.Role, name string, run func(context.Context)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.jobs == nil {
		r.jobs = map[string]func(context.Context){}
	}
	r.jobs[name] = run
}

// server is one process with the administration role on a database.
type server struct {
	api  *apitest.API
	rec  *fakeRecognizer
	keys *countingKeys
	// What the module is given to record with.
	metrics *telemetry.Metrics
	spans   *tracetest.SpanRecorder
}

// newServer composes the administration API with the module's part, as the binary does. rec nil: no recognizer.
func newServer(t testing.TB, d *dbtest.Database, rec *fakeRecognizer, mutate ...func(*admin.Options)) *server {
	t.Helper()
	s := &server{rec: rec, keys: &countingKeys{KeyProvider: vaulttest.ProviderFor(t, d)}}
	resource, err := telemetry.NewResource(map[string]string{"service.instance.id": "test"}, "v0.0.0")
	if err != nil {
		t.Fatal(err)
	}
	s.metrics, err = telemetry.NewMetrics(telemetry.MetricsOptions{Resource: resource, Prometheus: true, Interval: time.Minute,
		ServiceVersion: "v0.0.0", Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.metrics.Shutdown(context.Background()) })
	tracer, spans := testutil.SpanRecorder(t)
	s.spans = spans
	var client *recognizer.Client
	var catalogues psadmin.Catalogues
	if rec != nil {
		client = rec.client(t)
		// As the binary does at start: a client that has read no catalogue sends no similar word.
		// A transport of the test is not a recognizer to read it from.
		if rec.transport == nil {
			if _, err := client.Info(t.Context()); err != nil {
				t.Fatalf("the catalogue of the recognizer: %v", err)
			}
		}
		if rec.catalogue != nil {
			catalogues = rec.catalogue
		}
	}
	register := func(o *admin.Options) {
		base := apitest.BaseOptionsOf(o)
		keys, err := vault.NewKeyring(vault.KeyringOptions{Provider: s.keys, DB: base.DB})
		if err != nil {
			t.Fatal(err)
		}
		reg := &registry{}
		// Shared as the binary shares it, so that the verdicts are counted.
		asks := psgateway.NewRecognizer(psgateway.RecognizerOptions{Client: client,
			Judged: func(m recognizer.Mark, v recognizer.Verdict) {
				s.metrics.PseudonymizationVerdict(m.String(), v.String())
			}})
		m := pseudonymization.New(pseudonymization.Options{Recognizer: client, Catalogues: catalogues, Asks: asks})
		if err := m.Register(module.Kernel{Logger: base.Logger, Now: time.Now, Roles: []module.Role{module.RoleAdmin},
			DB: map[module.Role]*store.DB{module.RoleAdmin: base.DB}, Keys: keys, Admin: o.Base,
			Telemetry: func() (*telemetry.Metrics, trace.TracerProvider) { return s.metrics, tracer }}, reg); err != nil {
			t.Fatal(err)
		}
		o.Parts = slices.DeleteFunc(o.Parts, func(p admin.Part) bool { return p.Owner == moduleName })
		o.Parts = append(o.Parts, reg.parts...)
	}
	s.api = apitest.NewOn(t, d, append(slices.Clone(mutate), register)...)
	return s
}

// world is an installation with the upgrade complete, a recognizer and one tenant with its owner.
type world struct {
	*server
	d          *dbtest.Database
	tid, owner string
}

func newWorld(t testing.TB, mutate ...func(*admin.Options)) *world {
	t.Helper()
	d := newDB(t)
	s := newServer(t, d, newRecognizer(t), mutate...)
	d.CompleteUpgrade(t)
	return worldOn(t, d, s)
}

func worldOn(t testing.TB, d *dbtest.Database, s *server) *world {
	t.Helper()
	tn, key := s.api.Tenant(t, apitest.UniqueName("vault"))
	return &world{server: s, d: d, tid: tn.ID, owner: key}
}

// with is the same tenant reached through another process.
func (w *world) with(s *server) *world { return &world{server: s, d: w.d, tid: w.tid, owner: w.owner} }

func (w *world) url(sub string) string { return "/v1/tenants/" + w.tid + "/pseudonymization" + sub }

func (w *world) send(t testing.TB, method, sub string, body any, hdr ...http.Header) *apitest.Response {
	t.Helper()
	var h http.Header
	if len(hdr) > 0 {
		h = hdr[0]
	}
	return w.api.Do(t, method, w.url(sub), w.owner, body, h)
}

func (w *world) post(t testing.TB, sub string, body any) *apitest.Response {
	t.Helper()
	return w.send(t, http.MethodPost, sub, body)
}

// must posts and demands 200. A failure prints the status and the code, never the body.
func (w *world) must(t testing.TB, sub string, body, into any) {
	t.Helper()
	r := w.post(t, sub, body)
	if r.Status != http.StatusOK {
		t.Fatalf("POST %s: %d %q (fields %v), want 200", sub, r.Status, r.Problem(), fields(r))
	}
	if into != nil {
		r.JSON(t, into)
	}
}

// refused demands the status and the problem code.
func refused(t testing.TB, what string, r *apitest.Response, status int, code string) {
	t.Helper()
	if r.Status != status || r.Problem() != code {
		t.Errorf("%s: %d %q (fields %v), want %d %q", what, r.Status, r.Problem(), fields(r), status, code)
	}
}

func fields(r *apitest.Response) (out []string) {
	var p struct {
		Errors []struct {
			Field string `json:"field"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(r.Body, &p)
	for _, e := range p.Errors {
		out = append(out, e.Field)
	}
	return out
}

func successor(r *apitest.Response) string {
	var p struct {
		Successor string `json:"successor"`
	}
	_ = json.Unmarshal(r.Body, &p)
	return p.Successor
}

// textList reads the texts of an answer, as strings or as objects with a member text.
type textList []string

func (l *textList) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	for _, r := range raw {
		var s string
		if json.Unmarshal(r, &s) != nil {
			var o struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(r, &o); err != nil {
				return err
			}
			s = o.Text
		}
		*l = append(*l, s)
	}
	return nil
}

type protectOut struct {
	Scope  string   `json:"scope"`
	Texts  textList `json:"texts"`
	Counts []struct {
		Kind           string `json:"kind"`
		Known, Created int
	} `json:"counts"`
	SimilarWords []struct {
		Given    string `json:"given"`
		TakenFor string `json:"taken_for"`
	} `json:"similar_words"`
	UnknownTokens []string `json:"unknown_tokens"`
	OrdinaryLeft  int      `json:"ordinary_left"`
}

type restoreOut struct {
	Texts      textList `json:"texts"`
	Restored   int      `json:"restored"`
	Unknown    []string `json:"unknown"`
	Incomplete []string `json:"incomplete"`
	Near       []string `json:"near"`
	Nested     []string `json:"nested"`
}

type scopeCounts struct {
	Scope   string `json:"scope"`
	Entries int    `json:"entries"`
	People  int    `json:"people"`
}

type eraseOut struct {
	Scopes    []scopeCounts `json:"scopes"`
	Unmatched []int         `json:"unmatched"`
}

type scopeOut struct {
	ID           string  `json:"id"`
	Name         *string `json:"name"`
	Restore      string  `json:"restore"`
	SimilarWords bool    `json:"similar_words"`
	RetiredInto  *string `json:"retired_into"`
	Entries      int     `json:"entries"`
	People       int     `json:"people"`
	CreatedAt    string  `json:"created_at"`
	ErasedAt     *string `json:"erased_at"`
}

func textsOf(texts []string) []obj {
	out := []obj{}
	for _, s := range texts {
		out = append(out, obj{"text": s})
	}
	return out
}

func (w *world) protect(t testing.TB, scope string, texts ...string) protectOut {
	t.Helper()
	var out protectOut
	w.must(t, "/protect", obj{"scope": scope, "texts": textsOf(texts)}, &out)
	if len(out.Texts) != len(texts) {
		t.Fatalf("protect: %d texts for %d", len(out.Texts), len(texts))
	}
	return out
}

// protected gives the one text of a protect.
func (w *world) protected(t testing.TB, scope, text string) string {
	t.Helper()
	return w.protect(t, scope, text).Texts[0]
}

func (w *world) restore(t testing.TB, scope string, texts ...string) restoreOut {
	t.Helper()
	var out restoreOut
	w.must(t, "/restore", obj{"scope": scope, "texts": texts}, &out)
	if len(out.Texts) != len(texts) {
		t.Fatalf("restore: %d texts for %d", len(out.Texts), len(texts))
	}
	return out
}

func (w *world) restored(t testing.TB, scope, text string) string {
	t.Helper()
	return w.restore(t, scope, text).Texts[0]
}

// person is a declared person with these names.
func person(id string, names ...string) obj {
	list := []obj{}
	for _, n := range names {
		list = append(list, declared(n))
	}
	return obj{"id": id, "names": list}
}

// declared is a name as these suites declare it: a name given as one text is looked for whole only, so one of two
// words, whose words the tests use one at a time, is given as its two parts.
func declared(name string) obj {
	if given, family, two := strings.Cut(name, " "); two {
		return obj{"given": given, "family": family}
	}
	return obj{"text": name}
}

func (w *world) register(t testing.TB, scope string, people ...obj) {
	t.Helper()
	w.must(t, "/people/register", obj{"scope": scope, "people": people}, nil)
}

func (w *world) retire(t testing.TB, scope, into string) {
	t.Helper()
	w.must(t, "/scopes/retire", obj{"scope": scope, "into": into}, nil)
}

func (w *world) erase(t testing.TB, scope string, selector obj) eraseOut {
	t.Helper()
	body := obj{"scope": scope}
	for k, v := range selector {
		body[k] = v
	}
	var out eraseOut
	w.must(t, "/erase", body, &out)
	return out
}

func (w *world) describe(t testing.TB, scope string) scopeOut {
	t.Helper()
	var out scopeOut
	w.must(t, "/scopes/describe", obj{"scope": scope}, &out)
	return out
}

var reToken = regexp.MustCompile(`<[^<>]*>`)

func tokensIn(s string) []string { return reToken.FindAllString(s, -1) }

func ctxFor(t testing.TB) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func (w *world) count(t testing.TB, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := w.api.Super(t).QueryRow(ctxFor(t), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	return n
}

func (w *world) exec(t testing.TB, sql string, args ...any) {
	t.Helper()
	if _, err := w.api.Super(t).Exec(ctxFor(t), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

// scopeID is the identifier of the scope with this clear name.
func (w *world) scopeID(t testing.TB, name string) (id string) {
	t.Helper()
	if err := w.api.Super(t).QueryRow(ctxFor(t), `SELECT id::text FROM pandokos.pseudonymization_scope
		WHERE tenant_id = $1::uuid AND name = $2`, w.tid, name).Scan(&id); err != nil {
		t.Fatalf("the scope: %v", err)
	}
	return id
}

// rows counts the rows the tenant has in each table of the module.
func rows(t testing.TB, d *dbtest.Database, tid string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, tbl := range vaultTables {
		out[tbl] = d.Count(t, `SELECT count(*)::int FROM pandokos.`+tbl+` WHERE tenant_id = $1::uuid`, tid)
	}
	return out
}

type auditRow struct {
	Action, ResourceType, ResourceID, Outcome, Reason string
	Detail                                            map[string]any
}

// audit returns the tenant's audit rows of the module, the oldest first.
func (w *world) audit(t testing.TB) (out []auditRow) {
	t.Helper()
	r, err := w.api.Super(t).Query(ctxFor(t), `SELECT action, resource_type, resource_id, outcome, reason, detail::text
		FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action LIKE 'pseudonymization%' ORDER BY occurred_at, id`, w.tid)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for r.Next() {
		var a auditRow
		var detail string
		if err := r.Scan(&a.Action, &a.ResourceType, &a.ResourceID, &a.Outcome, &a.Reason, &detail); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(detail), &a.Detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

const letters = "abcdefghijklmnopqrstuvwxyz"

// invented is a word that is in no list, built at run time: it serves as a canary.
func invented(prefix string) string {
	b := make([]byte, 9)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return prefix + string(b)
}

func digits(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	var s strings.Builder
	for _, x := range b {
		s.WriteString(strconv.Itoa(int(x) % 10))
	}
	return s.String()
}

// found lists the columns, as table.column, of the whole schema that hold the text, in any case, a bytea read as
// the characters of its bytes.
func found(t testing.TB, d *dbtest.Database, text string) (out []string) {
	t.Helper()
	// A connection of its own: a test that takes the database away ends the ones that were open.
	d.WithSuper(t, func(ctx context.Context, super *dbtest.SuperConn) { out = foundOn(ctx, t, super, text) })
	return out
}

func foundOn(ctx context.Context, t testing.TB, super *dbtest.SuperConn, text string) (out []string) {
	t.Helper()
	r, err := super.Query(ctx, `SELECT c.table_name, c.column_name, c.data_type FROM information_schema.columns c
		JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'pandokos' AND t.table_type = 'BASE TABLE' ORDER BY 1, 2`)
	if err != nil {
		t.Fatal(err)
	}
	var cols [][3]string
	for r.Next() {
		var c [3]string
		if err := r.Scan(&c[0], &c[1], &c[2]); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	r.Close()
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	for _, c := range cols {
		expr := `"` + c[1] + `"::text`
		if c[2] == "bytea" {
			expr = `encode("` + c[1] + `", 'escape')`
		}
		var has bool
		if err := super.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pandokos."`+c[0]+`" WHERE position(lower($1) IN lower(`+expr+`)) > 0)`, text).Scan(&has); err != nil {
			t.Fatalf("%s.%s: %v", c[0], c[1], err)
		}
		if has {
			out = append(out, c[0]+"."+c[1])
		}
	}
	return out
}

// everyKind is a default policy under which the direct API asks the recognizer for what the calls of these tests hold:
// with no policy it replaces only what the scope knows.
func everyKind() obj {
	return obj{"default": true, "kinds": []string{"person", "address", "email", "phone", "card", "bank_account"}}
}

// detecting writes that policy for the tenant of the world.
func (w *world) detecting(t testing.TB) *world {
	t.Helper()
	w.putPolicy(t, "standard", everyKind())
	return w
}

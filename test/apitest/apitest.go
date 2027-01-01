// Package apitest gives tests a migrated database with the administration API running in front
// of it: the handler of internal/kernel/admin behind httptest, a bootstrap platform key made with the
// code path of pandokos init, and a client of the generated package.
package apitest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/cbadmin"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/events"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gwadmin"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing/genaiprices"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	_ "github.com/pandokos/pandokos/internal/modules/pseudonymization/perm" // its permissions and role, as the binary declares them
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psadmin"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// API is one running administration API.
type API struct {
	DB    *dbtest.Database
	URL   string              // of the httptest server in front of admin.New
	Logs  *testutil.LogBuffer // the handler's logger, level debug
	Admin *store.DB           // the admin pool the handler uses

	// KeyProvider and Sealer are what the handler seals credentials with: a local provider on a
	// key of the database (dbtest.Database.KEKFile), the version that migration activated.
	KeyProvider vault.KeyProvider
	Keyring     *vault.Keyring // on KeyProvider and the admin pool
	Sealer      *vault.Sealer

	// People are the services of sprint 4.2 behind the handler of an API made by NewPeople.
	People *People

	// PublicOrigin is the origin that browsers of the API send as Origin when it is not the address
	// of the test server (auth.public_origin); empty: the address of the test server.
	PublicOrigin string

	srv         *httptest.Server
	handler     http.Handler // what admin.New returned: AdminStats reads its Stats
	platformKey string
	mu          sync.Mutex
	secrets     []string
	owners      map[string]string        // tenant ID -> key of its first administrator (the owner), made by Tenant
	tenantOrgs  map[string]*Organization // tenant ID -> the organization that made it
	super       *pgx.Conn
	root        testing.TB
	orgMu       sync.Mutex
	tenantsOrg  *Organization // the organization of the tenants made by Tenant
}

// Response is a raw response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

var reKey = regexp.MustCompile(authn.Pattern)

// New creates a migrated database and an API on it. The optional functions change the options
// of the handler before it is built (for example the clock).
func New(tb testing.TB, mutate ...func(*admin.Options)) *API {
	tb.Helper()
	return NewOn(tb, dbtest.NewMigrated(tb), mutate...)
}

// NewOn builds the same on a given, already migrated database; the database may be the pooled
// view of a Database.
func NewOn(tb testing.TB, d *dbtest.Database, mutate ...func(*admin.Options)) *API {
	tb.Helper()
	return NewWithServer(tb, d, nil, mutate...)
}

// NewWithServer is NewOn with a function that configures the HTTP server in front of the handler
// before it starts, as the administration listener's timeouts are (the tests of streamed exports
// give it a short WriteTimeout). A nil function changes nothing.
func NewWithServer(tb testing.TB, d *dbtest.Database, configure func(*http.Server), mutate ...func(*admin.Options)) *API {
	tb.Helper()
	a := &API{DB: d, Logs: &testutil.LogBuffer{}, root: tb}
	a.Admin = d.Open(tb, store.RoleAdmin)
	logger := telemetry.NewLogger(a.Logs, "debug")
	tb.Cleanup(func() { // what the handler logged as wrong, for a test that failed
		if !tb.Failed() {
			return
		}
		for _, line := range strings.Split(a.Logs.String(), "\n") {
			if strings.Contains(line, `"level":"ERROR"`) || strings.Contains(line, `"level":"WARN"`) {
				tb.Logf("handler log: %s", line)
			}
		}
	})
	auth, err := authn.New(authn.Options{
		DB: a.Admin, Logger: logger, Kinds: []authn.Kind{authn.KindTenant, authn.KindPlatform, authn.KindOrganization},
	})
	if err != nil {
		tb.Fatal(err)
	}
	a.KeyProvider = vaulttest.ProviderFor(tb, d)
	if a.Keyring, err = vault.NewKeyring(vault.KeyringOptions{Provider: a.KeyProvider, DB: a.Admin}); err != nil {
		tb.Fatal(err)
	}
	domain, err := vault.NewDomain("llm-gateway", "provider-credentials")
	if err != nil {
		tb.Fatal(err)
	}
	if a.Sealer, err = vault.NewSealer(a.Keyring, domain); err != nil {
		tb.Fatal(err)
	}
	brokerDomain, err := vault.NewDomain("credential-broker", "connection-credentials")
	if err != nil {
		tb.Fatal(err)
	}
	brokerSealer, err := vault.NewSealer(a.Keyring, brokerDomain)
	if err != nil {
		tb.Fatal(err)
	}
	kernelDomain, err := vault.NewDomain("kernel", "webhook-secret")
	if err != nil {
		tb.Fatal(err)
	}
	kernelSealer, err := vault.NewSealer(a.Keyring, kernelDomain)
	if err != nil {
		tb.Fatal(err)
	}
	zones, err := limits.NewZones(time.UTC)
	if err != nil {
		tb.Fatal(err)
	}
	// The composition of cmd/pandokos: the kit, the kernel's options, and the gateway's part, all built before
	// the mutate functions run (a test that changes the kit or the gateway does it through WithBase and
	// WithGateway, and the handler is composed again from what they left).
	st := &build{
		base: admin.BaseOptions{Logger: logger, DB: a.Admin, Zones: gwadmin.Zones(zones), PriceDetailRead: perm.PriceListRead},
		cb:   cbadmin.Options{Sealer: brokerSealer, Keys: a.Keyring},
		gw:   gwadmin.Options{Sealer: a.Sealer, Snapshot: genaiprices.Snapshot(), Zones: zones, Ledger: limits.NewLedger(a.Admin), OrganizationLedger: limits.NewOrganizationLedger(a.Admin)},
	}
	o := admin.Options{Authenticator: auth, Sealer: kernelSealer, Keyring: a.Keyring}
	o.Events.Types = outbox.Types(events.Types())
	// The defaults of the installation (sprint 4.3): support actions on, one hour by default; a test
	// of the switch changes them in its mutate function.
	o.Support.Enabled, o.Support.MaxDuration = true, time.Hour
	o.OrganizationOIDC = admin.OrganizationOIDCOptions{Enabled: true}
	st.compose(tb, &o)
	states.Store(&o, st)
	defer states.Delete(&o)
	for _, m := range mutate {
		m(&o)
	}
	if st.dirty {
		st.compose(tb, &o)
	}
	h, err := admin.New(o)
	if err != nil {
		tb.Fatal(err)
	}
	a.handler = h
	a.srv = httptest.NewUnstartedServer(a.recording(h))
	if configure != nil {
		configure(a.srv.Config)
	}
	a.srv.Start()
	tb.Cleanup(a.srv.Close)
	a.URL = a.srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := admin.Bootstrap(ctx, a.Admin, admin.BootstrapOptions{TTL: time.Hour, Description: "apitest"})
	if errors.Is(err, admin.ErrUsableKeyExists) {
		// A second API on a database that has its bootstrap key (a test of the switch of support actions): it has no key of its own.
		return a
	}
	if err != nil {
		tb.Fatalf("bootstrap: %v", err)
	}
	a.platformKey = res.Key.Reveal()
	a.track(a.platformKey)
	return a
}

// recording notes every key that appears in a response, so that Secrets is complete whatever
// code issued the key.
func (a *API) recording(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &teeWriter{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		for _, k := range reKey.FindAllString(rec.buf.String(), -1) {
			a.track(k)
		}
	})
}

type teeWriter struct {
	http.ResponseWriter
	buf bytes.Buffer
}

// Unwrap lets http.ResponseController reach the connection (deadlines, flushing) through the tee.
func (t *teeWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

func (t *teeWriter) Write(p []byte) (int, error) {
	t.buf.Write(p)
	return t.ResponseWriter.Write(p)
}

func (a *API) track(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, k := range a.secrets {
		if k == key {
			return
		}
	}
	a.secrets = append(a.secrets, key)
}

// Root returns the testing.TB the API was made with, for helpers that need one after the test body started.
func (a *API) Root() testing.TB { return a.root }

// PlatformKey returns the bootstrap platform key.
func (a *API) PlatformKey() string { return a.platformKey }

// Client returns a generated client that authenticates with key.
func (a *API) Client(key string) *adminapi.Client {
	return &adminapi.Client{BaseURL: a.URL, HTTP: a.srv.Client(), Key: func() string { return key }}
}

// Tenant creates a tenant through the API and returns it with the key of its first administrator. The platform
// creates no tenant (sprint 13.1): the tenant is made by the administrator of an organization that the API makes
// for its tenants on the first call (a maximum that the tests do not reach), and read back with the platform key.
func (a *API) Tenant(tb testing.TB, name string) (t adminapi.Tenant, adminKey string) {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id, key := a.tenantsOrganization(tb).Tenant(tb, name)
	got, err := a.Client(a.platformKey).GetTenant(ctx, adminapi.GetTenantInput{Tenant: id})
	if err != nil {
		tb.Fatalf("read tenant %s: %v", name, err)
	}
	return *got, key
}

// TenantsOrganization is the organization of the tenants that Tenant creates.
func (a *API) TenantsOrganization(tb testing.TB) *Organization { return a.tenantsOrganization(tb) }

// tenantsOrganization is the organization of the tenants that Tenant creates.
func (a *API) tenantsOrganization(tb testing.TB) *Organization {
	tb.Helper()
	a.orgMu.Lock()
	defer a.orgMu.Unlock()
	if a.tenantsOrg == nil {
		a.tenantsOrg = a.Organization(tb, UniqueName("tenants"), 100000)
	}
	return a.tenantsOrg
}

// Credential registers a provider credential for the tenant through the API, with the key of
// its administrator and fixtures.CanaryCredential as the secret, and returns its metadata. The
// label must be unique among the tenant's credentials of that provider.
func (a *API) Credential(tb testing.TB, tenantID, adminKey, provider, label string) adminapi.Credential {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := a.Client(adminKey).CreateCredential(ctx, adminapi.CreateCredentialInput{Tenant: tenantID,
		Body: adminapi.CredentialCreate{Provider: provider, Label: label, Secret: fixtures.CanaryCredential}})
	if err != nil {
		tb.Fatalf("create credential %s: %v", label, err)
	}
	return *out
}

// Catalogue is what Catalog creates.
type Catalogue struct {
	Provider adminapi.Provider
	Endpoint adminapi.Endpoint // the default endpoint of Provider
	All      adminapi.Model    // availability all
	Selected adminapi.Model    // availability selected: granted to nobody
}

// Catalog creates, with the platform key, a provider (family openai), its endpoint and two models,
// one available to all tenants and one `selected`, and returns them. Every name is new.
func (a *API) Catalog(tb testing.TB) Catalogue {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := a.Client(a.platformKey)
	var out Catalogue
	p, err := c.CreateProvider(ctx, adminapi.CreateProviderInput{Body: adminapi.ProviderCreate{Name: UniqueName("synthetic"), ApiFamily: adminapi.ApiFamilyOpenai}})
	if err != nil {
		tb.Fatalf("create provider: %v", err)
	}
	out.Provider = *p
	e, err := c.CreateEndpoint(ctx, adminapi.CreateEndpointInput{Provider: p.Name, Body: adminapi.EndpointCreate{Name: UniqueName("ep"), BaseURL: "https://synthetic.invalid"}})
	if err != nil {
		tb.Fatalf("create endpoint: %v", err)
	}
	out.Endpoint = *e
	all, err := c.CreateModel(ctx, adminapi.CreateModelInput{Body: adminapi.ModelCreate{Provider: p.Name, Name: UniqueName("synthetic-model"), Availability: adminapi.ModelAvailabilityAll}})
	if err != nil {
		tb.Fatalf("create model: %v", err)
	}
	out.All = *all
	sel, err := c.CreateModel(ctx, adminapi.CreateModelInput{Body: adminapi.ModelCreate{Provider: p.Name, Name: UniqueName("synthetic-model"), Availability: adminapi.ModelAvailabilitySelected}})
	if err != nil {
		tb.Fatalf("create model: %v", err)
	}
	out.Selected = *sel
	return out
}

// Do sends a raw request. body is nil, a string or []byte (sent as it is), or any value (sent
// as JSON). A body gets Content-Type application/json unless hdr sets one.
func (a *API) Do(tb testing.TB, method, path, key string, body any, hdr http.Header) *Response {
	tb.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	case []byte:
		rd = bytes.NewReader(b)
	default:
		enc, err := json.Marshal(b)
		if err != nil {
			tb.Fatal(err)
		}
		rd = bytes.NewReader(enc)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, a.URL+path, rd)
	if err != nil {
		tb.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	resp, err := a.srv.Client().Do(req)
	if err != nil {
		tb.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		tb.Fatal(err)
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: b}
}

// Secrets returns the forms (testutil.KeyForms) of every key issued through a.
func (a *API) Secrets() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, k := range a.secrets {
		out = append(out, testutil.KeyForms(k)...)
	}
	return out
}

// Super returns one superuser connection of the database, made on the first call and kept for the
// life of the test (a new connection for every call would exhaust the server).
func (a *API) Super(tb testing.TB) *pgx.Conn {
	tb.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.super == nil {
		a.super = a.DB.Super(a.root) // on the test that made the API: a sub-test would close it too early
	}
	return a.super
}

// Tables returns the names of the tables of schema pandokos, from the catalogue.
func (a *API) Tables(tb testing.TB) []string {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := a.Super(tb).Query(ctx, `SELECT c.relname FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p') ORDER BY 1`)
	if err != nil {
		tb.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			tb.Fatal(err)
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		tb.Fatal(err)
	}
	return names
}

// Snapshot returns every row of every table of the schema (the tables in exclude left out) as
// one JSON text, read as superuser. Two snapshots are equal when nothing changed.
func (a *API) Snapshot(tb testing.TB, exclude ...string) string {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var sb strings.Builder
	for _, name := range a.Tables(tb) {
		skip := false
		for _, e := range exclude {
			// The head of a chain (sprint 6.2) moves with the rows of its log: whoever excludes
			// the log excludes its head.
			skip = skip || e == name || e == "audit_event" && name == "audit_chain" || e == "platform_audit_event" && name == "platform_audit_chain"
		}
		if skip {
			continue
		}
		var s string
		if err := a.Super(tb).QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text)::text, '[]') FROM pandokos.`+pgxIdent(name)+` t`).Scan(&s); err != nil {
			tb.Fatalf("snapshot of %s: %v", name, err)
		}
		sb.WriteString(name + ": " + s + "\n")
	}
	return sb.String()
}

// SnapshotTenant returns the rows of one tenant, in every table that has a tenant_id and in the
// tenant table itself, as one JSON text.
func (a *API) SnapshotTenant(tb testing.TB, tenantID string) string {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var sb strings.Builder
	for _, name := range a.Tables(tb) {
		col := "tenant_id"
		if name == "tenant" {
			col = "id"
		}
		var has bool
		if err := a.Super(tb).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'pandokos' AND table_name = $1 AND column_name = $2)`, name, col).Scan(&has); err != nil {
			tb.Fatal(err)
		}
		if !has {
			continue
		}
		var s string
		if err := a.Super(tb).QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text)::text, '[]') FROM pandokos.`+pgxIdent(name)+` t WHERE t.`+col+` = $1::uuid`, tenantID).Scan(&s); err != nil {
			tb.Fatalf("snapshot of %s: %v", name, err)
		}
		sb.WriteString(name + ": " + s + "\n")
	}
	return sb.String()
}

func pgxIdent(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// build is what NewWithServer composes the handler from: the kit's options, the gateway's and the broker's. A
// mutate function reaches it through WithBase, WithGateway, WithBroker and WithBrokerSealer.
type build struct {
	base  admin.BaseOptions
	gw    gwadmin.Options
	cb    cbadmin.Options
	dirty bool
}

// states maps the options a mutate function receives to the build they belong to.
var states sync.Map // *admin.Options -> *build

// compose builds the kit and the modules' parts from b and sets them in o: Base, and the parts of llm-gateway,
// credential-broker and pseudonymization in o.Parts (after the parts o already holds from other owners). The broker's part is left out
// while it has no route.
func (b *build) compose(tb testing.TB, o *admin.Options) {
	tb.Helper()
	base, err := admin.NewBase(b.base)
	if err != nil {
		tb.Fatal(err)
	}
	gw := b.gw
	gw.Base = base
	h, err := gwadmin.New(gw)
	if err != nil {
		tb.Fatal(err)
	}
	var parts []admin.Part
	for _, p := range o.Parts {
		if p.Owner != gwadmin.Owner && p.Owner != cbadmin.Owner {
			parts = append(parts, p)
		}
	}
	parts = append(parts, h.Part())
	cb := b.cb
	cb.Base = base
	if p := cbadmin.New(cb).Part(); !reflect.ValueOf(p.Routes).IsZero() {
		parts = append(parts, p)
	}
	// Pseudonymization's part, unless the options already hold one of their own.
	if !slices.ContainsFunc(parts, func(p admin.Part) bool { return p.Owner == psadmin.Owner }) {
		lists := names.Load()
		parts = append(parts, psadmin.New(psadmin.Options{Logger: base.Logger(), Lists: lists,
			Store:    psstore.New(psstore.Options{DB: base.DB(), Keys: o.Keyring, Lists: lists, Logger: base.Logger()}),
			Upgraded: base.DB().UpgradeCompleted, Catalogues: NewRecognizerCatalogue()}).Part())
	}
	o.Base, o.Parts = base, parts
	b.dirty = false
}

func buildOf(o *admin.Options) *build {
	st, ok := states.Load(o)
	if !ok {
		panic("apitest: WithBase and WithGateway work inside the options of apitest.New and its variants")
	}
	return st.(*build)
}

// WithBase returns a mutate function that changes the options of the kit (the clock, the pin, the pool, the
// logger); the handler is composed again from them.
func WithBase(f func(*admin.BaseOptions)) func(*admin.Options) {
	return func(o *admin.Options) {
		st := buildOf(o)
		f(&st.base)
		st.dirty = true
	}
}

// WithGateway returns a mutate function that changes the options of the gateway's handlers (the validator,
// the price refresh, the unknown-price policy).
func WithGateway(f func(*gwadmin.Options)) func(*admin.Options) {
	return func(o *admin.Options) {
		st := buildOf(o)
		f(&st.gw)
		st.dirty = true
	}
}

// WithBroker returns a mutate function that sets the options of the credential broker: the networks that private
// connections may reach (none by default).
func WithBroker(opts credentialbroker.Options) func(*admin.Options) {
	return func(o *admin.Options) {
		st := buildOf(o)
		st.cb.PrivateNetworks = opts.PrivateNetworks
		st.cb.Consent.RedirectURI = opts.RedirectURI
		st.dirty = true
	}
}

// WithBrokerSealer returns a mutate function that replaces the sealer of the broker's handlers (a key provider
// that fails).
func WithBrokerSealer(s *vault.Sealer) func(*admin.Options) {
	return func(o *admin.Options) {
		st := buildOf(o)
		st.cb.Sealer = s
		st.dirty = true
	}
}

// BaseOptionsOf returns a copy of the options the kit of o was built from, for a test that builds the
// handler again with a kit of its own (a logger it reads). It works inside a mutate function.
func BaseOptionsOf(o *admin.Options) admin.BaseOptions { return buildOf(o).base }

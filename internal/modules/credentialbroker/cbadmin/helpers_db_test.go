package cbadmin_test

// The administration of connections over the real handler of test/apitest (sprint 15.1).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/idem"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker"
	"github.com/pandokos/pandokos/test/apitest"
)

type connectionJSON struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	BaseURL     string `json:"base_url"`
	Private     bool   `json:"private"`
	Enabled     bool   `json:"enabled"`
	Scheme      struct {
		Type       string  `json:"type"`
		HeaderName *string `json:"header_name"`
		Username   *string `json:"username"`
	} `json:"scheme"`
	Access struct {
		All             bool     `json:"all"`
		ServiceAccounts []string `json:"service_accounts"`
	} `json:"access"`
	Credential *struct {
		Fingerprint string    `json:"fingerprint"`
		Hint        string    `json:"hint"`
		KeyVersion  int       `json:"key_version"`
		WrittenAt   time.Time `json:"written_at"`
	} `json:"credential"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type obj = map[string]any

// withIdempotency gives the handler the store of idempotency keys, which apitest.New leaves out.
func withIdempotency(o *admin.Options) {
	o.Idempotency = idem.NewStore(idem.Options{DB: apitest.BaseOptionsOf(o).DB, Retention: time.Hour})
}

// world is an installation with the upgrade complete, one tenant and its owner.
type world struct {
	api   *apitest.API
	tid   string
	owner string // the key of the tenant's owner
}

// newAPI returns an API whose upgrade to the schema of this sprint is not yet declared complete.
func newAPI(t *testing.T, mutate ...func(*admin.Options)) *apitest.API {
	t.Helper()
	return apitest.New(t, mutate...)
}

func newWorld(t *testing.T, mutate ...func(*admin.Options)) *world {
	t.Helper()
	api := newAPI(t, mutate...)
	api.DB.CompleteUpgrade(t)
	return worldOn(t, api)
}

func worldOn(t *testing.T, api *apitest.API) *world {
	t.Helper()
	tn, key := api.Tenant(t, apitest.UniqueName("conn"))
	return &world{api: api, tid: tn.ID, owner: key}
}

func privateNetworks(t *testing.T, prefixes ...string) func(*admin.Options) {
	t.Helper()
	var nets []netip.Prefix
	for _, p := range prefixes {
		nets = append(nets, netip.MustParsePrefix(p))
	}
	return apitest.WithBroker(credentialbroker.Options{PrivateNetworks: nets})
}

// path is /v1/tenants/{t}/connections followed by the segments.
func (w *world) path(segments ...string) string {
	return "/v1/tenants/" + w.tid + "/connections" + strings.Join(append([]string{""}, segments...), "/")
}

func (w *world) do(t testing.TB, method, path string, body any, hdr ...http.Header) *apitest.Response {
	t.Helper()
	var h http.Header
	if len(hdr) > 0 {
		h = hdr[0]
	}
	return w.api.Do(t, method, path, w.owner, body, h)
}

// ok demands the status and returns the connection of the answer.
func ok(t testing.TB, r *apitest.Response, status int) connectionJSON {
	t.Helper()
	if r.Status != status {
		t.Fatalf("status %d, want %d\n%s", r.Status, status, r.Body)
	}
	var c connectionJSON
	r.JSON(t, &c)
	return c
}

// refused demands the status and the problem code.
func refused(t testing.TB, what string, r *apitest.Response, status int, code string) {
	t.Helper()
	if r.Status != status || r.Problem() != code {
		t.Errorf("%s: %d %q, want %d %q\n%s", what, r.Status, r.Problem(), status, code, r.Body)
	}
}

func fields(r *apitest.Response) []string {
	var p struct {
		Errors []struct {
			Field string `json:"field"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(r.Body, &p)
	var out []string
	for _, e := range p.Errors {
		out = append(out, e.Field)
	}
	return out
}

// body is a connection that is accepted, with the members of extra over it.
func body(name string, extra ...obj) obj {
	b := obj{"name": name, "base_url": "https://api.example.test/v1", "scheme": obj{"type": "bearer"}}
	for _, e := range extra {
		for k, v := range e {
			b[k] = v
		}
	}
	return b
}

func (w *world) create(t testing.TB, b obj) connectionJSON {
	t.Helper()
	return ok(t, w.do(t, "POST", w.path(), b), 201)
}

func (w *world) get(t testing.TB, name string) connectionJSON {
	t.Helper()
	return ok(t, w.do(t, "GET", w.path(name), nil), 200)
}

func (w *world) patch(t testing.TB, name string, b obj) connectionJSON {
	t.Helper()
	return ok(t, w.do(t, "PATCH", w.path(name), b), 200)
}

func (w *world) write(t testing.TB, name, value string) connectionJSON {
	t.Helper()
	return ok(t, w.do(t, "PUT", w.path(name, "credential"), obj{"secret": value}), 200)
}

func (w *world) serviceAccount(t *testing.T, name string) string {
	t.Helper()
	var sa struct {
		ID string `json:"id"`
	}
	r := w.do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", obj{"name": name})
	if r.Status != 201 {
		t.Fatalf("create the service account %s: %d %s", name, r.Status, r.Body)
	}
	r.JSON(t, &sa)
	return sa.ID
}

func (w *world) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := w.api.Super(t).QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	return n
}

// rows is the number of connections and of stored credentials of the tenant.
func (w *world) rows(t *testing.T) (connections, stored int) {
	t.Helper()
	return w.count(t, `SELECT count(*)::int FROM pandokos.connection WHERE tenant_id = $1::uuid`, w.tid),
		w.count(t, `SELECT count(*)::int FROM pandokos.connection_credential WHERE tenant_id = $1::uuid`, w.tid)
}

type auditRow struct {
	Action, ResourceType, ResourceID, ActorType, ActorName, RequestID, Outcome string
	Detail                                                                     map[string]any
}

// audit lists the rows of the tenant's log for connections and their credentials and data keys, oldest first.
func (w *world) audit(t *testing.T) []auditRow {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := w.api.Super(t).Query(ctx, `SELECT action, resource_type, resource_id, actor_type, COALESCE(actor_name, ''), COALESCE(request_id, ''), outcome, detail
		FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND (action LIKE 'connection%' OR action = 'data_key.create') ORDER BY id`, w.tid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var a auditRow
		var detail []byte
		if err := rows.Scan(&a.Action, &a.ResourceType, &a.ResourceID, &a.ActorType, &a.ActorName, &a.RequestID, &a.Outcome, &detail); err != nil {
			t.Fatal(err)
		}
		if len(detail) > 0 {
			if err := json.Unmarshal(detail, &a.Detail); err != nil {
				t.Fatal(err)
			}
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func actions(rows []auditRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Action)
	}
	return slices.Clone(out)
}

package pseudonymization_test

// The values of a vault read whole, for the export of a tenant: T-2079, T-2080 and T-2081.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psadmin"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

type vaultLine struct {
	ScopeID    string `json:"scope_id"`
	Scope      string `json:"scope"`
	Token      string `json:"token"`
	Kind       string `json:"kind"`
	Value      string `json:"value"`
	CreatedAt  string `json:"created_at"`
	LastUsedOn string `json:"last_used_on"`
	People     []struct {
		ID     string `json:"id"`
		Number int    `json:"number"`
		Active bool   `json:"active"`
	} `json:"people"`
}

// word is a token as an audit row writes it: without its brackets.
func (l vaultLine) word() string { return strings.Trim(l.Token, "<>") }

func vaultLines(t testing.TB, body []byte) (out []vaultLine) {
	t.Helper()
	if len(body) == 0 {
		return nil
	}
	if body[len(body)-1] != '\n' {
		t.Fatal("the stream does not end with a whole line")
	}
	for _, raw := range bytes.Split(body[:len(body)-1], []byte{'\n'}) {
		var l vaultLine
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&l); err != nil {
			t.Fatalf("a line is not a value of the vault: %v", err)
		}
		out = append(out, l)
	}
	return out
}

func (w *world) exportValues(t testing.TB, body obj) []vaultLine {
	t.Helper()
	r := w.post(t, "/values/export", body)
	if r.Status != http.StatusOK {
		t.Fatalf("export: %d %q (fields %v)", r.Status, r.Problem(), fields(r))
	}
	if got := r.Header.Get("Content-Type"); got != "application/x-ndjson" {
		t.Errorf("the content type is %q", got)
	}
	return vaultLines(t, r.Body)
}

// exportRows are the audit rows of exports, the oldest first.
func (w *world) exportRows(t testing.TB) (out []auditRow) {
	t.Helper()
	for _, a := range w.audit(t) {
		if a.Action == "pseudonymization.export" {
			out = append(out, a)
		}
	}
	return out
}

func rowTokens(a auditRow) (out []string) {
	list, _ := a.Detail["tokens"].([]any)
	for _, v := range list {
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}

// many fills a scope with n declared values, fifteen for each person.
func (w *world) many(t testing.TB, scope string, n int) {
	t.Helper()
	var people []obj
	for i := 0; i*15 < n; i++ {
		var others []obj
		for j := range min(15, n-i*15) {
			others = append(others, obj{"label": "TICKET", "value": "tk-" + strconv.Itoa(i) + "-" + strconv.Itoa(j)})
		}
		people = append(people, obj{"id": "many-" + strconv.Itoa(i), "others": others})
	}
	w.register(t, scope, people...)
}

// T-2079: every token of every scope once, with the value that restore gives for it.
func TestExportVaultValues(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	first, last, other, second := invented("Zq"), invented("Qv"), invented("Zk"), invented("Zm")
	phone := "39" + digits(10)
	w.rec.people(first+" "+last, other, second)

	w.must(t, "/scopes/configure", obj{"scope": "kept", "restore": "exact"}, nil)
	w.register(t, "plain", obj{"id": "person-1", "names": []obj{{"given": first, "family": last}}, "phones": []string{phone}})
	w.protect(t, "plain", strings.ToUpper(other)+" scrive a "+second)
	w.protect(t, "kept", strings.ToUpper(other)+" e "+second)
	w.protect(t, "old", other)
	w.protect(t, "new", second)
	w.retire(t, "old", "new")
	w.protect(t, "gone", other)
	w.erase(t, "gone", obj{"all": true})
	w.protect(t, "empty-later", other)
	// An entry that was not used for a long time stays as old as it was.
	w.exec(t, `UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 300 WHERE tenant_id = $1::uuid`, w.tid)

	entries := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid`, w.tid)
	lines := w.exportValues(t, obj{})
	if len(lines) != entries {
		t.Fatalf("%d lines for %d entries", len(lines), entries)
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid AND last_used_on <> CURRENT_DATE - 300`, w.tid); n != 0 {
		t.Errorf("the export wrote the day of use of %d entries", n)
	}

	var scopes []string
	seen := map[string]bool{}
	for _, l := range lines {
		if len(scopes) == 0 || scopes[len(scopes)-1] != l.Scope {
			scopes = append(scopes, l.Scope)
		}
		if seen[l.Scope+" "+l.Token] {
			t.Errorf("the token %s of %s is there twice", l.Token, l.Scope)
		}
		seen[l.Scope+" "+l.Token] = true
		if l.ScopeID != w.scopeID(t, l.Scope) || l.CreatedAt == "" || len(l.LastUsedOn) != len("2026-01-02") {
			t.Errorf("a line of %s: the identifier or a date is wrong", l.Scope)
		}
	}
	// The order of the scopes is that of their creation; the erased one is in no line.
	if want := []string{"kept", "plain", "old", "new", "empty-later"}; !slices.Equal(scopes, want) {
		t.Errorf("the scopes are %v, want %v", scopes, want)
	}
	// Each value is what restore gives for its token alone, with the options of the scope.
	people := 0
	for _, l := range lines {
		if got := w.restored(t, l.Scope, l.Token); got != l.Value {
			t.Errorf("%s of %s: the value of the export is not what restore gives", l.Token, l.Scope)
		}
		for _, p := range l.People {
			if l.Scope != "plain" || p.ID != "person-1" || p.Number != 1 || !p.Active {
				t.Errorf("%s of %s: the person %+v", l.Token, l.Scope, p)
			}
			people++
		}
	}
	// The two words of the declared name and the phone.
	if people != 3 {
		t.Errorf("%d lines hold the declared person, want 3", people)
	}

	// The scopes of the body, in the order of creation whatever the order asked, each once.
	// A retired scope is asked by its name like any other.
	two := w.exportValues(t, obj{"scopes": []string{"new", "old", "gone", "kept", "new"}})
	var named []string
	for _, l := range two {
		if len(named) == 0 || named[len(named)-1] != l.Scope {
			named = append(named, l.Scope)
		}
	}
	if !slices.Equal(named, []string{"kept", "old", "new"}) {
		t.Errorf("the scopes asked give %v", named)
	}
	before := len(w.exportRows(t))
	r := w.post(t, "/values/export", obj{"scopes": []string{"plain", "nobody"}})
	refused(t, "an unknown scope", r, http.StatusNotFound, "not_found")
	if after := len(w.exportRows(t)); after != before {
		t.Errorf("a refused export wrote %d rows", after-before)
	}
	for _, v := range []string{first, last, second, phone} {
		if strings.Contains(string(r.Body), v) || strings.Contains(w.api.Logs.String(), v) {
			t.Error("a value is in a refusal or in the log")
		}
	}
}

// T-2080: who may read a whole vault.
func TestExportVaultValuesPermission(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	name := invented("Zq")
	w.rec.people(name)
	w.protect(t, "c", name)

	_, without := w.caller(t, "pseudonymization:manage", "pseudonymization:restore", "pseudonymization:protect")
	for _, body := range []obj{{}, {"scopes": []string{"c"}}} {
		r := without.Do(t, "POST", w.url("/values/export"), body, nil)
		refused(t, "without the permission", r, http.StatusForbidden, "forbidden")
		if strings.Contains(string(r.Body), name) {
			t.Error("a value is in the refusal")
		}
	}
	if n := len(w.exportRows(t)); n != 0 {
		t.Errorf("a refused export wrote %d rows", n)
	}
	_, with := w.caller(t, "pseudonymization:export")
	if r := with.Do(t, "POST", w.url("/values/export"), obj{}, nil); r.Status != http.StatusOK || len(vaultLines(t, r.Body)) != 1 {
		t.Errorf("with the permission: %d %q", r.Status, r.Problem())
	}

	// No value of another tenant, by name or in whole.
	other := worldOn(t, w.d, w.server).detecting(t)
	theirs := invented("Qv")
	w.rec.people(theirs)
	if out := other.protected(t, "c", theirs); strings.Contains(out, theirs) {
		t.Fatal("the value of the other tenant is not in its vault")
	}
	for _, l := range w.exportValues(t, obj{}) {
		if l.Value == theirs {
			t.Error("the export holds a value of another tenant")
		}
	}
	refused(t, "the other tenant", w.api.Do(t, "POST", other.url("/values/export"), w.owner, obj{}, nil), http.StatusNotFound, "not_found")
	if r := w.api.Do(t, "POST", w.url("/values/export"), w.api.PlatformKey(), obj{}, nil); r.Status != http.StatusForbidden && r.Status != http.StatusNotFound {
		t.Errorf("the platform: %d", r.Status)
	}

	for _, state := range []string{"suspended", "deleting"} {
		w.d.SuperExecReplica(t, state, `UPDATE pandokos.tenant SET state = '`+state+`' WHERE id = $1::uuid`, w.tid)
		r := w.api.Do(t, "POST", w.url("/values/export"), w.owner, obj{}, nil)
		refused(t, "a tenant "+state, r, http.StatusForbidden, "tenant_suspended")
		w.d.SuperExecReplica(t, state+" back", `UPDATE pandokos.tenant SET state = 'active' WHERE id = $1::uuid`, w.tid)
	}
}

// exporter is the handler of the module on the storage of a world, called with no server between, so that a test
// sees each write of the stream as it happens.
type exporter struct {
	s   *psadmin.Server
	ctx context.Context
}

func newExporter(t *testing.T, record func(context.Context, store.Tx, tenant.ID, audit.Event) error) (*world, exporter) {
	t.Helper()
	d := newDB(t)
	var db *store.DB
	s := newServer(t, d, newRecognizer(t), func(o *admin.Options) { db = apitest.BaseOptionsOf(o).DB })
	d.CompleteUpgrade(t)
	w := worldOn(t, d, s)
	keys, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, d), DB: db})
	if err != nil {
		t.Fatal(err)
	}
	id, err := tenant.ParseID(w.tid)
	if err != nil {
		t.Fatal(err)
	}
	ctx := authz.WithPrincipal(ctxFor(t), authz.Principal{Kind: authz.KindServiceAccount, ID: w.tid, TenantID: id})
	h := psadmin.New(psadmin.Options{Logger: slog.New(slog.DiscardHandler), Store: psstore.New(psstore.Options{DB: db, Keys: keys}),
		Upgraded: func(context.Context, int) (bool, error) { return true, nil }, Record: record})
	return w, exporter{s: h, ctx: ctx}
}

func (e exporter) stream(t *testing.T, tid string) *adminapi.Stream {
	t.Helper()
	out, err := e.s.ExportVaultValues(e.ctx, adminapi.ExportVaultValuesInput{Tenant: tid})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// watched is the writer of a stream: it sees each write, and may fail.
type watched struct {
	out    bytes.Buffer
	writes int
	seen   func(chunk []byte)
	fail   int // the write that fails, 0 for none
}

var errGone = errors.New("the client has gone")

func (w *watched) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == w.fail {
		return 0, errGone
	}
	if w.seen != nil {
		w.seen(p)
	}
	return w.out.Write(p)
}

// T-2081: a row of audit for each piece, committed before a value of the piece is written.
func TestExportVaultValuesAudit(t *testing.T) {
	t.Parallel()
	t.Run("a row for each piece, before its values", func(t *testing.T) {
		t.Parallel()
		w, e := newExporter(t, nil)
		w.many(t, "big", 450)
		w.many(t, "small", 3)
		written := 0
		out := &watched{seen: func(chunk []byte) {
			lines := vaultLines(t, chunk)
			if len(lines) > 200 {
				t.Errorf("a write holds %d lines: more than a piece is held", len(lines))
			}
			for _, l := range lines {
				// Asked on another connection, which sees only what is committed.
				if n := w.count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid
					AND action = 'pseudonymization.export' AND resource_id = $2 AND detail->'tokens' ? $3`, w.tid, l.ScopeID, l.word()); n != 1 {
					t.Fatalf("a value is written and %d committed rows hold its token", n)
				}
			}
			written += len(lines)
		}}
		if err := e.stream(t, w.tid).Write(e.ctx, out); err != nil {
			t.Fatal(err)
		}
		if written != 453 {
			t.Errorf("%d lines, want 453", written)
		}
		var sizes []int
		var tokens []string
		for _, a := range w.exportRows(t) {
			if a.ResourceType != "pseudonymization_scope" || a.Outcome != "success" {
				t.Errorf("a row: %s %s", a.ResourceType, a.Outcome)
			}
			sizes = append(sizes, len(rowTokens(a)))
			if a.Detail["count"] != float64(len(rowTokens(a))) || len(a.Detail) != 2 {
				t.Errorf("a row holds %d members and the count %v", len(a.Detail), a.Detail["count"])
			}
			tokens = append(tokens, rowTokens(a)...)
		}
		if !slices.Equal(sizes, []int{200, 200, 50, 3}) {
			t.Errorf("the rows hold %v tokens", sizes)
		}
		all := toJSON(t, w.exportRows(t))
		for _, l := range vaultLines(t, out.out.Bytes()) {
			if strings.Contains(all, `"`+l.Value+`"`) {
				t.Fatal("a row of audit holds a value")
			}
		}
		if len(tokens) != 453 {
			t.Errorf("%d tokens in the rows", len(tokens))
		}
	})
	t.Run("a head of the log that is busy for a while", func(t *testing.T) {
		t.Parallel()
		busy := 2
		w, e := newExporter(t, func(ctx context.Context, tx store.Tx, id tenant.ID, ev audit.Event) error {
			if ev.Action == "pseudonymization.export" && busy > 0 {
				busy--
				return &pgconn.PgError{Code: "55P03"}
			}
			return audit.RecordTenant(ctx, tx, id, ev)
		})
		w.many(t, "big", 250)
		out := &watched{}
		if err := e.stream(t, w.tid).Write(e.ctx, out); err != nil {
			t.Fatalf("the stream: %v", err)
		}
		if n, rows := len(vaultLines(t, out.out.Bytes())), len(w.exportRows(t)); n != 250 || rows != 2 {
			t.Errorf("%d lines and %d rows, want 250 and 2", n, rows)
		}
	})
	t.Run("a head of the log that stays busy", func(t *testing.T) {
		t.Parallel()
		asked := 0
		w, e := newExporter(t, func(ctx context.Context, tx store.Tx, id tenant.ID, ev audit.Event) error {
			if ev.Action == "pseudonymization.export" {
				asked++
				return &pgconn.PgError{Code: "55P03"}
			}
			return audit.RecordTenant(ctx, tx, id, ev)
		})
		w.many(t, "big", 3)
		out := &watched{}
		if err := e.stream(t, w.tid).Write(e.ctx, out); err == nil {
			t.Fatal("the stream ends well")
		}
		if asked != 5 || out.out.Len() != 0 {
			t.Errorf("%d attempts and %d bytes, want 5 and none", asked, out.out.Len())
		}
	})
	t.Run("a row that cannot be written", func(t *testing.T) {
		t.Parallel()
		rows := 0
		w, e := newExporter(t, func(ctx context.Context, tx store.Tx, id tenant.ID, ev audit.Event) error {
			if ev.Action == "pseudonymization.export" {
				if rows++; rows == 2 {
					return errors.New("no row")
				}
			}
			return audit.RecordTenant(ctx, tx, id, ev)
		})
		w.many(t, "big", 250)
		out := &watched{}
		if err := e.stream(t, w.tid).Write(e.ctx, out); err == nil {
			t.Fatal("the stream ends well")
		}
		if n := len(vaultLines(t, out.out.Bytes())); n != 200 {
			t.Errorf("%d lines, want those of the first piece alone", n)
		}
	})
	t.Run("a client that goes away", func(t *testing.T) {
		t.Parallel()
		w, e := newExporter(t, nil)
		w.many(t, "big", 650)
		out := &watched{fail: 2}
		if err := e.stream(t, w.tid).Write(e.ctx, out); !errors.Is(err, errGone) {
			t.Fatalf("the stream: %v", err)
		}
		if n := len(w.exportRows(t)); n != 2 {
			t.Errorf("%d rows for one piece read", n)
		}
	})
	for _, state := range []string{"suspended", "deleting"} {
		t.Run("a tenant that becomes "+state+" while the stream runs", func(t *testing.T) {
			t.Parallel()
			w, e := newExporter(t, nil)
			w.many(t, "big", 250)
			out := &watched{seen: func([]byte) {
				w.d.SuperExecReplica(t, state, `UPDATE pandokos.tenant SET state = '`+state+`' WHERE id = $1::uuid`, w.tid)
			}}
			if err := e.stream(t, w.tid).Write(e.ctx, out); err == nil {
				t.Error("the stream ends well: an export that the deletion empties would look whole")
			}
			if n := len(vaultLines(t, out.out.Bytes())); n != 200 {
				t.Errorf("%d lines, want those of the first piece alone", n)
			}
		})
	}
	t.Run("a tenant that stops being active after the last piece", func(t *testing.T) {
		t.Parallel()
		w, e := newExporter(t, nil)
		w.many(t, "big", 3)
		out := &watched{seen: func([]byte) {
			w.d.SuperExecReplica(t, "deleting", `UPDATE pandokos.tenant SET state = 'deleting' WHERE id = $1::uuid`, w.tid)
		}}
		if err := e.stream(t, w.tid).Write(e.ctx, out); err == nil {
			t.Error("the stream ends well")
		}
	})
}

func toJSON(t testing.TB, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

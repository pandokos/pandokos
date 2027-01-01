package pseudonymization_test

// What the store keeps, and what it does with the database, the keys and the locks: T-1930 to T-1932, T-1938,
// T-1966, T-1967 and T-1970 to T-1974. The moments between two statements are reached from outside: by the
// recognizer of the test, by a lock, by a trigger or a policy of the test, and by the key service.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// T-1930: a protected value is sealed; no column of any table holds it as text; the same value has another index in
// another scope and in another tenant.
func TestProtectedValuesAreSealed(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	first, last, phone := invented("Zq"), invented("Qv"), "333"+digits(7)
	w.rec.people(first + " " + last)
	other := worldOn(t, w.d, w.server).detecting(t)
	for _, at := range []struct {
		w     *world
		scope string
	}{{w, "contact-1"}, {w, "contact-2"}, {other, "contact-1"}} {
		at.w.protect(t, at.scope, first+" "+last+" chiama.")
		at.w.register(t, at.scope, obj{"id": "person-1", "phones": []string{phone}})
	}
	// The search finds a value that is there: a leak written by the test, then removed.
	w.exec(t, `UPDATE pandokos.tenant SET display_name = $2 WHERE id = $1::uuid`, w.tid, first)
	if got := found(t, w.d, first); !slices.Contains(got, "tenant.display_name") {
		t.Fatalf("the search does not find a value written in clear: %v", got)
	}
	w.exec(t, `UPDATE pandokos.tenant SET display_name = 'vault' WHERE id = $1::uuid`, w.tid)
	for i, v := range []string{first, last, phone} {
		if got := found(t, w.d, v); len(got) != 0 {
			t.Errorf("value %d is in clear in %v", i, got)
		}
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry`); n != 9 {
		t.Fatalf("%d entries, want 3 in each of 3 scopes", n)
	}
	if n := w.count(t, `SELECT count(DISTINCT lookup)::int FROM pandokos.pseudonymization_entry`); n != 9 {
		t.Errorf("%d different indexes of 9: a value shows the same in two scopes or two tenants", n)
	}
}

func (w *world) entryOf(t testing.TB, scope, kind string, number int) (id string) {
	t.Helper()
	if err := w.api.Super(t).QueryRow(ctxFor(t), `SELECT id::text FROM pandokos.pseudonymization_entry
		WHERE tenant_id = $1::uuid AND scope_id = $2::uuid AND kind = $3 AND number = $4`, w.tid, w.scopeID(t, scope), kind, number).Scan(&id); err != nil {
		t.Fatalf("the entry %s %d: %v", kind, number, err)
	}
	return id
}

// T-1931: a sealed value put in another entry, or a number given to another entry, does not open: internal, and a
// line that names the cause and no value.
func TestSealedValueIsBoundToItsToken(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	first, second := invented("Zq"), invented("Qv")
	w.rec.people(first, second)
	text := w.protected(t, "contact-1", first+" e "+second+".")
	tokens := tokensIn(text)
	if len(tokens) != 2 {
		t.Fatalf("%d tokens, want 2", len(tokens))
	}
	a, b := w.entryOf(t, "contact-1", "name", 1), w.entryOf(t, "contact-1", "name", 2)
	swap := func(column string) {
		if column == "number" {
			// Each takes the number of the other, so that a second call puts both back.
			na := w.count(t, `SELECT number FROM pandokos.pseudonymization_entry WHERE id = $1::uuid`, a)
			nb := w.count(t, `SELECT number FROM pandokos.pseudonymization_entry WHERE id = $1::uuid`, b)
			w.exec(t, `UPDATE pandokos.pseudonymization_entry SET number = 900000 WHERE id = $1::uuid`, a)
			w.exec(t, `UPDATE pandokos.pseudonymization_entry SET number = $2 WHERE id = $1::uuid`, b, na)
			w.exec(t, `UPDATE pandokos.pseudonymization_entry SET number = $2 WHERE id = $1::uuid`, a, nb)
			return
		}
		w.exec(t, `UPDATE pandokos.pseudonymization_entry x SET sealed = y.sealed FROM pandokos.pseudonymization_entry y
			WHERE (x.id, y.id) IN (($1::uuid, $2::uuid), ($2::uuid, $1::uuid))`, a, b)
	}
	for _, c := range []struct{ column, cause string }{{"sealed", "authentication"}, {"number", "binding"}} {
		swap(c.column)
		w.api.Logs.Reset()
		r := w.post(t, "/restore", obj{"scope": "contact-1", "texts": []string{text}})
		refused(t, c.column+" swapped", r, http.StatusInternalServerError, "internal")
		lines := w.api.Logs.Find(t, "pseudonymization entry unreadable")
		if len(lines) == 0 || lines[0]["cause"] != c.cause || lines[0]["level"] != "ERROR" {
			t.Errorf("%s swapped: %d lines, want one at error with cause %s", c.column, len(lines), c.cause)
		}
		for i, v := range []string{first, second} {
			if strings.Contains(string(r.Body)+w.api.Logs.String(), v) {
				t.Errorf("%s swapped: value %d is in the answer or the log", c.column, i)
			}
		}
		swap(c.column)
		if got := w.restored(t, "contact-1", text); got != first+" e "+second+"." {
			t.Errorf("after the %s is back, the text does not restore", c.column)
		}
	}
}

// refuseOnce makes the next times inserts of an entry fail as a violation of its index would.
func (w *world) refuseInserts(t testing.TB, times int) {
	t.Helper()
	w.exec(t, `CREATE SEQUENCE IF NOT EXISTS public.test_refusals`)
	w.exec(t, `SELECT setval('public.test_refusals', 1, false)`)
	w.exec(t, `CREATE OR REPLACE FUNCTION public.test_refuse() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$
		BEGIN IF nextval('public.test_refusals') <= `+strconv.Itoa(times)+` THEN
			RAISE unique_violation USING CONSTRAINT = 'pseudonymization_entry_lookup_key'; END IF; RETURN NEW; END $$`)
	w.exec(t, `CREATE OR REPLACE TRIGGER test_refuse BEFORE INSERT ON pandokos.pseudonymization_entry FOR EACH ROW EXECUTE FUNCTION public.test_refuse()`)
}

// T-1932: callers that bring the same new word at once get one token; a violation of the unique index runs the
// write once more; at the second violation the answer is 503 scope_busy with its line.
func TestOneTokenForOneWord(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Giulia", "Paola")
	w.protect(t, "contact-1", "Paola.")
	var wg sync.WaitGroup
	out := make([]string, 8)
	for i := range out {
		wg.Go(func() {
			r := w.post(t, "/protect", obj{"scope": "contact-1", "texts": []obj{{"text": "Mario."}}})
			var p protectOut
			if r.Status == http.StatusOK {
				r.JSON(t, &p)
				out[i] = strings.Join(p.Texts, "")
			}
		})
	}
	wg.Wait()
	for i := range out {
		if out[i] == "" || out[i] != out[0] {
			t.Errorf("caller %d got another answer than caller 0, or none", i)
		}
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry`); n != 2 {
		t.Errorf("%d entries, want 2", n)
	}

	w.refuseInserts(t, 1)
	if got := w.protected(t, "contact-1", "Giulia."); len(tokensIn(got)) != 1 {
		t.Error("after one violation the word has no token")
	}
	w.refuseInserts(t, 2) // a third attempt would succeed
	w.api.Logs.Reset()
	r := w.post(t, "/protect", obj{"scope": "contact-2", "texts": []obj{{"text": "Giulia."}}})
	refused(t, "a second violation", r, http.StatusServiceUnavailable, "scope_busy")
	if n := w.count(t, `SELECT last_value::int FROM public.test_refusals`); n != 2 {
		t.Errorf("%d attempts to insert, want 2", n)
	}
	lines := w.api.Logs.Find(t, "pseudonymization write repeated")
	if len(lines) == 0 || lines[0]["constraint"] != "pseudonymization_entry_lookup_key" || lines[0]["level"] != "WARN" {
		t.Errorf("%d lines of the repeated write, want one at warn with the constraint", len(lines))
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_scope WHERE name = 'contact-2'`); n != 0 {
		t.Error("the refused call left its scope")
	}
}

const agedDate = `UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 100`

// T-1938: only the entries the answer used are touched, and once a day.
func TestLastUse(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Giulia")
	mario := w.protected(t, "contact-1", "Mario.")
	w.protect(t, "contact-1", "Giulia.")
	today := func() int {
		return w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE last_used_on = CURRENT_DATE`)
	}
	version := func() int {
		return w.count(t, `SELECT sum(xmin::text::bigint)::bigint FROM pandokos.pseudonymization_entry`)
	}
	for what, use := range map[string]func(){
		"protect": func() { w.protect(t, "contact-1", "Ancora Mario.") },
		"restore": func() { w.restore(t, "contact-1", mario) },
	} {
		w.exec(t, agedDate)
		use()
		if n := today(); n != 1 {
			t.Errorf("%s touched %d entries, want the one it used", what, n)
		}
		before := version()
		use()
		if version() != before {
			t.Errorf("%s wrote an entry a second time the same day", what)
		}
	}
	w.exec(t, agedDate)
	w.must(t, "/check", obj{"scope": "contact-1", "texts": []string{mario}}, nil)
	if n := today(); n != 0 {
		t.Errorf("check touched %d entries", n)
	}
}

// writeBetween makes a read of the entries of a scope raise the scope's version, times times: a write that lands
// between the statements of the read.
func (w *world) writeBetween(t testing.TB, times int) {
	t.Helper()
	w.exec(t, `CREATE SEQUENCE IF NOT EXISTS public.test_writes`)
	w.exec(t, `SELECT setval('public.test_writes', 1, false)`)
	w.exec(t, `CREATE OR REPLACE FUNCTION public.test_write(s uuid) RETURNS boolean LANGUAGE plpgsql VOLATILE SECURITY DEFINER AS $$
		BEGIN IF nextval('public.test_writes') <= `+strconv.Itoa(times)+` THEN
			UPDATE pandokos.pseudonymization_scope SET version = version + 1 WHERE id = s; END IF; RETURN true; END $$`)
	w.exec(t, `DROP POLICY IF EXISTS test_write ON pandokos.pseudonymization_entry`)
	w.exec(t, `CREATE POLICY test_write ON pandokos.pseudonymization_entry AS RESTRICTIVE FOR SELECT TO pandokos_admin USING (public.test_write(scope_id))`)
}

// T-1966: a read without the lock is of one moment: after a write between its statements the read is done again;
// after three it is 503 scope_busy.
func TestReadIsOfOneMoment(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario")
	mario := w.protected(t, "contact-1", "Mario.")
	// How often the policy of the test is asked during one read that nothing disturbs.
	w.writeBetween(t, 0)
	w.protect(t, "contact-1", "Mario.")
	perRead := w.count(t, `SELECT last_value::int FROM public.test_writes`)
	w.writeBetween(t, 2*perRead)
	if got := w.protected(t, "contact-1", "Mario."); got != mario {
		t.Error("after two repeated reads the answer is another")
	}
	asked := w.rec.count.Load()
	w.writeBetween(t, 1)
	// A text not asked about before: the answer for one that was is remembered.
	if got := w.protected(t, "contact-1", "Ancora Mario."); got != "Ancora "+mario {
		t.Error("after a repeated read the answer is another")
	}
	if n := w.count(t, `SELECT last_value::int FROM public.test_writes`); n < 2 {
		t.Errorf("the entries were read %d times, want the read repeated", n)
	}
	if n := w.rec.count.Load() - asked; n != 1 {
		t.Errorf("the recognizer had %d requests, want 1", n)
	}
	w.writeBetween(t, 1000)
	refused(t, "a write during every read", w.post(t, "/protect", obj{"scope": "contact-1", "texts": []obj{{"text": "Mario."}}}),
		http.StatusServiceUnavailable, "scope_busy")
	// Three tries, or a first one and three repeats: the design says both.
	if n := w.count(t, `SELECT last_value::int FROM public.test_writes`); n < 3*perRead || n > 4*perRead {
		t.Errorf("%d reads before giving up, want 3 or 4", n/max(perRead, 1))
	}
}

// T-1967: a refused call writes nothing, not even the tenant's data key; two calls create one scope together; the
// tenant's limit of scopes; a deleted scope lowers the count.
func TestRefusedCallsWriteNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	// The policy is written by another process: writing one opens the data key, which the test removes below.
	w.with(newServer(t, w.d, w.rec)).detecting(t)
	w.rec.people("Mario")
	w.protect(t, "contact-probe", "Ciao.")
	w.exec(t, `DELETE FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, w.tid)
	before := w.api.SnapshotTenant(t, w.tid)
	text := []obj{{"text": "Mario."}}
	long := strings.Repeat("a ", 10001)
	for what, c := range map[string]struct {
		sub  string
		body any
	}{
		"too many texts":    {"/protect", obj{"scope": "s", "texts": textsOf(slices.Repeat([]string{"Mario."}, 257))}},
		"a text too long":   {"/protect", obj{"scope": "s", "texts": []obj{{"text": long}}}},
		"a bad scope name":  {"/protect", obj{"scope": "a b", "texts": text}},
		"an unknown member": {"/protect", obj{"scope": "s", "texts": text, "extra": true}},
		"a reserved label": {"/people/register", obj{"scope": "s", "people": []obj{
			{"id": "p", "names": []obj{{"text": "Mario"}}, "others": []obj{{"label": "NAME", "value": "x1"}}}}}},
		"a second person that is wrong": {"/people/register", obj{"scope": "s", "people": []obj{person("p", "Mario"), person("a b", "Mario")}}},
	} {
		r := w.post(t, c.sub, c.body)
		if r.Status != http.StatusBadRequest {
			t.Errorf("%s: %d %q, want 400", what, r.Status, r.Problem())
		}
	}
	w.rec.fail(http.StatusInternalServerError)
	refused(t, "the recognizer fails", w.post(t, "/protect", obj{"scope": "s", "texts": text}), http.StatusServiceUnavailable, "recognizer_unavailable")
	w.rec.fail(0)
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("a refused call wrote something")
	}

	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if r := w.post(t, "/protect", obj{"scope": "contact-1", "texts": text}); r.Status != http.StatusOK {
				t.Errorf("one of two calls that create a scope: %d %q", r.Status, r.Problem())
			}
		})
	}
	wg.Wait()
	scopes := func() int {
		return w.count(t, `SELECT scopes FROM pandokos.pseudonymization_settings WHERE tenant_id = $1::uuid`, w.tid)
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid`, w.tid); n != 1 || scopes() != 1 {
		t.Fatalf("%d scopes, the count says %d, want 1", n, scopes())
	}
	w.exec(t, `UPDATE pandokos.pseudonymization_settings SET scopes = 1000000 WHERE tenant_id = $1::uuid`, w.tid)
	refused(t, "over the limit of scopes", w.post(t, "/protect", obj{"scope": "contact-2", "texts": text}), http.StatusConflict, "tenant_scope_limit_reached")
	w.exec(t, `UPDATE pandokos.pseudonymization_settings SET scopes = 2 WHERE tenant_id = $1::uuid`, w.tid)
	w.must(t, "/scopes/configure", obj{"scope": "contact-3"}, nil)
	n := scopes()
	w.erase(t, "contact-3", obj{"all": true})
	if scopes() != n-1 {
		t.Errorf("after the deletion of a scope the count is %d, was %d", scopes(), n)
	}
}

func (w *world) stored(t testing.TB, id string) (name bool, lookup bool, erased bool) {
	t.Helper()
	if err := w.api.Super(t).QueryRow(ctxFor(t), `SELECT name IS NOT NULL, name_lookup IS NOT NULL, erased_at IS NOT NULL
		FROM pandokos.pseudonymization_scope WHERE id = $1::uuid`, id).Scan(&name, &lookup, &erased); err != nil {
		t.Fatalf("the scope row: %v", err)
	}
	return name, lookup, erased
}

// T-1970: the name of a scope erased whole is in no column; the same name finds its row and its numbers go on; a
// scope that issued no number is deleted, a retired one is not.
func TestNameOfAnErasedScope(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Giulia")
	name := "c-" + invented("q")
	w.protect(t, name, "Mario.")
	id := w.scopeID(t, name)
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_settings WHERE tenant_id = $1::uuid AND name_key_version IS NULL`, w.tid); n != 1 {
		t.Error("a tenant that erased nothing has a version of the key of names")
	}
	w.erase(t, name, obj{"all": true})
	if got := found(t, w.d, name); len(got) != 0 {
		t.Errorf("the name of the erased scope is in %v", got)
	}
	if clear, lookup, erased := w.stored(t, id); clear || !lookup || !erased {
		t.Errorf("the erased scope: name %v, lookup %v, erased %v", clear, lookup, erased)
	}
	if d := w.describe(t, name); d.Entries != 0 || d.ErasedAt == nil || d.Name != nil {
		t.Errorf("describe of the erased scope: %d entries, erased %v, with a name %v", d.Entries, d.ErasedAt != nil, d.Name != nil)
	}
	if got := w.protected(t, name, "Giulia."); got != "<NAME_2>." {
		t.Errorf("the numbers of the erased name do not go on: %q", got)
	}
	if clear, lookup, _ := w.stored(t, id); !clear || lookup {
		t.Error("the first write does not put the clear name back")
	}

	// Never a number: deleted; retired and erased alone: kept, with a fingerprint.
	w.must(t, "/scopes/configure", obj{"scope": "empty"}, nil)
	w.erase(t, "empty", obj{"all": true})
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid AND name = 'empty'`, w.tid); n != 0 {
		t.Error("a scope that issued no number keeps its row")
	}
	refused(t, "describe of a deleted scope", w.post(t, "/scopes/describe", obj{"scope": "empty"}), http.StatusNotFound, "not_found")
	w.must(t, "/scopes/configure", obj{"scope": "old"}, nil)
	old := w.scopeID(t, "old")
	w.retire(t, "old", name)
	w.erase(t, "old", obj{"all": true})
	if clear, lookup, _ := w.stored(t, old); clear || !lookup {
		t.Error("a retired scope erased alone does not keep its row with a fingerprint")
	}
	refused(t, "the retired, erased name", w.post(t, "/protect", obj{"scope": "old", "texts": []obj{{"text": "Mario."}}}), http.StatusConflict, "scope_retired")

	// Retiring into an erased scope puts its name back.
	w.protect(t, "into", "Mario.")
	into := w.scopeID(t, "into")
	w.erase(t, "into", obj{"all": true})
	w.protect(t, "from", "Giulia.")
	w.retire(t, "from", "into")
	if clear, lookup, _ := w.stored(t, into); !clear || lookup {
		t.Error("retire into an erased scope does not put its name back")
	}

	// A scope whose only content is a person declared with an identifier, in a tenant with no data key.
	other := worldOn(t, w.d, w.server)
	other.exec(t, `DELETE FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, other.tid)
	// The creation of the tenant already made a data key, with its row in the audit log.
	const created = `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'data_key.create'`
	rowsBefore := other.count(t, created, other.tid)
	other.must(t, "/people/register", obj{"scope": "only", "people": []obj{{"id": "person-7"}}}, nil)
	only := other.scopeID(t, "only")
	other.erase(t, "only", obj{"all": true})
	if clear, lookup, _ := other.stored(t, only); clear || !lookup {
		t.Error("the scope of a declared person is not erased to a fingerprint")
	}
	if n := other.count(t, `SELECT count(*)::int FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, other.tid); n != 1 {
		t.Errorf("%d data keys after the erasure, want the one it created", n)
	}
	if n := other.count(t, created, other.tid) - rowsBefore; n != 1 {
		t.Errorf("%d new rows data_key.create, want 1", n)
	}
	if got := found(t, w.d, "person-7"); len(got) != 0 {
		t.Errorf("the identifier of an erased person is in %v", got)
	}
}

// T-1971: under a retired name restore reads the retired scope's own entries only, with the two examples of the
// review and a chain of three.
func TestRetiredNameReadsItsOwnEntries(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Rossi", "Giulia", "Bianchi")
	a := w.protected(t, "a", "Mario Rossi.")
	b := w.protected(t, "b", "Giulia Mario Rossi.")
	w.retire(t, "a", "b")
	// The third number is the successor's only.
	bs := tokensIn(b)
	if len(bs) != 3 {
		t.Fatalf("%d tokens in b, want 3", len(bs))
	}
	got := w.restore(t, "a", bs[2])
	if got.Restored != 0 || !slices.Equal(got.Unknown, []string{bs[2]}) || got.Texts[0] != bs[2] {
		t.Errorf("a number of the successor under the retired name: %d restored, %d unknown", got.Restored, len(got.Unknown))
	}
	if got := w.restored(t, "a", a); got != "Mario Rossi." {
		t.Error("the retired scope does not restore its own text")
	}
	c := w.protected(t, "c", "Bianchi.")
	w.retire(t, "b", "c")
	for scope, want := range map[string][2]string{"a": {a, "Mario Rossi."}, "b": {b, "Giulia Mario Rossi."}, "c": {c, "Bianchi."}} {
		if got := w.restored(t, scope, want[0]); got != want[1] {
			t.Errorf("after the chain, %s does not restore its own text", scope)
		}
	}
	r := w.post(t, "/protect", obj{"scope": "a", "texts": []obj{{"text": "Giulia."}}})
	refused(t, "protect under a after the chain", r, http.StatusConflict, "scope_retired")
	if successor(r) != "c" {
		t.Errorf("the successor of a is %q, want c", successor(r))
	}
}

// T-1972: with a warm cache a restore, a check, a protect with nothing new and a write do not call the key service;
// a write on a cold cache calls it before its lock is taken.
func TestCallsOfTheKeyService(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Giulia", "Paola")
	mario := w.protected(t, "contact-1", "Mario.")
	w.restore(t, "contact-1", mario)
	calls := func(fn func()) int64 {
		before := w.keys.calls.Load()
		fn()
		return w.keys.calls.Load() - before
	}
	if n := calls(func() {
		w.restore(t, "contact-1", mario)
		w.must(t, "/check", obj{"scope": "contact-1", "texts": []string{mario}}, nil)
		w.protect(t, "contact-1", "Ciao Mario.")
	}); n != 0 {
		t.Errorf("reads with a warm cache called the key service %d times", n)
	}
	// The data key is wrapped by the key of the organization, which is in memory: a write asks the key service
	// for nothing.
	if n := calls(func() { w.protect(t, "contact-1", "Giulia.") }); n != 0 {
		t.Errorf("a write with a warm cache called the key service %d times", n)
	}
	// The invalidation of the tenant makes the next read open the data key again. That is no call of the key
	// service, so it is seen with a data key that no longer opens: a warm cache reads all the same.
	db := w.d.Open(t, store.RoleAdmin)
	ring, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, w.d), DB: db})
	if err != nil {
		t.Fatal(err)
	}
	vaultStore := psstore.New(psstore.Options{DB: db, Keys: ring})
	id, err := tenant.ParseID(w.tid)
	if err != nil {
		t.Fatal(err)
	}
	read := func() error {
		_, _, err := vaultStore.Read(ctxFor(t), id, "contact-1")
		return err
	}
	if err := read(); err != nil {
		t.Fatalf("read of the store: %v", err)
	}
	// Flips the last byte of the wrapped key; a second time puts it back.
	spoil := func() {
		// The trigger of the table asks for the session of the tenant.
		w.d.WithSuper(t, func(ctx context.Context, c *dbtest.SuperConn) {
			if _, err := c.Exec(ctx, `SELECT set_config('app.tenant_id', $1, false)`, w.tid); err != nil {
				t.Fatal(err)
			}
			if _, err := c.Exec(ctx, `UPDATE pandokos.tenant_data_key SET wrapped_key = set_byte(wrapped_key,
				length(wrapped_key) - 1, get_byte(wrapped_key, length(wrapped_key) - 1) # 1)
				WHERE tenant_id = $1::uuid`, w.tid); err != nil {
				t.Fatal(err)
			}
		})
	}
	spoil()
	if err := read(); err != nil {
		t.Errorf("a read with a warm cache opened the data key: %v", err)
	}
	vaultStore.Invalidate("organization:" + w.d.OrganizationOf(t, id).String())
	if err := read(); err != nil {
		t.Errorf("a notification about an organization dropped the data key of a tenant: %v", err)
	}
	vaultStore.Invalidate("vault:" + w.tid)
	if err := read(); err == nil {
		t.Error("a read after the invalidation did not open the data key")
	}
	spoil()

	cold := w.with(newServer(t, w.d, w.rec))
	var mu sync.Mutex
	var locked []bool
	conn := w.d.Super(t)
	cold.keys.mu.Lock()
	cold.keys.seen = func() {
		mu.Lock()
		defer mu.Unlock()
		tx, err := conn.Begin(ctxFor(t))
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tx.Rollback(ctxFor(t)) }()
		_, err = tx.Exec(ctxFor(t), `SELECT 1 FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid FOR UPDATE NOWAIT`, w.tid)
		locked = append(locked, err != nil)
	}
	cold.keys.mu.Unlock()
	cold.protect(t, "contact-1", "Paola.")
	mu.Lock()
	defer mu.Unlock()
	if len(locked) == 0 || locked[0] {
		t.Errorf("a write on a cold cache: the first call of the key service found the lock held: %v", locked)
	}
}

// links counts the rows of a person that hold an entry of the kind, by form 0 or a declared name.
func (w *world) links(t testing.TB, kind string, declared bool) int {
	t.Helper()
	return w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_person_entry l JOIN pandokos.pseudonymization_entry e
		ON e.tenant_id = l.tenant_id AND e.id = l.entry_id WHERE l.tenant_id = $1::uuid AND e.kind = $2 AND (l.form > 0) = $3`, w.tid, kind, declared)
}

// T-1973: what a deleted entry takes with it, by the retention job and by an erasure: the other values stay with
// the person, and a declared name that loses a word stops being a name, its other words kept.
func TestWhatADeletedEntryTakes(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"retention", "erase"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			phone, mail := "333"+digits(7), invented("m")+"@example.test"
			w.register(t, "contact-1", obj{"id": "person-1", "names": []obj{declared("Mario Rossi")}, "phones": []string{phone}, "emails": []string{mail}})
			remove := func(kind, value string) {
				if how == "erase" {
					w.erase(t, "contact-1", obj{"values": []obj{{"text": value}}})
					return
				}
				w.exec(t, `UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE`)
				w.exec(t, `UPDATE pandokos.pseudonymization_entry SET last_used_on = CURRENT_DATE - 100
					WHERE kind = $1 AND (kind <> 'name' OR number = (SELECT min(number) FROM pandokos.pseudonymization_entry WHERE kind = 'name'))`, kind)
				w.exec(t, `UPDATE pandokos.pseudonymization_settings SET unused_retention_days = 30 WHERE tenant_id = $1::uuid`, w.tid)
				before := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry`)
				run := retentionJob(t, w.d)
				start(t, run)
				eventually(t, 30*time.Second, "the old entry is gone", func() bool {
					return w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry`) == before-1
				})
			}
			remove("phone", phone)
			if w.links(t, "phone", false) != 0 || w.links(t, "email", false) != 1 || w.links(t, "name", true) != 2 {
				t.Fatalf("after the phone: %d phone, %d e-mail, %d words of names", w.links(t, "phone", false), w.links(t, "email", false), w.links(t, "name", true))
			}
			remove("name", "Mario")
			if w.links(t, "name", true) != 0 || w.links(t, "name", false) != 1 {
				t.Errorf("after one word: %d words in a declared name, %d as values", w.links(t, "name", true), w.links(t, "name", false))
			}
			got := w.protected(t, "contact-1", "Scrive Rossi.")
			if strings.Contains(got, "PERSON") || strings.Contains(got, "Rossi") {
				t.Error("the word that is left is in clear, or still written as a person: " + got)
			}
			w.erase(t, "contact-1", obj{"people": []string{"person-1"}})
			if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry`); n != 0 {
				t.Errorf("after the person, %d entries are left of it", n)
			}
		})
	}
}

// typed is n token-shaped parts that no scope issued, from the number.
func typed(from, n int) string {
	var b bytes.Buffer
	for i := range n {
		b.WriteString("<NAME_" + strconv.Itoa(from+i) + "> ")
	}
	return b.String()
}

// T-1974: the bound on text entries: more than 500 different ones in a call are refused; over 1,000 the oldest give
// way, never one the call uses; those of today go last.
func TestBoundOnTextEntries(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	r := w.post(t, "/protect", obj{"scope": "contact-1", "texts": []obj{{"text": typed(100000, 501)}}})
	refused(t, "501 different typed tokens", r, http.StatusBadRequest, "invalid_request")
	if !slices.Equal(fields(r), []string{"texts"}) {
		t.Errorf("fields %v, want texts", fields(r))
	}
	first := w.protected(t, "contact-1", typed(1000, 500))
	w.exec(t, agedDate)
	w.protect(t, "contact-1", typed(2000, 500))
	held := func() int {
		return w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE kind = 'text'`)
	}
	if held() != 1000 {
		t.Fatalf("%d text entries, want 1000", held())
	}
	// 400 of the old ones and 100 new: all 500 stay and restore.
	text := typed(1000, 400) + typed(3000, 100)
	out := w.protected(t, "contact-1", text)
	if got := w.restore(t, "contact-1", out); got.Texts[0] != text || len(got.Unknown) != 0 {
		t.Errorf("a token of the answer was deleted by its own call: %d unknown", len(got.Unknown))
	}
	if held() > 1000 {
		t.Errorf("%d text entries, over the bound", held())
	}
	// The 100 that gave way were the old ones the call did not use, the lowest numbers first: none of today's.
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE kind = 'text' AND number BETWEEN 501 AND 1000`); n != 500 {
		t.Errorf("%d of the 500 of today are left", n)
	}
	if got := w.restore(t, "contact-1", first); len(got.Unknown) != 100 {
		t.Errorf("%d tokens of the first call are unknown, want the 100 that gave way", len(got.Unknown))
	}
}

// T-1947, the last limit: an operation that waits on the database ends at its own time, 30 s, with 503
// unavailable, and writes nothing.
func TestOperationTimeout(t *testing.T) {
	if testing.Short() {
		t.Skip("waits 30 s")
	}
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario")
	mario := w.protected(t, "contact-1", "Mario.")
	before := w.api.SnapshotTenant(t, w.tid)
	// A lock on the table is not a lock on a scope: nothing but the time of the operation ends the wait.
	commit, _ := w.holdLock(t, `LOCK TABLE pandokos.pseudonymization_entry IN ACCESS EXCLUSIVE MODE`)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.api.URL+w.url("/restore"),
		strings.NewReader(`{"scope":"contact-1","texts":["`+mario+`"]}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+w.owner)
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("no answer after %s", time.Since(start).Round(time.Second))
	}
	defer func() { _ = resp.Body.Close() }()
	var problem struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&problem); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); resp.StatusCode != http.StatusServiceUnavailable || problem.Code != "unavailable" || took > 35*time.Second {
		t.Errorf("%d %q after %s", resp.StatusCode, problem.Code, took.Round(time.Second))
	}
	commit()
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("something was written")
	}
}

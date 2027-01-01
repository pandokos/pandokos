package pseudonymization_test

// The direct API as a caller sees it: T-1939 to T-1950, T-1953, T-1954, T-1968 and T-1969.

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/personal"
)

// T-1939: protect, then restore much later, normalized and exact; the counts.
func TestProtectThenRestore(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("MARIO ROSSI")
	const text = "Ho sentito MARIO ROSSI oggi."
	w.must(t, "/scopes/configure", obj{"scope": "kept", "restore": "exact"}, nil)
	out := w.protect(t, "plain", text)
	exact := w.protect(t, "kept", text)
	for _, p := range []protectOut{out, exact} {
		if len(tokensIn(p.Texts[0])) == 0 || strings.Contains(p.Texts[0], "MARIO") || strings.Contains(p.Texts[0], "ROSSI") {
			t.Fatal("the name is not replaced by tokens")
		}
		created, known := 0, 0
		for _, c := range p.Counts {
			if c.Kind != "name" {
				t.Errorf("a count of kind %q", c.Kind)
			}
			created, known = created+c.Created, known+c.Known
		}
		if created != 2 || known != 0 {
			t.Errorf("counts: %d created, %d known, want 2 and 0", created, known)
		}
	}
	again := w.protect(t, "plain", text)
	if again.Texts[0] != out.Texts[0] || len(again.Counts) != 1 || again.Counts[0].Known != 2 || again.Counts[0].Created != 0 {
		t.Error("the same text is not protected the same, with its two values known")
	}
	w.exec(t, `UPDATE pandokos.pseudonymization_entry SET created_at = now() - interval '300 days', last_used_on = CURRENT_DATE - 300`)
	if got := w.restored(t, "plain", out.Texts[0]); got != "Ho sentito Mario Rossi oggi." {
		t.Error("normalized does not restore the name with its capitals")
	}
	if got := w.restored(t, "kept", exact.Texts[0]); got != text {
		t.Error("exact does not restore the characters as written")
	}
}

// T-1940: restore gives the values of that scope only; what is not restored is listed; strict refuses, restores
// nothing and is audited as a failure; a value that looks like a token is not restored twice; a scope that does
// not exist answers as an empty one and writes no audit row.
func TestRestore(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Giulia", "Paola")
	mario := w.protected(t, "one", "Mario")
	w.protect(t, "two", "Giulia e Paola")
	got := w.restore(t, "two", mario+" <NAME_9> "+mario)
	if got.Restored != 2 || !strings.HasPrefix(got.Texts[0], "Giulia <NAME_9> ") || !slices.Equal(got.Unknown, []string{"<NAME_9>"}) {
		t.Errorf("the other scope's values: %d restored, unknown %v", got.Restored, got.Unknown)
	}
	if strings.Contains(got.Texts[0], "Mario") {
		t.Error("restore gives a value of another scope")
	}
	other := worldOn(t, w.d, w.server)
	if res := other.restore(t, "one", mario); res.Restored != 0 || res.Texts[0] != mario {
		t.Error("restore gives a value of another tenant")
	}

	rowsBefore := len(w.audit(t))
	for _, strict := range []bool{false, true} {
		var res restoreOut
		r := w.post(t, "/restore", obj{"scope": "nobody", "texts": []string{mario}, "strict": strict})
		if strict {
			refused(t, "strict on a scope that does not exist", r, http.StatusConflict, "tokens_not_restored")
			continue
		}
		if r.Status != 200 {
			t.Fatalf("restore under an unknown name: %d %q", r.Status, r.Problem())
		}
		r.JSON(t, &res)
		if res.Restored != 0 || !slices.Equal(res.Unknown, []string{mario}) {
			t.Error("an unknown scope does not answer as an empty one")
		}
	}
	if n := len(w.audit(t)) - rowsBefore; n != 0 {
		t.Errorf("a scope that does not exist wrote %d audit rows", n)
	}

	r := w.post(t, "/restore", obj{"scope": "one", "texts": []string{mario, "ciao <NAME_9>"}, "strict": true})
	refused(t, "strict", r, http.StatusConflict, "tokens_not_restored")
	if !slices.Equal(fields(r), []string{"texts[1]"}) || strings.Contains(string(r.Body), "Mario") {
		t.Errorf("strict: fields %v, or a value in the answer", fields(r))
	}
	rows := w.audit(t)[rowsBefore:]
	if len(rows) != 1 || rows[0].Action != "pseudonymization.restore" || rows[0].Outcome != "failure" || rows[0].Detail["tokens"] != nil {
		t.Errorf("the refused strict restoration: %d rows", len(rows))
	}
	// Where the audit row of a restoration cannot be written, no value comes back.
	refuse := func(sql string) {
		t.Helper()
		if _, err := w.d.Super(t).Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	refuse(`CREATE FUNCTION pandokos.test_refuse_audit() RETURNS trigger LANGUAGE plpgsql
		AS $$ BEGIN RAISE EXCEPTION 'no audit row'; END $$`)
	refuse(`CREATE TRIGGER test_refuse_audit BEFORE INSERT ON pandokos.audit_event
		FOR EACH ROW WHEN (NEW.action = 'pseudonymization.restore') EXECUTE FUNCTION pandokos.test_refuse_audit()`)
	r = w.post(t, "/restore", obj{"scope": "one", "texts": []string{mario}})
	if r.Status != http.StatusInternalServerError || r.Problem() != "internal" || strings.Contains(string(r.Body), "Mario") {
		t.Errorf("restore with no audit row: %d %q, or a value in the answer", r.Status, r.Problem())
	}
	refuse(`DROP TRIGGER test_refuse_audit ON pandokos.audit_event`)
	// A value that has the shape of a token comes back and is not searched again.
	text := w.protected(t, "three", "Scrive <NAME_1> da qui")
	if got := w.restored(t, "three", text); got != "Scrive <NAME_1> da qui" {
		t.Errorf("a typed token is restored as %q", got)
	}
	long := w.post(t, "/restore", obj{"scope": "one", "texts": []string{typed(5000, 250)}})
	var many restoreOut
	long.JSON(t, &many)
	if len(many.Unknown) != 200 {
		t.Errorf("%d tokens listed, want at most 200", len(many.Unknown))
	}
}

// T-1941: check says what is unknown, incomplete, nearly right and nested, and gives no value.
func TestCheck(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario")
	mario := w.protected(t, "one", "Mario")
	deep := func(s string, levels int) string {
		for range levels {
			b, err := json.Marshal(obj{"a": s})
			if err != nil {
				t.Fatal(err)
			}
			s = string(b)
		}
		return s
	}
	r := w.post(t, "/check", obj{"scope": "one", "texts": []string{mario + " <NAME_7> <PERSON_1> <name 1> NAME_8", deep("<NAME_9>", 5)}})
	if r.Status != 200 {
		t.Fatalf("check: %d %q", r.Status, r.Problem())
	}
	var out struct {
		Known      int      `json:"known"`
		Unknown    []string `json:"unknown"`
		Incomplete []string `json:"incomplete"`
		Near       []string `json:"near"`
		Nested     []string `json:"nested"`
	}
	r.JSON(t, &out)
	if out.Known != 1 || !slices.Contains(out.Unknown, "<NAME_7>") || !slices.Contains(out.Near, "<name 1>") || !slices.Contains(out.Near, "NAME_8") {
		t.Errorf("known %d, unknown %v, near %v", out.Known, out.Unknown, out.Near)
	}
	if !slices.Contains(append(out.Unknown, out.Incomplete...), "<PERSON_1>") || len(out.Nested) != 1 {
		t.Errorf("the person without words: unknown %v, incomplete %v; nested %v", out.Unknown, out.Incomplete, out.Nested)
	}
	if strings.Contains(string(r.Body), "Mario") || strings.Contains(string(r.Body), "mario") {
		t.Error("check gives a value")
	}
}

type registerOut struct {
	Scope  string `json:"scope"`
	People []struct {
		ID      string `json:"id"`
		Person  int    `json:"person"` // the number of the person in its tokens
		Created bool   `json:"created"`
	} `json:"people"`
	EntriesCreated int `json:"entries_created"`
}

// T-1942: register and remove, before and after the messages.
func TestRegisterAndRemove(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario Rossi", "Giulia Bianchi")
	seen := w.protected(t, "c", "Mario Rossi")
	if strings.Contains(seen, "PERSON") {
		t.Fatal("a person that nobody declared")
	}
	phone := "333" + digits(7)
	declare := obj{"scope": "c", "people": []obj{
		{"id": "person-1", "names": []obj{{"given": "Mario", "family": "Rossi"}}, "phones": []string{phone}, "others": []obj{{"label": "TICKET", "value": "A-123"}}},
		person("person-2", "Giulia Bianchi"),
	}}
	var out registerOut
	w.must(t, "/people/register", declare, &out)
	if len(out.People) != 2 || !out.People[0].Created || out.People[0].ID != "person-1" || out.EntriesCreated != 4 {
		t.Errorf("register: %d people, %d entries created, want 2 and 4 (two names were known)", len(out.People), out.EntriesCreated)
	}
	number := out.People[0].Person
	if number < 1 || out.People[1].Person < 1 || number == out.People[1].Person {
		t.Errorf("the numbers of the people: %d and %d", number, out.People[1].Person)
	}
	declared := w.protected(t, "c", "Mario Rossi chiama, pratica A-123.")
	if !regexp.MustCompile("^<PERSON_" + strconv.Itoa(number) + "[:>]").MatchString(declared) {
		t.Errorf("the token does not hold the number %d of the answer: %q", number, declared)
	}
	if !strings.HasPrefix(declared, "<PERSON_") || !strings.Contains(declared, "<TICKET_1>") {
		t.Errorf("after the declaration: %q", declared)
	}
	if w.restored(t, "c", seen) != "Mario Rossi" || w.restored(t, "c", declared) != "Mario Rossi chiama, pratica A-123." {
		t.Error("an old or a new text does not restore")
	}
	before, rowsBefore := w.api.SnapshotTenant(t, w.tid), len(w.audit(t))
	w.must(t, "/people/register", declare, &out)
	if out.EntriesCreated != 0 || out.People[0].Created || w.api.SnapshotTenant(t, w.tid) != before || len(w.audit(t)) != rowsBefore {
		t.Error("a repeated registration changes or records something")
	}
	// A person replaced: the names of the call are its names.
	w.register(t, "c", person("person-1", "Paola Verdi"))
	if got := w.protected(t, "c", "Mario Rossi"); strings.Contains(got, "PERSON") {
		t.Errorf("a replaced name is still a person: %q", got)
	}
	var removed struct {
		Removed int `json:"removed"`
	}
	w.must(t, "/people/remove", obj{"scope": "c", "people": []string{"person-2", "nobody"}}, &removed)
	if removed.Removed != 1 {
		t.Errorf("removed %d, want 1", removed.Removed)
	}
	after := w.protected(t, "c", "Giulia Bianchi")
	if strings.Contains(after, "PERSON") || w.restored(t, "c", after) != "Giulia Bianchi" {
		t.Errorf("after the removal: %q", after)
	}
	refused(t, "remove on a scope that does not exist", w.post(t, "/people/remove", obj{"scope": "no", "people": []string{"p"}}), 404, "not_found")

	for what, c := range map[string]struct {
		people obj
		field  []string
	}{
		"a reserved label":        {obj{"id": "p", "others": []obj{{"label": "COGNOME", "value": "x1"}}}, nil},
		"a label not in capitals": {obj{"id": "p", "others": []obj{{"label": "ab", "value": "x1"}}}, nil},
		"an unknown member":       {obj{"id": "p", "Luigi Neri": "x"}, []string{"people[0]"}},
		"one inside a name":       {obj{"id": "p", "names": []obj{{"text": "Ada"}, {"Luigi Neri": "x"}}}, []string{"people[0].names[1]"}},
		"a value of 513 bytes":    {obj{"id": "p", "emails": []string{strings.Repeat("a", 513)}}, nil},
	} {
		r := w.post(t, "/people/register", obj{"scope": "c", "people": []obj{c.people}})
		refused(t, what, r, http.StatusBadRequest, "invalid_request")
		if c.field != nil && !slices.Equal(fields(r), c.field) {
			t.Errorf("%s: fields %v, want %v", what, fields(r), c.field)
		}
		if strings.Contains(string(r.Body), "Luigi") {
			t.Errorf("%s: the member's name is repeated", what)
		}
	}
}

// T-1943: erase by person, value, token and whole; the tokens are unknown afterwards; unmatched; one selector.
func TestErase(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Giulia", "Paola", "Carlo")
	text := w.protected(t, "c", "Mario, Giulia, Paola, Carlo")
	toks := tokensIn(text)
	if len(toks) != 4 {
		t.Fatalf("%d tokens, want 4", len(toks))
	}
	w.register(t, "c", person("person-1", "Giulia"))
	unknown := func(n int) {
		t.Helper()
		if got := w.restore(t, "c", text); len(got.Unknown) != n {
			t.Errorf("%d tokens unknown, want %d", len(got.Unknown), n)
		}
	}
	for n, sel := range []obj{
		{"values": []obj{{"text": "MARIO"}, {"text": "Nessuno"}}},
		{"people": []string{"person-1", "person-9"}},
		{"tokens": []string{toks[2], "<NAME_99>"}},
	} {
		out := w.erase(t, "c", sel)
		if len(out.Scopes) != 1 || out.Scopes[0].Scope != "c" || out.Scopes[0].Entries != 1 || !slices.Equal(out.Unmatched, []int{1}) {
			t.Errorf("selector %d: %d scopes, unmatched %v", n, len(out.Scopes), out.Unmatched)
		}
		unknown(n + 1)
	}
	w.erase(t, "c", obj{"all": true})
	unknown(4)
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid AND name IS NOT NULL`, w.tid); n != 0 {
		t.Errorf("after all, %d scopes keep a clear name", n)
	}
	for tbl, n := range rows(t, w.d, w.tid) {
		if n != 0 && tbl != "pseudonymization_settings" && tbl != "pseudonymization_scope" && tbl != "pseudonymization_counter" {
			t.Errorf("after all, %s holds %d rows", tbl, n)
		}
	}
	for what, body := range map[string]obj{
		"no selector":   {"scope": "c"},
		"two selectors": {"scope": "c", "all": true, "people": []string{"p"}},
	} {
		refused(t, what, w.post(t, "/erase", body), http.StatusBadRequest, "invalid_request")
	}
	refused(t, "a scope that does not exist", w.post(t, "/erase", obj{"scope": "no", "all": true}), 404, "not_found")
}

// T-1944: retire through the API.
func TestRetireThroughTheAPI(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Giulia")
	old := w.protected(t, "a", "Mario")
	w.protect(t, "b", "Giulia")
	w.protect(t, "c", "Giulia")
	var s scopeOut
	w.must(t, "/scopes/retire", obj{"scope": "a", "into": "b"}, &s)
	if s.Name == nil || *s.Name != "a" || s.RetiredInto == nil || *s.RetiredInto != "b" {
		t.Error("retire does not answer the retired scope")
	}
	refused(t, "retiring a retired scope", w.post(t, "/scopes/retire", obj{"scope": "a", "into": "c"}), 409, "scope_retired")
	r := w.post(t, "/scopes/retire", obj{"scope": "c", "into": "a"})
	refused(t, "retiring into a retired scope", r, 409, "scope_retired")
	if successor(r) != "b" {
		t.Errorf("successor %q", successor(r))
	}
	refused(t, "a scope into itself", w.post(t, "/scopes/retire", obj{"scope": "c", "into": "c"}), 400, "invalid_request")
	refused(t, "a scope that does not exist", w.post(t, "/scopes/retire", obj{"scope": "c", "into": "no"}), 404, "not_found")
	w.retire(t, "b", "c")
	for _, name := range []string{"a", "b"} {
		for sub, body := range map[string]obj{
			"/protect":          {"scope": name, "texts": []obj{{"text": "Mario"}}},
			"/people/register":  {"scope": name, "people": []obj{person("p", "Mario")}},
			"/people/remove":    {"scope": name, "people": []string{"p"}},
			"/scopes/configure": {"scope": name, "similar_words": true},
		} {
			r := w.post(t, sub, body)
			refused(t, sub+" under "+name, r, 409, "scope_retired")
			if successor(r) != "c" {
				t.Errorf("%s under %s: successor %q, want c", sub, name, successor(r))
			}
		}
		w.must(t, "/check", obj{"scope": name, "texts": []string{old}}, nil)
		if d := w.describe(t, name); d.RetiredInto == nil || *d.RetiredInto != "c" {
			t.Errorf("describe of %s", name)
		}
	}
	if w.restored(t, "a", old) != "Mario" {
		t.Error("the retired scope does not restore")
	}
}

type scopeList struct {
	Items      []scopeOut `json:"items"`
	NextCursor string     `json:"next_cursor"`
}

// T-1945: the list in the order of creation with its cursor; describe; configure.
func TestScopes(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario")
	for _, s := range []string{"z", "m", "a"} {
		w.must(t, "/scopes/configure", obj{"scope": s}, nil)
	}
	var names []string
	var cursor string
	for range 4 {
		// As in the other lists, the first page is asked without a cursor: an empty one is refused.
		query := "/scopes?limit=2"
		if cursor != "" {
			query += "&cursor=" + cursor
		}
		r := w.send(t, "GET", query, nil)
		if r.Status != 200 {
			t.Fatalf("list: %d %q", r.Status, r.Problem())
		}
		var page scopeList
		r.JSON(t, &page)
		for _, s := range page.Items {
			names = append(names, *s.Name)
		}
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if !slices.Equal(names, []string{"z", "m", "a"}) {
		t.Errorf("the list is %v, want the order of creation", names)
	}
	d := w.describe(t, "z")
	if d.ID == "" || d.Restore != "normalized" || d.SimilarWords || d.Entries != 0 || d.People != 0 || d.CreatedAt == "" || d.ErasedAt != nil {
		t.Errorf("describe: %+v", d)
	}
	var s scopeOut
	w.must(t, "/scopes/configure", obj{"scope": "z", "restore": "exact"}, &s)
	if s.Restore != "exact" {
		t.Error("restore of an empty scope does not change")
	}
	refused(t, "similar words with exact", w.post(t, "/scopes/configure", obj{"scope": "z", "similar_words": true}), 409, "invalid_state")
	w.protect(t, "z", "Mario")
	refused(t, "restore of a scope with entries", w.post(t, "/scopes/configure", obj{"scope": "z", "restore": "normalized"}), 409, "invalid_state")
	w.must(t, "/scopes/configure", obj{"scope": "m", "similar_words": true}, &s)
	if !s.SimilarWords {
		t.Error("similar words are not on")
	}
	refused(t, "describe of no scope", w.post(t, "/scopes/describe", obj{"scope": "no"}), 404, "not_found")
}

type settingsOut struct {
	DefaultRestore      string `json:"default_restore"`
	DefaultSimilarWords bool   `json:"default_similar_words"`
	UnusedRetentionDays *int   `json:"unused_retention_days"`
}

// T-1946: the settings; a new scope takes them, an existing one keeps its own.
func TestSettings(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario")
	settings := func(method string, body any) settingsOut {
		t.Helper()
		r := w.send(t, method, "/settings", body)
		if r.Status != 200 {
			t.Fatalf("%s settings: %d %q", method, r.Status, r.Problem())
		}
		var s settingsOut
		r.JSON(t, &s)
		return s
	}
	if s := settings("GET", nil); s.DefaultRestore != "normalized" || s.DefaultSimilarWords || s.UnusedRetentionDays != nil {
		t.Errorf("the defaults: %+v", s)
	}
	w.protect(t, "before", "Mario")
	if s := settings("PATCH", obj{"default_restore": "exact", "unused_retention_days": 30}); s.DefaultRestore != "exact" || s.UnusedRetentionDays == nil || *s.UnusedRetentionDays != 30 {
		t.Errorf("after the update: %+v", s)
	}
	if s := settings("PATCH", obj{}); s.DefaultRestore != "exact" || s.UnusedRetentionDays == nil {
		t.Error("an absent member changes")
	}
	w.protect(t, "after", "Mario")
	if w.describe(t, "before").Restore != "normalized" || w.describe(t, "after").Restore != "exact" {
		t.Error("the scopes do not have the settings of their creation")
	}
	refused(t, "similar words with exact", w.send(t, "PATCH", "/settings", obj{"default_similar_words": true}), 409, "invalid_state")
	for _, days := range []int{0, 3651} {
		refused(t, "retention "+strconv.Itoa(days), w.send(t, "PATCH", "/settings", obj{"unused_retention_days": days}), 400, "invalid_request")
	}
}

// labelled are n values with a label, each different.
func labelled(prefix string, n int) (out []obj) {
	for i := range n {
		out = append(out, obj{"label": "TICKET", "value": prefix + "-" + strconv.Itoa(i)})
	}
	return out
}

// T-1947: every limit of the design, with its status, code and field; nothing written.
func TestLimits(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario")
	w.protect(t, "c", "Mario")
	people := func(n int, extra obj) []obj {
		var out []obj
		for i := range n {
			p := obj{"id": "p-" + strconv.Itoa(i)}
			for k, v := range extra {
				p[k] = v
			}
			out = append(out, p)
		}
		return out
	}
	long := strings.Repeat("a ", 10001)
	before := w.api.SnapshotTenant(t, w.tid)
	for what, c := range map[string]struct {
		sub          string
		body         any
		status       int
		code, fields string
	}{
		"a body over 1 MiB":    {"/protect", obj{"scope": "c", "texts": []obj{{"text": strings.Repeat("a", 1<<20)}}}, 413, "request_too_large", ""},
		"257 texts":            {"/protect", obj{"scope": "c", "texts": textsOf(slices.Repeat([]string{"x"}, 257))}, 400, "invalid_request", "texts"},
		"a text of 20,001":     {"/protect", obj{"scope": "c", "texts": []obj{{"text": long}}}, 400, "invalid_request", ""},
		"texts of 60,000 more": {"/protect", obj{"scope": "c", "texts": textsOf(slices.Repeat([]string{long[:20000]}, 4))}, 400, "invalid_request", ""},
		"101 people":           {"/people/register", obj{"scope": "c", "people": people(101, nil)}, 400, "invalid_request", ""},
		"17 names":             {"/people/register", obj{"scope": "c", "people": people(1, obj{"names": slices.Repeat([]obj{{"text": "Ada"}}, 17)})}, 400, "invalid_request", ""},
		"17 phones":            {"/people/register", obj{"scope": "c", "people": people(1, obj{"phones": slices.Repeat([]string{"3331234567"}, 17)})}, 400, "invalid_request", ""},
		"33 other values":      {"/people/register", obj{"scope": "c", "people": people(1, obj{"others": labelled("a", 33)})}, 400, "invalid_request", ""},
		"an other of 257":      {"/people/register", obj{"scope": "c", "people": people(1, obj{"others": []obj{{"label": "TICKET", "value": strings.Repeat("a", 257)}}})}, 400, "invalid_request", ""},
		"a label of 17":        {"/people/register", obj{"scope": "c", "people": people(1, obj{"others": []obj{{"label": strings.Repeat("A", 17), "value": "x"}}})}, 400, "invalid_request", ""},
		"five levels":          {"/protect", obj{"scope": "c", "texts": []obj{{"text": nested("x", 5)}}}, 422, "json_not_preserved", ""},
	} {
		r := w.post(t, c.sub, c.body)
		refused(t, what, r, c.status, c.code)
		if c.fields != "" && !slices.Contains(fields(r), c.fields) {
			t.Errorf("%s: fields %v, want %s", what, fields(r), c.fields)
		}
	}
	w.rec.people(strings.Repeat("a", 513))
	refused(t, "a found word of 513 bytes", w.post(t, "/protect", obj{"scope": "c", "texts": []obj{{"text": strings.Repeat("a", 513)}}}), 400, "invalid_request")
	if w.api.SnapshotTenant(t, w.tid) != before {
		t.Error("a refused call wrote something")
	}

	// The scope's maxima: 1,000 people and 10,000 entries, without those of kind text.
	for i := range 10 {
		var ps []obj
		for j := range 100 {
			ps = append(ps, obj{"id": "p-" + strconv.Itoa(i*100+j)})
		}
		w.register(t, "full", ps...)
	}
	refused(t, "the 1,001st person", w.post(t, "/people/register", obj{"scope": "full", "people": []obj{{"id": "one-more"}}}), 409, "scope_limit_reached")
	for i := range 4 {
		var ps []obj
		for j := range 100 {
			ps = append(ps, obj{"id": "q-" + strconv.Itoa(j), "others": labelled(strconv.Itoa(i*100+j), 25)})
		}
		w.register(t, "many", ps...)
	}
	refused(t, "the 10,001st entry", w.post(t, "/people/register", obj{"scope": "many", "people": []obj{{"id": "one-more", "others": labelled("z", 1)}}}), 409, "scope_limit_reached")
	if got := w.protected(t, "many", "<NAME_1>"); !strings.HasPrefix(got, "<TEXT_") {
		t.Errorf("a full scope refuses a typed token: %q", got)
	}
	w.exec(t, `UPDATE pandokos.pseudonymization_counter SET last = 999999 WHERE series = 'name' AND scope_id = (SELECT id FROM pandokos.pseudonymization_scope WHERE name = 'c')`)
	w.rec.people("Giulia")
	refused(t, "a full series", w.post(t, "/protect", obj{"scope": "c", "texts": []obj{{"text": "Giulia"}}}), 409, "scope_limit_reached")
}

// A call of the direct API holds 60,000 characters, which one request to the recognizer does not: it is divided.
func TestDirectAPILongCall(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	text := strings.Repeat("a ", 10000)
	if out := w.protect(t, "c", text, text, text); out.Texts[0] != text {
		t.Error("a text with no value is changed")
	}
}

// nested is the value inside n documents, each a string of the next.
func nested(value string, n int) string {
	s := value
	for range n {
		b, _ := json.Marshal(obj{"a": s})
		s = string(b)
	}
	return s
}

// T-1948: the role matrix, another tenant, keys of no tenant, and what may be carried.
func TestPermissions(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario")
	w.protect(t, "c", "Mario")
	call := func(roles []string, permissions ...string) *apitest.Caller {
		t.Helper()
		var sa struct {
			ID string `json:"id"`
		}
		if len(permissions) > 0 {
			roles = append(roles, w.api.CustomRole(t, w.tid, permissions...))
		}
		r := w.api.Do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", w.owner, obj{"name": apitest.UniqueName("caller"), "roles": roles}, nil)
		if r.Status != 201 {
			t.Fatalf("a service account with %v: %d %q", roles, r.Status, r.Problem())
		}
		r.JSON(t, &sa)
		var key struct {
			Secret string `json:"secret"`
		}
		r = w.api.Do(t, "POST", "/v1/tenants/"+w.tid+"/virtual-keys", w.owner, obj{"service_account_id": sa.ID}, nil)
		if r.Status != 201 {
			t.Fatalf("a key: %d %q", r.Status, r.Problem())
		}
		r.JSON(t, &key)
		return &apitest.Caller{API: w.api, Key: key.Secret, Name: strings.Join(roles, "+")}
	}
	const (
		protect = "pseudonymization:protect"
		restore = "pseudonymization:restore"
		manage  = "pseudonymization:manage"
		export  = "pseudonymization:export"
	)
	needs := map[string]string{"protectTexts": protect, "restoreTexts": restore, "checkTexts": protect, "registerPeople": protect, "removePeople": protect,
		"eraseValues": manage, "retireScope": manage, "configureScope": manage, "describeScope": manage, "listScopes": manage,
		"getPseudonymizationSettings": manage, "updatePseudonymizationSettings": manage, "exportVaultValues": export}
	holders := []struct {
		caller *apitest.Caller
		holds  []string
	}{
		{call([]string{"pseudonymization-user"}), []string{protect}},
		{call([]string{"tenant-admin"}), []string{protect, restore, manage, export}},
		{call(nil, export), []string{export}},
		{call([]string{"read-only"}), nil},
		{call([]string{"auditor"}), nil},
		{call([]string{"developer"}), nil},
		{call(nil, restore), []string{restore}},
		{call(nil, manage), []string{manage}},
	}
	for _, h := range holders {
		for _, op := range operationCalls("matrix") {
			r := h.caller.Do(t, op.method, w.url(op.sub), op.body, nil)
			allowed := slices.Contains(h.holds, needs[op.name])
			if allowed == apitest.Refused(r) || (allowed && r.Status == 404 && r.Problem() == "") {
				t.Errorf("%s: %s is %d %q, allowed %v", h.caller.Name, op.name, r.Status, r.Problem(), allowed)
			}
		}
	}
	// Another tenant's owner sees no scope of this one; keys of the platform and of an organization get nothing.
	other := worldOn(t, w.d, w.server)
	refused(t, "another tenant's scope", other.post(t, "/scopes/describe", obj{"scope": "c"}), 404, "not_found")
	orgKey := w.api.TenantsOrganization(t).CallerWith(t, "organization-admin")
	for who, key := range map[string]string{"another tenant": other.owner, "the platform": w.api.PlatformKey(), "an organization": orgKey.Key} {
		for _, op := range operationCalls("matrix") {
			r := w.api.Do(t, op.method, w.url(op.sub), key, op.body, nil)
			if r.Status != 403 && r.Status != 404 {
				t.Errorf("%s: %s is %d %q", who, op.name, r.Status, r.Problem())
			}
		}
	}
	// Who may not restore does not give the permission to another.
	low := call(nil, "service_account:write", "virtual_key:write", protect)
	r := low.Do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", obj{"name": "up", "roles": []string{"tenant-admin"}}, nil)
	refused(t, "escalation", r, 403, "escalation_refused")
}

// T-1949: an Idempotency-Key on an operation stores nothing and replays nothing.
func TestIdempotencyKeyIsIgnored(t *testing.T) {
	t.Parallel()
	w := newWorld(t, withIdempotency).detecting(t)
	w.rec.people("Mario", "Giulia")
	hdr := http.Header{"Idempotency-Key": {"one-key-for-all"}}
	before := w.count(t, `SELECT count(*)::int FROM pandokos.idempotency_key WHERE tenant_id = $1::uuid`, w.tid)
	first := w.send(t, "POST", "/protect", obj{"scope": "c", "texts": []obj{{"text": "Mario"}}}, hdr)
	second := w.send(t, "POST", "/protect", obj{"scope": "c", "texts": []obj{{"text": "Giulia"}}}, hdr)
	if first.Status != 200 || second.Status != 200 || string(first.Body) == string(second.Body) {
		t.Fatalf("a key on protect: %d %q, %d %q", first.Status, first.Problem(), second.Status, second.Problem())
	}
	for _, op := range operationCalls("other") {
		w.send(t, op.method, op.sub, op.body, hdr)
	}
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.idempotency_key WHERE tenant_id = $1::uuid`, w.tid) - before; n != 0 {
		t.Errorf("%d idempotency rows", n)
	}
}

// T-1950: the audit rows with their details; 450 tokens give three; protect writes none but for a similar word and
// the first data key; the reason is empty.
func TestAuditRows(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	// The policy is written by another process: writing one opens the data key, which the test removes below.
	w.with(newServer(t, w.d, w.rec)).detecting(t)
	declared := "Ferrari"
	slip := "Ferrrai"
	w.rec.people("Mario", declared, slip)
	w.exec(t, `DELETE FROM pandokos.tenant_data_key WHERE tenant_id = $1::uuid`, w.tid)
	seen := len(w.audit(t)) // the row of the policy that the calls are under
	step := func(what string, want ...string) []auditRow {
		t.Helper()
		all := w.audit(t)
		got := all[seen:]
		seen = len(all)
		var actions []string
		for _, r := range got {
			actions = append(actions, r.Action)
			if r.Reason != "" {
				t.Errorf("%s: a reason is recorded", what)
			}
		}
		slices.Sort(actions)
		slices.Sort(want)
		if !slices.Equal(actions, want) {
			t.Fatalf("%s wrote %v, want %v", what, actions, want)
		}
		return got
	}
	keys := func(r auditRow) []string {
		var out []string
		for k := range r.Detail {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	details := func(r auditRow, id string, want ...string) {
		t.Helper()
		slices.Sort(want)
		if !slices.Equal(keys(r), want) || r.ResourceType != "pseudonymization_scope" || r.ResourceID != id {
			t.Errorf("%s: detail %v of %s, want %v", r.Action, keys(r), r.ResourceType, want)
		}
	}
	// The creation of the tenant already made a data key, with its row; the one deleted above is made again.
	const created = `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'data_key.create'`
	rowsBefore := w.count(t, created, w.tid)
	text := w.protected(t, "c", "Mario")
	step("protect")
	if n := w.count(t, created, w.tid) - rowsBefore; n != 1 {
		t.Errorf("%d new rows data_key.create, want 1", n)
	}
	id := w.scopeID(t, "c")

	w.register(t, "c", person("person-1", declared))
	row := step("register", "pseudonymization.register")[0]
	details(row, id, "people", "entries_created")

	w.must(t, "/scopes/configure", obj{"scope": "c", "similar_words": true}, nil)
	step("configure", "pseudonymization_scope.configure")
	if got := w.protect(t, "c", slip); len(got.SimilarWords) != 1 {
		t.Fatalf("%d similar words reported, want 1", len(got.SimilarWords))
	}
	row = step("a similar word", "pseudonymization.similar_word")[0]
	details(row, id, "word", "taken_for", "cause")
	if row.Detail["cause"] != "one_slip" {
		t.Errorf("cause %v", row.Detail["cause"])
	}
	w.register(t, "c", person("person-2", slip))
	for _, r := range step("a declaration that ends it", "pseudonymization.register", "pseudonymization.similar_word") {
		if r.Action == "pseudonymization.similar_word" && r.Detail["cause"] != "declared" {
			t.Errorf("cause %v", r.Detail["cause"])
		}
	}

	w.restore(t, "c", text+" "+text+" <NAME_99>")
	row = step("restore", "pseudonymization.restore")[0]
	details(row, id, "texts", "restored", "not_restored", "tokens", "row", "rows")
	if tokens, _ := row.Detail["tokens"].([]any); len(tokens) != 1 || tokens[0] != "NAME_1" || row.Outcome != "success" {
		t.Errorf("restore: tokens %v, outcome %s", row.Detail["tokens"], row.Outcome)
	}
	w.must(t, "/check", obj{"scope": "c", "texts": []string{text}}, nil)
	step("check")

	typedText := w.protected(t, "c", typed(7000, 450))
	step("protect of typed tokens")
	w.restore(t, "c", typedText)
	total := 0
	for _, r := range step("450 tokens", "pseudonymization.restore", "pseudonymization.restore", "pseudonymization.restore") {
		tokens, _ := r.Detail["tokens"].([]any)
		total += len(tokens)
		if len(tokens) > 200 || r.Detail["rows"] != float64(3) {
			t.Errorf("a row of %d tokens, rows %v", len(tokens), r.Detail["rows"])
		}
	}
	if total != 450 {
		t.Errorf("%d tokens in the three rows", total)
	}

	w.must(t, "/people/remove", obj{"scope": "c", "people": []string{"person-2"}}, nil)
	details(step("remove", "pseudonymization.remove")[0], id, "people", "entries_created")
	w.erase(t, "c", obj{"people": []string{"person-1"}})
	row = step("erase", "pseudonymization.erase")[0]
	details(row, id, "selector", "entries", "people", "cause")
	if row.Detail["cause"] != "requested" {
		t.Errorf("cause %v", row.Detail["cause"])
	}
	w.protect(t, "d", "Mario")
	w.retire(t, "d", "c")
	row = step("retire", "pseudonymization.retire")[0]
	details(row, w.scopeID(t, "d"), "into", "moved")
	if r := w.send(t, "PATCH", "/settings", obj{"unused_retention_days": 90}); r.Status != 200 {
		t.Fatalf("settings: %d", r.Status)
	}
	step("settings", "pseudonymization_settings.update")
}

// T-1953: documents with names as keys, numbers and escapes: valid after protect, equal after restore.
func TestJSONDocuments(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario Rossi", "Nicol\u00f2")
	w.rec.Value("phone", "3331234567")
	for i, doc := range []string{
		`{"Mario Rossi": {"notes": "ciao\nMario Rossi", "active": true}, "n": [1, 2.50, null]}`,
		`{"a":"Nicol\u00f2","phone":3331234567,"b":"\u003c x \u003e"}`,
		`[  "Mario Rossi" ,	{"x":"say \"Mario Rossi\""} ]`,
	} {
		got := w.protected(t, "c"+strconv.Itoa(i), doc)
		if !json.Valid([]byte(got)) || strings.Contains(got, "Rossi") || got == doc {
			t.Errorf("document %d: not protected or not valid", i)
			continue
		}
		var a, b any
		if err := json.Unmarshal([]byte(w.restored(t, "c"+strconv.Itoa(i), got)), &a); err != nil {
			t.Errorf("document %d: the restored text is not valid", i)
			continue
		}
		_ = json.Unmarshal([]byte(doc), &b)
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		if string(x) != string(y) {
			t.Errorf("document %d: the restored document is another", i)
		}
	}
}

// T-1954: the names and the addresses the recognizer finds become tokens, the address one; the texts are sent in
// one request. With no policy only what the scope knows is replaced, and no kind is asked.
func TestWithARecognizer(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	// A language with lists of names tells the given from the family name.
	if r := w.send(t, http.MethodPatch, "/settings", obj{"language": "en"}); r.Status != http.StatusOK {
		t.Fatalf("settings: %d %q", r.Status, r.Problem())
	}
	w.rec.Person("Mario Rossi", personal.Part{Text: "Mario", Role: "given"}, personal.Part{Text: "Rossi", Role: "family"})
	w.rec.addresses("via Roma 12")
	asked := w.rec.count.Load()
	out := w.protect(t, "c", "Sono Mario Rossi", "abito in via Roma 12.")
	if n := w.rec.count.Load() - asked; n != 1 {
		t.Errorf("%d requests to the recognizer, want 1", n)
	}
	w.rec.mu.Lock()
	sent := len(w.rec.texts)
	w.rec.mu.Unlock()
	if sent != 2 {
		t.Errorf("%d texts in the request, want 2", sent)
	}
	if len(tokensIn(out.Texts[0])) != 2 || out.Texts[1] != "abito in <ADDRESS_1>." {
		t.Errorf("%d tokens in the first; the second is %q", len(tokensIn(out.Texts[0])), out.Texts[1])
	}
	none := newServer(t, w.d, nil)
	r := w.with(none).post(t, "/protect", obj{"scope": "c", "texts": []obj{{"text": "Sono Mario"}}})
	refused(t, "no recognizer", r, 409, "recognizer_not_configured")
	for status, want := range map[int]struct {
		status int
		code   string
	}{503: {503, "recognizer_unavailable"}, 413: {413, "recognizer_too_large"}} {
		w.rec.fail(status)
		r := w.post(t, "/protect", obj{"scope": "c", "texts": []obj{{"text": "Sono Mario"}}})
		refused(t, "the recognizer answers "+strconv.Itoa(status), r, want.status, want.code)
	}
	w.rec.fail(0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.rec.once(func() {
		select {
		case <-ctx.Done():
		case <-time.After(4 * time.Second):
		}
	})
	refused(t, "a late recognizer", w.post(t, "/protect", obj{"scope": "c", "texts": []obj{{"text": "Sono Mario"}}}), 504, "recognizer_timeout")

	// With the policy gone only the known values are replaced: the words of names are asked about, and no kind.
	if r := w.send(t, http.MethodDelete, "/policies/standard", nil); r.Status != http.StatusNoContent {
		t.Fatalf("delete: %d %q", r.Status, r.Problem())
	}
	asked = w.rec.count.Load()
	var known protectOut
	w.must(t, "/protect", obj{"scope": "c", "texts": []obj{{"text": "via  Roma, 12 di Rossi"}}}, &known)
	if !strings.HasPrefix(known.Texts[0], "<ADDRESS_1> di <SURNAME_") {
		t.Errorf("no policy: %q", known.Texts[0])
	}
	if last := w.rec.Asked(); w.rec.count.Load()-asked != 1 || len(last[len(last)-1].Kinds) != 0 {
		t.Errorf("no policy: %d requests, the last for %v", w.rec.count.Load()-asked, last[len(last)-1].Kinds)
	}
	w.with(none).must(t, "/protect", obj{"scope": "c", "texts": []obj{{"text": "Sono Mario"}}}, &known)
	if strings.Contains(known.Texts[0], "Mario") {
		t.Error("with no recognizer a known name word is left in clear")
	}
}

func counts(out eraseOut) map[string][2]int {
	m := map[string][2]int{}
	for _, s := range out.Scopes {
		m[s.Scope] = [2]int{s.Entries, s.People}
	}
	return m
}

// T-1968: erasure over a group of two merged scopes with a person declared in both.
func TestEraseOverAGroup(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Rossi", "Giulia", "Paola")
	type group struct {
		w    *world
		a, b string
	}
	build := func() group {
		g := group{w: worldOn(t, w.d, w.server).detecting(t)}
		g.a = g.w.protected(t, "a", "Mario Rossi e Giulia")
		g.b = g.w.protected(t, "b", "Paola e Giulia")
		for _, s := range []string{"a", "b"} {
			g.w.register(t, s, person("person-1", "Mario Rossi"))
		}
		g.w.retire(t, "a", "b")
		return g
	}
	unknown := func(g group) (int, int) {
		return len(g.w.restore(t, "a", g.a).Unknown), len(g.w.restore(t, "b", g.b).Unknown)
	}
	for _, under := range []string{"a", "b"} {
		g := build()
		out := g.w.erase(t, under, obj{"values": []obj{{"text": "Giulia"}, {"text": "Nessuno"}}})
		if c := counts(out); c["a"] != [2]int{1, 0} || c["b"] != [2]int{1, 0} || !slices.Equal(out.Unmatched, []int{1}) {
			t.Errorf("values under %s: %v, unmatched %v", under, c, out.Unmatched)
		}
		out = g.w.erase(t, under, obj{"people": []string{"person-1"}})
		if c := counts(out); c["a"][1] != 1 || c["b"][1] != 1 || c["a"][0] != 2 {
			t.Errorf("people under %s: %v", under, c)
		}
	}
	g := build()
	tok := tokensIn(g.a)
	// A token means something in the named scope only; its value is erased in all.
	out := g.w.erase(t, "a", obj{"tokens": []string{tok[len(tok)-1]}})
	if c := counts(out); c["a"][0] != 1 || c["b"][0] != 1 {
		t.Errorf("a token under a: %v", c)
	}
	g = build()
	out = g.w.erase(t, "a", obj{"all": true})
	if c := counts(out); c["a"][0] != 3 || len(c) != 1 {
		t.Errorf("all under the retired name: %v", c)
	}
	if ua, ub := unknown(g); ua == 0 || ub != 0 {
		t.Errorf("all under a: unknown %d in a, %d in b", ua, ub)
	}
	if d := g.w.describe(t, "a"); d.RetiredInto == nil {
		t.Error("a retired scope erased alone is no longer retired")
	}
	g = build()
	out = g.w.erase(t, "b", obj{"all": true})
	if c := counts(out); len(c) != 2 {
		t.Errorf("all under the successor: %v", c)
	}
	if n := g.w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid`, g.w.tid); n != 0 {
		t.Errorf("%d entries left of the group", n)
	}
	for _, s := range []string{"a", "b"} {
		g.w.protect(t, s, "Paola")
	}
}

// T-1969: documents inside strings, to four levels; deeper is refused by protect and listed by restore.
func TestDocumentsInsideStrings(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario", "Rossi")
	doc := func(levels int) string {
		s := `{"Mario":"scrive \"Rossi\"","n":3331234567}`
		for range levels - 1 {
			b, err := json.Marshal(obj{"in": s})
			if err != nil {
				t.Fatal(err)
			}
			s = string(b)
		}
		return s
	}
	unwrap := func(s string, levels int) bool {
		for range levels - 1 {
			var v struct {
				In string `json:"in"`
			}
			if json.Unmarshal([]byte(s), &v) != nil {
				return false
			}
			s = v.In
		}
		return json.Valid([]byte(s))
	}
	for levels := 2; levels <= 4; levels++ {
		scope := "c" + strconv.Itoa(levels)
		// A number is found when it is a value the scope knows: nothing the recognizer says makes one of it.
		w.register(t, scope, obj{"id": "person-1", "phones": []string{"3331234567"}})
		got := w.protected(t, scope, doc(levels))
		if !unwrap(got, levels) || strings.Contains(got, "Mario") || strings.Contains(got, "Rossi") || strings.Contains(got, "3331234567") {
			t.Errorf("%d levels: not protected or not valid at every level", levels)
			continue
		}
		if w.restored(t, scope, got) != doc(levels) {
			t.Errorf("%d levels: not equal after restore", levels)
		}
	}
	r := w.post(t, "/protect", obj{"scope": "c5", "texts": []obj{{"text": "x"}, {"text": doc(5)}}})
	refused(t, "five levels", r, 422, "json_not_preserved")
	if !slices.Equal(fields(r), []string{"texts[1]"}) {
		t.Errorf("five levels: fields %v", fields(r))
	}
	mario := w.protected(t, "c5", "Mario")
	b, _ := json.Marshal(obj{"here": mario, "deep": nested(mario, 4)})
	got := w.restore(t, "c5", string(b))
	if got.Restored != 1 || !slices.Equal(got.Nested, []string{mario}) || !json.Valid([]byte(got.Texts[0])) {
		t.Errorf("restore of five levels: %d restored, nested %v", got.Restored, got.Nested)
	}
}

// configure counts as a write: on a scope erased whole it puts the clear name back, and records no change of
// options that was not made.
func TestConfigureNamesAnErasedScope(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Mario")
	for _, c := range []struct {
		scope   string
		options obj
		audited int
	}{
		{"plain", obj{}, 0},
		{"changed", obj{"similar_words": true}, 1},
	} {
		w.protect(t, c.scope, "Mario")
		w.erase(t, c.scope, obj{"all": true})
		if d := w.describe(t, c.scope); d.Name != nil && *d.Name != "" {
			t.Fatalf("%s: an erased scope has a name", c.scope)
		}
		before := len(w.audit(t))
		body := obj{"scope": c.scope}
		maps.Copy(body, c.options)
		var out scopeOut
		w.must(t, "/scopes/configure", body, &out)
		for what, d := range map[string]scopeOut{"configure": out, "describe": w.describe(t, c.scope)} {
			if d.Name == nil || *d.Name != c.scope {
				t.Errorf("%s: %s does not give the name", c.scope, what)
			}
		}
		if got := len(w.audit(t)) - before; got != c.audited {
			t.Errorf("%s: %d audit rows, want %d", c.scope, got, c.audited)
		}
	}
}

package pseudonymization_test

// No value in any output (design 6): T-1951 and T-1952.

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/testutil"
)

// canaries are values built at run time, one for each way a value enters.
type canaries struct {
	text, name, phone, labelled, erase, member, scope, person string
}

func newCanaries() canaries {
	return canaries{text: invented("Zt"), name: invented("Zn"), phone: "39" + digits(10), labelled: invented("Lv"),
		erase: invented("Ze"), member: invented("Zm"), scope: "s-" + invented("q"), person: "p-" + invented("q")}
}

func (c canaries) values() []string {
	return []string{c.text, c.name, c.phone, c.labelled, c.erase, c.member}
}

// plant makes every call that takes a value, the refused ones included, and returns the bodies of the answers
// that are not the two that may hold one.
func (c canaries) plant(t *testing.T, w *world) (bodies []string) {
	t.Helper()
	w.rec.people(c.text, c.name)
	note := func(r *apitest.Response) { bodies = append(bodies, string(r.Body)) }
	out := w.protected(t, c.scope, "scrive "+c.text+" ora")
	w.register(t, c.scope, obj{"id": c.person, "names": []obj{{"text": c.name}}, "phones": []string{c.phone},
		"others": []obj{{"label": "TICKET", "value": c.labelled}}})
	if !strings.Contains(w.restored(t, c.scope, out), c.text) {
		t.Fatal("the planted value does not come back")
	}
	note(w.post(t, "/check", obj{"scope": c.scope, "texts": []string{out + " " + c.text}}))
	note(w.post(t, "/erase", obj{"scope": c.scope, "values": []obj{{"text": c.erase}}}))
	note(w.post(t, "/scopes/describe", obj{"scope": c.scope}))
	note(w.send(t, "GET", "/scopes", nil))
	for _, bad := range []struct {
		sub  string
		body any
	}{
		{"/protect", obj{"scope": c.scope, "texts": []obj{{"text": c.text}}, c.member: true}},
		{"/protect", obj{"scope": c.scope, "texts": []obj{{"text": c.text, c.member: c.name}}}},
		{"/protect", obj{"scope": c.scope + " x", "texts": []obj{{"text": c.text}}}},
		{"/protect", `{"scope":"` + c.scope + `","texts":[{"text":"` + c.text + `"`},
		{"/protect", obj{"scope": c.scope, "texts": []obj{{"text": c.text}}, "detect": c.name}},
		{"/protect", obj{"scope": c.scope, "texts": textsOf(slices.Repeat([]string{c.text}, 257))}},
		{"/people/register", obj{"scope": c.scope, "people": []obj{{"id": c.name + " x", "phones": []string{c.phone}}}}},
		{"/people/register", obj{"scope": c.scope, "people": []obj{{"id": "p", c.member: c.name}}}},
		{"/people/register", obj{"scope": c.scope, "people": []obj{{"id": "p", "others": []obj{{"label": c.labelled, "value": "x"}}}}}},
		{"/erase", obj{"scope": c.scope, "values": []obj{{"text": c.erase, "kind": c.name}}}},
		{"/erase", obj{"scope": c.scope, "tokens": []string{c.erase}, "all": true}},
		{"/restore", obj{"scope": c.scope, "texts": []string{out, c.text + " <NAME_999>"}, "strict": true}},
		{"/scopes/retire", obj{"scope": c.scope, "into": c.name}},
		{"/scopes/configure", obj{"scope": c.scope, "restore": c.name}},
	} {
		r := w.post(t, bad.sub, bad.body)
		if r.Status < 400 || r.Status >= 500 {
			t.Errorf("%s with a canary: %d %q", bad.sub, r.Status, r.Problem())
		}
		note(r)
	}
	return bodies
}

// absent looks for the values in the log, the metrics, the spans, the bodies and every column of every table; the
// scope name and the person's identifier may be in their own columns and nowhere else.
func (c canaries) absent(t *testing.T, w *world, bodies []string) {
	t.Helper()
	scrape := httptest.NewRecorder()
	w.metrics.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	// The search is of something: the module's requests are counted.
	if !strings.Contains(scrape.Body.String(), "pandokos_pseudonymization_requests") {
		t.Error("the metrics the module was given count no request of it")
	}
	var spans strings.Builder
	for _, s := range w.spans.Ended() {
		fmt.Fprintln(&spans, s.Name(), s.Status().Description, s.Attributes())
		for _, e := range s.Events() {
			fmt.Fprintln(&spans, e.Name, e.Attributes)
		}
	}
	all := map[string]string{"the log": w.api.Logs.String(), "the answers": strings.Join(bodies, "\n"), "the metrics": scrape.Body.String(), "the spans": spans.String()}
	for where, text := range all {
		for i, v := range append(c.values(), c.scope, c.person) {
			// A describe and a list name the scope to who asks for it.
			if where == "the answers" && v == c.scope {
				continue
			}
			for _, form := range testutil.SecretForms(v) {
				if strings.Contains(strings.ToLower(text), strings.ToLower(form)) {
					t.Errorf("canary %d is in %s", i, where)
					break
				}
			}
		}
	}
	for i, v := range c.values() {
		if got := found(t, w.d, v); len(got) != 0 {
			t.Errorf("canary %d is in %v", i, got)
		}
	}
	for _, at := range []struct{ value, column string }{{c.scope, "pseudonymization_scope.name"}, {c.person, "pseudonymization_person.external_id"}} {
		if got := found(t, w.d, at.value); !slices.Equal(got, []string{at.column}) {
			t.Errorf("the name is in %v, want %s alone", got, at.column)
		}
	}
}

// T-1951: the canary of the normal working.
func TestCanary(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	c := newCanaries()
	// The search finds a leak written by the test on purpose.
	w.exec(t, `UPDATE pandokos.tenant SET display_name = $2 WHERE id = $1::uuid`, w.tid, c.text)
	if len(found(t, w.d, c.text)) == 0 {
		t.Fatal("the search does not find a value written in clear")
	}
	w.exec(t, `UPDATE pandokos.tenant SET display_name = 'vault' WHERE id = $1::uuid`, w.tid)
	bodies := c.plant(t, w)
	c.absent(t, w, bodies)
	// Erased whole, the name and the identifier are in no column.
	w.erase(t, c.scope, obj{"all": true})
	for i, v := range []string{c.scope, c.person} {
		if got := found(t, w.d, v); len(got) != 0 {
			t.Errorf("after the erasure %d is in %v", i, got)
		}
	}
}

// T-1952: the canary under failures: a key that does not unwrap, a database that goes away, a recognizer that
// echoes its request, a panic.
func TestCanaryUnderFailure(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	c := newCanaries()
	bodies := c.plant(t, w)
	fail := func(what string, body any) {
		t.Helper()
		r := w.post(t, "/protect", body)
		if r.Status < 500 {
			t.Errorf("%s: %d %q", what, r.Status, r.Problem())
		}
		bodies = append(bodies, string(r.Body))
	}
	body := obj{"scope": c.scope, "texts": []obj{{"text": "di " + c.text + " e " + c.name + " " + c.phone}}}

	w.rec.fail(http.StatusInternalServerError)
	fail("a recognizer that echoes", body)
	w.rec.fail(0)

	cold := w.with(newServer(t, w.d, w.rec))
	cold.keys.mu.Lock()
	cold.keys.fails = true
	cold.keys.mu.Unlock()
	r := cold.post(t, "/protect", obj{"scope": c.scope, "texts": []obj{{"text": c.text + " " + invented("Qx")}}})
	if r.Status < 500 {
		t.Errorf("a key that does not unwrap: %d %q", r.Status, r.Problem())
	}
	bodies = append(bodies, string(r.Body)+cold.api.Logs.String())

	// A panic while a value is in hand: in the call of the recognizer, on the goroutine of the request. A warm key
	// cache asks the key service for nothing, and the unsealer asks on a goroutine of its own, where a panic ends
	// the process.
	broken := newRecognizer(t)
	broken.transport = panicking{}
	panics := w.with(newServer(t, w.d, broken))
	r = panics.post(t, "/protect", obj{"scope": c.scope, "texts": []obj{{"text": c.erase}}})
	if r.Status < 500 {
		t.Errorf("a panic: %d %q", r.Status, r.Problem())
	}
	bodies = append(bodies, string(r.Body)+panics.api.Logs.String())

	w.exec(t, `ALTER TABLE pandokos.pseudonymization_entry RENAME TO test_gone`)
	fail("a table that goes away", body)
	w.exec(t, `ALTER TABLE pandokos.test_gone RENAME TO pseudonymization_entry`)
	w.d.SetAcceptingConnections(t, false)
	fail("a database that goes away", body)
	w.d.SetAcceptingConnections(t, true)

	c.absent(t, w, bodies)
}

// panicking is a transport that panics, as a defect in the middle of a call would.
type panicking struct{}

func (panicking) RoundTrip(*http.Request) (*http.Response, error) { panic("a failure in the call") }

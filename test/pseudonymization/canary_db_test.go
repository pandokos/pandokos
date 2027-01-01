package pseudonymization_test

// No value in any output (design 6): T-1951, T-1952 and, with the policies, T-2004.

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// canaries are values built at run time, one for each way a value enters.
type canaries struct {
	text, name, phone, labelled, erase, member, scope, person string
	// A name of two words declared as one text, a nickname, a handle, and a declared word with a writing of it one
	// slip away.
	whole, nickname, handle, known, slip string
}

func newCanaries() canaries {
	known := invented("Zk")
	// The slip changes the last letter.
	slip := known[:len(known)-1] + "z"
	if slip == known {
		slip = known[:len(known)-1] + "x"
	}
	return canaries{known: known, slip: slip, whole: invented("Zw") + " " + invented("Zu"), nickname: invented("Zi"),
		handle: invented("zh") + "_85", text: invented("Zt"), name: invented("Zn"), phone: "39" + digits(10), labelled: invented("Lv"),
		erase: invented("Ze"), member: invented("Zm"), scope: "s-" + invented("q"), person: "p-" + invented("q")}
}

// values are looked for one by one: of the whole name also each of its words, and the known word, which is what the
// recognizer is asked about, what is similar to it and what its link leads to.
func (c canaries) values() []string {
	return append([]string{c.text, c.name, c.phone, c.labelled, c.erase, c.member, c.whole, c.nickname, c.handle,
		c.known, c.slip}, strings.Fields(c.whole)...)
}

// plant makes every call that takes a value, the refused ones included, and returns the bodies of the answers
// that are not the two that may hold one.
func (c canaries) plant(t *testing.T, w *world) (bodies []string) {
	t.Helper()
	w.rec.people(c.text, c.name)
	note := func(r *apitest.Response) { bodies = append(bodies, string(r.Body)) }
	out := w.protected(t, c.scope, "scrive "+c.text+" ora")
	if strings.Contains(out, c.text) {
		t.Fatal("the planted value is left in clear")
	}
	w.register(t, c.scope, obj{"id": c.person, "names": []obj{{"text": c.name}}, "phones": []string{c.phone},
		"others": []obj{{"label": "TICKET", "value": c.labelled}}})
	if !strings.Contains(w.restored(t, c.scope, out), c.text) {
		t.Fatal("the planted value does not come back")
	}
	c.plantNames(t, w)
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

// plantNames declares the whole name, the nickname, the handle and the known word, and protects a call in which the
// nickname is judged no name and the slip is taken for the known word.
func (c canaries) plantNames(t *testing.T, w *world) {
	t.Helper()
	w.must(t, "/scopes/configure", obj{"scope": c.scope, "similar_words": true}, nil)
	w.register(t, c.scope, obj{"id": c.person + "-2", "names": []obj{{"text": c.whole}, {"text": c.nickname},
		{"text": c.handle}, {"given": c.known, "family": invented("Zf")}}})
	w.rec.NotAName(c.nickname)
	w.rec.Judge("", c.slip, "similar", "misspelled")
	var out protectOut
	w.must(t, "/protect", obj{"scope": c.scope, "language": "it", "texts": []obj{{"text": c.whole + " detto " +
		c.nickname + " scrive a " + c.handle + " e a " + c.slip}}}, &out)
	if out.OrdinaryLeft != 1 || len(out.SimilarWords) != 1 || !strings.Contains(out.Texts[0], c.nickname) {
		t.Fatalf("the names: %d left, %d similar", out.OrdinaryLeft, len(out.SimilarWords))
	}
	for _, v := range []string{c.whole, c.handle, c.slip} {
		if strings.Contains(out.Texts[0], v) {
			t.Fatal("a planted name is left in clear")
		}
	}
	// The link of the slip restores the slip.
	if got := w.restored(t, c.scope, out.SimilarWords[0].Given); got != c.slip {
		t.Fatal("the slip does not come back")
	}
}

// absent looks for the values in the log, the metrics, the spans, the bodies and every column of every table; the
// scope name and the person's identifier may be in their own columns and nowhere else.
func (c canaries) absent(t *testing.T, w *world, bodies []string) {
	t.Helper()
	scrape := httptest.NewRecorder()
	w.metrics.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	// The search is of something: the module's requests are counted.
	for _, name := range []string{"pandokos_pseudonymization_requests", "pandokos_pseudonymization_verdicts"} {
		if !strings.Contains(scrape.Body.String(), name) {
			t.Errorf("the metrics the module was given do not count %s", name)
		}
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

// T-1951, T-2801: the canary of the normal working.
func TestCanary(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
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
	w := newWorld(t).detecting(t)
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
	body := obj{"scope": c.scope, "texts": []obj{{"text": "di " + c.text + " e " + c.name + " " + c.phone +
		", " + c.whole + ", " + c.nickname + ", " + c.handle + " e " + c.slip}}}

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

// planted are the values that a policy holds, and one that its custom pattern finds, each built at run time.
type planted struct {
	term, allowed, literal, matched, description, member string
}

func newPlanted() planted {
	return planted{term: invented("Zq"), allowed: invented("Qv"), literal: invented("Xk"), matched: invented("Vy"),
		description: invented("Wj"), member: invented("Zm")}
}

// sealed are the values that no output may hold at all, the answers of the content and of the direct API to their own
// caller apart.
func (c planted) sealed() []string {
	return []string{c.term, c.allowed, c.literal, c.matched, c.member}
}

func (c planted) policy() obj {
	return obj{"description": c.description, "default": true, "kinds": []string{"email", "person", "address"},
		"terms": terms("PROJECT", c.term), "allow": []string{c.allowed},
		"patterns": []obj{{"label": "PRACTICE", "expression": c.literal + "-[0-9]{6}"}, {"label": "CASEFILE", "expression": "Vy[a-z]{9}"}}}
}

// plantPolicies makes every call about a policy, the refused ones included, and returns the bodies of the answers that
// may hold none.
func (c planted) plantPolicies(t *testing.T, w *world) (bodies []string) {
	t.Helper()
	note := func(r *apitest.Response) { bodies = append(bodies, string(r.Body)) }
	w.putPolicy(t, "standard", c.policy())
	account := w.newAccount(t, "planted")
	w.bind(t, account, obj{"policy": "standard"})
	_, writer := w.caller(t, permWrite)
	text := "di " + c.term + " per " + c.allowed + ", pratica " + c.literal + "-123456 e " + c.matched
	out := w.protect(t, "planted", text)
	for _, v := range []string{c.term, c.literal, c.matched} {
		if strings.Contains(out.Texts[0], v) {
			t.Fatal("a planted value is left in clear")
		}
	}
	if w.restored(t, "planted", out.Texts[0]) != text {
		t.Fatal("the planted values do not come back")
	}
	if r := w.send(t, "GET", "/policies/standard/content", nil); !strings.Contains(string(r.Body), c.term) {
		t.Fatalf("the content: %d %q", r.Status, r.Problem())
	}
	for _, sub := range []string{"/policies", "/policies/standard", "/bindings", "/accounts/" + account} {
		r := w.send(t, "GET", sub, nil)
		// The description is shown to who reads the policy.
		bodies = append(bodies, strings.ReplaceAll(string(r.Body), c.description, ""))
	}
	weaker := obj{"description": c.description, "default": true, "kinds": []string{"email"}, "allow": []string{c.allowed, c.term}}
	note(w.as(t, writer, "PUT", "/policies/standard", weaker))
	note(w.send(t, "DELETE", "/policies/standard", nil))
	note(w.post(t, "/protect", obj{"scope": "planted", "texts": []obj{{"text": text}}, "detect": "known"}))
	with := func(member string, value any) obj { return full0(c.policy(), member, value) }
	for _, bad := range []any{
		with(c.member, c.term),
		with("kinds", []string{c.term}),
		with("language", c.term),
		with("exempt_models", []string{c.term}),
		with("default", c.term),
		with("terms", c.term),
		with("terms", []obj{{"label": c.term, "values": []string{c.allowed}}}),
		with("terms", []obj{{"label": "PROJECT", "values": []string{c.term + "\x01"}}}),
		with("terms", []obj{{"label": "PROJECT", "values": []string{c.term}, c.member: c.allowed}}),
		with("patterns", []obj{{"label": "PRACTICE", "expression": c.literal + "("}}),
		with("patterns", []obj{{"label": "PRACTICE", "expression": c.literal + ".*"}}),
		with("patterns", []obj{{"expression": c.literal}}),
		with("allow", []string{c.allowed + "\x01"}),
		with("allow", []any{c.allowed, 7}),
		with("description", c.description+"\n"+c.term),
		`{"terms":[{"label":"PROJECT","values":["` + c.term + `"]}]`,
	} {
		r := w.send(t, "PUT", "/policies/standard", bad)
		if r.Status != 400 {
			t.Errorf("an invalid policy: %d %q", r.Status, r.Problem())
		}
		note(r)
	}
	note(w.send(t, "PUT", "/accounts/"+account, obj{"policy": "standard", "extra": c.term}))
	return bodies
}

func (c planted) absent(t *testing.T, w *world, bodies []string) {
	t.Helper()
	scrape := httptest.NewRecorder()
	w.metrics.Handler().ServeHTTP(scrape, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	var spans strings.Builder
	for _, s := range w.spans.Ended() {
		fmt.Fprintln(&spans, s.Name(), s.Status().Description, s.Attributes())
		for _, e := range s.Events() {
			fmt.Fprintln(&spans, e.Name, e.Attributes)
		}
	}
	all := map[string]string{"the log": w.api.Logs.String(), "the answers": strings.Join(bodies, "\n"), "the metrics": scrape.Body.String(), "the spans": spans.String()}
	for where, text := range all {
		for i, v := range append(c.sealed(), c.description) {
			for _, form := range testutil.SecretForms(v) {
				if strings.Contains(strings.ToLower(text), strings.ToLower(form)) {
					t.Errorf("canary %d is in %s", i, where)
					break
				}
			}
		}
	}
	// Every column of every table: the audit logs, the events and the idempotency records among them.
	for i, v := range c.sealed() {
		if got := found(t, w.d, v); len(got) != 0 {
			t.Errorf("canary %d is in %v", i, got)
		}
	}
}

// T-2004: the canary of the policies, in the normal working and under failure.
func TestCanaryOfThePolicies(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	c := newPlanted()
	bodies := c.plantPolicies(t, w)
	c.absent(t, w, bodies)
	if got := found(t, w.d, c.description); !slices.Equal(got, []string{"pseudonymization_policy.description"}) {
		t.Errorf("the description is in %v", got)
	}
	fail := func(what string, status int, code string) {
		t.Helper()
		r := w.post(t, "/protect", obj{"scope": "planted", "texts": []obj{{"text": "di " + c.term}}})
		if r.Status != status || code != "" && r.Problem() != code {
			t.Errorf("%s: %d %q", what, r.Status, r.Problem())
		}
		bodies = append(bodies, string(r.Body))
	}
	// An expression that this binary does not accept, sealed as the store seals it.
	storeExpression(t, w, "standard", c.literal+".*")
	fail("an expression that does not compile", 409, "policy_unusable")
	if !strings.Contains(w.api.Logs.String(), `"cause":"expression"`) {
		t.Error("no line with the cause")
	}
	w.d.SuperExecReplica(t, "spoil", `UPDATE pandokos.pseudonymization_policy SET sealed = decode(repeat('00', 61), 'hex')`)
	fail("a content that does not open", 409, "policy_unusable")
	bodies = append(bodies, string(w.send(t, "GET", "/policies/standard/content", nil).Body))
	w.d.SetAcceptingConnections(t, false)
	r := w.post(t, "/protect", obj{"scope": "planted", "texts": []obj{{"text": "di " + c.term}}})
	if r.Status < 500 {
		t.Errorf("a database that goes away: %d %q", r.Status, r.Problem())
	}
	bodies = append(bodies, string(r.Body), string(w.send(t, "PUT", "/policies/standard", c.policy()).Body))
	w.d.SetAcceptingConnections(t, true)
	c.absent(t, w, bodies)
}

// storeExpression replaces the content of a policy with one that holds an expression the API would refuse.
func storeExpression(t *testing.T, w *world, name, expression string) {
	t.Helper()
	db := w.d.Open(t, store.RoleAdmin)
	ring, err := vault.NewKeyring(vault.KeyringOptions{Provider: vaulttest.ProviderFor(t, w.d), DB: db})
	if err != nil {
		t.Fatal(err)
	}
	s := psstore.New(psstore.Options{DB: db, Keys: ring, Logger: slog.New(slog.DiscardHandler)})
	tid, err := tenant.ParseID(w.tid)
	if err != nil {
		t.Fatal(err)
	}
	p := policy.Policy{Name: name, Default: true, Content: policy.Content{Patterns: []policy.Pattern{{Label: "PRACTICE", Expression: expression}}}}
	if _, err := s.PutPolicy(asPlatform(t), tid, p, true, nil); err != nil {
		t.Fatalf("store the expression: %v", err)
	}
}

// panicking is a transport that panics, as a defect in the middle of a call would.
type panicking struct{}

func (panicking) RoundTrip(*http.Request) (*http.Response, error) { panic("a failure in the call") }

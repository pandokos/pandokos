package pseudonymization_test

// The policies and the bindings as a caller sees them (sprint.md §6.4 to §6.6, §6.14 to §6.16, §6.18): T-1994 to
// T-1998, T-2000 to T-2003 and the calls of T-2014.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
)

const (
	permRead   = "pseudonymization_policy:read"
	permWrite  = "pseudonymization_policy:write"
	permWeaken = "pseudonymization_policy:weaken"
)

type policyOut struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Default        bool     `json:"default"`
	Kinds          []string `json:"kinds"`
	Usable         bool     `json:"usable"`
	UnusableReason string   `json:"unusable_reason"`
	Unreadable     string   `json:"unreadable"`
	ExemptModels   []string `json:"exempt_models"`
	PatternCount   int      `json:"pattern_count"`
	TermCount      int      `json:"term_count"`
	AllowCount     int      `json:"allow_count"`
	ContentLost    bool     `json:"content_lost"`
	Version        int      `json:"version"`
	BoundAccounts  int      `json:"bound_accounts"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
}

type accountOut struct {
	Binding string `json:"binding"`
	Policy  string `json:"policy"`
	Applies struct {
		Source string `json:"source"`
		Policy string `json:"policy"`
	} `json:"applies"`
}

type bindingsOut struct {
	Items []struct {
		ServiceAccount string `json:"service_account"`
		Name           string `json:"name"`
		Policy         string `json:"policy"`
		Exempt         bool   `json:"exempt"`
	} `json:"items"`
	NextCursor string `json:"next_cursor"`
}

// caller is a service account of the tenant whose custom role holds these permissions, with its key.
func (w *world) caller(t testing.TB, permissions ...string) (string, *apitest.Caller) {
	t.Helper()
	roles := []string{w.api.CustomRole(t, w.tid, permissions...)}
	id := w.newAccount(t, apitest.UniqueName("caller"), roles...)
	r := w.api.Do(t, "POST", "/v1/tenants/"+w.tid+"/virtual-keys", w.owner, obj{"service_account_id": id}, nil)
	var key struct {
		Secret string `json:"secret"`
	}
	if r.Status != http.StatusCreated {
		t.Fatalf("a key: %d %q", r.Status, r.Problem())
	}
	r.JSON(t, &key)
	return id, &apitest.Caller{API: w.api, Key: key.Secret, Name: strings.Join(permissions, " ")}
}

func (w *world) newAccount(t testing.TB, name string, roles ...string) string {
	t.Helper()
	body := obj{"name": name}
	if len(roles) > 0 {
		body["roles"] = roles
	}
	r := w.api.Do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", w.owner, body, nil)
	var sa struct {
		ID string `json:"id"`
	}
	if r.Status != http.StatusCreated {
		t.Fatalf("a service account: %d %q", r.Status, r.Problem())
	}
	r.JSON(t, &sa)
	return sa.ID
}

func (w *world) as(t testing.TB, c *apitest.Caller, method, sub string, body any) *apitest.Response {
	t.Helper()
	return c.Do(t, method, w.url(sub), body, nil)
}

// putPolicy writes a policy as the owner, who may weaken, and demands 200.
func (w *world) putPolicy(t testing.TB, name string, body obj) policyOut {
	t.Helper()
	r := w.send(t, http.MethodPut, "/policies/"+name, body)
	if r.Status != http.StatusOK {
		t.Fatalf("put %s: %d %q (fields %v)", name, r.Status, r.Problem(), fields(r))
	}
	var out policyOut
	r.JSON(t, &out)
	return out
}

func (w *world) policy(t testing.TB, name string) policyOut {
	t.Helper()
	r := w.send(t, http.MethodGet, "/policies/"+name, nil)
	if r.Status != http.StatusOK {
		t.Fatalf("get %s: %d %q", name, r.Status, r.Problem())
	}
	var out policyOut
	r.JSON(t, &out)
	return out
}

// bind sets the binding of an account as the owner and demands 200.
func (w *world) bind(t testing.TB, account string, body obj) accountOut {
	t.Helper()
	r := w.send(t, http.MethodPut, "/accounts/"+account, body)
	if r.Status != http.StatusOK {
		t.Fatalf("bind: %d %q (fields %v)", r.Status, r.Problem(), fields(r))
	}
	var out accountOut
	r.JSON(t, &out)
	return out
}

func (w *world) account(t testing.TB, account string) accountOut {
	t.Helper()
	r := w.send(t, http.MethodGet, "/accounts/"+account, nil)
	if r.Status != http.StatusOK {
		t.Fatalf("the account: %d %q", r.Status, r.Problem())
	}
	var out accountOut
	r.JSON(t, &out)
	return out
}

// policyState is every row of the two tables of the tenant: what a refused change must leave as it was.
func (w *world) policyState(t testing.TB) (out string) {
	t.Helper()
	if err := w.api.Super(t).QueryRow(ctxFor(t), `SELECT
		coalesce((SELECT string_agg(x::text, E'\n' ORDER BY x.id) FROM pandokos.pseudonymization_policy x WHERE x.tenant_id = $1::uuid), '') ||
		coalesce((SELECT string_agg(b::text, E'\n' ORDER BY b.service_account_id) FROM pandokos.pseudonymization_binding b WHERE b.tenant_id = $1::uuid), '')`,
		w.tid).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func terms(label string, values ...string) []obj { return []obj{{"label": label, "values": values}} }

// T-1994: put creates and replaces; a repeat writes nothing and audits nothing; a member left out takes its default;
// the content only with write; the list by name with its cursor; the deletion, a policy in use and the limit.
func TestPoliciesThroughTheAPI(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	full := obj{"description": "the usual one", "default": true, "kinds": []string{"email", "person", "address"},
		"patterns": []obj{{"label": "PRACTICE", "expression": "PR-[0-9]{6}"}}, "terms": terms("PROJECT", "Aurora", "Boreale"),
		"allow": []string{"Studio Esempio"}, "exempt_models": []string{"local/small"}, "unreadable": "allow"}
	// A first default with these weakens nothing but what the owner may.
	got := w.putPolicy(t, "standard", full)
	if got.Name != "standard" || got.Version != 1 || !got.Default || got.PatternCount != 1 || got.TermCount != 2 || got.AllowCount != 1 ||
		!got.Usable || got.ContentLost || got.CreatedAt == "" || !slices.Equal(got.Kinds, []string{"address", "email", "person"}) {
		t.Errorf("put: version %d, counts %d %d %d, kinds %v", got.Version, got.PatternCount, got.TermCount, got.AllowCount, got.Kinds)
	}
	before, rowsBefore := w.policyState(t), len(w.audit(t))
	if again := w.putPolicy(t, "standard", full); again.Version != 1 || w.policyState(t) != before || len(w.audit(t)) != rowsBefore {
		t.Error("a repeat writes or audits")
	}

	r := w.send(t, http.MethodGet, "/policies/standard", nil)
	var members map[string]any
	r.JSON(t, &members)
	for _, m := range []string{"patterns", "terms", "allow"} {
		if _, ok := members[m]; ok {
			t.Errorf("get gives %s", m)
		}
	}
	for _, v := range []string{"Aurora", "Studio Esempio", "PR-[0-9]"} {
		if strings.Contains(string(r.Body), v) || strings.Contains(string(w.send(t, "GET", "/policies", nil).Body), v) {
			t.Errorf("a read without the content gives %q", v)
		}
	}
	_, reader := w.caller(t, permRead)
	_, writer := w.caller(t, permWrite)
	refused(t, "the content without write", w.as(t, reader, "GET", "/policies/standard/content", nil), 403, "forbidden")
	r = w.as(t, writer, "GET", "/policies/standard/content", nil)
	var content struct {
		Patterns []struct{ Label, Expression string }
		Terms    []struct {
			Label  string
			Values []string
		}
		Allow []string
	}
	if r.Status != 200 {
		t.Fatalf("the content: %d %q", r.Status, r.Problem())
	}
	r.JSON(t, &content)
	if len(content.Patterns) != 1 || content.Patterns[0].Expression != "PR-[0-9]{6}" || len(content.Terms) != 1 ||
		!slices.Equal(content.Terms[0].Values, []string{"Aurora", "Boreale"}) || !slices.Equal(content.Allow, []string{"Studio Esempio"}) {
		t.Error("the content is not what was put")
	}

	// A member left out takes its default: the whole is replaced.
	w.putPolicy(t, "other", full0(full, "default", false))
	got = w.putPolicy(t, "other", obj{"kinds": []string{}})
	if got.Version != 2 || got.Description != "" || got.Default || len(got.Kinds) != 0 || got.Unreadable != "refuse" || len(got.ExemptModels) != 0 || got.PatternCount+got.TermCount+got.AllowCount != 0 {
		t.Errorf("an empty put: %+v", got)
	}
	r = w.send(t, "GET", "/policies/other/content", nil)
	if strings.TrimSpace(string(r.Body)) != `{"patterns":[],"terms":[],"allow":[]}` {
		t.Errorf("an empty content: %d", r.Status)
	}
	// An empty list of kinds is none.
	if got = w.putPolicy(t, "none", obj{"kinds": []string{}}); len(got.Kinds) != 0 || got.Kinds == nil {
		t.Errorf("an empty list of kinds: %v", got.Kinds)
	}

	var page struct {
		Items      []policyOut `json:"items"`
		NextCursor string      `json:"next_cursor"`
	}
	var names []string
	for cursor := ""; ; cursor = page.NextCursor {
		page.Items, page.NextCursor = nil, ""
		query := "/policies?limit=2"
		if cursor != "" {
			query += "&cursor=" + cursor
		}
		r = w.send(t, "GET", query, nil)
		if r.Status != 200 {
			t.Fatalf("list: %d %q", r.Status, r.Problem())
		}
		r.JSON(t, &page)
		for _, p := range page.Items {
			names = append(names, p.Name)
		}
		if page.NextCursor == "" || len(names) > 10 {
			break
		}
	}
	if !slices.Equal(names, []string{"none", "other", "standard"}) {
		t.Errorf("the list: %v", names)
	}
	refused(t, "a cursor that is none", w.send(t, "GET", "/policies?cursor=Not+One", nil), 400, "invalid_request")

	// The refusals of what is written, by the place of each, and nothing of the value.
	before = w.policyState(t)
	secretValue := invented("Zq")
	for field, body := range map[string]obj{
		"kinds":                  {"kinds": []string{"name"}},
		"patterns[0].expression": {"kinds": []string{}, "patterns": []obj{{"label": "PRACTICE", "expression": secretValue + ".*"}}},
		"terms[0].values[0]":     {"kinds": []string{}, "terms": terms("PROJECT", "\x01"+secretValue)},
		"allow[0]":               {"kinds": []string{}, "allow": []string{secretValue + "\n" + secretValue}},
		"description":            {"kinds": []string{}, "description": "two\nlines"},
	} {
		r := w.send(t, http.MethodPut, "/policies/faulty", body)
		refused(t, field, r, 400, "invalid_request")
		if !slices.Equal(fields(r), []string{field}) || strings.Contains(string(r.Body), secretValue) {
			t.Errorf("%s: fields %v, or a value in the answer", field, fields(r))
		}
	}
	if w.policyState(t) != before {
		t.Error("a refused put wrote")
	}

	account := w.newAccount(t, "program")
	w.bind(t, account, obj{"policy": "other"})
	if got := w.policy(t, "other").BoundAccounts; got != 1 {
		t.Errorf("%d bound accounts", got)
	}
	refused(t, "a policy in use", w.send(t, "DELETE", "/policies/other", nil), 409, "policy_in_use")
	if r := w.send(t, "DELETE", "/policies/none", nil); r.Status != 204 {
		t.Errorf("delete: %d %q", r.Status, r.Problem())
	}
	for _, sub := range []string{"/policies/none", "/policies/none/content"} {
		refused(t, "a deleted policy", w.send(t, "GET", sub, nil), 404, "not_found")
	}
	refused(t, "delete again", w.send(t, "DELETE", "/policies/none", nil), 404, "not_found")
	for i := range 48 {
		w.putPolicy(t, fmt.Sprintf("p%02d", i), obj{"kinds": []string{}})
	}
	refused(t, "the 51st policy", w.send(t, "PUT", "/policies/one-too-many", obj{"kinds": []string{}}), 409, "policy_limit_reached")
}

// full0 is a copy of a body with one member set.
func full0(body obj, member string, value any) obj {
	out := obj{}
	for k, v := range body {
		out[k] = v
	}
	out[member] = value
	return out
}

// T-1995: at most one default; a put moves it in one transaction; two puts at once leave one.
func TestTheDefaultThroughTheAPI(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.putPolicy(t, "first", obj{"default": true, "kinds": []string{}})
	w.putPolicy(t, "second", obj{"default": true, "kinds": []string{}})
	if w.policy(t, "first").Default || w.policy(t, "first").Version != 2 || !w.policy(t, "second").Default {
		t.Error("the default did not move")
	}
	for round := range 20 {
		var wg sync.WaitGroup
		for _, name := range []string{"first", "second"} {
			wg.Go(func() {
				r := w.send(t, "PUT", "/policies/"+name, obj{"default": true, "kinds": []string{}, "description": fmt.Sprint(round)})
				if r.Status != 200 {
					t.Errorf("round %d: %d %q", round, r.Status, r.Problem())
				}
			})
		}
		wg.Wait()
		if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_policy WHERE tenant_id = $1::uuid AND is_default`, w.tid); n != 1 {
			t.Fatalf("round %d: %d defaults", round, n)
		}
	}
}

// T-1996: set, exempt and clear; applies in each of the four cases; an unknown account and another tenant's are 404;
// the list.
func TestBindingsThroughTheAPI(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bound, exempt, free := w.newAccount(t, "bound"), w.newAccount(t, "exempt"), w.newAccount(t, "free")
	check := func(account, binding, policy, source, applies string) {
		t.Helper()
		a := w.account(t, account)
		if a.Binding != binding || a.Policy != policy || a.Applies.Source != source || a.Applies.Policy != applies {
			t.Errorf("the account: %+v, want %s %q by %s %q", a, binding, policy, source, applies)
		}
	}
	check(free, "none", "", "none", "")
	w.putPolicy(t, "strict", obj{"default": true, "kinds": []string{}})
	w.putPolicy(t, "second", obj{"kinds": []string{}})
	w.bind(t, bound, obj{"policy": "second"})
	w.bind(t, exempt, obj{"exempt": true})
	check(bound, "policy", "second", "binding", "second")
	check(exempt, "exempt", "", "exempt", "")
	check(free, "none", "", "default", "strict")

	var page bindingsOut
	r := w.send(t, "GET", "/bindings?limit=1", nil)
	r.JSON(t, &page)
	if r.Status != 200 || len(page.Items) != 1 || page.NextCursor != page.Items[0].ServiceAccount {
		t.Fatalf("the first page: %d, %d items", r.Status, len(page.Items))
	}
	var rest bindingsOut
	w.send(t, "GET", "/bindings?cursor="+page.NextCursor, nil).JSON(t, &rest)
	all := append(page.Items, rest.Items...)
	if len(all) != 2 || rest.NextCursor != "" {
		t.Fatalf("%d bindings", len(all))
	}
	for _, b := range all {
		if b.ServiceAccount == bound && (b.Name != "bound" || b.Policy != "second" || b.Exempt) ||
			b.ServiceAccount == exempt && (b.Name != "exempt" || b.Policy != "" || !b.Exempt) {
			t.Errorf("a binding: %+v", b)
		}
	}
	refused(t, "a cursor that is none", w.send(t, "GET", "/bindings?cursor=nothing", nil), 400, "invalid_request")

	before := w.policyState(t)
	for what, body := range map[string]obj{
		"both": {"policy": "second", "exempt": true}, "neither": {}, "exempt false": {"exempt": false},
	} {
		refused(t, what, w.send(t, "PUT", "/accounts/"+free, body), 400, "invalid_request")
	}
	refused(t, "a policy that is not there", w.send(t, "PUT", "/accounts/"+free, obj{"policy": "never"}), 404, "not_found")
	other := worldOn(t, w.d, w.server)
	theirs := other.newAccount(t, "theirs")
	for _, account := range []string{theirs, "00000000-0000-7000-8000-000000000000"} {
		for _, call := range []struct {
			method string
			body   any
		}{{"GET", nil}, {"PUT", obj{"exempt": true}}, {"PUT", obj{"policy": "second"}}, {"DELETE", nil}} {
			refused(t, call.method+" an account of another", w.send(t, call.method, "/accounts/"+account, call.body), 404, "not_found")
		}
	}
	if w.policyState(t) != before {
		t.Error("a refused call wrote")
	}

	if r := w.send(t, "DELETE", "/accounts/"+bound, nil); r.Status != 204 {
		t.Errorf("clear: %d %q", r.Status, r.Problem())
	}
	check(bound, "none", "", "default", "strict")
	rows := len(w.audit(t))
	if r := w.send(t, "DELETE", "/accounts/"+bound, nil); r.Status != 204 || len(w.audit(t)) != rows {
		t.Errorf("clear an account with no binding: %d, %d rows more", r.Status, len(w.audit(t))-rows)
	}
}

// weakeningRow is one row of the table of the design: the members of a policy that protects more, and of the one that
// protects less by this word alone.
type weakeningRow struct {
	word         string
	strong, weak obj
}

func weakeningRows() []weakeningRow {
	base := func(member string, value any) obj {
		b := obj{"kinds": []string{"email", "person", "address"}}
		if value != nil {
			b[member] = value
		}
		return b
	}
	pattern := []obj{{"label": "PRACTICE", "expression": "PR-[0-9]{6}"}}
	return []weakeningRow{
		{"kinds", obj{"kinds": []string{"email", "phone", "person", "address"}}, base("", nil)},
		{"patterns", base("patterns", pattern), base("", nil)},
		{"terms", base("terms", terms("PROJECT", "Aurora")), base("", nil)},
		{"allow", base("", nil), base("allow", []string{"Studio Esempio"})},
		{"unreadable", base("", nil), base("unreadable", "allow")},
		{"exempt_models", base("", nil), base("exempt_models", []string{"local/small"})},
	}
}

// weakened demands the refusal with these words, nothing written and no audit row, from who may only write; then the
// change by who may weaken, audited with the words in the row of the action.
func (w *world) weakened(t *testing.T, what string, writer, weakener *apitest.Caller, method, sub string, body any, action string, words ...string) {
	t.Helper()
	before, rows := w.policyState(t), len(w.audit(t))
	r := w.as(t, writer, method, sub, body)
	refused(t, what, r, http.StatusForbidden, "weakening_refused")
	if !slices.Equal(fields(r), words) {
		t.Errorf("%s: fields %v, want %v", what, fields(r), words)
	}
	if w.policyState(t) != before || len(w.audit(t)) != rows {
		t.Errorf("%s: something was written", what)
	}
	r = w.as(t, weakener, method, sub, body)
	if r.Status >= 300 {
		t.Fatalf("%s by who may weaken: %d %q (fields %v)", what, r.Status, r.Problem(), fields(r))
	}
	for _, row := range w.audit(t)[rows:] {
		if row.Action != action {
			continue
		}
		got, _ := row.Detail["weakened"].([]any)
		if len(got) == 0 {
			continue
		}
		var list []string
		for _, x := range got {
			list = append(list, fmt.Sprint(x))
		}
		if !slices.Equal(list, words) {
			t.Errorf("%s: the row has weakened %v, want %v", what, list, words)
		}
		return
	}
	t.Errorf("%s: no row %s with what was weakened", what, action)
}

// free demands that who may only write makes a change that weakens nothing.
func (w *world) free(t *testing.T, what string, writer *apitest.Caller, method, sub string, body any) {
	t.Helper()
	rows := len(w.audit(t))
	if r := w.as(t, writer, method, sub, body); r.Status >= 300 {
		t.Errorf("%s: %d %q (fields %v), want it done with write alone", what, r.Status, r.Problem(), fields(r))
	}
	for _, row := range w.audit(t)[rows:] {
		if row.Detail["weakened"] != nil {
			t.Errorf("%s: a row has weakened", what)
		}
	}
}

// T-1997: each row of the table of weakening through each of the three places: a policy, a binding and the default.
func TestWeakeningThroughTheAPI(t *testing.T) {
	t.Parallel()
	const (
		update, bound = "pseudonymization_policy.update", "pseudonymization_binding.set"
		cleared       = "pseudonymization_binding.clear"
	)
	for _, row := range weakeningRows() {
		t.Run(row.word, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			_, writer := w.caller(t, permWrite)
			_, weakener := w.caller(t, permWrite, permWeaken)
			asDefault := func(b obj) obj { return full0(b, "default", true) }

			// A policy replaced.
			w.putPolicy(t, "one", row.strong)
			w.weakened(t, "a policy replaced", writer, weakener, "PUT", "/policies/one", row.weak, update, row.word)
			w.free(t, "the policy put back", writer, "PUT", "/policies/one", row.strong)

			// A binding.
			w.putPolicy(t, "weak", row.weak)
			account := w.newAccount(t, "program")
			w.bind(t, account, obj{"policy": "one"})
			w.weakened(t, "a binding", writer, weakener, "PUT", "/accounts/"+account, obj{"policy": "weak"}, bound, row.word)
			w.free(t, "the binding put back", writer, "PUT", "/accounts/"+account, obj{"policy": "one"})
			w.putPolicy(t, "one", asDefault(row.strong))
			w.bind(t, account, obj{"policy": "one"})
			if r := w.send(t, "DELETE", "/accounts/"+account, nil); r.Status != 204 {
				t.Fatalf("clear: %d %q", r.Status, r.Problem())
			}

			// The default given to another.
			w.weakened(t, "the default moved", writer, weakener, "PUT", "/policies/weak", asDefault(row.weak), update, row.word)
			w.free(t, "the default moved back", writer, "PUT", "/policies/one", asDefault(row.strong))

			// A binding cleared to a weaker default.
			w.bind(t, account, obj{"policy": "one"})
			w.putPolicy(t, "weak", asDefault(row.weak))
			w.weakened(t, "a binding cleared", writer, weakener, "DELETE", "/accounts/"+account, nil, cleared, row.word)
		})
	}

	t.Run("removed", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		_, writer := w.caller(t, permWrite)
		_, weakener := w.caller(t, permWrite, permWeaken)
		strong := obj{"default": true, "kinds": []string{"email", "person", "address"}}
		w.putPolicy(t, "one", strong)
		account := w.newAccount(t, "program")
		w.weakened(t, "an exemption", writer, weakener, "PUT", "/accounts/"+account, obj{"exempt": true}, bound, "removed", "kinds")
		w.free(t, "the exemption cleared", writer, "DELETE", "/accounts/"+account, nil)
		w.weakened(t, "the default taken away", writer, weakener, "PUT", "/policies/one", full0(strong, "default", false), update, "removed", "kinds")
		w.free(t, "the default given back", writer, "PUT", "/policies/one", strong)
		w.weakened(t, "the default deleted", writer, weakener, "DELETE", "/policies/one", nil, "pseudonymization_policy.delete", "removed", "kinds")
		// A binding cleared where there is no default.
		w.putPolicy(t, "one", full0(strong, "default", false))
		w.bind(t, account, obj{"policy": "one"})
		w.weakened(t, "a binding cleared to none", writer, weakener, "DELETE", "/accounts/"+account, nil, cleared, "removed", "kinds")
		// A policy that is neither the default nor bound protects nobody.
		w.free(t, "a policy deleted", writer, "DELETE", "/policies/one", nil)
	})

	// A content that cannot be read is compared with nothing.
	t.Run("content_unknown", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		_, writer := w.caller(t, permWrite)
		_, weakener := w.caller(t, permWrite, permWeaken)
		body := obj{"kinds": []string{}, "terms": terms("PROJECT", "Aurora")}
		spoil := func(name string) {
			w.d.SuperExecReplica(t, "spoil", `UPDATE pandokos.pseudonymization_policy SET sealed = decode(repeat('00', 61), 'hex')
				WHERE name = '`+name+`'`)
		}
		w.putPolicy(t, "broken", body)
		spoil("broken")
		refused(t, "the content of a broken policy", w.send(t, "GET", "/policies/broken/content", nil), 409, "policy_unusable")
		account := w.newAccount(t, "program")
		w.weakened(t, "a binding to it", writer, weakener, "PUT", "/accounts/"+account, obj{"policy": "broken"}, bound, "content_unknown")
		w.weakened(t, "a replacement", writer, weakener, "PUT", "/policies/broken", body, update, "content_unknown")
	})

	// From nothing: where there is no policy no kind is looked for, so only an allow list protects less than that.
	t.Run("from nothing", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		_, writer := w.caller(t, permWrite)
		before := w.policyState(t)
		r := w.as(t, writer, "PUT", "/policies/mail", obj{"default": true, "kinds": []string{"email"}, "allow": []string{"Studio Esempio"}})
		refused(t, "a first default that allows", r, 403, "weakening_refused")
		if !slices.Equal(fields(r), []string{"allow"}) || w.policyState(t) != before {
			t.Errorf("fields %v, or something was written", fields(r))
		}
		w.free(t, "a first default with a kind", writer, "PUT", "/policies/mail", obj{"default": true, "kinds": []string{"email"}})
	})
}

// T-1998: who may do each of the nine operations.
func TestPolicyPermissions(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.putPolicy(t, "standard", obj{"default": true, "kinds": []string{}})
	account := w.newAccount(t, "program")
	w.bind(t, account, obj{"policy": "standard"})
	type call struct {
		name, method, sub string
		body              any
		needs             string
	}
	calls := []call{
		{"listPolicies", "GET", "/policies", nil, permRead},
		{"getPolicy", "GET", "/policies/standard", nil, permRead},
		{"getPolicyContent", "GET", "/policies/standard/content", nil, permWrite},
		{"putPolicy", "PUT", "/policies/another", obj{"kinds": []string{}}, permWrite},
		{"deletePolicy", "DELETE", "/policies/another", nil, permWrite},
		{"listPolicyBindings", "GET", "/bindings", nil, permRead},
		{"getAccountPolicy", "GET", "/accounts/" + account, nil, permRead},
		{"setAccountPolicy", "PUT", "/accounts/" + account, obj{"policy": "standard"}, permWrite},
		{"clearAccountPolicy", "DELETE", "/accounts/" + account, nil, permWrite},
	}
	ofRole := func(role string) *apitest.Caller { return w.api.AsRole(t, w.tid, role) }
	_, reads := w.caller(t, permRead)
	_, weakens := w.caller(t, permWeaken)
	for _, h := range []struct {
		caller *apitest.Caller
		holds  []string
	}{
		{ofRole("tenant-admin"), []string{permRead, permWrite}},
		{ofRole("auditor"), []string{permRead}},
		{ofRole("read-only"), []string{permRead}},
		{ofRole("developer"), nil},
		{ofRole("pseudonymization-user"), nil},
		{reads, []string{permRead}},
		{weakens, nil},
	} {
		for _, c := range calls {
			r := w.as(t, h.caller, c.method, c.sub, c.body)
			if allowed := slices.Contains(h.holds, c.needs); allowed == apitest.Refused(r) {
				t.Errorf("%s: %s is %d %q, allowed %v", h.caller.Name, c.name, r.Status, r.Problem(), allowed)
			}
		}
	}
	other := worldOn(t, w.d, w.server)
	before := w.policyState(t)
	org := w.api.TenantsOrganization(t).CallerWith(t, "organization-admin")
	for who, key := range map[string]string{"another tenant": other.owner, "the platform": w.api.PlatformKey(), "an organization": org.Key} {
		for _, c := range calls {
			if r := w.api.Do(t, c.method, w.url(c.sub), key, c.body, nil); r.Status != 403 && r.Status != 404 {
				t.Errorf("%s: %s is %d %q", who, c.name, r.Status, r.Problem())
			}
		}
	}
	if w.policyState(t) != before {
		t.Error("a caller from outside wrote")
	}
	// No support action carries the three.
	open := func(permission string) *apitest.Response {
		return w.api.Do(t, "POST", "/v1/tenant-support/"+w.tid+"/actions", w.api.PlatformKey(),
			obj{"reason": apitest.Reason("open"), "permissions": []string{permission}}, nil)
	}
	if r := open("member:read"); r.Status != http.StatusCreated {
		t.Fatalf("a support action: %d %q", r.Status, r.Problem())
	}
	for _, p := range []string{permRead, permWrite, permWeaken} {
		if r := open(p); r.Status < 400 || r.Status >= 500 {
			t.Errorf("a support action with %s: %d %q", p, r.Status, r.Problem())
		}
	}
	// Who may not weaken does not give the permission to another.
	_, low := w.caller(t, "service_account:write", "virtual_key:write", permWrite)
	strong := w.api.CustomRole(t, w.tid, permWeaken)
	refused(t, "escalation", low.Do(t, "POST", "/v1/tenants/"+w.tid+"/service-accounts", obj{"name": "up", "roles": []string{strong}}, nil),
		403, "escalation_refused")
}

// T-2000: a policy with names where no recognizer is configured is refused when written; under such a policy each
// failure of the recognizer refuses the call and returns no text; a policy of patterns alone needs no recognizer.
func TestPoliciesAndTheRecognizer(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	d.CompleteUpgrade(t)
	w := worldOn(t, d, newServer(t, d, newRecognizer(t)))
	none := w.with(newServer(t, d, nil))

	before := w.policyState(t)
	refused(t, "a kind with no recognizer", none.send(t, "PUT", "/policies/names", obj{"kinds": []string{"email"}}), 409, "recognizer_not_configured")
	refused(t, "name alone", none.send(t, "PUT", "/policies/names", obj{"kinds": []string{"person"}}), 409, "recognizer_not_configured")
	if w.policyState(t) != before {
		t.Error("a refused policy was written")
	}
	none.putPolicy(t, "plain", obj{"default": true, "kinds": []string{},
		"patterns": []obj{{"label": "PRACTICE", "expression": "PR-[0-9]{6}"}}})
	if out := none.protect(t, "c", "pratica PR-123456"); strings.Contains(out.Texts[0], "PR-123456") {
		t.Error("a policy of patterns does not protect with no recognizer")
	}
	calls := w.rec.count.Load()
	w.protect(t, "c2", "pratica PR-123456")
	if w.rec.count.Load() != calls {
		t.Error("the recognizer is asked under a policy without names")
	}

	w.putPolicy(t, "plain", obj{"default": true, "kinds": []string{"email", "person"}})
	for status, want := range map[int]struct {
		status int
		code   string
	}{
		http.StatusInternalServerError:   {503, "recognizer_unavailable"},
		http.StatusGatewayTimeout:        {504, "recognizer_timeout"},
		http.StatusRequestEntityTooLarge: {413, "recognizer_too_large"},
	} {
		w.rec.fail(status)
		text := "scrivi a " + invented("u") + "@example.com"
		r := w.post(t, "/protect", obj{"scope": "c3", "texts": []obj{{"text": text}}})
		refused(t, want.code, r, want.status, want.code)
		if strings.Contains(string(r.Body), `"texts"`) || strings.Contains(string(r.Body), "@example") {
			t.Errorf("%s: a text is returned", want.code)
		}
		w.rec.fail(0)
	}
	refused(t, "a policy with names on a process without a recognizer",
		none.post(t, "/protect", obj{"scope": "c3", "texts": []obj{{"text": "a text"}}}), 409, "recognizer_not_configured")
	if n := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_scope WHERE tenant_id = $1::uuid AND name = 'c3'`, w.tid); n != 0 {
		t.Error("a refused call wrote a scope")
	}
}

type policied struct {
	protectOut
	Policy  *string `json:"policy"`
	Allowed *int    `json:"allowed"`
}

func (w *world) policied(t testing.TB, c *apitest.Caller, scope, detect, text string) (policied, *apitest.Response) {
	t.Helper()
	body := obj{"scope": scope, "texts": []obj{{"text": text}}}
	if detect != "" {
		body["detect"] = detect
	}
	var out policied
	r := w.as(t, c, "POST", "/protect", body)
	if r.Status == 200 {
		r.JSON(t, &out)
	}
	return out, r
}

// T-2001: each cell of the direct API under a policy; policy and allowed in the answer; an exempt account's call is
// that with no policy, and no request says what is looked for.
func TestTheDirectAPIUnderAPolicy(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.rec.people("Mario")
	w.rec.emails("zeta@example.com")
	owner := &apitest.Caller{API: w.api, Key: w.owner}
	exemptID, exempt := w.caller(t, "pseudonymization:protect")
	boundID, boundCaller := w.caller(t, "pseudonymization:protect")
	const text = "Mario scrive da zeta@example.com per Zefiro e Studio Zefiro."
	check := func(what string, c *apitest.Caller, scope, detect string, policy string, asked bool, gone, stays []string) {
		t.Helper()
		calls := w.rec.count.Load()
		// A text of its own for each cell: the answer of the recognizer for one already asked about is remembered.
		out, r := w.policied(t, c, scope, detect, text+" "+scope)
		if r.Status != 200 {
			t.Fatalf("%s: %d %q (fields %v)", what, r.Status, r.Problem(), fields(r))
		}
		name := ""
		if out.Policy != nil {
			name = *out.Policy
		}
		if name != policy || (policy == "") != (out.Policy == nil) || out.Allowed == nil {
			t.Errorf("%s: policy %q, allowed %v", what, name, out.Allowed)
		}
		if got := w.rec.count.Load() != calls; got != asked {
			t.Errorf("%s: the recognizer is asked: %v", what, got)
		}
		for _, v := range gone {
			if strings.Contains(out.Texts[0], v) {
				t.Errorf("%s: %q is left in clear", what, v)
			}
		}
		for _, v := range stays {
			if !strings.Contains(out.Texts[0], v) {
				t.Errorf("%s: %q is replaced", what, v)
			}
		}
	}
	left := []string{"Mario", "zeta@example.com", "Zefiro"}
	// With no policy only what the scope knows is replaced: nothing is asked for a scope that knows nothing, and
	// for one that knows a name word its places are.
	known := func(scope string) {
		w.register(t, scope, person("p1", "Mario"))
	}
	check("no policy, nothing known", owner, "a", "", "", false, nil, left)
	known("b")
	check("no policy, known", owner, "b", "", "", true, []string{"Mario"}, []string{"zeta@example.com", "Zefiro"})

	w.putPolicy(t, "names", obj{"default": true, "kinds": []string{"email", "person", "address"}, "terms": terms("PROJECT", "Zefiro"),
		"allow": []string{"Studio Zefiro"}})
	w.putPolicy(t, "plain", obj{"kinds": []string{"email"}})
	check("a policy", owner, "c", "", "names", true, []string{"Mario", "zeta@example.com", "per Zefiro"}, []string{"Studio Zefiro"})
	out, _ := w.policied(t, owner, "c", "", text)
	if out.Allowed == nil || *out.Allowed != 1 {
		t.Errorf("allowed %v, want 1", out.Allowed)
	}
	w.bind(t, boundID, obj{"policy": "plain"})
	check("a policy without names", boundCaller, "d", "", "plain", true, []string{"zeta@example.com"}, []string{"Mario", "Zefiro"})
	w.bind(t, exemptID, obj{"exempt": true})
	check("an exempt account", exempt, "e", "", "", false, nil, left)
	known("f")
	check("an exempt account, known", exempt, "f", "", "", true, []string{"Mario"}, []string{"zeta@example.com", "Zefiro"})

	// The member detect is gone: a request that has it is refused, whatever it says.
	before := w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid`, w.tid)
	for what, c := range map[string]*apitest.Caller{"under the default": owner, "under a binding": boundCaller, "with no policy": exempt} {
		for _, detect := range []string{"known", "all"} {
			calls := w.rec.count.Load()
			_, r := w.policied(t, c, "g", detect, text)
			refused(t, detect+" "+what, r, 400, "invalid_request")
			if w.rec.count.Load() != calls || strings.Contains(string(r.Body), "Mario") {
				t.Errorf("%s %s: fields %v", detect, what, fields(r))
			}
		}
	}
	if w.count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_entry WHERE tenant_id = $1::uuid`, w.tid) != before {
		t.Error("a refused call wrote")
	}
}

// T-2002: kinds, an expression, terms and an allow list, end to end; a JSON document stays valid and comes back equal.
func TestProtectAndRestoreUnderAPolicy(t *testing.T) {
	t.Parallel()
	w := newWorld(t).detecting(t)
	w.rec.people("Rossi")
	w.rec.Value("email", "zeta@example.com")
	w.rec.Value("phone", "347 1234567")
	w.rec.Value("tax_code", "RSSMRA85M01H501Q")
	w.send(t, "PATCH", "/settings", obj{"country": "IT"})
	w.putPolicy(t, "standard", obj{"default": true, "kinds": []string{"email", "phone", "tax_code", "person", "address"},
		"patterns": []obj{{"label": "PRACTICE", "expression": "PR-[0-9]{6}"}}, "terms": terms("PROJECT", "Aurora", "Boreale"),
		"allow": []string{"Studio Legale Rossi"}})
	document := `{"da":"zeta@example.com","tel":"347 1234567","cf":"RSSMRA85M01H501Q","pratica":"PR-123456",` +
		`"progetto":"Aurora","studio":"Studio Legale Rossi","n":12}`
	out := w.protect(t, "c", document, "Il codice PR-654321 di Boreale.")
	for _, v := range []string{"zeta@example.com", "347 1234567", "RSSMRA85M01H501Q", "PR-123456", "PR-654321", `"Aurora"`, "Boreale"} {
		if strings.Contains(out.Texts[0]+out.Texts[1], v) {
			t.Errorf("%q is left in clear", v)
		}
	}
	if !strings.Contains(out.Texts[0], "Studio Legale Rossi") || !strings.Contains(out.Texts[0], "<PRACTICE_") ||
		!strings.Contains(out.Texts[0], "<PROJECT_") || !json.Valid([]byte(out.Texts[0])) {
		t.Error("the allow list, the labels of the policy or the document")
	}
	var others int
	for _, c := range out.Counts {
		if c.Kind == "other" {
			others += c.Created
		}
	}
	if others != 4 {
		t.Errorf("%d values of the kind other, want 4", others)
	}
	back := w.restore(t, "c", out.Texts...)
	if back.Texts[0] != document || back.Texts[1] != "Il codice PR-654321 di Boreale." {
		t.Error("the texts do not come back")
	}
}

// T-2003: the audit rows with their details, one a policy when the default moves; a changed description is said and
// neither text; no value in any.
func TestPolicyAudit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	term, allowed, literal, described := invented("Zq"), invented("Qv"), invented("Xk"), invented("Wj")
	first := obj{"description": described, "default": true, "kinds": []string{}, "terms": terms("PROJECT", term), "allow": []string{allowed},
		"patterns": []obj{{"label": "PRACTICE", "expression": literal + "-[0-9]{6}"}}}
	w.putPolicy(t, "first", first)
	rows := w.audit(t)
	var created auditRow
	for _, r := range rows {
		if r.Action == "pseudonymization_policy.create" {
			created = r
		}
	}
	id := ""
	if err := w.api.Super(t).QueryRow(ctxFor(t), `SELECT id::text FROM pandokos.pseudonymization_policy WHERE tenant_id = $1::uuid`, w.tid).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if created.ResourceType != "pseudonymization_policy" || created.ResourceID != id || created.Detail["policy"] != "first" ||
		created.Detail["description_changed"] != true || created.Detail["content_changed"] != true {
		t.Errorf("the row of the creation: %v", created.Detail)
	}
	counts := func(row auditRow, member string, from, to float64) {
		t.Helper()
		c, _ := row.Detail[member].(map[string]any)
		if c["from"] != from || c["to"] != to {
			t.Errorf("%s: %v, want from %v to %v", member, row.Detail[member], from, to)
		}
	}
	counts(created, "terms", 0, 1)
	counts(created, "patterns", 0, 1)
	counts(created, "allow", 0, 1)
	if got := fmt.Sprint(created.Detail["labels_added"]); got != "[PRACTICE PROJECT]" {
		t.Errorf("labels_added %s", got)
	}

	n := len(w.audit(t))
	w.putPolicy(t, "second", obj{"default": true, "kinds": []string{}})
	moved := w.audit(t)[n:]
	policies := map[string]auditRow{}
	for _, r := range moved {
		policies[fmt.Sprint(r.Detail["policy"])] = r
	}
	if len(moved) != 2 || policies["second"].Action != "pseudonymization_policy.create" ||
		policies["first"].Action != "pseudonymization_policy.update" || policies["first"].ResourceID != id {
		t.Errorf("the rows when the default moves: %d", len(moved))
	}
	if c, _ := policies["first"].Detail["default"].(map[string]any); c["from"] != true || c["to"] != false {
		t.Errorf("the default of the one that lost it: %v", policies["first"].Detail)
	}

	n = len(w.audit(t))
	other := invented("Wk")
	w.putPolicy(t, "first", obj{"description": other, "kinds": []string{}, "terms": terms("CLIENT", term, term+"x")})
	last := w.audit(t)[n:]
	if len(last) != 1 || last[0].Detail["description_changed"] != true || last[0].Detail["description"] != nil || last[0].Detail["content_changed"] != true {
		t.Fatalf("an update: %d rows", len(last))
	}
	if last[0].Detail["kinds"] != nil {
		t.Error("a member that did not change is in the row")
	}
	counts(last[0], "terms", 1, 2)
	if got := fmt.Sprint(last[0].Detail["labels_added"], last[0].Detail["labels_removed"]); got != "[CLIENT] [PRACTICE PROJECT]" {
		t.Errorf("labels added and removed: %s", got)
	}

	account := w.newAccount(t, "program")
	n = len(w.audit(t))
	w.bind(t, account, obj{"policy": "first"})
	w.bind(t, account, obj{"exempt": true})
	w.send(t, "DELETE", "/accounts/"+account, nil)
	w.send(t, "DELETE", "/policies/first", nil)
	got := w.audit(t)[n:]
	if len(got) != 4 {
		t.Fatalf("%d rows", len(got))
	}
	for i, want := range []struct{ action, from, to string }{
		{"pseudonymization_binding.set", "default:second", "policy:first"},
		{"pseudonymization_binding.set", "policy:first", "exempt"},
		{"pseudonymization_binding.clear", "exempt", "default:second"},
	} {
		r := got[i]
		if r.Action != want.action || r.ResourceType != "service_account" || r.ResourceID != account || r.Detail["from"] != want.from || r.Detail["to"] != want.to {
			t.Errorf("row %d: %s %v", i, r.Action, r.Detail)
		}
	}
	if d := got[3]; d.Action != "pseudonymization_policy.delete" || d.ResourceID != id || d.Detail["policy"] != "first" || d.Detail["default"] != false {
		t.Errorf("the deletion: %s %v", d.Action, d.Detail)
	}
	all, err := json.Marshal(w.audit(t))
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range []string{term, allowed, literal, described, other} {
		if strings.Contains(string(all), v) {
			t.Errorf("value %d is in the audit log", i)
		}
	}
}

// T-2003, the transaction: a change whose audit row cannot be written is not made.
func TestAPolicyChangeWithNoAuditIsUndone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.putPolicy(t, "standard", obj{"default": true, "kinds": []string{}})
	w.putPolicy(t, "other", obj{"kinds": []string{}})
	account := w.newAccount(t, "program")
	w.bind(t, account, obj{"policy": "other"})
	bound := w.newAccount(t, "free")
	before := w.policyState(t)
	w.exec(t, `CREATE FUNCTION pandokos.zz_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit is down'; END $$`)
	w.exec(t, `CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.audit_event FOR EACH ROW
		WHEN (NEW.action LIKE 'pseudonymization\_%') EXECUTE FUNCTION pandokos.zz_fail()`)
	for what, call := range map[string]struct {
		method, sub string
		body        any
	}{
		"a creation":        {"PUT", "/policies/third", obj{"kinds": []string{}}},
		"a moved default":   {"PUT", "/policies/other", obj{"default": true, "kinds": []string{}}},
		"a binding":         {"PUT", "/accounts/" + bound, obj{"exempt": true}},
		"a binding cleared": {"DELETE", "/accounts/" + account, nil},
	} {
		r := w.send(t, call.method, call.sub, call.body)
		refused(t, what, r, 500, "internal")
		if w.policyState(t) != before {
			t.Errorf("%s: written with no audit record", what)
		}
	}
	w.exec(t, `DROP TRIGGER a_fail ON pandokos.audit_event`)
	w.bind(t, account, obj{"exempt": true})
	before = w.policyState(t)
	w.exec(t, `CREATE TRIGGER a_fail BEFORE INSERT ON pandokos.audit_event FOR EACH ROW
		WHEN (NEW.action LIKE 'pseudonymization\_%') EXECUTE FUNCTION pandokos.zz_fail()`)
	refused(t, "a deletion", w.send(t, "DELETE", "/policies/other", nil), 500, "internal")
	if w.policyState(t) != before {
		t.Error("deleted with no audit record")
	}
}

// T-2014, the calls: long runs are answered under a policy with the six kinds, a pattern and a term.
func TestLongValuesAreAnswered(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.send(t, "PATCH", "/settings", obj{"country": "IT"})
	w.putPolicy(t, "standard", obj{"default": true, "kinds": []string{"email", "phone", "tax_code", "bank_account", "card", "vat"},
		"patterns": []obj{{"label": "PRACTICE", "expression": "PR-[0-9]{6}"}}, "terms": terms("PROJECT", "zefiro nord")})
	blob := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\x00\x10\x83\x10\x51\x87 zz", 900)))[:8000]
	for i, text := range []string{
		blob,
		blob[:4000] + "@" + blob[4000:],
		strings.Repeat("eyJh", 20) + "." + strings.Repeat("Qm9keQ", 300) + "." + strings.Repeat("c2ln", 30),
		strings.Repeat("a", 300) + "@example.com",
		"zefiro" + strings.Repeat(" ", 300) + "nord",
		strings.Repeat("a", 400) + "PR-123456",
	} {
		r := w.post(t, "/protect", obj{"scope": fmt.Sprintf("long-%d", i), "texts": []obj{{"text": text}}})
		if r.Status != 200 {
			t.Errorf("text %d: %d %q (fields %v)", i, r.Status, r.Problem(), fields(r))
		}
	}
}

// A policy written without the member requires a scope; turning that off, also while the policy is made, is a
// weakening.
func TestScopeRequiredByDefault(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, writer := w.caller(t, permWrite)
	_, weakener := w.caller(t, permWrite, permWeaken)
	const create, update = "pseudonymization_policy.create", "pseudonymization_policy.update"
	required := func(name string) bool {
		t.Helper()
		var out struct {
			ScopeRequired *bool `json:"scope_required"`
		}
		w.send(t, http.MethodGet, "/policies/"+name, nil).JSON(t, &out)
		if out.ScopeRequired == nil {
			t.Fatalf("a read of %s does not say scope_required", name)
		}
		return *out.ScopeRequired
	}
	plain := obj{"kinds": []string{"email"}}
	w.free(t, "a policy that says nothing of the scope", writer, "PUT", "/policies/quiet", plain)
	if !required("quiet") {
		t.Error("a policy written without the member does not require a scope")
	}
	off := obj{"kinds": []string{"email"}, "scope_required": false}
	w.weakened(t, "a policy made with no scope", writer, weakener, "PUT", "/policies/loose", off, create, "scope_required")
	w.weakened(t, "the requirement turned off", writer, weakener, "PUT", "/policies/quiet", off, update, "scope_required")
	w.free(t, "a repeat", writer, "PUT", "/policies/quiet", off)
	w.free(t, "the requirement back, the member left out", writer, "PUT", "/policies/quiet", plain)
	if !required("quiet") || required("loose") {
		t.Error("what was written is not what is read")
	}
}

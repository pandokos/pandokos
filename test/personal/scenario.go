package personal

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Tenant is a tenant that the scenario works in: its identifier and the key of its administrator.
type Tenant struct{ Name, ID, Key, KeyFile string }

// Installation is what the scenario needs of the one under test. It sends with a client of its own.
type Installation struct {
	Client     *http.Client
	Admin      string // the base address of the administration listener
	Recognizer *Recognizer
	Tenants    []Tenant
	// Plant is told every value before it is sent, and Restrict every name of a scope and identifier of a person.
	Plant    func(...Value)
	Restrict func(Value)
	// Command runs a command of the line with the key file and returns its outputs. It must not scan the standard
	// output for planted values: it is the answer of the caller.
	Command func(tb testing.TB, keyFile string, args ...string) (stdout, stderr []byte)
}

// Answer is what a caller got back.
type Answer struct {
	Source string
	Status int
	Body   []byte
	// Own are the values that a successful answer may hold.
	Own []Value
}

// Planted is what the scenario planted and got.
type Planted struct {
	Sets    []Set // two for each tenant
	Answers []Answer
	// Requests are the identifiers of the requests, for the controls.
	Requests []string
	// Scopes and People are the names of the scopes and the identifiers of the people: not personal, and allowed in
	// their columns, in what describes scopes and in what a database writes.
	Scopes, People []string
}

// Values are every value of every set.
func (p Planted) Values() []Value {
	var out []Value
	for _, s := range p.Sets {
		out = append(out, s.Values()...)
	}
	return out
}

func random(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = 'a' + b[i]%26
	}
	return prefix + string(b)
}

type scenario struct {
	tb testing.TB
	in Installation
	p  Planted
}

// call sends one request of the administration API as the tenant.
func (s *scenario) call(t Tenant, method, path string, body any, header http.Header) Answer {
	s.tb.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	default:
		data, err := json.Marshal(b)
		if err != nil {
			s.tb.Fatal(err)
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, s.in.Admin+path, r)
	if err != nil {
		s.tb.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", "Bearer "+t.Key)
	if r != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.in.Client.Do(req)
	if err != nil {
		s.tb.Fatalf("%s: %v", method, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		s.tb.Fatal(err)
	}
	var head bytes.Buffer
	_ = resp.Header.Write(&head)
	if id := resp.Header.Get("X-Request-Id"); id != "" {
		s.p.Requests = append(s.p.Requests, id)
	}
	return Answer{Source: method + " " + path, Status: resp.StatusCode, Body: append(head.Bytes(), data...)}
}

// ok sends a request that must succeed; own are the values its answer may hold.
func (s *scenario) ok(t Tenant, method, sub string, body any, own []Value, out any) {
	s.tb.Helper()
	a := s.call(t, method, "/v1/tenants/"+t.ID+"/pseudonymization"+sub, body, nil)
	// The answer is read before the planted values are known to be in it: a failure quotes nothing of it.
	if a.Status/100 != 2 {
		s.tb.Fatalf("%s %s: status %d", method, sub, a.Status)
	}
	a.Own = own
	s.p.Answers = append(s.p.Answers, a)
	if out != nil {
		_, body, _ := bytes.Cut(a.Body, []byte("{"))
		if err := json.Unmarshal(append([]byte("{"), body...), out); err != nil {
			s.tb.Fatalf("%s %s: the answer is not the expected JSON", method, sub)
		}
	}
}

// refused sends a request that must be refused; no error answer may hold a value.
func (s *scenario) refused(t Tenant, method, path string, body any, header http.Header) {
	s.tb.Helper()
	a := s.call(t, method, path, body, header)
	if a.Status < 400 || a.Status > 499 {
		s.tb.Errorf("a request with a value in a wrong place, %d answers of this kind so far: status %d", len(s.p.Answers), a.Status)
	}
	s.p.Answers = append(s.p.Answers, a)
}

type texts struct {
	Texts []struct{ Text string } `json:"texts"`
}

// sentence puts a value in a text, with the word that announces it where one is needed.
func sentence(v Value) string {
	switch v.Kind {
	case Phone:
		return "tel. " + v.Text + " domani"
	case VAT:
		return "partita IVA " + v.Text + " ora"
	default:
		return "scrive " + v.Text + " oggi"
	}
}

type object = map[string]any

// PlantDirect sends values through every operation of the direct API that takes one, the refused ones included, for
// each tenant and two scopes of each, and through the commands protect and restore. It fails the test when a value
// that the policy protects is left in a protected text, or does not come back.
func PlantDirect(tb testing.TB, in Installation) Planted {
	tb.Helper()
	s := &scenario{tb: tb, in: in}
	for _, t := range in.Tenants {
		s.tenant(t)
	}
	return s.p
}

func (s *scenario) tenant(t Tenant) {
	tb := s.tb
	tb.Helper()
	names := []string{random("s-"), random("s-")}
	sets := []Set{For(t.Name, names[0]), For(t.Name, names[1])}
	s.p.Sets = append(s.p.Sets, sets...)
	for _, set := range sets {
		s.in.Plant(set.Values()...)
	}
	s.scopes(names...)

	// The national kinds need a country.
	s.ok(t, http.MethodPatch, "/settings", object{"country": "IT"}, nil, nil)
	var terms, patterns, allow []any
	var policyOwn []Value
	for i, set := range sets {
		s.in.Recognizer.Person(set.Value(Unknown).Text)
		s.in.Recognizer.Address(set.Value(Address).Text)
		s.verified(set)
		terms = append(terms, object{"label": "PROJECT", "values": []string{set.Value(Term).Text}})
		patterns = append(patterns, object{"label": []string{"PRACTICE", "CASEFILE"}[i], "expression": set.Literal + "-[0-9]{6}"})
		allow = append(allow, set.Value(Allowed).Text)
		policyOwn = append(policyOwn, set.Value(Term), set.Value(Allowed), set.Value(Match))
	}
	policy := object{"default": true, "kinds": []string{"person", "address", "email", "phone", "tax_code", "bank_account", "card", "vat"},
		"terms": terms, "patterns": patterns, "allow": allow}
	s.ok(t, http.MethodPut, "/policies/canary", policy, nil, nil)
	s.ok(t, http.MethodGet, "/policies/canary/content", nil, policyOwn, nil)
	for _, sub := range []string{"/policies", "/policies/canary", "/bindings", "/settings"} {
		s.ok(t, http.MethodGet, sub, nil, nil, nil)
	}

	var both []Value
	for i, set := range sets {
		scope, person := names[i], random("p-")
		s.p.People = append(s.p.People, person)
		s.in.Restrict(Value{Kind: PersonID, Text: person})
		own := set.Values()
		s.ok(t, http.MethodPost, "/scopes/configure", object{"scope": scope, "similar_words": true}, nil, nil)
		s.ok(t, http.MethodPost, "/people/register", object{"scope": scope, "people": []any{object{"id": person,
			"names": []any{object{"text": set.Value(Name).Text}}, "phones": []string{set.Value(Phone).Text},
			"emails": []string{set.Value(Email).Text}, "addresses": []string{set.Value(Address).Text},
			"tax_codes": []string{set.Value(TaxCode).Text}, "ibans": []string{set.Value(IBAN).Text},
			"others": []any{object{"label": "TICKET", "value": set.Value(Labeled).Text}},
		}}}, nil, nil)

		var in []any
		for _, v := range own {
			in = append(in, object{"text": sentence(v)})
		}
		var protected texts
		s.ok(t, http.MethodPost, "/protect", object{"scope": scope, "texts": in}, []Value{set.Value(Allowed)}, &protected)
		if len(protected.Texts) != len(own) {
			tb.Fatalf("protect answers %d texts for %d", len(protected.Texts), len(own))
		}
		out := make([]string, len(own))
		for j, v := range own {
			out[j] = protected.Texts[j].Text
			held := len(Search([]byte(out[j]), []Value{v})) > 0
			if held != (v.Kind == Allowed) {
				tb.Errorf("protect: the %s is left in clear: %t", v.Kind, held)
			}
		}
		var restored struct{ Texts []string }
		s.ok(t, http.MethodPost, "/restore", object{"scope": scope, "texts": out}, own, &restored)
		for j, v := range own {
			if j < len(restored.Texts) && len(Search([]byte(restored.Texts[j]), []Value{v})) == 0 {
				tb.Errorf("restore: the %s does not come back", v.Kind)
			}
		}
		s.ok(t, http.MethodPost, "/check", object{"scope": scope, "texts": []string{out[0] + " " + set.Value(Name).Text}}, nil, nil)
		s.ok(t, http.MethodPost, "/scopes/describe", object{"scope": scope}, nil, nil)
		s.ok(t, http.MethodGet, "/scopes", nil, nil, nil)
		// The values of a scope, read whole: every one of its own, and no other.
		both = append(both, own...)
		s.ok(t, http.MethodPost, "/values/export", object{"scopes": []string{scope}}, own, nil)
		if i == 0 {
			s.commands(t, scope, set)
			s.wrong(t, scope, person, set)
		}
		s.ok(t, http.MethodPost, "/people/remove", object{"scope": scope, "people": []string{person}}, nil, nil)
		s.ok(t, http.MethodPost, "/erase", object{"scope": scope, "values": []any{object{"text": set.Value(Email).Text}}}, nil, nil)
		if i == 1 {
			into := random("r-")
			s.scopes(into)
			s.ok(t, http.MethodPost, "/scopes/configure", object{"scope": into}, nil, nil)
			s.ok(t, http.MethodPost, "/scopes/retire", object{"scope": scope, "into": into}, nil, nil)
		}
	}
	// Every scope of the tenant: what is left of its values, and no value of another tenant.
	s.ok(t, http.MethodPost, "/values/export", object{}, both, nil)
}

// verified tells the recognizer the values of a set that a rule verifies, each with its canonical form.
func (s *scenario) verified(set Set) {
	for kind, k := range map[string]Kind{"email": Email, "phone": Phone, "tax_code": TaxCode, "bank_account": IBAN,
		"card": Card, "vat": VAT} {
		text := set.Value(k).Text
		s.in.Recognizer.Canonical(kind, text, strings.ReplaceAll(text, " ", ""))
	}
}

func (s *scenario) scopes(names ...string) {
	for _, n := range names {
		s.p.Scopes = append(s.p.Scopes, n)
		s.in.Restrict(Value{Kind: ScopeName, Text: n})
	}
}

// commands are pseudonymization protect and restore.
func (s *scenario) commands(t Tenant, scope string, set Set) {
	tb := s.tb
	tb.Helper()
	dir := tb.TempDir()
	run := func(verb string, body any, own []Value) []byte {
		data, err := json.Marshal(body)
		if err != nil {
			tb.Fatal(err)
		}
		file := filepath.Join(dir, verb+".json")
		if err := os.WriteFile(file, data, 0o600); err != nil {
			tb.Fatal(err)
		}
		stdout, stderr := s.in.Command(tb, t.KeyFile, "pseudonymization", verb, "--tenant", t.ID, "--file", file, "-o", "json")
		s.p.Answers = append(s.p.Answers, Answer{Source: "stdout of pseudonymization " + verb, Status: 200, Body: stdout, Own: own},
			Answer{Source: "stderr of pseudonymization " + verb, Status: 200, Body: stderr})
		return stdout
	}
	name := set.Value(Name)
	var protected texts
	if err := json.Unmarshal(run("protect", object{"scope": scope, "texts": []any{object{"text": sentence(name)}}}, nil), &protected); err != nil ||
		len(protected.Texts) != 1 {
		tb.Fatal("pseudonymization protect answers no text")
	}
	if back := run("restore", object{"scope": scope, "texts": []string{protected.Texts[0].Text}}, []Value{name}); len(Search(back, []Value{name})) == 0 {
		tb.Error("pseudonymization restore does not give the name back")
	}
}

// wrong sends values where they do not belong: members, names, a path, a query, a header and a body that stops.
func (s *scenario) wrong(t Tenant, scope, person string, set Set) {
	tb := s.tb
	tb.Helper()
	name, unknown, phone, labeled := set.Value(Name).Text, set.Value(Unknown).Text, set.Value(Phone).Text, set.Value(Labeled).Text
	base := "/v1/tenants/" + t.ID + "/pseudonymization"
	text := []any{object{"text": name}}
	for _, bad := range []struct {
		sub  string
		body any
	}{
		{"/protect", object{"scope": scope, "texts": text, unknown: true}},
		{"/protect", object{"scope": scope, "texts": []any{object{"text": name, unknown: phone}}}},
		{"/protect", object{"scope": scope + " x", "texts": text}},
		{"/protect", object{"scope": name, "texts": text}},
		{"/protect", `{"scope":"` + scope + `","texts":[{"text":"` + name + `"`},
		{"/protect", object{"scope": scope, "texts": text, "detect": unknown}},
		{"/protect", object{"scope": scope, "texts": slices.Repeat(text, 257)}},
		{"/people/register", object{"scope": scope, "people": []any{object{"id": name, "phones": []string{phone}}}}},
		{"/people/register", object{"scope": scope, "people": []any{object{"id": "p", unknown: name}}}},
		{"/people/register", object{"scope": scope, "people": []any{object{"id": "p", "others": []any{object{"label": labeled, "value": "x"}}}}}},
		{"/erase", object{"scope": scope, "values": []any{object{"text": name, "kind": unknown}}}},
		{"/erase", object{"scope": scope, "tokens": []string{name}, "all": true}},
		{"/restore", object{"scope": scope, "texts": []string{name + " <NAME_999>"}, "strict": true}},
		{"/scopes/retire", object{"scope": scope, "into": name}},
		{"/scopes/configure", object{"scope": scope, "restore": name}},
		{"/scopes/describe", object{"scope": person + " " + name}},
		{"/values/export", object{"scopes": []string{name}}},
		{"/values/export", object{"scopes": []string{scope}, unknown: phone}},
	} {
		s.refused(t, http.MethodPost, base+bad.sub, bad.body, nil)
	}
	s.refused(t, http.MethodGet, "/v1/tenants/"+url.PathEscape(name)+"/pseudonymization/scopes", nil, nil)
	s.refused(t, http.MethodGet, base+"/policies/"+url.PathEscape(name), nil, nil)
	s.refused(t, http.MethodGet, base+"/"+url.PathEscape(unknown), nil, nil)
	s.refused(t, http.MethodGet, base+"/scopes?cursor="+url.QueryEscape(name), nil, nil)
	s.refused(t, http.MethodGet, base+"/scopes?limit="+url.QueryEscape(phone), nil, nil)
	s.refused(t, http.MethodDelete, base+"/protect", nil, nil)
	s.refused(t, http.MethodPost, base+"/protect", "not JSON "+name, http.Header{"X-Pandokos-Scope": {phone}})
}

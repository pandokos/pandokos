package psgateway_test

// The calls as version 2 of the recognizer's contract makes them: what is asked of it, what is done with its findings
// and verdicts, and what refuses a call. The recognizer is the fake of the test suites, which finds what it is told.

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psgateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
	"github.com/pandokos/pandokos/test/personal"
)

// nineteen are the kinds of the contract.
var nineteen = strings.Fields("person address place email phone card bank_account tax_code vat identity_document " +
	"id_code date organization account secret network_address url coordinates vehicle")

// world is a gateway over a store in memory and the fake recognizer.
type world struct {
	*psgateway.Gateway
	recognizer *personal.Recognizer
	store      *memStore
}

// asking gives a gateway whose account has a policy of these kinds.
func asking(t *testing.T, kinds []string, change ...func(*policy.Policy)) world {
	t.Helper()
	r := personal.NewRecognizer(t)
	s := with(func(p *policy.Policy) {
		p.Kinds = []canon.Kind{}
		for _, k := range kinds {
			p.Kinds = append(p.Kinds, canon.Kind(k))
		}
		for _, c := range change {
			c(p)
		}
	})
	_, address, _ := strings.Cut(r.Env()[0], "=")
	client := connected(t, address)
	return world{gatewayOf(t, s, func(o *psgateway.Options) { o.Recognizer = client }), r, s}
}

// alone gives a gateway with no recognizer, whose policy lists no kind.
func alone(t *testing.T) world {
	t.Helper()
	s := with(func(p *policy.Policy) { p.Kinds = []canon.Kind{} })
	return world{gatewayOf(t, s, nil), nil, s}
}

// declare registers people in the scope "s1".
func (w world) declare(t *testing.T, people ...scope.Person) {
	t.Helper()
	state := w.store.state("s1")
	plan, _, err := state.Register(people)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	state.Apply(plan)
	if w.store.scopes == nil {
		w.store.scopes = map[string]*scope.State{}
	}
	w.store.scopes["s1"] = state
}

// one is what a call of one text in the scope "s1" sends.
func (w world) one(t *testing.T, text string) string {
	t.Helper()
	return begin(t, w.Gateway, call("s1", text)).Texts()[0]
}

func expect(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: sent %q, want %q", what, got, want)
	}
}

// refused expects the refusal of a call.
func refused(t *testing.T, w world, what string, c psgateway.Call, want psgateway.Refusal) {
	t.Helper()
	_, err := w.Begin(context.Background(), c)
	var r *psgateway.Refusal
	if !errors.As(err, &r) {
		t.Errorf("%s: not refused", what)
		return
	}
	if *r != want {
		t.Errorf("%s: refused %+v, want %+v", what, *r, want)
	}
}

func pairs(asked []personal.Asked) (out []string) {
	for _, a := range asked {
		out = append(out, a.Language+"-"+a.Country)
	}
	slices.Sort(out)
	return out
}

// T-2757: the nearest language and country win, and the labels are those of the call.
func TestLanguageAndCountry(t *testing.T) {
	const text, value = "write to Ada", "Ada"
	for _, x := range []struct {
		what                                             string
		tenantLanguage, tenantCountry, language, country string
		pair                                             string
		label                                            token.Language
	}{
		{what: "none", pair: "-", label: "en"},
		{what: "of the tenant", tenantLanguage: "it", tenantCountry: "IT", pair: "it-IT", label: "it"},
		{what: "of the request", tenantLanguage: "it", tenantCountry: "IT", language: "fr", country: "FR", pair: "fr-FR", label: "fr"},
		{what: "a country of the request", tenantLanguage: "de", tenantCountry: "DE", country: "GB", pair: "de-GB", label: "de"},
		{what: "a language of the request", tenantCountry: "ES", language: "es", pair: "es-ES", label: "es"},
	} {
		w := asking(t, []string{"person"})
		w.recognizer.Person(value)
		w.store.applied.Language, w.store.applied.Country = x.tenantLanguage, x.tenantCountry
		c := call("", text)
		c.Language, c.Country = x.language, x.country
		got := begin(t, w.Gateway, c).Texts()[0]
		expect(t, x.what, got, "write to <"+token.Label("name", false, x.label)+"_1>")
		if p := pairs(w.recognizer.Asked()); !slices.Equal(p, []string{x.pair}) {
			t.Errorf("%s: asked %q", x.what, p)
		}
	}
}

// T-2757: a marked part has its own pair, and parts are asked by pair, one question each; the labels stay those of
// the call.
func TestLanguageAndCountryOfAMarker(t *testing.T) {
	w := asking(t, []string{"person"}, func(p *policy.Policy) { p.Analyse = "marked" })
	w.recognizer.Person("Ada")
	w.store.applied.Language, w.store.applied.Country = "it", "IT"
	open := func(attributes string) string { return "<<pandokos:C:protect" + attributes + ">>" }
	const end = "<<pandokos:C:end>>"
	c := call("", "Ada "+open("")+"Ada one"+end+open(" language=de")+"Ada two"+end+open(" country=CH")+"x"+end,
		open(" country=DE language=de")+"Ada three"+end+open(" language=de country=DE")+"Ada four"+end)
	c.Marker = "C"
	// CH is not in the catalogue of the fake: the third part is given a listed one.
	c.Texts[0].Value = strings.Replace(c.Texts[0].Value, "country=CH", "country=GB", 1)
	got := begin(t, w.Gateway, c).Texts()
	expect(t, "the first text", got[0], "Ada <NOME_1> one<NOME_1> twox")
	expect(t, "the second text", got[1], "<NOME_1> three<NOME_1> four")
	if p := pairs(w.recognizer.Asked()); !slices.Equal(p, []string{"de-DE", "de-IT", "it-GB", "it-IT"}) {
		t.Errorf("asked %q", p)
	}
}

// T-2757: a marker that is not written as it must be refuses the call: nothing it was meant to protect is sent.
func TestMalformedMarkers(t *testing.T) {
	w := asking(t, []string{"person"}, func(p *policy.Policy) { p.Analyse = "marked" })
	w.recognizer.Person("Ada")
	for _, open := range []string{
		"protect  language=de", "protect language=DE", "protect language=d", "protect country=de", "protect country=DEU",
		"protect language=de language=de", "protect country=DE country=DE", "protect lang=de", "protect language=de ",
		"protect ", "protect language=de  country=DE", "protectlanguage=de", "protect language=de,country=DE",
		"protect language=", "protect x", "protect language=de country=DE more=1",
		// A language and a country that the recognizer does not list.
		"protect language=xx", "protect country=XX",
	} {
		// A well written part before it does not make the call pass.
		for _, text := range []string{
			"<<pandokos:C:" + open + ">>Ada<<pandokos:C:end>>",
			"<<pandokos:C:protect>>x<<pandokos:C:end>> <<pandokos:C:" + open + ">>Ada<<pandokos:C:end>>",
		} {
			c := call("", text)
			c.Marker = "C"
			refused(t, w, open, c, psgateway.Refusal{Code: "content_not_protectable", Reason: "marker"})
		}
	}
	c := call("", "<<pandokos:C:protect language=de")
	c.Marker = "C"
	refused(t, w, "no end of the marker", c, psgateway.Refusal{Code: "content_not_protectable", Reason: "marker"})
	if n := len(w.recognizer.Asked()); n != 0 {
		t.Errorf("%d questions of refused calls", n)
	}
}

// T-2757: a header that is not a language or a country, or names one the recognizer does not list, refuses the call
// and names the header.
func TestHeadersOfLanguageAndCountry(t *testing.T) {
	const language, country = "X-Pandokos-Language", "X-Pandokos-Country"
	w := asking(t, []string{"person"})
	for _, x := range []struct{ language, country, member string }{
		{"IT", "", language}, {"ita", "", language}, {"it,en", "", language}, {"xx", "", language}, {"i", "", language},
		{"", "it", country}, {"", "ITA", country}, {"", "IT,GB", country}, {"", "XX", country},
	} {
		c := call("", "Ada")
		c.Language, c.Country = x.language, x.country
		_, err := w.Begin(context.Background(), c)
		var r *psgateway.Refusal
		if !errors.As(err, &r) || r.Code != "invalid_request" || r.Member != x.member {
			t.Errorf("%q %q: %v", x.language, x.country, err)
		}
	}
	// With no recognizer only the form is checked.
	a := alone(t)
	c := call("", "Ada")
	c.Language, c.Country = "xx", "XX"
	begin(t, a.Gateway, c)
	c.Language = "XX"
	refused(t, a, "the form, with no recognizer", c,
		psgateway.Refusal{Code: "invalid_request", Reason: "language", Member: language})
	c.Language, c.Country = "", "X"
	refused(t, a, "the form, with no recognizer", c,
		psgateway.Refusal{Code: "invalid_request", Reason: "country", Member: country})
}

// T-2758: a finding of each kind becomes a token with its label, and restores what was written.
func TestEveryKindGetsAToken(t *testing.T) {
	for _, language := range []token.Language{"en", "it"} {
		w := asking(t, nineteen)
		w.store.applied.Language, w.store.applied.Country = string(language), "GB"
		var texts, want []string
		for _, kind := range nineteen {
			value := "value of " + strings.ReplaceAll(kind, "_", " ") + " here"
			label := token.Label(kind, false, language)
			if kind == "person" {
				value = "Qorvel"
				label = token.Label("name", false, language)
			}
			w.recognizer.Value(kind, value)
			texts, want = append(texts, "see "+value+" now"), append(want, "see <"+label+"_1> now")
		}
		s := begin(t, w.Gateway, call("s1", texts...))
		for i, got := range s.Texts() {
			expect(t, nineteen[i], got, want[i])
			expect(t, nineteen[i]+" restored", s.NewText(false).Whole(got), texts[i])
		}
	}
}

// T-2758: two writings that have one canonical form are one token. A sign that a writing of a value known by then
// has around it is no part of it, and stays.
func TestOneCanonicalFormOneToken(t *testing.T) {
	w := asking(t, []string{"phone", "date"})
	w.recognizer.Canonical("phone", "012 345 678", "+4412345678")
	w.recognizer.Canonical("phone", "(0)12-345.678", "+4412345678")
	w.recognizer.Canonical("date", "3 May 2001", "2001-05-03")
	w.recognizer.Canonical("date", "03/05/2001", "2001-05-03")
	w.recognizer.Value("date", "4 May 2001")
	s := begin(t, w.Gateway, call("s1", "012 345 678, (0)12-345.678", "3 May 2001, 03/05/2001, 4 May 2001"))
	expect(t, "phones", s.Texts()[0], "<PHONE_1>, (<PHONE_1>")
	expect(t, "dates", s.Texts()[1], "<DATE_1>, <DATE_1>, <DATE_2>")
	expect(t, "restored", s.NewText(false).Whole("<PHONE_1>"), "012 345 678")
	// The scope knows it from the canonical form in the next call.
	expect(t, "again", w.one(t, "(0)12-345.678"), "(<PHONE_1>")
}

// T-2758: a known value that is no name keeps its token where a finding overlaps it, and what is left of the finding
// is replaced.
func TestKnownValueWinsOverAFinding(t *testing.T) {
	w := asking(t, []string{"address", "email"})
	w.declare(t, scope.Person{ID: "p1", Emails: []string{"ada@example.org"}})
	w.recognizer.Value("address", "mail ada@example.org today")
	expect(t, "a finding over a known value", w.one(t, "mail ada@example.org today"), "<ADDRESS_1> <EMAIL_1> <ADDRESS_2>")
}

// T-2759: a person is written by its words and their roles; a title and initials stay in clear.
func TestNamesFromParts(t *testing.T) {
	part := func(text, role string) personal.Part { return personal.Part{Text: text, Role: role} }
	w := asking(t, []string{"person"})
	w.store.applied.Language = "it"
	w.recognizer.Person("dott. Zelda Quor", part("dott.", "title"), part("Zelda", "given"), part("Quor", "family"))
	w.recognizer.Person("Ivo R. Brandt", part("Ivo", "name"), part("Brandt", "family"))
	w.recognizer.Person("Nils De Vrij", part("Nils", "given"), part("De Vrij", "family"))
	s := begin(t, w.Gateway, call("s1", "dott. Zelda Quor", "Ivo R. Brandt", "Nils De Vrij", "De Vrij"))
	expect(t, "roles and a title", s.Texts()[0], "dott. <NOME_1> <COGNOME_2>")
	expect(t, "initials", s.Texts()[1], "<NOME_3> R. <COGNOME_4>")
	expect(t, "a part of two words", s.Texts()[2], "<NOME_5> <COGNOME_6>")
	expect(t, "the part alone", s.Texts()[3], "<COGNOME_6>")
	expect(t, "restored", s.NewText(false).Whole(s.Texts()[2]), "Nils De Vrij")
}

// T-2759: a declared name found by the recognizer is one token of its person; a part made of known words takes
// them; the role of the first time stays.
func TestNamesThatTheScopeKnows(t *testing.T) {
	part := func(text, role string) personal.Part { return personal.Part{Text: text, Role: role} }
	w := asking(t, []string{"person"})
	w.store.applied.Language = "en" // without a language with lists of names every part is of the role name
	w.declare(t, scope.Person{ID: "p1", Names: []scope.Name{{Given: "Zelda", Family: "Quor"}}},
		scope.Person{ID: "p2", Names: []scope.Name{{Given: "Anna", Family: "Brandt"}}})
	w.recognizer.Person("Zelda Quor", part("Zelda", "family"), part("Quor", "given"))
	w.recognizer.Person("Anna Brandt", part("Anna Brandt", "family"))
	expect(t, "a declared name", w.one(t, "Zelda Quor"), "<PERSON_1:NAME_2 SURNAME_3>")
	expect(t, "a part of known words", w.one(t, "Anna Brandt"), "<PERSON_4:NAME_5 SURNAME_6>")
	w.recognizer.Person("Olaf Quist", part("Olaf", "given"), part("Quist", "family"))
	expect(t, "first time", w.one(t, "Olaf Quist"), "<NAME_7> <SURNAME_8>")
	w.recognizer.Person("Mr Quist", part("Mr", "title"), part("Quist", "given"))
	expect(t, "the role of the first time", w.one(t, "Mr Quist"), "Mr <SURNAME_8>")
}

// T-2760: the verdict on a known word decides it, inside a person or not.
func TestVerdicts(t *testing.T) {
	w := asking(t, []string{"person", "address"})
	w.declare(t, scope.Person{ID: "p1", Names: []scope.Name{{Given: "Mark", Family: "Rossi"}}})
	w.recognizer.NotAName("mark")
	expect(t, "name and not a name", w.one(t, "Rossi, please mark it"), "<SURNAME_3>, please mark it")
	w.recognizer.Value("address", "Rossi Road 5")
	expect(t, "a word inside an address", w.one(t, "at Rossi Road 5"), "at <ADDRESS_1>")
	w.recognizer.Person("Mark Twain")
	expect(t, "a person with a known word", w.one(t, "Mark Twain"), "<NAME_2> <NAME_4>")
}

// T-2760: candidates travel when the policy lists no person, and with no kind at all.
func TestVerdictsWithNoKind(t *testing.T) {
	w := asking(t, []string{})
	w.declare(t, scope.Person{ID: "p1", Names: []scope.Name{{Given: "Mark", Family: "Rossi"}}})
	w.recognizer.NotAName("mark")
	expect(t, "no kind", w.one(t, "Mark: mark this"), "<NAME_2>: mark this")
	asked := w.recognizer.Asked()
	if len(asked) != 1 || len(asked[0].Kinds) != 0 || asked[0].Candidates != 2 {
		t.Errorf("asked %+v", asked)
	}
}

// T-2760: a word learnt in the call is asked once more, with no kind, and never a third time.
func TestAWordLearntInTheCall(t *testing.T) {
	for _, not := range []bool{false, true} {
		w := asking(t, []string{"person"})
		w.store.applied.Language = "en" // a title and a surname are known in a language
		w.recognizer.Person("Ms Zelda Quor", personal.Part{Text: "Ms", Role: "title"},
			personal.Part{Text: "Zelda", Role: "given"}, personal.Part{Text: "Quor", Role: "family"})
		want := "then <NAME_1> left"
		if not {
			w.recognizer.NotAName("Zelda")
			want = "then Zelda left"
		}
		s := begin(t, w.Gateway, call("s1", "Ms Zelda Quor", "then Zelda left"))
		expect(t, "where it was found", s.Texts()[0], "Ms <NAME_1> <SURNAME_2>")
		expect(t, "where it stands too", s.Texts()[1], want)
		asked := w.recognizer.Asked()
		if len(asked) != 2 || len(asked[1].Kinds) != 0 || asked[1].Candidates != 1 {
			t.Errorf("asked %+v", asked)
		}
	}
}

// T-2761: with no recognizer every known name word is replaced; with one that is down, a call that needs it is
// refused.
func TestWithoutARecognizer(t *testing.T) {
	mark := scope.Person{ID: "p1", Names: []scope.Name{{Given: "Mark", Family: "Rossi"}}}
	a := alone(t)
	a.declare(t, mark)
	expect(t, "no recognizer", a.one(t, "Mark: mark this"), "<NAME_2>: <NAME_2> this")

	w := asking(t, []string{})
	w.declare(t, mark)
	w.recognizer.Down(true)
	refused(t, w, "down, with a candidate", call("s1", "mark this"),
		psgateway.Refusal{Code: "protection_unavailable", Reason: "recognizer"})
	expect(t, "down, with nothing to ask", w.one(t, "sign this"), "sign this")
}

// T-2762: what is certain refuses an identifier; one that is no participant's name is not asked about, so a name the
// recognizer would find does not refuse it. The members below stand for any such identifier: the families give only
// the names of participants, and never read the name of a tool.
func TestIdentifiersAreNotAsked(t *testing.T) {
	w := asking(t, []string{"person", "phone"})
	w.declare(t, scope.Person{ID: "p1", Names: []scope.Name{{Given: "Mark", Family: "Rossi"}},
		Emails: []string{"ada@example.org"}})
	w.recognizer.NotAName("mark")
	w.recognizer.Person("Olaf Quist")
	with := func(value string) psgateway.Call {
		c := call("s1", "hello")
		c.Identifiers = []psgateway.Identifier{{Member: "tools[0].function.name", Value: "ping"},
			{Member: "tools[1].function.name", Value: value}}
		return c
	}
	for _, value := range []string{"send_to ada@example.org", "mark_as_read", "find Zanzibar"} {
		refused(t, w, value, with(value), psgateway.Refusal{Code: "content_not_protectable", Reason: "identifier",
			Member: "tools[1].function.name"})
	}
	if n := len(w.recognizer.Asked()); n != 0 {
		t.Errorf("%d questions", n)
	}
	begin(t, w.Gateway, with("Olaf Quist"))
	if asked := w.recognizer.Asked(); len(asked) != 1 || asked[0].Texts != 1 {
		t.Errorf("asked %+v", asked)
	}
}

// T-2763: kept parts and metadata values refuse for what is certain, and for a finding that a rule verified. They are
// texts of the one question of the call.
func TestKeptPartsAndMetadata(t *testing.T) {
	const verified, unverified, allowed = "id 99 100 101", "id 55 66 77", "id 11 22 33"
	w := asking(t, []string{"person", "phone"}, func(p *policy.Policy) { p.Content.Allow = []string{allowed} })
	w.declare(t, scope.Person{ID: "p1", Names: []scope.Name{{Given: "Mark", Family: "Rossi"}},
		Emails: []string{"ada@example.org"}})
	w.recognizer.Canonical("phone", verified, "+4499100101")
	w.recognizer.Canonical("phone", allowed, "+44112233")
	w.recognizer.Value("phone", unverified)
	w.recognizer.Person("Olaf Quist")
	places := map[string]func(*psgateway.Call, string){
		"kept":     func(c *psgateway.Call, v string) { c.Searched = []string{"thinking", v} },
		"metadata": func(c *psgateway.Call, v string) { c.Metadata = []string{v} },
	}
	for place, put := range places {
		for _, value := range []string{"ada@example.org", "Rossi", "Zanzibar", verified} {
			c := call("s1", "hello")
			put(&c, "note: "+value)
			refused(t, w, place+" "+strconv.Quote(value), c,
				psgateway.Refusal{Code: "content_not_protectable", Reason: "searched"})
		}
		for _, value := range []string{unverified, "Olaf Quist", allowed, "<NAME_9>"} {
			c := call("s1", "hello")
			put(&c, "note: "+value)
			begin(t, w.Gateway, c)
		}
	}
	before := len(w.recognizer.Asked())
	c := call("s1", "one", "two")
	c.Searched, c.Metadata = []string{"three"}, []string{"four"}
	begin(t, w.Gateway, c)
	asked := w.recognizer.Asked()[before:]
	if len(asked) != 1 || asked[0].Texts != 4 || !slices.Equal(asked[0].Kinds, []string{"person", "phone"}) {
		t.Errorf("asked %+v", asked)
	}
}

// T-2763: with no kind nothing is asked about them, and under marked parts what is kept is not searched.
func TestKeptPartsWithNothingToAsk(t *testing.T) {
	const verified = "id 99 100 101"
	none := asking(t, []string{})
	none.recognizer.Canonical("phone", verified, "+4499100101")
	c := call("", "hello")
	c.Searched, c.Metadata = []string{verified}, []string{verified}
	begin(t, none.Gateway, c)
	if n := len(none.recognizer.Asked()); n != 0 {
		t.Errorf("%d questions with no kind", n)
	}
	marked := asking(t, []string{"phone"}, func(p *policy.Policy) { p.Analyse = "marked" })
	marked.recognizer.Canonical("phone", verified, "+4499100101")
	c = call("", "<<pandokos:C:protect>>hello<<pandokos:C:end>>")
	c.Marker, c.Searched = "C", []string{verified}
	begin(t, marked.Gateway, c)
}

// T-2764: a given name and a family name are each one word, whole, and so is a name given as one text: its words
// alone are not known.
func TestDeclaredNames(t *testing.T) {
	w := alone(t)
	w.declare(t, scope.Person{ID: "p1", Names: []scope.Name{{Text: "Paolo De Rossi"}}},
		scope.Person{ID: "p2", Names: []scope.Name{{Text: "Anna D' Angelo"}}},
		scope.Person{ID: "p3", Names: []scope.Name{{Given: "Anne Marie", Family: "Van Dyke"}}})
	expect(t, "one text", w.one(t, "Paolo De Rossi"), "<PERSON_1:NAME_2>")
	expect(t, "its words", w.one(t, "Rossi, Paolo De"), "Rossi, Paolo De")
	expect(t, "with an apostrophe", w.one(t, "Anna D' Angelo, D' Angelo"), "<PERSON_3:NAME_4>, D' Angelo")
	expect(t, "given and family", w.one(t, "Van Dyke and Anne Marie"), "<SURNAME_7> and <NAME_6>")
}

// T-2762: the name of a participant is asked about with what is kept. A person refuses it, and what a rule verified;
// what is only a guess of another kind does not, and the allow list holds. No other identifier is sent.
func TestNamesOfParticipants(t *testing.T) {
	const verified, unverified, allowed = "id 99 100 101", "id 55 66 77", "Ivo Brandt"
	w := asking(t, []string{"person", "phone"}, func(p *policy.Policy) { p.Content.Allow = []string{allowed} })
	w.recognizer.Person("Olaf Quist")
	w.recognizer.Person(allowed)
	w.recognizer.Canonical("phone", verified, "+4499100101")
	w.recognizer.Value("phone", unverified)
	named := func(member, value string) psgateway.Call {
		c := call("s1", "hello")
		c.Identifiers = []psgateway.Identifier{{Member: "messages[].name", Value: "ping"}, {Member: member, Value: value},
			{Member: member, Value: value}}
		return c
	}
	for _, member := range []string{"messages[].name", "input[].name"} {
		for _, value := range []string{"Olaf Quist", verified} {
			refused(t, w, member+" "+value, named(member, value),
				psgateway.Refusal{Code: "content_not_protectable", Reason: "identifier", Member: member})
		}
		for _, value := range []string{unverified, allowed} {
			begin(t, w.Gateway, named(member, value))
		}
	}
	for _, a := range w.recognizer.Asked() {
		// The text, the name before and the name, each once.
		if a.Texts > 3 {
			t.Errorf("asked %+v", a)
		}
	}
	tool := asking(t, []string{"person"})
	tool.recognizer.Person("Olaf Quist")
	begin(t, tool.Gateway, named("tools[0].function.name", "Olaf Quist"))
	if asked := tool.recognizer.Asked(); len(asked) != 1 || asked[0].Texts != 2 {
		t.Errorf("another identifier was sent: %+v", asked)
	}
	// With no kinds nothing is asked about it.
	none := asking(t, []string{})
	none.recognizer.Person("Olaf Quist")
	begin(t, none.Gateway, named("messages[].name", "Olaf Quist"))
	// Under marked parts the name is asked about all the same.
	marked := asking(t, []string{"person"}, func(p *policy.Policy) { p.Analyse = "marked" })
	marked.recognizer.Person("Olaf Quist")
	c := named("messages[].name", "Olaf Quist")
	c.Texts[0].Value, c.Marker = "<<pandokos:C:protect>>hello<<pandokos:C:end>>", "C"
	refused(t, marked, "marked", c,
		psgateway.Refusal{Code: "content_not_protectable", Reason: "identifier", Member: "messages[].name"})
}

// A language or a country of the tenant that the recognizer does not list is refused before it is asked, as it would
// not be for the answers of another recognizer.
func TestTheTenantsPlaceUnlisted(t *testing.T) {
	for reason, place := range map[string][2]string{"language": {"zz", "IT"}, "country": {"it", "ZZ"}} {
		w := asking(t, []string{"email"})
		w.store.applied.Language, w.store.applied.Country = place[0], place[1]
		refused(t, w, reason, call("s1", "hello"), psgateway.Refusal{Code: "protection_unavailable", Reason: reason})
		if n := len(w.recognizer.Asked()); n != 0 {
			t.Errorf("%s: %d questions", reason, n)
		}
		// A value that the call gives instead is the one asked.
		c := call("s1", "hello")
		c.Language, c.Country = "fr", "FR"
		begin(t, w.Gateway, c)
	}
}

// A call made again asks nothing, and the next turn of a conversation asks for its new message alone, although a
// name was learnt in the turn before: what was asked about a text does not change with what the scope learns.
func TestACallMadeAgainAsksNothing(t *testing.T) {
	part := func(text, role string) personal.Part { return personal.Part{Text: text, Role: role} }
	w := asking(t, []string{"person"})
	w.store.applied.Language = "en"
	w.recognizer.Person("Ms Zelda Quor", part("Ms", "title"), part("Zelda", "given"), part("Quor", "family"))
	turn := []string{"Ms Zelda Quor", "then Zelda left"}
	first := begin(t, w.Gateway, call("s1", turn...)).Texts()
	before := len(w.recognizer.Asked())
	again := begin(t, w.Gateway, call("s1", turn...)).Texts()
	if asked := w.recognizer.Asked()[before:]; len(asked) != 0 || !slices.Equal(again, first) {
		t.Errorf("the call made again asked %+v", asked)
	}
	begin(t, w.Gateway, call("s1", append(turn, "did Zelda say more?")...))
	asked := w.recognizer.Asked()[before:]
	if len(asked) != 2 || asked[0].Texts != 1 || asked[0].Candidates != 0 || asked[1].Texts != 1 || asked[1].Candidates != 1 {
		t.Errorf("the next turn asked %+v", asked)
	}
}

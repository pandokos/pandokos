//go:build recognizer

// The rules of contract version 2, asked over HTTP: one subtest for each test that the trial of the contract made
// (experiments/pseudonymization/contract/tests), with the changes of version 2. Every person and value is invented.
package recognizer_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	cf   = "RSSMRA85T10A562S"            // the example of the documentation of the tax code
	iban = "IT60X0542811101000000123456" // the example of the register of IBAN
)

var examples = []string{
	"Sono il dott. Mario De Luca, tel. 342 000 1234, scrivi a mario.deluca@example.com",
	"Abito in via Giuseppe Verdi 3, 20121 Milano. IBAN " + iban + ", codice fiscale " + cf + ", carta 4111 1111 1111 1111.",
	"Il server 10.0.0.12 e il sito https://www.example.com, nato il 12/03/1980, targa FA123BC",
	"",
	"😀👩‍👩‍👧 Oggi ho visto Lucia Ferrari 😀 allo 06 6982 1234!",
}

// TestT2726Info is T-2726: the description and the paths.
func TestT2726Info(t *testing.T) {
	c := start(t, startOptions{})
	t.Run("the description is a catalogue", func(t *testing.T) {
		i := c.info(t)
		if i.Contract != "2.0" || i.Engine.Name != "pandokos-recognizer" || i.Engine.Version != "1.0.0" {
			t.Errorf("contract %q, engine %+v", i.Contract, i.Engine)
		}
		if !digestForm.MatchString(i.Digest) || !digestForm.MatchString(i.Model.Digest) || i.Model.Name != "pii-redactor-base-q8" {
			t.Errorf("digest %q, model %+v", i.Digest, i.Model)
		}
		if got := slices.Sorted(maps.Keys(i.Languages)); !slices.Equal(got, languageCodes) {
			t.Errorf("languages %v", got)
		}
		for name, l := range i.Languages {
			if l.Roles == nil || l.Similar == nil {
				t.Errorf("%s does not say roles and similar", name)
			}
		}
		if !slices.Equal(i.Countries, countryCodes) {
			t.Errorf("countries %v", i.Countries)
		}
		if got, want := slices.Sorted(maps.Keys(i.Kinds)), slices.Sorted(slices.Values(allKinds)); !slices.Equal(got, want) {
			t.Errorf("kinds %v", got)
		}
		for kind, k := range i.Kinds {
			if (k.Level != "measured" && k.Level != "declared") || (k.Measured != nil) != (k.Level == "measured") {
				t.Errorf("%s: level %q with measured pairs %v", kind, k.Level, k.Measured != nil)
				continue
			}
			countries := i.Countries
			if k.Countries != nil {
				countries = *k.Countries
			}
			if (k.Countries != nil) != slices.Contains([]string{"tax_code", "vat", "identity_document"}, kind) {
				t.Errorf("%s: countries are there only for a national kind", kind)
			}
			if k.Measured == nil {
				continue
			}
			for _, pair := range *k.Measured {
				language, country, _ := strings.Cut(pair, "-")
				if _, ok := i.Languages[language]; !ok || !slices.Contains(countries, country) {
					t.Errorf("%s is measured in %s, which is not of the catalogue", kind, pair)
				}
			}
		}
		if v := i.Kinds["vat"].Countries; v == nil || slices.Contains(*v, "US") {
			t.Errorf("vat: countries %v", v)
		}
		l := i.Limits
		if l.Body != 1048576 || l.Texts != 256 || l.Candidates != 4096 || l.Text != l.Total || l.Total == 0 || l.Total%1000 != 0 {
			t.Errorf("limits %+v", l)
		}
	})
	t.Run("every kind that the description gives a country can be asked", func(t *testing.T) {
		i := c.info(t)
		for _, country := range i.Countries {
			c.ask(t, []string{"ok"}, i.kindsOf(country), fields{"country": country})
		}
	})
	t.Run("the paths of version 1 are gone", func(t *testing.T) {
		if status, _ := c.post(t, "/v1/info", nil, nil); status != 404 {
			t.Errorf("/v1/info: %d", status)
		}
		if status, _ := c.post(t, "/v1/analyze", []byte(`{"texts":["x"]}`), nil); status != 404 {
			t.Errorf("/v1/analyze: %d", status)
		}
	})
}

// TestT2727Requests is T-2727: what a request may be.
func TestT2727Requests(t *testing.T) {
	c := start(t, startOptions{})
	ok, person := []string{"ok"}, []string{"person"}

	t.Run("what is not known is an error that names it", func(t *testing.T) {
		for _, x := range []struct {
			member       string
			more         fields
			kinds        []string
			code, naming string
		}{
			{"kinds", nil, []string{"person", "horoscope"}, "unknown_kind", "horoscope"},
			{"language", fields{"language": "pt"}, person, "unknown_language", "pt"},
			{"country", fields{"country": "PT"}, person, "unknown_country", "PT"},
		} {
			t.Run(x.member, func(t *testing.T) {
				if e := c.refused(t, 400, ok, x.kinds, x.more); e.Code != x.code || e.Value != x.naming {
					t.Errorf("%+v", e)
				}
			})
		}
	})
	t.Run("a national kind needs a country", func(t *testing.T) {
		want := errorOf{"country_required", "a kind needs a country", "tax_code"}
		if e := c.refused(t, 400, ok, []string{"tax_code"}, nil); e != want {
			t.Errorf("%+v", e)
		}
		// A country without the kind is no error: nothing is found.
		r := c.ask(t, []string{"VAT GB 123 4567 89"}, []string{"vat"}, fields{"country": "US"})
		if len(r[0].Findings) != 0 {
			t.Errorf("vat in US: %d findings", len(r[0].Findings))
		}
		c.ask(t, ok, []string{"id_code"}, nil) // the model reads it too, and it needs none
	})
	t.Run("a request that is not the one of the contract", func(t *testing.T) {
		for i, change := range []fields{
			{"kinds": nil}, {"kinds": "person"}, {"kinds": []string{"person", "person"}}, {"kinds": []int{1}},
			{"kinds": []string{"Mario Rossi"}}, {"language": "italiano"}, {"language": nil}, {"country": "it"},
			{"country": "Mario Rossi"}, {"timeout_ms": 0}, {"timeout_ms": 1.5}, {"other": 1}, {"texts": "ok"},
			{"candidates": []any{}}, {"candidates": []any{[]any{}, []any{}}}, {"candidates": []any{fields{"start": 0}}},
		} {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				body := fields{"texts": []string{"Mario Rossi"}, "kinds": person}
				maps.Copy(body, change)
				status, r := c.post(t, "/v2/analyze", marshal(t, body), nil)
				if status != 400 || r.Error == nil || *r.Error != (errorOf{Code: "invalid_request", Message: "the request is not valid"}) {
					t.Errorf("%d %s", status, r.raw)
				}
			})
		}
	})
	t.Run("kinds must be said", func(t *testing.T) {
		if status, _ := c.post(t, "/v2/analyze", []byte(`{"texts":["ok"]}`), nil); status != 400 {
			t.Errorf("%d", status)
		}
	})
	t.Run("a candidate that points at nothing", func(t *testing.T) {
		for i, x := range [][3]any{{0, 6, "maybe"}, {0, 0, "known"}, {3, 2, "known"}, {-1, 3, "known"}, {0, 99, "known"},
			{true, 3, "known"}, {5, 6, "known"}, {12, 14, "known"}} {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				more := fields{"candidates": [][]fields{{{"start": x[0], "end": x[1], "mark": x[2]}}}}
				if e := c.refused(t, 400, []string{"Mario Rossi 12"}, person, more); e.Code != "invalid_request" {
					t.Errorf("%+v", e)
				}
			})
		}
	})
	t.Run("candidates are in order and do not overlap", func(t *testing.T) {
		a, b := candidate{0, 5, "known"}, candidate{6, 11, "known"}
		text := []string{"Mario Rossi"}
		r := c.ask(t, text, person, fields{"candidates": [][]candidate{{a, b}}})
		if r[0].Verdicts == nil || len(*r[0].Verdicts) != 2 {
			t.Error("not two verdicts")
		}
		for _, wrong := range [][]candidate{{b, a}, {a, a}, {a, {4, 11, "known"}}} {
			if e := c.refused(t, 400, text, person, fields{"candidates": [][]candidate{wrong}}); e.Code != "invalid_request" {
				t.Errorf("%v: %+v", wrong, e)
			}
		}
	})
	t.Run("over a limit", func(t *testing.T) {
		l := c.info(t).Limits
		var many []candidate
		for i := range l.Candidates + 1 {
			many = append(many, candidate{2 * i, 2*i + 1, "known"})
		}
		for _, x := range []struct {
			texts []string
			more  fields
		}{
			{[]string{strings.Repeat("a", l.Text+1)}, nil},
			{make([]string, l.Texts+1), nil},
			{[]string{strings.Repeat("a ", l.Candidates+1)}, fields{"candidates": [][]candidate{many}}},
		} {
			if e := c.refused(t, 413, x.texts, person, x.more); e.Code != "too_large" {
				t.Errorf("%+v", e)
			}
		}
	})
	t.Run("the time of the caller", func(t *testing.T) {
		text := repeated("Mario Rossi abita a Roma. ", c.info(t).Limits.Text)
		if e := c.refused(t, 504, []string{text}, person, fields{"timeout_ms": 50}); e.Code != "timeout" {
			t.Errorf("%+v", e)
		}
	})
	t.Run("the head and the type are checked as before", func(t *testing.T) {
		if status, _ := c.post(t, "/v2/analyze", []byte(`{}`), map[string]string{"Content-Type": "text/plain"}); status != 415 {
			t.Errorf("text/plain: %d", status)
		}
		if status, _ := c.post(t, "/v2/analyze", nil, nil); status != 405 {
			t.Errorf("GET: %d", status)
		}
		if status, _ := c.post(t, "/v2/analyze", []byte(`{"texts": [], "texts": [], "kinds": []}`), nil); status != 400 {
			t.Errorf("a member twice: %d", status)
		}
		if got := c.raw(t, "NONSENSE\r\n\r\n"); !strings.Contains(got, "invalid_request") {
			t.Errorf("no request line: %q", got)
		}
	})
}

// TestT2728Findings is T-2728: what is found and how it is written.
func TestT2728Findings(t *testing.T) {
	c := start(t, startOptions{})
	i := c.info(t)
	every := i.kindsOf("IT")

	t.Run("findings are in the text sorted and never overlap", func(t *testing.T) {
		status, r := c.post(t, "/v2/analyze", marshal(t, request(examples, every, italian())), nil)
		if status != 200 || len(r.Results) != len(examples) || len(r.Results[3].Findings) != 0 || r.Results[3].Verdicts != nil {
			t.Fatalf("%d %.300s", status, r.raw)
		}
		if r.Digest != i.Digest || r.Model != i.Model {
			t.Errorf("the answer is of %q %+v, the description of %q %+v", r.Digest, r.Model, i.Digest, i.Model)
		}
		for n, res := range r.Results {
			text, past := examples[n], 0
			for _, f := range res.Findings {
				if !slices.Contains(every, f.Kind) || past > f.Start || f.Start >= f.End || f.End > len([]rune(text)) {
					t.Errorf("text %d: %+v after %d", n, f, past)
				}
				if (f.Parts != nil) != (f.Kind == "person") {
					t.Errorf("text %d: parts of a %s", n, f.Kind)
				}
				if got := cut(text, f.Start, f.End); strings.TrimSpace(got) != got {
					t.Errorf("text %d: %q has spaces at its ends", n, got)
				}
				past = f.End
				inside := f.Start
				for _, p := range f.Parts {
					if inside > p.Start || p.Start >= p.End || p.End > f.End || !slices.Contains([]string{"given", "family", "name", "title"}, p.Role) {
						t.Errorf("text %d: part %+v of %+v", n, p, f)
					}
					inside = p.End
				}
			}
		}
	})
	t.Run("what is found", func(t *testing.T) {
		r := c.ask(t, examples, every, italian())
		for _, x := range []struct {
			text int
			want found
		}{
			{0, found{"342 000 1234", "phone"}}, {0, found{"mario.deluca@example.com", "email"}},
			{1, found{"via Giuseppe Verdi 3, 20121 Milano", "address"}}, {1, found{iban, "bank_account"}}, {1, found{cf, "tax_code"}},
			{1, found{"4111 1111 1111 1111", "card"}}, {2, found{"10.0.0.12", "network_address"}}, {2, found{"12/03/1980", "date"}},
			{4, found{"Lucia Ferrari", "person"}}, {4, found{"06 6982 1234", "phone"}},
		} {
			if got := shown(examples[x.text], r[x.text]); !slices.Contains(got, x.want) {
				t.Errorf("text %d: %v is not in %v", x.text, x.want, got)
			}
		}
	})
	t.Run("the parts of a name", func(t *testing.T) {
		text := examples[0]
		r := c.ask(t, []string{text}, []string{"person"}, italian())[0]
		if len(r.Findings) == 0 {
			t.Fatal("no person")
		}
		var words, roles []string
		for _, p := range r.Findings[0].Parts {
			if p.Role != "title" {
				words, roles = append(words, cut(text, p.Start, p.End)), append(roles, p.Role)
			}
		}
		if !slices.Equal(words, []string{"Mario", "De Luca"}) ||
			!slices.Equal(roles, []string{"given", "family"}) && !slices.Equal(roles, []string{"name", "name"}) {
			t.Errorf("%v %v", words, roles)
		}
		r = c.ask(t, []string{"La firma è di ROSSI MARIO, grazie"}, []string{"person"}, italian())[0]
		var canonical []string
		if len(r.Findings) > 0 {
			for _, p := range r.Findings[0].Parts {
				canonical = append(canonical, p.Canonical)
			}
		}
		if !slices.Equal(canonical, []string{"Rossi", "Mario"}) {
			t.Errorf("canonical %v", canonical)
		}
	})
	t.Run("without a language the roles are not known", func(t *testing.T) {
		r := c.ask(t, []string{"Buongiorno, sono Mario Rossi di Torino"}, []string{"person"}, nil)[0]
		if len(r.Findings) == 0 {
			t.Fatal("no person")
		}
		for _, p := range r.Findings[0].Parts {
			if p.Role != "name" {
				t.Errorf("role %s", p.Role)
			}
		}
	})
	t.Run("only what is asked", func(t *testing.T) {
		for _, kinds := range [][]string{{"person"}, {"phone"}, {"email", "date"}, {"address"}} {
			for _, r := range c.ask(t, examples, kinds, italian()) {
				for _, f := range r.Findings {
					if !slices.Contains(kinds, f.Kind) {
						t.Errorf("%v: a %s", kinds, f.Kind)
					}
				}
			}
		}
		for _, r := range c.ask(t, examples, nil, fields{"country": "IT"}) {
			if len(r.Findings) != 0 {
				t.Error("findings with no kind asked")
			}
		}
	})
	t.Run("the codes of a person or firm", func(t *testing.T) {
		text := "codice fiscale " + cf + ", l'altro è " + cf[:len(cf)-1] + "X" // the second has a wrong check letter
		type code struct {
			kind, text string
			canonical  bool
		}
		kinds := func(asked ...string) (out []code) {
			for _, f := range c.ask(t, []string{text}, asked, italian())[0].Findings {
				out = append(out, code{f.Kind, cut(text, f.Start, f.End), f.Canonical != ""})
			}
			return out
		}
		if got := kinds("tax_code"); !slices.Equal(got, []code{{"tax_code", cf, true}}) {
			t.Errorf("tax_code: %v", got)
		}
		if got := kinds("id_code"); len(got) == 0 || got[0] != (code{"id_code", cf, true}) {
			t.Errorf("id_code: %v", got)
		}
		got := kinds("id_code", "tax_code")
		if len(got) == 0 || got[0] != (code{"tax_code", cf, true}) {
			t.Fatalf("both: %v", got)
		}
		for _, x := range got[1:] {
			if x.kind != "id_code" || x.canonical {
				t.Errorf("both: %v", x)
			}
		}
	})
	t.Run("one value has one canonical form", func(t *testing.T) {
		for _, x := range []struct {
			kind string
			ways []string
		}{
			{"phone", []string{"342 000 1234", "+39 342 0001234", "0039 342.000.1234"}},
			{"bank_account", []string{iban, "IT60 X054 2811 1010 0000 0123 456"}},
			{"tax_code", []string{cf, strings.ToLower(cf), "RSSMRA 85T10 A562S"}},
			{"card", []string{"4111111111111111", "4111-1111-1111-1111"}},
			{"email", []string{"Mario.Bianchi@Example.com", "mario.bianchi@example.com"}},
		} {
			got := map[string]bool{}
			for _, way := range x.ways {
				for _, f := range c.ask(t, []string{"eccolo: " + way + " grazie"}, []string{x.kind}, italian())[0].Findings {
					got[f.Canonical] = true
				}
			}
			if len(got) != 1 || got[""] {
				t.Errorf("%s: %d forms, one of them empty: %v", x.kind, len(got), got[""])
			}
		}
	})
	t.Run("a phone with no country", func(t *testing.T) {
		text := "chiama +39 342 000 1234"
		r := c.ask(t, []string{text}, []string{"phone"}, nil)[0]
		if len(r.Findings) != 1 || cut(text, r.Findings[0].Start, r.Findings[0].End) != "+39 342 000 1234" ||
			r.Findings[0].Canonical != "+393420001234" {
			t.Errorf("%+v", r.Findings)
		}
	})
	t.Run("a phone with an extension has no canonical form", func(t *testing.T) {
		const text = "chiama +1 650-253-0000 ext. 111 oppure +1 650-253-0000 ext. 222"
		r := c.ask(t, []string{text}, []string{"phone"}, italian())[0]
		if got, want := shown(text, r), []found{{"+1 650-253-0000 ext. 111", "phone"}, {"+1 650-253-0000 ext. 222", "phone"}}; !slices.Equal(got, want) {
			t.Fatalf("%v, want %v", got, want)
		}
		for _, f := range r.Findings {
			if f.Canonical != "" {
				t.Errorf("canonical %q", f.Canonical)
			}
		}
	})
	t.Run("a dotted word is not cut", func(t *testing.T) {
		for _, text := range []string{"Ho parlato con giulia.romano ieri", "Anna.Bianchi ha scritto", "L'utente paolo.esposito non entra",
			"Vedi https://giulia.romano", "Vedi api.internalsecretkey, grazie"} {
			for _, kinds := range [][]string{{"url"}, {"person", "url"}, every} {
				for _, f := range shown(text, c.ask(t, []string{text}, kinds, italian())[0]) {
					_, after, _ := strings.Cut(text, f.Text)
					if next, _ := utf8.DecodeRuneInString(after); unicode.IsLetter(next) {
						t.Errorf("%q: a %s ends inside a word, %q", text, f.Kind, f.Text)
					}
				}
			}
		}
		for _, url := range []string{"example.community", "www.example.com", "https://example.com/a"} {
			text := "Il sito è " + url + " da ieri"
			if got := shown(text, c.ask(t, []string{text}, []string{"url"}, italian())[0]); !slices.Equal(got, []found{{url, "url"}}) {
				t.Errorf("%q: %v", text, got)
			}
		}
	})
	t.Run("a name of words of one character", func(t *testing.T) {
		for _, text := range []string{"Il signor 王 伟 ha firmato il contratto", "La dottoressa 李 娜 ha firmato"} {
			var got []string
			for _, f := range c.ask(t, []string{text}, []string{"person"}, italian())[0].Findings {
				for _, p := range f.Parts {
					if word := cut(text, p.Start, p.End); p.Role != "title" && len([]rune(word)) == 1 {
						got = append(got, word)
					}
				}
			}
			if len(got) != 2 {
				t.Errorf("%q: the words %v are in the name", text, got)
			}
		}
	})
	t.Run("positions are code points", func(t *testing.T) {
		before := "😀🇮🇹 e\u0301 " + norm.NFD.String("perché così ") + "👩‍👩‍👧 "
		text := before + "mail lucia.ferrari@example.com, cf " + cf + ", sono Nicolo\u0300 Ferrari"
		got := shown(text, c.ask(t, []string{text}, []string{"email", "tax_code", "person"}, italian())[0])
		for _, want := range []found{{"lucia.ferrari@example.com", "email"}, {cf, "tax_code"}, {"Nicolo\u0300 Ferrari", "person"}} {
			if !slices.Contains(got, want) {
				t.Errorf("%v is not in %v", want, got)
			}
		}
	})
	t.Run("texts share nothing", func(t *testing.T) {
		var alone []result
		for _, text := range examples {
			alone = append(alone, c.ask(t, []string{text}, every, italian())[0])
		}
		if got := c.ask(t, examples, every, italian()); string(marshal(t, got)) != string(marshal(t, alone)) {
			t.Errorf("together:\n%s\nalone:\n%s", marshal(t, got), marshal(t, alone))
		}
	})
	t.Run("a long text has no edges", func(t *testing.T) {
		// Values all along a text of many parts, found and judged wherever they fall.
		line := "Lucia Ferrari ha scritto da lucia.ferrari@example.com e ha chiamato dal 342 000 1234 per la riunione del reparto. "
		text := strings.Repeat(line, 80)
		var candidates []candidate
		for n := range 80 {
			a := n * len([]rune(line))
			candidates = append(candidates, candidate{a, a + 5, "known"})
		}
		r := c.ask(t, []string{text}, []string{"person", "email", "phone"}, italian(fields{"candidates": [][]candidate{candidates}}))[0]
		count := map[found]int{}
		for _, f := range shown(text, r) {
			count[f]++
		}
		for _, want := range []found{{"Lucia Ferrari", "person"}, {"lucia.ferrari@example.com", "email"}, {"342 000 1234", "phone"}} {
			if count[want] != 80 {
				t.Errorf("%v: %d of 80", want, count[want])
			}
		}
		if len(r.Findings) != 240 || r.Verdicts == nil || !slices.Equal(*r.Verdicts, slices.Repeat([]string{"name"}, 80)) {
			t.Errorf("%d findings", len(r.Findings))
		}
	})
}

// TestT2729Verdicts is T-2729: the words the caller points at.
func TestT2729Verdicts(t *testing.T) {
	c := start(t, startOptions{})
	every := c.info(t).kindsOf("IT")

	t.Run("verdicts are there when candidates are", func(t *testing.T) {
		if r := c.ask(t, []string{"Mario"}, []string{"person"}, italian())[0]; r.Verdicts != nil {
			t.Error("verdicts without candidates")
		}
		r := c.ask(t, []string{"Mario"}, []string{"person"}, italian(fields{"candidates": [][]candidate{{}}}))[0]
		if r.Verdicts == nil || len(*r.Verdicts) != 0 {
			t.Error("no empty verdicts")
		}
	})
	t.Run("a known word is a name unless there is evidence against", func(t *testing.T) {
		for _, x := range [][3]string{
			{"Domani viene Rosa Conti a firmare", "Rosa", "name"},
			{"zorvan ok", "zorvan", "name"}, // a word that says nothing
			{"Il codice della riunione è di 12 cifre e la porta si apre con la chiave", "chiave", "not_a_name"},
		} {
			if got, _ := c.verdict(t, x[0], x[1], "known", "person"); got != x[2] {
				t.Errorf("%q: %s, want %s", x[1], got, x[2])
			}
		}
	})
	t.Run("a similar word is a name written wrong only with evidence", func(t *testing.T) {
		for _, x := range [][3]string{
			{"Buongiorno, sono Giovvanni Conti e abito a Roma", "Giovvanni", "misspelled"},
			{"Buongiorno, sono Giovanna Conti e abito a Roma", "Giovanna", "name"}, // another name
			{"La riunione è spostata al 12 marzo alle 10", "marzo", "not_a_name"},
		} {
			if got, _ := c.verdict(t, x[0], x[1], "similar", "person"); got != x[2] {
				t.Errorf("%q: %s, want %s", x[1], got, x[2])
			}
		}
	})
	t.Run("similar words need a language", func(t *testing.T) {
		more := fields{"candidates": [][]candidate{{{0, 5, "similar"}}}}
		if e := c.refused(t, 400, []string{"Marco viene"}, []string{"person"}, more); e.Code != "similar_unavailable" {
			t.Errorf("%+v", e)
		}
	})
	t.Run("candidates are judged when no person is asked", func(t *testing.T) {
		got, findings := c.verdict(t, "Domani viene Rosa Conti a firmare", "Rosa", "known", "phone")
		if got != "name" || len(findings) != 0 {
			t.Errorf("%s with %d findings", got, len(findings))
		}
	})
	t.Run("nothing but the person stays on a name", func(t *testing.T) {
		for _, x := range [][2]string{{"Il signor Molfetta arriva domani", "Molfetta"}, {"Domani viene Rosa Conti a firmare", "Rosa Conti"},
			{"Ho visto Milano ieri", "Milano"}, {"Firenze Conti ha chiamato", "Firenze"}} {
			got, findings := c.verdict(t, x[0], x[1], "known", every...)
			a, b := at(t, x[0], x[1])
			for _, f := range findings {
				if got != "not_a_name" && f.Start < b && a < f.End && f.Kind != "person" {
					t.Errorf("%q: %s and a %s on it", x[1], got, f.Kind)
				}
			}
		}
	})
	t.Run("a known word inside a longer value", func(t *testing.T) {
		text := "Abito in via Rosa 3, 20121 Milano"
		got, findings := c.verdict(t, text, "Rosa", "known", "person", "address")
		if want := []found{{"via Rosa 3, 20121 Milano", "address"}}; got != "not_a_name" || !slices.Equal(shown(text, result{Findings: findings}), want) {
			t.Errorf("%s %v", got, shown(text, result{Findings: findings}))
		}
		text = "scrivi a rosa.conti@example.com"
		got, findings = c.verdict(t, text, "rosa", "known", "email")
		if want := []found{{"rosa.conti@example.com", "email"}}; got != "not_a_name" || !slices.Equal(shown(text, result{Findings: findings}), want) {
			t.Errorf("%s %v", got, shown(text, result{Findings: findings}))
		}
	})
}

package detect_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// TestWords: what belongs to one name word is not divided, and a value is found in its own leaf of a document.
func TestWords(t *testing.T) {
	// Particles, apostrophes and hyphens do not divide what the rules found.
	one(t, "an apostrophe", "all", newVault(), "il sig. D'Angelo", []marked{person("D'Angelo")}, name("D'Angelo"))
	one(t, "a hyphen, one half marked", "all", newVault(), "c'è Rossi-Zzyzxq qui", []marked{person("Rossi")}, name("Rossi-Zzyzxq"))
	one(t, "two addresses cut apart by words", "all", newVault(), "via Roma 1 oppure via Milano 2",
		[]marked{street("via Roma 1"), street("via Milano 2")}, address("via Roma 1"), address("via Milano 2"))

	// A known e-mail in a document without spaces is found: each string is read on its own.
	one(t, "a minified document", "known", holding(key("email", "mario@example.com")),
		`{"a":"mario@example.com","b":"x"}`, nil, want{part: "mario@example.com", kind: "email"})
	// A number that holds a known value is taken whole.
	one(t, "a number with decimals", "known", holding(other("CODE", "12")), `[12.5]`, nil,
		want{part: "12.5", kind: "other", label: "CODE", asNumber: true})
	// Of two known values that overlap, the longer keeps its span and the rest of the other is replaced too.
	one(t, "two known values", "known", holding(other("AAA", "uno due"), other("BBB", "due tre quattro")),
		"cod uno due tre quattro.", nil,
		want{part: "uno", kind: "other", label: "AAA", remainder: true}, want{part: "due tre quattro", kind: "other", label: "BBB"})
}

// TestKinds: each kind that is found by its key, and every kind of an exact scope, found by its characters.
func TestKinds(t *testing.T) {
	v := holding(key("tax_code", "RSSMRA80A01H501U"), key("card", "4111111111111111"), key("vat", "IT01234567890"))
	one(t, "identifiers", "known", v, "cf rssmra80a01h501u carta 4111 1111 1111 1111 iva IT 01234567890", nil,
		want{part: "rssmra80a01h501u", kind: "tax_code"}, want{part: "4111 1111 1111 1111", kind: "card"},
		want{part: "IT 01234567890", kind: "vat"})
	e := holding(key("name", "Mario"), key("phone", "333 123 4567"), key("address", "Via Roma, 12"))
	e.state.Options.Restore = canon.Exact
	one(t, "exact", "known", e, "Mario, mario, 333 123 4567, 3331234567, Via Roma, 12 e via Roma 12", nil,
		name("Mario"), want{part: "333 123 4567", kind: "phone"}, address("Via Roma, 12"))
}

// TestLeavesNothing: in a document within a document, with characters of several bytes, protecting replaces every
// value whole and restoring gives the text back.
func TestLeavesNothing(t *testing.T) {
	v := newVault()
	plan, _, err := v.state.Register([]scope.Person{{
		ID: "c1", Names: []scope.Name{{Text: "Nicol\u00f2 D'Angelo"}}, Phones: []string{"3331234567"},
		Emails: []string{"nico@example.com"}, Addresses: []string{"via Citt\u00e0 4"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	v.apply(plan)
	const text = `{"é€𝄞":"però Nicolò D’Angelo, nico@example.com 😀","in":"{\"tel\":3331234567,\"via\":\"è in via Città 4 ✓\"}"}`
	p := &detect.Pipeline{Lists: names.Load()}
	vs := views(t, text)
	got := found(t, p, "known", v, vs)
	repl, plan, _, err := v.state.Protect([]scope.Text{{View: vs[0]}}, got)
	if err != nil {
		t.Fatal(err)
	}
	v.apply(plan)
	out, err := vs[0].Rewrite(repl[0])
	if err != nil {
		t.Fatal(err)
	}
	for i, value := range []string{"Nicol", "Angelo", "nico", "example", "333", "Citt\u00e0 4"} {
		if strings.Contains(out, value) {
			t.Errorf("value %d is left in the text", i)
		}
	}
	back := views(t, out)
	r, _ := scope.Restore(back, v.shown, near)
	restored, err := back[0].Rewrite(r[0])
	// The apostrophe comes back in its one form.
	if err != nil || restored != strings.ReplaceAll(text, "\u2019", "'") {
		t.Errorf("the text does not restore: %v, %d bytes", err, len(restored))
	}
}

// BenchmarkFind looks for a scope of 4,000 values in texts of growing length: the time a byte stays the same.
func BenchmarkFind(b *testing.B) {
	var values []value
	for i := range 1000 {
		values = append(values, key("name", fmt.Sprintf("nome%c%c%c", 'a'+i%26, 'a'+i/26%26, 'a'+i/676)),
			key("phone", fmt.Sprintf("333%07d", i)), key("address", fmt.Sprintf("via roma %d", i)),
			other("CODE", fmt.Sprintf("X-%d", i)))
	}
	v := holding(values...)
	known := v.state.Known()
	p := &detect.Pipeline{Lists: names.Load()}
	const line = "Il sig. Mario Rossi abita in via Roma 12, tel 333 0000012, pratica X-7 <NAME_1> però 😀.\n"
	for _, lines := range []int{100, 1000, 10000} {
		text := strings.Repeat(line, lines)
		vs := views(b, text)
		b.Run(fmt.Sprintf("bytes=%d", len(text)), func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			b.ReportAllocs()
			for b.Loop() {
				p.Find(vs, detect.Spans{}, scan(b, p, vs, policy.Baseline()), known, near)
			}
		})
	}
}

// BenchmarkScanFind is what a call pays for its texts under a policy with six kinds, without and with expressions
// and terms of the tenant.
func BenchmarkScanFind(b *testing.B) {
	kinds := []canon.Kind{canon.Email, canon.Phone, canon.TaxCode, canon.IBAN, canon.Card, canon.VAT}
	plain := policy.Policy{Kinds: kinds}
	full := policy.Policy{Kinds: kinds}
	for i := range 20 {
		full.Content.Patterns = append(full.Content.Patterns,
			policy.Pattern{Label: "CODE", Expression: fmt.Sprintf(`PR%02d-[0-9]{4}`, i)})
	}
	terms := policy.Terms{Label: "CLIENT"}
	for i := range 2000 {
		terms.Values = append(terms.Values, fmt.Sprintf("Cliente %c%c%c Società", 'a'+i%26, 'a'+i/26%26, 'a'+i/676))
	}
	full.Content.Terms = []policy.Terms{terms}

	v := holding(key("name", "mario"), key("phone", "3330000012"), key("email", "mario@example.com"))
	known := v.state.Known()
	p := &detect.Pipeline{Lists: names.Load()}
	const line = "Il sig. Mario Rossi scrive a mario@example.com, tel 333 0000012, però la pratica PR07-1234 è aperta. "
	for _, c := range []struct {
		name string
		p    policy.Policy
	}{{"six-kinds", plain}, {"expressions-terms", full}} {
		rules, err := policy.Compile(&c.p)
		if err != nil {
			b.Fatal(err)
		}
		for _, characters := range []int{200, 20000} {
			text := string([]rune(strings.Repeat(line, characters/100+1))[:characters])
			vs := views(b, text)
			b.Run(fmt.Sprintf("%s/characters=%d", c.name, characters), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					p.Find(vs, detect.Spans{}, scan(b, p, vs, rules), known, near)
				}
			})
		}
	}
}

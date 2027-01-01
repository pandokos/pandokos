package detect_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// fuzzKnown are the values a scope may hold in FuzzFind, as they are registered: a bit of an argument chooses each.
var fuzzKnown = []struct {
	kind  scope.Kind
	label string
	value string
}{
	{scope.KindName, "", "Zzyzx"},
	{scope.KindName, "", "Qw\u00ebrtj\u00f2"},
	{scope.KindEmail, "", "zed.quokka@example.org"},
	{scope.KindPhone, "", "+39 347 765 4321"},
	{scope.KindBankAccount, "", "IT60 X054 2811 1010 0000 0123 456"},
	{scope.KindAddress, "", "via delle Zzyzx, 12"},
	{scope.KindOther, "TICKET", "PR-998877"},
	{scope.KindOther, "PROJECT", "\u5317\u6597 zefiro"},
}

// answering is a recognizer in memory. For each text it gives the findings that marks describe, three bytes each:
// the gap from the one before, the length, and the kind, whether a rule verified it and the verdicts. It keeps what
// it said of each text.
type answering struct {
	marks []byte
	said  map[string][]recognizer.Finding
}

func (a *answering) Ask(_ context.Context, q recognizer.Question, _ ...recognizer.AskOption) (recognizer.Answer, error) {
	answer := recognizer.Answer{Digest: digest, Results: make([]recognizer.Result, len(q.Texts))}
	kinds := []string{"person", "address", "secret", "person", "phone", "url", "person", "email"}
	for i, text := range q.Texts {
		r := &answer.Results[i]
		rune0 := func(at int) int { // the first boundary of a character from at on
			for at < len(text) && !utf8.RuneStart(text[at]) {
				at++
			}
			return min(at, len(text))
		}
		at := 0
		for n := 0; n+2 < len(a.marks) && len(r.Findings) < 100; n += 3 {
			start := rune0(at + int(a.marks[n]%32))
			length := 1 + int(a.marks[n+1]%64)
			if a.marks[n+1]&0x80 != 0 {
				length *= 20 // longer than a value may be
			}
			end := rune0(start + length)
			if start >= end {
				break
			}
			at = end
			kind := kinds[a.marks[n+2]&7]
			if !slices.Contains(q.Kinds, kind) {
				continue
			}
			f := recognizer.Finding{Start: start, End: end, Kind: kind}
			if a.marks[n+2]&8 != 0 {
				f.Canonical = "zz " + strings.Repeat("9", int(a.marks[n+2]>>4))
			}
			if kind == "person" {
				cut := rune0(start + (end-start)/2)
				roles := []recognizer.Role{recognizer.Given, recognizer.Family, recognizer.Name, recognizer.Title}
				f.Parts = []recognizer.Part{{Start: start, End: cut, Role: roles[a.marks[n+2]>>4&3]},
					{Start: cut, End: end, Role: recognizer.Name}}
				if cut == start {
					f.Parts = f.Parts[1:]
				}
			}
			r.Findings = append(r.Findings, f)
		}
		if a.said != nil && a.said[text] == nil {
			a.said[text] = r.Findings
		}
		if i < len(q.Candidates) {
			for n := range q.Candidates[i] {
				v := recognizer.VerdictName
				if len(a.marks) > 0 && a.marks[n%len(a.marks)]&1 != 0 {
					v = recognizer.VerdictNotAName
				}
				r.Verdicts = append(r.Verdicts, v)
			}
		}
	}
	return answer, nil
}

// fuzzKey is the key of a value as a scope of that mode holds it.
func fuzzKey(mode canon.Mode, value string, asWritten bool) string {
	switch {
	case mode == canon.Exact:
		return value
	case asWritten:
		return canon.Written(value)
	}
	return canon.Form(value)
}

// FuzzFind holds, for any text, any known values of a set and any answer of the recognizer: each finding lies inside
// the view that is returned, begins and ends on character boundaries, comes after the one before and overlaps none; a
// known value that is no name word and that the view holds as it was registered, set apart from its neighbours, is
// found; what the recognizer found in a text that is read as it stands is replaced, but for titles and what is in no
// word of a person; and a text protected in a scope that keeps names exact is the text again when restored.
func FuzzFind(f *testing.F) {
	marks := []byte{0, 5, 0x3c, 1, 40, 0x3d, 2, 3, 0x02, 0, 63, 0x3c}
	for _, text := range []string{
		"", "a", "call Zzyzx Qwërtjò at +39 347 765 4321 or zed.quokka@example.org",
		`ri\nZzyzx \u005aZzyzx c:\users\zzyzx \\nQwërtjò \ud800 \u00`,
		`{"who":"Zzyzx","n":393477654321,"note":"{\"iban\":\"IT60X0542811101000000123456\"}","e":"a\/b\tc"}`,
		`[1,"via delle Zzyzx, 12",{"PR-998877":"PR-998877"}]`,
		"<NAME_1> <PERSON_1:NAME_2 SURNAME_3> NAME_4 \\u003cEMAIL_1\\u003e <NAME",
		"Zzyzx\u0301 e\u0301' d'Zzyzx O\u2019Qwërtjò-Zzyzx 北斗 zefiro北斗\xf0\x9f\x98\x80",
		"Sig. Rossi abita in via Roma 12, CF RSSMRA80A01H501U, carta 4111 1111 1111 1111",
		strings.Repeat("Zzyzx a@b.co 3471234567 ", 300),
		strings.Repeat(`\\n`, 500) + "Qwërtjò" + strings.Repeat("é", 2000),
	} {
		f.Add(text, uint16(0xffff), uint8(0), uint16(0), marks)
		f.Add(text, uint16(0x00ff), uint8(3), uint16(7), []byte{})
		f.Add(text, uint16(0x01a5), uint8(9), uint16(30), []byte{0, 63, 0x3c, 0, 63, 0x80})
	}
	all := append(slices.Clone(sixKinds), named...)
	rules := ruled(f, all, custom("PRACTICE", "PR-[0-9]{6}", "PAIR", "[0-9]{2}.[A-Z]{1,9}"),
		terms("PRODUCT", "nord via", "C++"))

	f.Fuzz(func(t *testing.T, text string, chosen uint16, planted uint8, at uint16, marks []byte) {
		if len(text) > 1<<14 || len(marks) > 600 || !utf8.ValidString(text) {
			return
		}
		mode := canon.Normalized
		if chosen&0x8000 != 0 {
			mode = canon.Exact
		}
		known := scope.Known{Mode: mode}
		var registered []string
		for i, v := range fuzzKnown {
			if chosen&(1<<i) == 0 {
				continue
			}
			registered = append(registered, v.value)
			if v.kind == scope.KindName {
				known.Names = append(known.Names, fuzzKey(mode, v.value, false))
				continue
			}
			ref := scope.Ref{Kind: v.kind, Label: v.label, Number: i + 1}
			// An e-mail address is kept as written.
			kept := v.kind == scope.KindEmail
			known.Values = append(known.Values, scope.KnownValue{Ref: ref, Key: fuzzKey(mode, v.value, kept), AsWritten: kept})
		}
		slices.Sort(known.Names)
		// One value is written into the text, at a place the input chooses.
		if planted&0x80 == 0 {
			i := int(at) % (len(text) + 1)
			for i > 0 && i < len(text) && !utf8.RuneStart(text[i]) {
				i--
			}
			text = text[:i] + "; " + fuzzKnown[int(planted)%len(fuzzKnown)].value + " ; " + text[i:]
		}
		view, err := jsontext.Decode(text, true)
		if err != nil {
			return
		}
		said := &answering{marks: marks, said: map[string][]recognizer.Finding{}}
		p := &detect.Pipeline{Recognizer: said}
		spans, err := p.Recognize(context.Background(), "all", []jsontext.View{view},
			detect.Request{Kinds: rules.Kinds, Known: known})
		if err != nil {
			t.Fatal(err)
		}
		scanned, err := p.Scan([]jsontext.View{view}, rules)
		if err != nil {
			return
		}
		out, read, _ := p.Find([]jsontext.View{view}, spans, scanned, known, near)
		if len(out) != 1 || len(read) != 1 {
			t.Fatalf("%d lists and %d views for one text", len(out), len(read))
		}
		whole := read[0].Text()
		boundary := func(i int) bool { return i == len(whole) || utf8.RuneStart(whole[i]) }
		covered := make([]bool, len(whole))
		end := 0
		for _, x := range out[0] {
			if x.Start < end || x.End <= x.Start || x.End > len(whole) {
				t.Fatalf("a finding from %d to %d after one that ends at %d, of %d bytes", x.Start, x.End, end, len(whole))
			}
			if !boundary(x.Start) || !boundary(x.End) {
				t.Fatalf("a finding from %d to %d cuts a character", x.Start, x.End)
			}
			end = x.End
			for i := x.Start; i < x.End; i++ {
				covered[i] = true
			}
		}
		// In a document only the strings are read: a key is not.
		regions := [][2]int{{0, len(whole)}}
		if leaves := read[0].Leaves(); len(leaves) > 0 {
			regions = regions[:0]
			for _, l := range leaves {
				if !l.Number {
					regions = append(regions, [2]int{l.Start, l.End})
				}
			}
		}
		// What a rule left, and what is read twice, are apart: a text with no backslash that is no document.
		asItStands := !strings.ContainsRune(text, '\\') && len(view.Leaves()) == 0
		if asItStands {
			for _, x := range said.said[text] {
				spans := [][2]int{{x.Start, x.End}}
				if x.Kind == "person" {
					spans = spans[:0]
					for _, w := range x.Parts {
						if w.Role != recognizer.Title {
							spans = append(spans, [2]int{w.Start, w.End})
						}
					}
				}
				for _, s := range spans {
					for i, c := range text[s[0]:s[1]] {
						must := unicode.IsLetter(c) || unicode.IsDigit(c) || x.Kind == "secret" && !unicode.IsSpace(c)
						if must && !covered[s[0]+i] {
							t.Fatalf("a byte at %d of what was found, from %d to %d, is not replaced", s[0]+i, s[0], s[1])
						}
					}
				}
			}
		}
		if asItStands && mode == canon.Exact && len(registered) == 0 {
			restores(t, read[0], out[0])
		}
		for _, value := range registered {
			if value == "Zzyzx" || value == "Qw\u00ebrtj\u00f2" {
				continue // a verdict leaves a name word
			}
			apart := "; " + value + " ;"
			for _, r := range regions {
				for from := r[0]; ; {
					i := strings.Index(whole[from:r[1]], apart)
					if i < 0 {
						break
					}
					start := from + i + 2
					for n, c := range value {
						if (unicode.IsLetter(c) || unicode.IsDigit(c)) && !covered[start+n] {
							t.Fatalf("byte %d of a known value of %d bytes, at %d, is not found", n, len(value), start)
						}
					}
					from = start
				}
			}
		}
	})
}

// restores protects a view in an empty scope that keeps names exact, and compares the text restored with it.
func restores(t *testing.T, view jsontext.View, found []scope.Found) {
	t.Helper()
	v := newVault()
	v.state.Options.Restore = canon.Exact
	repl, plan, _, err := v.state.Protect([]scope.Text{{View: view}}, [][]scope.Found{found})
	var refused *scope.Error
	if errors.As(err, &refused) && refused.Code != "internal" {
		return // over a limit: nothing is protected and nothing is sent
	}
	if err != nil {
		t.Fatalf("Protect: %v", err)
	}
	v.apply(plan)
	out, err := view.Rewrite(repl[0])
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	back := jsontext.Literal(out)
	r, _ := scope.Restore([]jsontext.View{back}, v.shown, near)
	if restored, err := back.Rewrite(r[0]); err != nil || restored != view.Source() {
		t.Fatalf("a text of %d bytes restores as one of %d: %v", len(view.Source()), len(restored), err)
	}
}

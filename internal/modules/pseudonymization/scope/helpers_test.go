package scope_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// The invented people of the model of the experiments: some share a word, some words are ordinary words, some are
// one slip apart.
var (
	people = [][2]string{
		{"Mario", "Rossi"}, {"Mario", "Bianchi"}, {"Rosa", "Costa"}, {"Enrico", "De Luca"}, {"Elisabetta", "Rossi"},
		{"Marco", "Rossin"}, {"Nicol\u00f2", "D'Angelo"}, {"Mario", "Rossin"},
	}
	listedFirst = []string{"mario", "marco", "maria", "enrico", "elisabetta", "rosa", "luca", "nicol\u00f2", "nicolo"}
	listedLast  = []string{"rossi", "costa", "bianchi", "de luca", "d'angelo"}
	unlisted    = []string{"rossin", "enrcio", "maro", "bianchii", "betta"}
	ordinary    = []string{"rosa", "costa", "rossi", "bianchi"}
)

var unaccent = strings.NewReplacer("\u00e0", "a", "\u00e8", "e", "\u00e9", "e", "\u00ec", "i", "\u00f2", "o", "\u00f9", "u")

// tidy is the key of a name word as this test computes it: lower case, one apostrophe, no space after it.
func tidy(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(s), "\u2019", "'"), "' ", "'")
}

// fold is tidy without accents.
func fold(s string) string { return unaccent.Replace(tidy(s)) }

var (
	rePiece = regexp.MustCompile(`(?i)(?:de |d['\x{2019}] ?)?\p{L}+`)
	// reLike is what the stand-in of detection takes as token-shaped or a near miss.
	reLike = regexp.MustCompile(`(?i)<(?:PERSONA|PERSON|COGNOME|SURNAME|NOME|NAME|TESTO|TEXT|BADGE)[ _:]?\d[^<>]{0,100}>`)
)

func near(label string) bool {
	switch label {
	case "PERSON", "NAME", "SURNAME", "ADDRESS", "EMAIL", "PHONE", "TAXCODE", "IBAN", "CARD", "VAT", "TEXT",
		"PERSONA", "NOME", "COGNOME", "INDIRIZZO", "TELEFONO", "CODICEFISCALE", "CARTA", "PARTITAIVA", "TESTO", "BADGE":
		return true
	}
	return false
}

// spot is a finding of the stand-in of detection, in bytes. run numbers the runs of name words of a text from 1;
// it is 0 for what is no name word.
type spot struct {
	start, end     int
	kind, label    string
	run            int
	asNumber, part bool
	family         bool
}

// box is one scope as the store holds it: the state, and the text to restore of each entry, kept from the plans.
type box struct {
	t     testing.TB
	s     *scope.State
	shown map[scope.Ref]scope.Shown
	words map[scope.Ref]string // the keys of the name words
	more  []string             // words the stand-in of detection knows besides the invented people
}

func newBox(t testing.TB, o scope.Options) *box {
	return &box{t: t, s: &scope.State{Options: o}, shown: map[scope.Ref]scope.Shown{}, words: map[scope.Ref]string{}}
}

func (b *box) apply(p scope.Plan) {
	b.s.Apply(p)
	for _, e := range p.Entries {
		ref := scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}
		b.shown[ref] = scope.Shown{Text: e.Shown, AsNumber: e.AsNumber}
		if e.Kind == "name" {
			b.words[ref] = e.Key
		}
	}
	for _, ref := range p.Deleted.Entries {
		delete(b.shown, ref)
		delete(b.words, ref)
	}
}

// detect stands for the stages of detection, as in the model: the token-shaped parts, and the words of the invented
// people and of the scope; an ordinary word needs a capital inside the text or another name word beside it.
func (b *box) detect(text string) (out []spot) {
	known := map[string]bool{}
	for _, list := range [][]string{listedFirst, unlisted, b.more, {"rossi", "costa", "bianchi", "de luca", "d'angelo"}} {
		for _, w := range list {
			known[fold(w)] = true
		}
	}
	for _, key := range b.words {
		known[fold(key)] = true
	}
	run := 0
	segment := func(from, to int) {
		s := text[from:to]
		var found [][]int
		for _, m := range rePiece.FindAllStringIndex(s, -1) {
			if known[fold(s[m[0]:m[1]])] {
				found = append(found, m)
			}
		}
		last := -1 // the end of the word kept before
		for i, m := range found {
			w := s[m[0]:m[1]]
			beside := i > 0 && s[found[i-1][1]:m[0]] == " " || i+1 < len(found) && s[m[1]:found[i+1][0]] == " "
			first, _ := utf8.DecodeRuneInString(w)
			if slices.Contains(ordinary, fold(w)) && (!unicode.IsUpper(first) || m[0] == 0) && !beside {
				continue
			}
			if last < 0 || s[last:m[0]] != " " {
				run++
			}
			last = m[1]
			out = append(out, spot{start: from + m[0], end: from + m[1], kind: "name", run: run, family: slices.Contains(listedLast, fold(w))})
		}
	}
	at := 0
	for _, m := range reLike.FindAllStringIndex(text, -1) {
		segment(at, m[0])
		out = append(out, spot{start: m[0], end: m[1], kind: "text"})
		at = m[1]
	}
	segment(at, len(text))
	return out
}

// input is one text of a call with its findings. The texts have no escapes: a view is its source.
type input struct {
	text      string
	protected bool
	spots     []spot
}

type answer struct {
	out  []string
	plan scope.Plan
	rep  scope.ProtectReport
	err  error
}

// protect gives the findings their tokens and, unless the call is refused, makes its change.
func (b *box) protect(in ...input) answer {
	b.t.Helper()
	var texts []scope.Text
	var found [][]scope.Found
	for _, x := range in {
		v, err := jsontext.Decode(x.text, true)
		if err != nil {
			b.t.Fatalf("Decode: %v", err)
		}
		texts = append(texts, scope.Text{View: v, Protected: x.protected})
		var f []scope.Found
		for _, s := range x.spots {
			f = append(f, scope.Found{
				Start: s.start, End: s.end, Kind: scope.Kind(s.kind), Label: s.label, Written: x.text[s.start:s.end],
				AsNumber: s.asNumber, Part: s.part, NameRun: s.run, Family: s.family,
			})
		}
		found = append(found, f)
	}
	repl, plan, rep, err := b.s.Protect(texts, found)
	a := answer{plan: plan, rep: rep, err: err}
	if err != nil {
		return a
	}
	if len(repl) != len(in) {
		b.t.Fatalf("Protect: replacements for %d texts of %d", len(repl), len(in))
	}
	for i := range in {
		out, err := texts[i].View.Rewrite(repl[i])
		if err != nil {
			b.t.Fatalf("Rewrite: %v", err)
		}
		a.out = append(a.out, out)
	}
	b.apply(plan)
	return a
}

// say protects one text with what the stand-in finds in it, and gives the text with tokens.
func (b *box) say(text string) string {
	b.t.Helper()
	a := b.protect(input{text: text, spots: b.detect(text)})
	if a.err != nil {
		b.t.Fatalf("Protect of %d bytes: %v", len(text), a.err)
	}
	return a.out[0]
}

// restore puts back the values of a text, as a restoration does: the tokens are read, their entries fetched, the
// text written.
func (b *box) restore(text string) (string, scope.RestoreReport) {
	b.t.Helper()
	v, err := jsontext.Decode(text, false)
	if err != nil {
		b.t.Fatalf("Decode: %v", err)
	}
	views := []jsontext.View{v}
	refs, _ := scope.Refs(views, near)
	fetched := map[scope.Ref]scope.Shown{}
	for _, ref := range refs {
		if s, ok := b.shown[ref]; ok {
			fetched[ref] = s
		}
	}
	repl, rep := scope.Restore(views, fetched, near)
	if len(repl) != 1 {
		b.t.Fatalf("Restore: replacements for %d texts of 1", len(repl))
	}
	out, err := v.Rewrite(repl[0])
	if err != nil {
		b.t.Fatalf("Rewrite: %v", err)
	}
	return out, rep
}

func (b *box) register(p ...scope.Person) (scope.RegisterReport, error) {
	plan, rep, err := b.s.Register(p)
	if err == nil {
		b.apply(plan)
	}
	return rep, err
}

// named is a declared name of these words: one as a text, and two as the two parts, each kept whole.
func named(words []string) scope.Name {
	if len(words) > 1 {
		return scope.Name{Given: words[0], Family: strings.Join(words[1:], " ")}
	}
	return scope.Name{Text: words[0]}
}

// declareV07 declares a person whose names are stored word by word, in the order of each name, as v0.7 stored them:
// no declaration makes a name of three words any more.
func (b *box) declareV07(id string, forms [][]string) (scope.RegisterReport, error) {
	p := scope.Person{ID: id}
	for _, f := range forms {
		for _, w := range f {
			p.Names = append(p.Names, scope.Name{Text: w})
		}
	}
	rep, err := b.register(p)
	if err != nil {
		return rep, err
	}
	// The names of one word give way to the names as they are.
	var old, names scope.Plan
	for form, f := range forms {
		for position, w := range f {
			for ref, key := range b.words {
				if key == w || b.s.Options.Restore == canon.Normalized && key == tidy(w) {
					names.Links = append(names.Links, scope.Link{Person: id, Form: form + 1, Position: position, Ref: ref})
					break
				}
			}
		}
	}
	for form := range p.Names {
		old.Deleted.Links = append(old.Deleted.Links, scope.Link{Person: id, Form: form + 1})
	}
	b.apply(old)
	b.apply(names)
	return rep, nil
}

// declare registers one person, and gives its number.
func (b *box) declare(id string, fullNames ...string) int {
	b.t.Helper()
	p := scope.Person{ID: id}
	for _, n := range fullNames {
		p.Names = append(p.Names, named(strings.Fields(n)))
	}
	rep, err := b.register(p)
	if err != nil {
		b.t.Fatalf("Register: %v", err)
	}
	if len(rep.People) != 1 || rep.People[0].ID != id || rep.People[0].Number < 1 {
		b.t.Fatalf("Register: %d people in the answer, or no number", len(rep.People))
	}
	return rep.People[0].Number
}

func (b *box) remove(id ...string) int {
	plan, n := b.s.Remove(id)
	b.apply(plan)
	return n
}

func (b *box) erase(sel scope.Selector) scope.EraseReport {
	b.t.Helper()
	plan, rep, err := b.s.Erase(sel)
	if err != nil {
		b.t.Fatalf("Erase: %v", err)
	}
	b.apply(plan)
	return rep
}

var reToken = regexp.MustCompile(`<(?:(PERSONA|PERSON)_([1-9]\d{0,5}):)?((?:[A-Z]+_[1-9]\d{0,5})(?: [A-Z]+_[1-9]\d{0,5}){0,7})>`)

// series is the series a label of a word reads.
func series(label string) string {
	switch label {
	case "NAME", "SURNAME", "NOME", "COGNOME":
		return "name"
	case "TEXT", "TESTO":
		return "text"
	}
	return label
}

// tokenWords gives the labels and numbers of the words of a match of reToken.
func tokenWords(group string) (out [][2]string) {
	for _, w := range strings.Split(group, " ") {
		label, n, _ := strings.Cut(w, "_")
		out = append(out, [2]string{label, n})
	}
	return out
}

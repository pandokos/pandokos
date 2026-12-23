package scope_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// expect fails unless got is want. Tokens and positions may be printed, the text of a value may not.
func expect(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: tokens %v, %d bytes; want tokens %v, %d bytes", what, reToken.FindAllString(got, -1), len(got), reToken.FindAllString(want, -1), len(want))
	}
}

// single gives the number of the token of a text that is one token of one word.
func single(t *testing.T, out string) int {
	t.Helper()
	m := reToken.FindStringSubmatch(out)
	if m == nil || m[0] != out || m[1] != "" || strings.Contains(m[3], " ") {
		t.Fatalf("not one token of one word: %v in %d bytes", reToken.FindAllString(out, -1), len(out))
	}
	var n int
	if _, err := fmt.Sscanf(tokenWords(m[3])[0][1], "%d", &n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestProtectedTexts is T-1918: a text declared protected keeps the tokens the scope knows; the others and the near
// misses become TEXT tokens and are listed. A text is restored once.
func TestProtectedTexts(t *testing.T) {
	b := newBox(t, modelLists(t), scope.Options{})
	protected := func(text string) answer {
		t.Helper()
		a := b.protect(input{text: text, protected: true, spots: b.detect(text)})
		if a.err != nil {
			t.Fatal(a.err)
		}
		return a
	}
	expect(t, "a name", b.say("Mario"), "<NAME_1>")

	a := protected("<NAME_1> <NOME_1> <NAME_9> <name 1> <NAME_1>")
	expect(t, "known and unknown tokens", a.out[0], "<NAME_1> <NOME_1> <TEXT_1> <TEXT_2> <NAME_1>")
	if got := slices.Sorted(slices.Values(a.rep.Unknown)); !slices.Equal(got, []string{"<NAME_9>", "<name 1>"}) {
		t.Errorf("listed as unknown: %v", got)
	}
	// The rest of a protected text is analysed as any other.
	expect(t, "a protected text with a new name", protected("<NAME_1> e Luca").out[0], "<NAME_1> e <NAME_2>")

	// The same token-shaped text has the same token.
	a = protected("<NAME_9>")
	expect(t, "the same unknown token again", a.out[0], "<TEXT_1>")
	if len(a.plan.Entries) != 0 {
		t.Errorf("%d new entries for a text seen before", len(a.plan.Entries))
	}
	// Not declared protected, even a token of the scope is a value like another.
	expect(t, "a typed token", b.say("<NAME_1>"), "<TEXT_3>")

	// Restoring once gives the typed token back; restoring again is something else.
	once, rep := b.restore("<TEXT_3>")
	expect(t, "restored once", once, "<NAME_1>")
	if len(rep.Unknown) != 0 || rep.Restored == 0 {
		t.Errorf("a restoration of a known token: %d restored, %v unknown", rep.Restored, rep.Unknown)
	}
	if twice, _ := b.restore(once); twice == once {
		t.Error("restoring twice is restoring once: the typed token was not of the scope")
	}

	// What is not restored stays as written and is listed, each once; a near miss is listed apart.
	got, rep := b.restore("<NAME_1> <NAME_77> <NAME_77> <name 1> <PHONE_1>")
	expect(t, "unknown tokens", got, "Mario <NAME_77> <NAME_77> <name 1> <PHONE_1>")
	if u := slices.Sorted(slices.Values(rep.Unknown)); !slices.Equal(u, []string{"<NAME_77>", "<PHONE_1>"}) {
		t.Errorf("unknown: %v", u)
	}
	if !slices.Equal(rep.Near, []string{"<name 1>"}) {
		t.Errorf("near: %v", rep.Near)
	}

	// The token of another scope: the same label and number name another value there, and nothing here.
	other := newBox(t, modelLists(t), scope.Options{})
	expect(t, "another scope", other.say("Luca"), "<NAME_1>")
	got, rep = newBox(t, modelLists(t), scope.Options{}).restore("<NAME_1>")
	expect(t, "an empty scope", got, "<NAME_1>")
	if !slices.Equal(rep.Unknown, []string{"<NAME_1>"}) {
		t.Errorf("an empty scope: unknown %v", rep.Unknown)
	}
	got, _ = other.restore("<NAME_1> <NAME_2>")
	expect(t, "tokens of the first scope in the second", got, "Luca <NAME_2>")

	// Below the fourth level of documents a token is listed, not restored.
	deep := `<NAME_1>`
	for range 5 {
		deep = `{"p":"` + strings.ReplaceAll(strings.ReplaceAll(deep, `\`, `\\`), `"`, `\"`) + `"}`
	}
	got, rep = b.restore(deep)
	if got != deep || !slices.Equal(rep.Nested, []string{"<NAME_1>"}) {
		t.Errorf("a token five levels down: nested %v, changed %v", rep.Nested, got != deep)
	}
}

// TestSimilarWords is T-1920: a new word one slip from one word of the scope takes its token, only when each
// condition of the rule holds.
func TestSimilarWords(t *testing.T) {
	l := lists(t,
		[]string{"enrico", "marco", "mario", "maria", "luca", "jos\u00e9", "porta"},
		[]string{"bianchi", "ferrari"}, []string{"porto"})
	on := scope.Options{SimilarWords: true}
	words := []string{"enrico", "enrcio", "enrixo", "enric", "enricco", "enrcoi", "zorvan", "zorvam", "marco", "mario",
		"marxo", "maria", "porta", "porto", "luca", "luco", "jos\u00e9", "jos\u00e8", "marko", "kelti"}
	fresh := func(o scope.Options) *box {
		b := newBox(t, l, o)
		b.more = words
		return b
	}
	// taken says which number the second word is given in a scope that holds the first words.
	for _, c := range []struct {
		what    string
		before  []string
		word    string
		similar bool
		options scope.Options
	}{
		{"two letters exchanged", []string{"Enrico"}, "Enrcio", true, on},
		{"a letter changed", []string{"Enrico"}, "Enrixo", true, on},
		{"a letter missing", []string{"Enrico"}, "Enric", true, on},
		{"a letter added", []string{"Enrico"}, "Enricco", true, on},
		{"two slips", []string{"Enrico"}, "Enrcoi", false, on},
		{"a target neither declared nor listed", []string{"Zorvan"}, "Zorvam", false, on},
		{"a new word that is in the lists", []string{"Mario"}, "Maria", false, on},
		{"a new word that is an ordinary word", []string{"Porta"}, "Porto", false, on},
		{"four letters", []string{"Luca"}, "Luco", false, on},
		{"four letters in five bytes", []string{"Jos\u00e9"}, "Jos\u00e8", false, on},
		{"two words one slip away", []string{"Marco", "Mario"}, "Marxo", false, on},
		{"the option off", []string{"Enrico"}, "Enrcio", false, scope.Options{}},
		{"an exact scope", []string{"Enrico"}, "Enrcio", false, scope.Options{Restore: canon.Exact, SimilarWords: true}},
		{"never the reverse", []string{"Enrcio"}, "Enrico", false, on},
	} {
		b := fresh(c.options)
		var numbers []int
		for _, w := range c.before {
			numbers = append(numbers, single(t, strings.TrimPrefix(b.say("Sig "+w), "Sig ")))
		}
		a := b.protect(input{text: c.word, spots: b.detect(c.word)})
		if a.err != nil || len(a.plan.Entries) != 1 {
			t.Errorf("%s: %v, %d new entries", c.what, a.err, len(a.plan.Entries))
			continue
		}
		e := a.plan.Entries[0]
		n := single(t, a.out[0])
		if c.similar {
			if n != numbers[0] || e.AliasOf != numbers[0] || e.Number == numbers[0] || len(a.rep.SimilarWords) != 1 {
				t.Errorf("%s: token %d, entry %d for %d, %d reported; want the token of %d", c.what, n, e.Number, e.AliasOf, len(a.rep.SimilarWords), numbers[0])
				continue
			}
			if got := a.rep.SimilarWords[0].TakenFor; !strings.HasSuffix(got, fmt.Sprintf("_%d>", numbers[0])) {
				t.Errorf("%s: reported as taken for %s", c.what, got)
			}
		} else if n != e.Number || slices.Contains(numbers, n) || e.AliasOf != 0 || len(a.rep.SimilarWords) != 0 {
			t.Errorf("%s: token %d, entry %d for %d, %d reported; want a token of its own", c.what, n, e.Number, e.AliasOf, len(a.rep.SimilarWords))
		}
	}

	// A declared word is a target also when no list has it.
	b := fresh(on)
	b.declare("c1", "Zorvan Kelti")
	got := b.say("Zorvam")
	if back, _ := b.restore(got); back != "Zorvan" {
		t.Errorf("a slip of a declared word restores %d bytes, %v", len(back), reToken.FindAllString(got, -1))
	}

	// Declaring the word ends it, also with the option off; turning the option off keeps what exists.
	b = fresh(on)
	expect(t, "the target", b.say("Enrico"), "<NAME_1>")
	expect(t, "the slip", b.say("Enrcio"), "<NAME_1>")
	b.s.Options.SimilarWords = false
	expect(t, "the slip with the option off", b.say("Enrcio"), "<NAME_1>")
	plan, _, err := b.s.Register([]scope.Person{{ID: "c1", Names: []scope.Name{{Text: "Enrcio Kelti"}}}})
	if err != nil || !slices.Equal(plan.Cleared, []int{2}) {
		t.Errorf("declaring a similar word: %v, cleared %v, want [2]", err, plan.Cleared)
	}
	b.apply(plan)
	expect(t, "the declared word", b.say("Enrcio"), "<NAME_2>")

	// A person is never written through a similar word.
	b = fresh(on)
	p := b.declare("c1", "Enrico Ferrari")
	expect(t, "the declared person", b.say("Enrico Ferrari"), fmt.Sprintf("<PERSON_%d:NAME_2 SURNAME_3>", p))
	expect(t, "the person through a slip", b.say("Enrcio Ferrari"), "<NAME_2> <SURNAME_3>")

	// Erasing the target or the word deletes the similar word.
	for i, erased := range []struct {
		value string
		left  int // the number that still restores, 0 for none
	}{{"Enrico", 0}, {"Enrcio", 1}} {
		b = fresh(on)
		b.say("Enrico")
		b.say("Enrcio")
		b.erase(scope.Selector{Values: []scope.Value{{Text: erased.value}}})
		got, _ := b.restore("<NAME_1>\x1f<NAME_2>")
		want := "<NAME_1>\x1f<NAME_2>"
		if erased.left == 1 {
			want = "Enrico\x1f<NAME_2>"
		}
		expect(t, fmt.Sprintf("erasure %d", i), got, want)
		a := b.protect(input{text: "Enrcio", spots: b.detect("Enrcio")})
		if a.err != nil || len(a.plan.Entries) != 1 || a.plan.Entries[0].Number < 3 {
			t.Errorf("erasure %d: the word does not come back with a new number: %v, %d entries", i, a.err, len(a.plan.Entries))
		}
	}
}

// TestPeople is T-1921: when a run of name words is written as a person.
func TestPeople(t *testing.T) {
	b := newBox(t, modelLists(t), scope.Options{})
	p := b.declare("c1", "Mario Rossi") // person 1, words 2 and 3
	if p != 1 {
		t.Fatalf("the first person has number %d", p)
	}
	for i, c := range [][2]string{
		{"Mario Rossi", "<PERSON_1:NAME_2 SURNAME_3>"},
		{"Rossi Mario", "<PERSON_1:SURNAME_3 NAME_2>"},
		{"ecco mario rossi.", "ecco <PERSON_1:NAME_2 SURNAME_3>."},
		{"Mario, Rossi", "<NAME_2>, <SURNAME_3>"},
		{"Mario  Rossi", "<NAME_2>  <SURNAME_3>"},
		{"Mario\nRossi", "<NAME_2>\n<SURNAME_3>"},
		{"Mario e Rossi", "<NAME_2> e <SURNAME_3>"},
		{"Mario", "<NAME_2>"},
	} {
		expect(t, fmt.Sprintf("case %d", i), b.say(c[0]), c[1])
	}
	// The number of the person is not read when restoring, and without words nothing is restored.
	got, rep := b.restore("<PERSON_99:NAME_2 SURNAME_3> <PERSON_1>")
	expect(t, "person tokens", got, "Mario Rossi <PERSON_1>")
	if !slices.Equal(rep.Incomplete, []string{"<PERSON_1>"}) {
		t.Errorf("incomplete: %v", rep.Incomplete)
	}
	got, rep = b.restore("<PERSON_1:NAME_2 SURNAME_44>")
	expect(t, "a person token with an unknown word", got, "<PERSON_1:NAME_2 SURNAME_44>")
	if !slices.Equal(rep.Unknown, []string{"<PERSON_1:NAME_2 SURNAME_44>"}) {
		t.Errorf("unknown: %v", rep.Unknown)
	}
	// Declaring the same again changes nothing.
	plan, _, err := b.s.Register([]scope.Person{{ID: "c1", Names: []scope.Name{{Text: "Mario Rossi"}}}})
	if err != nil || len(plan.Entries)+len(plan.People)+len(plan.Deleted.Entries)+len(plan.Deleted.People) != 0 {
		t.Errorf("a repeated registration: %v, %d entries, %d people", err, len(plan.Entries), len(plan.People))
	}

	// Three words only as declared.
	rosa := b.declare("c2", "Rosa Maria Costa")
	if got := b.say("Rosa Maria Costa"); !strings.HasPrefix(got, fmt.Sprintf("<PERSON_%d:", rosa)) {
		t.Errorf("three words as declared: %v", reToken.FindAllString(got, -1))
	}
	for i, text := range []string{"Maria Rosa Costa", "Costa Rosa Maria", "Costa Maria Rosa"} {
		if got := b.say(text); strings.Contains(got, "PERSON") {
			t.Errorf("other order %d: %v", i, reToken.FindAllString(got, -1))
		}
	}

	// A name declared alone.
	luca := b.declare("c3", "Luca")
	if got := b.say("Luca"); !strings.HasPrefix(got, fmt.Sprintf("<PERSON_%d:NAME_", luca)) {
		t.Errorf("a name declared alone: %v", reToken.FindAllString(got, -1))
	}

	// Two people with one name are never told apart.
	b.declare("c4", "Mario Rossi")
	for _, text := range []string{"Mario Rossi", "Rossi Mario"} {
		if got := b.say(text); strings.Contains(got, "PERSON") {
			t.Errorf("two people with one name: %v", reToken.FindAllString(got, -1))
		}
	}
	// Removed: no longer a person, its tokens restore, and the other of the two is then the only one.
	if n := b.remove("c4", "nobody"); n != 1 {
		t.Errorf("removed %d, want 1", n)
	}
	expect(t, "the one left", b.say("Mario Rossi"), "<PERSON_1:NAME_2 SURNAME_3>")
	b.remove("c1")
	expect(t, "after removal", b.say("Mario Rossi"), "<NAME_2> <SURNAME_3>")
	got, _ = b.restore("<PERSON_1:NAME_2 SURNAME_3>")
	expect(t, "an old person token", got, "Mario Rossi")

	// {given, family} replaces the roles stored.
	b = newBox(t, modelLists(t), scope.Options{})
	expect(t, "before", b.say("Mario Rossi"), "<NAME_1> <SURNAME_2>")
	if _, err := b.register(scope.Person{ID: "c1", Names: []scope.Name{{Given: "Rossi", Family: "Mario"}}}); err != nil {
		t.Fatal(err)
	}
	expect(t, "after", b.say("Mario e Rossi"), "<SURNAME_1> e <NAME_2>")

	// Erasing a person takes its words and values, also those a text used before anybody declared them; a word of
	// another person and a word of nobody stay.
	b = newBox(t, modelLists(t), scope.Options{})
	expect(t, "never declared", b.say("Mario Bianchi"), "<NAME_1> <SURNAME_2>")
	b.declare("c1", "Mario Rossi")      // person 3; Rossi 4
	b.declare("c2", "Elisabetta Rossi") // person 5; Elisabetta 6
	rep1 := b.erase(scope.Selector{People: []string{"c1"}})
	if rep1.People != 1 || rep1.Entries != 1 {
		t.Errorf("erased %d people and %d entries, want 1 and 1: the surname is another person's", rep1.People, rep1.Entries)
	}
	got, _ = b.restore("<NAME_1> <SURNAME_2> <SURNAME_4> <NAME_6>")
	expect(t, "after the first erasure", got, "<NAME_1> Bianchi Rossi Elisabetta")
	b.erase(scope.Selector{People: []string{"c2"}})
	got, _ = b.restore("<SURNAME_2> <SURNAME_4> <NAME_6>")
	expect(t, "after the second erasure", got, "Bianchi <SURNAME_4> <NAME_6>")
}

// TestNumbers is T-1922: a number is never issued again; a person takes the next number of the series of the words;
// a full series refuses.
func TestNumbers(t *testing.T) {
	b := newBox(t, modelLists(t), scope.Options{})
	expect(t, "a first word", b.say("Mario"), "<NAME_1>")
	b.erase(scope.Selector{Values: []scope.Value{{Text: "Mario"}}})
	expect(t, "after the erasure of a value", b.say("Mario"), "<NAME_2>")

	if p := b.declare("c1", "Luca Rossi"); p != 3 {
		t.Errorf("the person has number %d, want 3", p)
	}
	expect(t, "the words after the person", b.say("Luca e Rossi"), "<NAME_4> e <SURNAME_5>")
	b.erase(scope.Selector{People: []string{"c1"}})
	if p := b.declare("c1", "Luca Rossi"); p != 6 {
		t.Errorf("after the erasure of a person: %d, want 6", p)
	}
	b.erase(scope.Selector{All: true})
	got, _ := b.restore("<NAME_2> <NAME_7> <SURNAME_8>")
	expect(t, "after the erasure of the scope", got, "<NAME_2> <NAME_7> <SURNAME_8>")
	expect(t, "after the erasure of the scope", b.say("Mario"), "<NAME_9>")

	// Each series counts by itself, and a value is one entry however it is written, per kind.
	value := func(text, kind, label string, asNumber, part bool) string {
		t.Helper()
		a := b.protect(input{text: text, spots: []spot{{start: 0, end: len(text), kind: kind, label: label, asNumber: asNumber, part: part}}})
		if a.err != nil {
			t.Fatal(a.err)
		}
		return a.out[0]
	}
	for i, c := range []struct {
		text, kind, label string
		asNumber, part    bool
		want              string
	}{
		{"+39 333 123 4567", "phone", "", false, false, "<PHONE_1>"},
		{"333.123.4567", "phone", "", false, false, "<PHONE_1>"},
		{"333 123 4568", "phone", "", false, false, "<PHONE_2>"},
		{"3331234567", "phone", "", true, false, "<PHONE_3>"}, // a number of a document is its own value
		{"mario@example.com", "email", "", false, false, "<EMAIL_1>"},
		{"Mario@Example.com", "email", "", false, false, "<EMAIL_1>"},
		{"AB-12", "other", "BADGE", false, false, "<BADGE_1>"},
		{"AB-12", "other", "TICKET", false, false, "<TICKET_1>"},
		{"ab-12", "other", "BADGE", false, false, "<BADGE_2>"},
		{"via Roma 12", "address", "", false, false, "<ADDRESS_1>"},
		{"Via Roma, 12", "address", "", false, false, "<ADDRESS_1>"},
		{"via Roma 12", "address", "", false, true, "<ADDRESS_2>"}, // a remainder is not the value
		{"via Roma 12", "address", "", false, true, "<ADDRESS_2>"},
		{"VRDGLI85M41F205X", "tax_code", "", false, false, "<TAXCODE_1>"},
		{"IT60X0542811101000000123456", "iban", "", false, false, "<IBAN_1>"},
		{"4111 1111 1111 1111", "card", "", false, false, "<CARD_1>"},
		{"IT01234567890", "vat", "", false, false, "<VAT_1>"},
	} {
		expect(t, fmt.Sprintf("value %d", i), value(c.text, c.kind, c.label, c.asNumber, c.part), c.want)
	}
	got, _ = b.restore("<PHONE_1> <BADGE_2> <ADDRESS_1>")
	expect(t, "restored as first stored", got, "+39 333 123 4567 ab-12 via Roma 12")

	// A full series refuses what would need a new number in it, and nothing else.
	b = newBox(t, modelLists(t), scope.Options{})
	b.say("Mario")
	b.apply(scope.Plan{Counters: map[string]int{"name": 999999}})
	refused := func(what string, plan scope.Plan, err error) {
		t.Helper()
		var e *scope.Error
		if !errors.As(err, &e) {
			t.Errorf("%s: %v, want a refusal of the scope", what, err)
		}
		if len(plan.Entries)+len(plan.People) != 0 {
			t.Errorf("%s: a refused call changes something", what)
		}
	}
	a := b.protect(input{text: "Luca", spots: []spot{{start: 0, end: 4, kind: "name", run: 1}}})
	refused("a new word", a.plan, a.err)
	plan, _, err := b.s.Register([]scope.Person{{ID: "c1", Names: []scope.Name{{Text: "Mario"}}}})
	refused("a new person", plan, err)
	expect(t, "a known word", b.say("Mario"), "<NAME_1>")
	expect(t, "another series", value("333 123 4567", "phone", "", false, false), "<PHONE_1>")
	b = newBox(t, modelLists(t), scope.Options{})
	b.apply(scope.Plan{Counters: map[string]int{"name": 999998}})
	expect(t, "the last number", b.say("Luca"), "<NAME_999999>")
}

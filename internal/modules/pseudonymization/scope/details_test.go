package scope_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// TestUsed: a plan names by Ref the stored entries its answer used, each once; a number alone would not say which.
func TestUsed(t *testing.T) {
	b := newBox(t, modelLists(t), scope.Options{})
	if a := b.protect(input{text: "Mario <NAME_9>", spots: b.detect("Mario <NAME_9>")}); len(a.plan.Used) != 0 {
		t.Errorf("%d used in a call that only creates", len(a.plan.Used))
	}
	text := "Mario e Mario <NAME_9> <NAME_1>"
	a := b.protect(input{text: text, protected: true, spots: b.detect(text)})
	want := []scope.Ref{{Kind: "name", Number: 1}, {Kind: "text", Number: 1}}
	for _, ref := range want {
		if !slices.Contains(a.plan.Used, ref) {
			t.Errorf("not used: %v", ref)
		}
	}
	if len(a.plan.Used) != len(want) {
		t.Errorf("%d used, want %d", len(a.plan.Used), len(want))
	}
}

// TestTitle: a word alone is a surname after a title, and every occurrence of a token is counted as restored.
func TestTitle(t *testing.T) {
	b := newBox(t, modelLists(t), scope.Options{})
	expect(t, "after a title", b.say("chiede il dott. Marco"), "chiede il dott. <SURNAME_1>")
	expect(t, "the role stays", b.say("Marco"), "<SURNAME_1>")
	if _, rep := b.restore("<SURNAME_1> <NAME_1> <SURNAME_1>"); rep.Restored != 3 {
		t.Errorf("%d restored, want 3", rep.Restored)
	}
}

// TestOneSlipFromTwo: two name words one slip away leave the new word its own token, also when only one of them
// could be taken.
func TestOneSlipFromTwo(t *testing.T) {
	l := lists(t, []string{"enrico"}, nil, nil)
	b := newBox(t, l, scope.Options{SimilarWords: true})
	b.more = []string{"enrixo", "enrizo"}
	b.s.Options.SimilarWords = false
	expect(t, "a listed word", b.say("Sig Enrico"), "Sig <SURNAME_1>")
	expect(t, "an unlisted one", b.say("Sig Enrixo"), "Sig <SURNAME_2>")
	b.s.Options.SimilarWords = true
	expect(t, "one slip from both", b.say("Sig Enrizo"), "Sig <SURNAME_3>")
}

// TestTextBound: the oldest entries of token-shaped input give way to new ones, never one the call uses; a call
// that leaves none to delete is refused.
func TestTextBound(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var held scope.Plan
	var all []string
	for n := 1; n <= 1000; n++ {
		written := fmt.Sprintf("<ZZ_%d>", n)
		all = append(all, fmt.Sprintf("<TEXT_%d>", n))
		held.Entries = append(held.Entries, scope.NewEntry{
			Kind: "text", Number: n, Key: written, Shown: written, LastUsed: day.AddDate(0, 0, (1000-n)/500),
		})
	}
	b := newBox(t, modelLists(t), scope.Options{})
	b.apply(held)

	// The numbers 501 to 1000 are of the older day; 501 is used by the call and stays.
	text := "<TEXT_501> <NAME_1> <NAME_2>"
	a := b.protect(input{text: text, protected: true, spots: b.detect(text)})
	if a.err != nil {
		t.Fatal(a.err)
	}
	want := []scope.Ref{{Kind: "text", Number: 502}, {Kind: "text", Number: 503}}
	if !slices.Equal(a.plan.Deleted.Entries, want) {
		t.Errorf("deleted %v, want %v", a.plan.Deleted.Entries, want)
	}

	// Every entry of the scope used, and one more brought.
	_, rest := b.restore(strings.Join(all, " "))
	kept := slices.DeleteFunc(all, func(token string) bool { return slices.Contains(rest.Unknown, token) })
	text = strings.Join(append(kept, "<TEXT_1001>", "<TEXT_1002>", "<NAME_3>"), " ")
	a = b.protect(input{text: text, protected: true, spots: b.detect(text)})
	var refusal *scope.Error
	if !errors.As(a.err, &refusal) || refusal.Code != "invalid_request" || refusal.Field != "texts" {
		t.Errorf("%v, want invalid_request on texts", a.err)
	}
	if len(a.plan.Entries)+len(a.plan.Deleted.Entries) != 0 {
		t.Error("a refused call changes something")
	}
}

// TestKeysThatWouldMerge: two declared values whose normal form keeps nothing of either stay two values.
func TestKeysThatWouldMerge(t *testing.T) {
	b := newBox(t, modelLists(t), scope.Options{})
	if _, err := b.register(
		scope.Person{ID: "c1", Phones: []string{"interno uno"}},
		scope.Person{ID: "c2", Phones: []string{"interno due"}},
	); err != nil {
		t.Fatal(err)
	}
	got, _ := b.restore("<PHONE_1>, <PHONE_2>")
	expect(t, "two values", got, "interno uno, interno due")
}

// TestLongPersonToken: a person whose token would be longer than the longest that is read is written word by word.
func TestLongPersonToken(t *testing.T) {
	b := newBox(t, modelLists(t), scope.Options{})
	words := []string{"Ba", "Ce", "Di", "Fo", "Gu", "Ha", "Ke", "Li"}
	b.more = []string{"ba", "ce", "di", "fo", "gu", "ha", "ke", "li"}
	b.apply(scope.Plan{Counters: map[string]int{"name": 999900}})
	name := strings.Join(words, " ")
	if _, err := b.register(scope.Person{ID: "c1", Names: []scope.Name{{Family: name}}}); err != nil {
		t.Fatal(err)
	}
	a := b.protect(input{text: name, spots: b.detect(name)})
	if a.err != nil {
		t.Fatal(a.err)
	}
	if strings.Contains(a.out[0], "PERSON") {
		t.Errorf("a token of %d bytes", len(a.out[0]))
	}
	got, _ := b.restore(a.out[0])
	expect(t, "restored", got, name)
}

// TestKeysOfAGroup: the keys of an erased person are erased elsewhere but where an active person has them; those of
// a token, everywhere.
func TestKeysOfAGroup(t *testing.T) {
	l := modelLists(t)
	first, second := newBox(t, l, scope.Options{}), newBox(t, l, scope.Options{})
	first.declare("c1", "Mario Rossi")
	second.declare("c2", "Elisabetta Rossi")
	second.say("chiede Mario")

	sel := scope.Selector{People: []string{"c1"}}
	sel.Keys = first.s.Keys(sel)
	rep := second.erase(sel)
	if rep.Entries != 1 || !slices.Equal(rep.Unmatched, []int{0}) {
		t.Errorf("%d entries erased, unmatched %v; want the given name alone", rep.Entries, rep.Unmatched)
	}
	rep = second.erase(scope.Selector{Keys: first.s.Keys(scope.Selector{Tokens: []string{"<SURNAME_3>", "<NAME_9>"}})})
	if rep.Entries != 1 {
		t.Errorf("%d entries erased by the key of a token, want 1", rep.Entries)
	}
}

// TestRefusals: what a registration refuses leaves no plan.
func TestRefusals(t *testing.T) {
	b := newBox(t, modelLists(t), scope.Options{})
	for i, c := range []struct {
		people []scope.Person
		field  string
	}{
		{[]scope.Person{{ID: "c1"}, {ID: "c1"}}, "people[1].id"},
		{[]scope.Person{{ID: "c1", Names: []scope.Name{{Text: "Mario", Given: "Mario"}}}}, "people[0].names[0]"},
		{[]scope.Person{{ID: "c1", Phones: []string{"333 123 4567", " "}}}, "people[0].phones[1]"},
		{[]scope.Person{{ID: "c1", Others: []scope.Value{{Label: "NOME", Text: "x"}}}}, "people[0].others[0]"},
	} {
		plan, _, err := b.s.Register(c.people)
		var e *scope.Error
		if !errors.As(err, &e) || e.Field != c.field || len(plan.Entries)+len(plan.People)+len(plan.Links) != 0 {
			t.Errorf("case %d: %v", i, err)
		}
	}
}

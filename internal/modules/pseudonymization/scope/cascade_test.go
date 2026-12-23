package scope_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

func word(n int) scope.Ref { return scope.Ref{Kind: canon.Name, Number: n} }

// TestCascade: what an entry deleted for its age takes with it, decided from the numbers and links alone: a
// declared name that holds it stops being one and its other words stay with the person, the words taken for it
// go too, and nothing else does.
func TestCascade(t *testing.T) {
	phone := scope.Ref{Kind: canon.Phone, Number: 1}
	code := scope.Ref{Kind: canon.Other, Label: "CODE", Number: 1}
	links := []scope.Link{
		{Person: "p1", Form: 0, Position: 0, Ref: phone},
		{Person: "p1", Form: 0, Position: 1, Ref: code},
		{Person: "p1", Form: 1, Position: 0, Ref: word(1)},
		{Person: "p1", Form: 1, Position: 1, Ref: word(2)},
		{Person: "p1", Form: 2, Position: 0, Ref: word(3)},
		{Person: "p2", Form: 1, Position: 0, Ref: word(2)},
		{Person: "p3", Form: 1, Position: 0, Ref: word(3)},
	}
	got := scope.Cascade([]scope.Ref{word(1), phone}, map[int]int{7: 1, 8: 3}, links)
	if want := []scope.Ref{word(1), word(7), phone}; !slices.Equal(got.Deleted.Entries, want) {
		t.Errorf("%d entries deleted, want %d", len(got.Deleted.Entries), len(want))
	}
	// The name that held the deleted word goes whole, with the phone; the other name and value stay.
	if want := []scope.Link{links[0], links[2], links[3]}; !slices.Equal(got.Deleted.Links, want) {
		t.Errorf("links deleted: %d, want %d", len(got.Deleted.Links), len(want))
	}
	// Its other word becomes a value of the person, at the first place left free by the values that stay.
	if want := []scope.Link{{Person: "p1", Form: 0, Position: 0, Ref: word(2)}}; !slices.Equal(got.Links, want) {
		t.Errorf("new links: %d, want %d", len(got.Links), len(want))
	}
	if len(got.Deleted.People)+len(got.Entries)+len(got.People) != 0 {
		t.Error("the plan changes more than entries and links")
	}
}

// TestCascadeIsErasure: for any entry of a scope, deleting it for its age changes the declarations as erasing it
// by its token does.
func TestCascadeIsErasure(t *testing.T) {
	s := &scope.State{Lists: modelLists(t), Options: scope.Options{SimilarWords: true}}
	plan, _, err := s.Register([]scope.Person{
		{ID: "a", Names: []scope.Name{{Text: "Mario Rossi"}, {Text: "Enrico Costa"}}, Phones: []string{"3331234567"}},
		{ID: "b", Names: []scope.Name{{Text: "Rosa Rossi"}}, Emails: []string{"rosa@example.com"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Apply(plan)
	links := plan.Links
	takenFor := map[int]int{}
	for _, e := range plan.Entries {
		ref := scope.Ref{Kind: e.Kind, Label: e.Label, Number: e.Number}
		token := tokenOf(t, ref)
		erased, _, err := s.Erase(scope.Selector{Tokens: []string{token}})
		if err != nil {
			t.Fatal(err)
		}
		cascade := scope.Cascade([]scope.Ref{ref}, takenFor, links)
		if !slices.Equal(cascade.Deleted.Entries, erased.Deleted.Entries) ||
			!slices.Equal(cascade.Deleted.Links, erased.Deleted.Links) || !slices.Equal(cascade.Links, erased.Links) {
			t.Errorf("entry %d of kind %s: the two differ", e.Number, e.Kind)
		}
	}
}

func tokenOf(t *testing.T, ref scope.Ref) string {
	t.Helper()
	labels := map[canon.Kind]string{canon.Name: "NAME", canon.Phone: "PHONE", canon.Email: "EMAIL"}
	if labels[ref.Kind] == "" {
		t.Fatalf("no label for the kind %s", ref.Kind)
	}
	return "<" + labels[ref.Kind] + "_" + strconv.Itoa(ref.Number) + ">"
}

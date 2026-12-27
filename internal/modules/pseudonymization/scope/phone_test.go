package scope_test

import (
	"errors"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// TestShortPhone: a phone of fewer than six digits would never be found in a text, so it cannot be declared.
func TestShortPhone(t *testing.T) {
	for i, c := range []struct {
		phone   string
		refused bool
	}{{"12345", true}, {"1 2 3 4 5", true}, {"+39 12345", true}, {"interno", true}, {"123456", false}, {"06 1234", false}} {
		s := &scope.State{Lists: modelLists(t)}
		_, _, err := s.Register([]scope.Person{{ID: "a", Phones: []string{"3331234567", c.phone}}})
		var e *scope.Error
		switch {
		case !c.refused && err != nil:
			t.Errorf("case %d: %v", i, err)
		case c.refused && (!errors.As(err, &e) || e.Code != "invalid_request" || e.Field != "people[0].phones[1]"):
			t.Errorf("case %d: %v, want invalid_request on the phone", i, err)
		}
	}
}

// TestPhoneWithOtherWords: a declared phone holds digits, spaces and the signs of a phone, and nothing else, in a scope
// of either mode.
func TestPhoneWithOtherWords(t *testing.T) {
	for phone, accepted := range map[string]bool{
		"+39 395 123 4567": true, "0039 395.123.4567": true, "(06) 123-45/67": true, "395\u00a0123\u00a04567": true, "\u0663\u0669\u0665 123 4567": true,
		"395 123 4567 (moglie)": false, "tel. 395 123 4567": false, "395 123 4567 int. 4": false, "395 123 4567, 395": false,
		"395 123 4567; note": false, "395_123_4567": false, "395 123 4567 \u2764": false,
	} {
		for _, mode := range []canon.Mode{canon.Normalized, canon.Exact} {
			s := &scope.State{Lists: modelLists(t), Options: scope.Options{Restore: mode}}
			_, _, err := s.Register([]scope.Person{{ID: "a", Phones: []string{phone}}})
			var e *scope.Error
			if accepted != (err == nil) || !accepted && (!errors.As(err, &e) || e.Code != "invalid_request" || e.Field != "people[0].phones[0]") {
				t.Errorf("%q: %v", phone, err)
			}
		}
	}
}

// TestShownPhone: a stored phone is known by its digits, so an answer is given its phone alone, whatever else it was
// stored with.
func TestShownPhone(t *testing.T) {
	for stored, want := range map[string]string{
		"+39 395 123 4567":                 "+39 395 123 4567",
		"(06) 123 - 4567":                  "(06) 123 - 4567",
		"395 123 4567 (moglie, oncologia)": "395 123 4567",
		"tel. +39 395 123 4567":            "+39 395 123 4567",
		"casa (06) 123 4567, sera":         "(06) 123 4567",
		"395 123, poi 4567":                "395 123 4567",
	} {
		s := &scope.State{Lists: modelLists(t)}
		add := func(kind canon.Kind, key string) scope.Ref {
			s.Apply(scope.Plan{Entries: []scope.NewEntry{{Kind: kind, Number: 1, Key: key, Shown: stored}}})
			return scope.Ref{Kind: kind, Number: 1}
		}
		if got, ok := s.Shown(add(canon.Phone, canon.Key(canon.Phone, canon.Normalized, stored))); !ok || got.Text != want {
			t.Errorf("%q is given as %q, want %q", stored, got.Text, want)
		}
		if got, _ := s.Shown(add(canon.Address, stored)); got.Text != stored {
			t.Errorf("an address %q is given as %q", stored, got.Text)
		}
		// Known by all it holds, it is given as it was written.
		s = &scope.State{Lists: modelLists(t), Options: scope.Options{Restore: canon.Exact}}
		if got, _ := s.Shown(add(canon.Phone, stored)); got.Text != stored {
			t.Errorf("in the exact mode %q is given as %q", stored, got.Text)
		}
	}
}

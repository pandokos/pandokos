package scope_test

import (
	"errors"
	"testing"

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

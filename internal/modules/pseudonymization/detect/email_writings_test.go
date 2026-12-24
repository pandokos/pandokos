package detect_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// TestEmailWritings is T-1976: a known value and the allow list take the writings of an address that the pattern
// takes, with the same key.
func TestEmailWritings(t *testing.T) {
	const v = "anna.d'angelo~casa@example.com"
	r := ruled(t, sixKinds)
	for i, text := range []string{"scrivi a " + v + " oggi", "scrivi a Anna.D'Angelo~Casa@Example.com.2 volte"} {
		view, found, _ := under(t, r, holding(key("email", v)), text, nil)
		if len(found) != 1 || canon.Key(found[0].Kind, canon.Normalized, view.Text()[found[0].Start:found[0].End]) != v {
			t.Errorf("text %d: the known address is not found by its key: %d findings", i, len(found))
		}
	}
	r = ruled(t, sixKinds, allowed(v))
	for i, text := range []string{v, "<" + v + ">-2024"} {
		if _, found, report := under(t, r, holding(), text, nil); len(found) != 0 || report.Allowed != 1 {
			t.Errorf("text %d: the allowed address is not left: %d findings, %d allowed", i, len(found), report.Allowed)
		}
	}
}

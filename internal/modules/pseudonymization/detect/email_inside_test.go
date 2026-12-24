package detect_test

import (
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// TestKnownAddressInside is T-1976: a known or allowed address keeps its own token, or stays, inside a longer
// address that the pattern takes, when what is outside it is a short piece with an apostrophe or what runs on from
// its last label after a digit.
func TestKnownAddressInside(t *testing.T) {
	const v = "nicola.ferrari@example.com"
	r := ruled(t, sixKinds)
	found := func(known []value, text string) []string {
		view, got, _ := under(t, r, holding(known...), text, nil)
		var out []string
		for _, f := range got {
			out = append(out, view.Text()[f.Start:f.End])
		}
		return out
	}
	declared := []value{key("email", v)}
	for i, row := range []struct {
		known      []value
		text, want string
	}{
		{declared, "d'" + v, v},
		{declared, "e'" + v + " ok", v},
		{declared, "e\u2019" + v, v},
		{declared, v + "1", v},
		{declared, "e'" + v + "12abc", v},
		// Anything else outside it, and the longer address is what is replaced.
		{declared, "anna.d'" + v, "anna.d'" + v},
		{declared, v + "munity", v + "munity"},
		{declared, v + "x1", v + "x1"},
		{declared, "anna." + v, "anna." + v},
		{[]value{key("email", v), key("email", "d'"+v)}, "d'" + v, "d'" + v},
		{[]value{key("email", v+"1")}, v + "1", v + "1"},
		{nil, "d'" + v, "d'" + v},
		{nil, v + "1", v + "1"},
	} {
		if got := found(row.known, row.text); !slices.Equal(got, []string{row.want}) {
			t.Errorf("row %d: %d findings, or not the part wanted", i, len(got))
		}
	}
	r = ruled(t, sixKinds, allowed(v))
	for i, text := range []string{"d'" + v, v + "1", "e'" + v + "1"} {
		if _, got, report := under(t, r, holding(), text, nil); len(got) != 0 || report.Allowed != 1 {
			t.Errorf("allowed, row %d: %d findings, %d allowed", i, len(got), report.Allowed)
		}
	}
	for i, text := range []string{"anna." + v, v + "x1"} {
		if _, got, _ := under(t, r, holding(), text, nil); len(got) != 1 || got[0].Kind != canon.Email {
			t.Errorf("not allowed, row %d: %d findings", i, len(got))
		}
	}
}

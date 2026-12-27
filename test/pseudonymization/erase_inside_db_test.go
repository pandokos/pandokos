package pseudonymization_test

// An erasure takes the kept texts, typed in the shape of a token, that hold what is erased.

import (
	"slices"
	"strings"
	"testing"
)

func TestEraseTakesTheTextsThatHoldAValue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	const phone, other = "3951234567", "3337654321"
	inside, apart, only := "<TELEFONO:395 123 4567>", "<TELEFONO:"+other+">", "<telefono "+phone+">"
	for name, selector := range map[string]obj{
		"values": {"values": []obj{{"text": phone}}},
		"people": {"people": []string{"p1"}},
		"tokens": {"tokens": []string{"<PHONE_1>"}},
	} {
		// One scope with the person and two texts, and one retired into it with a text alone.
		live, retired := "live-"+name, "retired-"+name
		w.register(t, live, obj{"id": "p1", "phones": []string{phone}})
		first, second := w.protected(t, live, "scrivi "+inside), w.protected(t, live, "scrivi "+apart)
		third := w.protected(t, retired, "scrivi "+only)
		if r := w.post(t, "/scopes/retire", obj{"scope": retired, "into": live}); r.Status != 200 {
			t.Fatalf("%s: retire: %d %s", name, r.Status, r.Body)
		}
		out := w.erase(t, live, selector)
		if len(out.Unmatched) != 0 || len(out.Scopes) != 2 || out.Scopes[0].Entries != 2 || out.Scopes[1].Entries != 1 {
			t.Errorf("%s: the answer is %+v", name, out)
		}
		digits := func(s string) string { return strings.ReplaceAll(s, " ", "") }
		for i, back := range []string{w.restored(t, live, first), w.restored(t, retired, third)} {
			if strings.Contains(digits(back), phone) {
				t.Errorf("%s: text %d comes back with the value erased", name, i)
			}
		}
		if back := w.restored(t, live, second); !strings.Contains(back, apart) {
			t.Errorf("%s: the text with another phone is %q", name, back)
		}
	}
	// A value that a scope holds in such a text alone is found too, and one it does not hold is said to be so.
	kept := w.protected(t, "text-only", "scrivi "+only)
	out := w.erase(t, "text-only", obj{"values": []obj{{"text": other}, {"text": phone}}})
	if !slices.Equal(out.Unmatched, []int{0}) || len(out.Scopes) != 1 || out.Scopes[0].Entries != 1 {
		t.Errorf("a text alone: %+v", out)
	}
	if strings.Contains(w.restored(t, "text-only", kept), phone) {
		t.Error("a text alone comes back with the value erased")
	}
}

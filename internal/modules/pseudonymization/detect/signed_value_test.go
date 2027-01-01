package detect_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// A given value that is also what the recognizer finds, with signs at its ends, is the value as it was found: its
// place is that of the value known, and what is stored and restored has the signs.
func TestKnownValueFoundWithSigns(t *testing.T) {
	const text = "chiamate il numero +39 333 000 1234."
	found := marking(verified(of("phone", "+39 333 000 1234"), "+393330001234"))
	got, views, _ := call(t, found, ruled(t, []scope.Kind{scope.KindPhone}), holding(key("phone", "393330001234")), text)
	if len(got[0]) != 1 {
		t.Fatalf("%d findings", len(got[0]))
	}
	f := got[0][0]
	if place := views[0].Text()[f.Start:f.End]; place != "39 333 000 1234" || f.Written != "+39 333 000 1234" {
		t.Errorf("place %q, written %q", place, f.Written)
	}
}

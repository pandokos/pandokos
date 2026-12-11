package tenant

import "testing"

// TestPin is T-1285: the zero value allows every tenant, PinTo allows one, Pinned and ID report it.
func TestPin(t *testing.T) {
	a, b := ID{1}, ID{2}

	var zero Pin
	if zero.Pinned() {
		t.Error("the zero pin is pinned")
	}
	if !zero.ID().IsZero() {
		t.Errorf("the zero pin's ID is %v", zero.ID())
	}
	for _, id := range []ID{a, b, {}, {0xff, 0xee}} {
		if !zero.Allows(id) {
			t.Errorf("the zero pin refuses %v", id)
		}
	}

	p := PinTo(a)
	if !p.Pinned() {
		t.Error("PinTo(a) is not pinned")
	}
	if p.ID() != a {
		t.Errorf("ID = %v, want %v", p.ID(), a)
	}
	if !p.Allows(a) {
		t.Error("the pin refuses its own tenant")
	}
	for _, id := range []ID{b, {}, {1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}} {
		if p.Allows(id) {
			t.Errorf("the pin to %v allows %v", a, id)
		}
	}
	// A pin is a value: copies are independent and comparable.
	q := p
	if q != p || PinTo(b) == p || zero == p {
		t.Error("pins do not compare as values")
	}
	// The pin to the zero ID is a pin, not a pool cell: it allows nothing but the zero ID.
	z := PinTo(ID{})
	if !z.Pinned() || z.Allows(a) {
		t.Errorf("PinTo(zero): pinned=%v allows(a)=%v", z.Pinned(), z.Allows(a))
	}
}

package tenant

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// TestPin is T-1285: the zero value allows every tenant, a pin does not without the database, Pinned and
// Organization report it.
func TestPin(t *testing.T) {
	a, b := ID{1}, ID{2}
	oa, ob := organization.ID{1}, organization.ID{2}

	var zero Pin
	if zero.Pinned() {
		t.Error("the zero pin is pinned")
	}
	if !zero.Organization().IsZero() {
		t.Errorf("the zero pin's organization is %v", zero.Organization())
	}
	for _, id := range []ID{a, b, {}, {0xff, 0xee}} {
		if !zero.Allows(id) {
			t.Errorf("the zero pin refuses %v", id)
		}
	}

	p := PinToOrganization(oa)
	if !p.Pinned() {
		t.Error("PinToOrganization(oa) is not pinned")
	}
	if p.Organization() != oa {
		t.Errorf("Organization = %v, want %v", p.Organization(), oa)
	}
	for _, id := range []ID{a, b, {}} {
		if p.Allows(id) {
			t.Errorf("the pin to %v allows %v without asking the database", oa, id)
		}
	}
	// A pin is a value: copies are independent and comparable.
	q := p
	if q != p || PinToOrganization(ob) == p || zero == p {
		t.Error("pins do not compare as values")
	}
	// The pin to the zero ID is a pin, not a pool cell: it allows nothing.
	z := PinToOrganization(organization.ID{})
	if !z.Pinned() || z.Allows(a) || z.AllowsOrganization(oa) || z.AllowsOrganization(organization.ID{}) {
		t.Errorf("PinToOrganization(zero): pinned=%v allows(a)=%v", z.Pinned(), z.Allows(a))
	}
}

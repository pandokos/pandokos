package tenant

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// TestPinKinds is T-1586: the two kinds of pin, and the zero value is a pool cell.
func TestPinKinds(t *testing.T) {
	a, b := ID{1}, ID{2}
	oa, ob := organization.ID{0xa1}, organization.ID{0xb2}

	var zero Pin
	if zero.Kind() != PinNone || zero.Pinned() || !zero.Organization().IsZero() {
		t.Errorf("the zero pin: kind %v, pinned %v, organization %v; want a pool", zero.Kind(), zero.Pinned(), zero.Organization())
	}
	if !zero.Allows(a) || !zero.Allows(b) {
		t.Error("a pool allows every tenant")
	}
	if !zero.AllowsOrganization(oa) {
		t.Error("a pool allows every organization")
	}

	po := PinToOrganization(oa)
	if po.Kind() != PinOrganization || !po.Pinned() || po.Organization() != oa {
		t.Errorf("an organization pin: kind %v, pinned %v, organization %v", po.Kind(), po.Pinned(), po.Organization())
	}
	if po.Allows(a) || po.Allows(ID{}) {
		t.Error("an organization pin does not know the tenants of the organization: Allows fails closed and the store asks the database")
	}
	if !po.AllowsOrganization(oa) {
		t.Error("the pinned organization is refused")
	}
	if po.AllowsOrganization(ob) {
		t.Error("another organization is allowed")
	}
	if po.AllowsOrganization(organization.ID{}) {
		t.Error("the zero organization is allowed by an organization pin")
	}

	if PinToOrganization(oa) != po || PinToOrganization(ob) == po || zero == po {
		t.Error("pins do not compare as values")
	}
}

//go:build sprint134

package tenant

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// TestPinKinds is T-1586: the three kinds of pin, and the zero value is a pool cell.
func TestPinKinds(t *testing.T) {
	a, b := ID{1}, ID{2}
	oa, ob := organization.ID{0xa1}, organization.ID{0xb2}

	var zero Pin
	if zero.Kind() != PinNone || zero.Pinned() || !zero.Organization().IsZero() || !zero.ID().IsZero() {
		t.Errorf("the zero pin: kind %v, pinned %v, organization %v, tenant %v; want a pool", zero.Kind(), zero.Pinned(), zero.Organization(), zero.ID())
	}
	if !zero.Allows(a) {
		t.Error("a pool allows every tenant")
	}
	if allowed, decided := zero.AllowsOrganization(oa); !allowed || !decided {
		t.Errorf("a pool and an organization: allowed %v, decided %v; want true, true", allowed, decided)
	}

	po := PinToOrganization(oa)
	if po.Kind() != PinOrganization || !po.Pinned() || po.Organization() != oa || !po.ID().IsZero() {
		t.Errorf("an organization pin: kind %v, pinned %v, organization %v, tenant %v", po.Kind(), po.Pinned(), po.Organization(), po.ID())
	}
	if po.Allows(a) || po.Allows(ID{}) {
		t.Error("an organization pin does not know the tenants of the organization: Allows fails closed and the store asks the database")
	}
	if allowed, decided := po.AllowsOrganization(oa); !allowed || !decided {
		t.Errorf("the pinned organization: allowed %v, decided %v; want true, true", allowed, decided)
	}
	if allowed, decided := po.AllowsOrganization(ob); allowed || !decided {
		t.Errorf("another organization: allowed %v, decided %v; want false, true", allowed, decided)
	}
	if allowed, _ := po.AllowsOrganization(organization.ID{}); allowed {
		t.Error("the zero organization is allowed by an organization pin")
	}

	pt := PinTo(a)
	if pt.Kind() != PinTenant || !pt.Pinned() || pt.ID() != a || !pt.Organization().IsZero() {
		t.Errorf("a tenant pin: kind %v, pinned %v, tenant %v, organization %v", pt.Kind(), pt.Pinned(), pt.ID(), pt.Organization())
	}
	if !pt.Allows(a) || pt.Allows(b) {
		t.Error("the tenant pin of v0.4 allows its tenant and no other")
	}
	if _, decided := pt.AllowsOrganization(oa); decided {
		t.Error("a tenant pin does not decide on an organization: the store resolves it")
	}

	if PinToOrganization(oa) != po || PinToOrganization(ob) == po || po == pt || zero == po {
		t.Error("pins do not compare as values")
	}
}

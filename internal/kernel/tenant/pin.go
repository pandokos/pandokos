package tenant

import "github.com/pandokos/pandokos/internal/kernel/organization"

// PinKind says what a cell is pinned to.
type PinKind int

const (
	// PinNone is a pool cell: it serves every tenant.
	PinNone PinKind = iota
	// PinOrganization is a cell that serves one organization and its tenants (sprint 13.4).
	PinOrganization
	// PinTenant is the pin of v0.4, one tenant; it is deprecated and resolves to its organization when the
	// database knows one.
	PinTenant
)

// Pin says what a cell serves (sprint 8.3, section 5.1; sprint 13.4). The zero value is a pool cell: it
// allows every tenant. A pin made by PinTo allows one tenant only, one made by PinToOrganization the tenants of
// one organization, which only the database knows. It is built once from the configuration and handed to the
// store, the authenticator and the administration server.
type Pin struct {
	id           ID
	organization organization.ID
	kind         PinKind
}

// PinTo returns the pin that allows id and no other tenant.
func PinTo(id ID) Pin { return Pin{id: id, kind: PinTenant} }

// PinToOrganization returns the pin that allows the organization id and its tenants.
func PinToOrganization(id organization.ID) Pin { return Pin{organization: id, kind: PinOrganization} }

// Kind returns what the cell is pinned to.
func (p Pin) Kind() PinKind { return p.kind }

// Pinned reports whether the cell serves one tenant or one organization only.
func (p Pin) Pinned() bool { return p.kind != PinNone }

// ID returns the tenant the cell is pinned to; the zero ID unless the pin is a tenant's.
func (p Pin) ID() ID { return p.id }

// Organization returns the organization the cell is pinned to; the zero ID unless the pin is an organization's.
func (p Pin) Organization() organization.ID { return p.organization }

// Allows reports whether the cell may serve the tenant id without asking the database: always for a pool cell,
// only for the pinned tenant for a tenant pin. An organization pin does not know its tenants: it fails closed and
// the store answers (store.DB.PinAllowsTenant).
func (p Pin) Allows(id ID) bool {
	switch p.kind {
	case PinNone:
		return true
	case PinTenant:
		return p.id == id
	}
	return false
}

// AllowsOrganization reports whether the cell may serve the organization id. decided is false for a tenant pin,
// which only the database can answer.
func (p Pin) AllowsOrganization(id organization.ID) (allowed, decided bool) {
	switch p.kind {
	case PinNone:
		return true, true
	case PinOrganization:
		return !id.IsZero() && p.organization == id, true
	}
	return false, false
}

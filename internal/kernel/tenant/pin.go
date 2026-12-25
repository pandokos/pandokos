package tenant

import "github.com/pandokos/pandokos/internal/kernel/organization"

// PinKind says what a cell is pinned to.
type PinKind int

const (
	// PinNone is a pool cell: it serves every tenant.
	PinNone PinKind = iota
	// PinOrganization is a cell that serves one organization and its tenants (sprint 13.4).
	PinOrganization
)

// Pin says what a cell serves (sprint 8.3, section 5.1; sprint 13.4). The zero value is a pool cell: it
// allows every tenant. A pin made by PinToOrganization allows the tenants of one organization, which only the
// database knows. It is built once from the configuration and handed to the store, the authenticator and the
// administration server.
type Pin struct {
	organization organization.ID
	kind         PinKind
}

// PinToOrganization returns the pin that allows the organization id and its tenants.
func PinToOrganization(id organization.ID) Pin { return Pin{organization: id, kind: PinOrganization} }

// Kind returns what the cell is pinned to.
func (p Pin) Kind() PinKind { return p.kind }

// Pinned reports whether the cell serves one organization only.
func (p Pin) Pinned() bool { return p.kind != PinNone }

// Organization returns the organization the cell is pinned to; the zero ID for a pool cell.
func (p Pin) Organization() organization.ID { return p.organization }

// Allows reports whether the cell may serve the tenant id without asking the database: only for a pool cell. An
// organization pin does not know its tenants: it fails closed and the store answers (store.DB.PinAllowsTenant).
func (p Pin) Allows(ID) bool { return p.kind == PinNone }

// AllowsOrganization reports whether the cell may serve the organization id.
func (p Pin) AllowsOrganization(id organization.ID) bool {
	return p.kind == PinNone || (!id.IsZero() && p.organization == id)
}

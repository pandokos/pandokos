package tenant

// Pin says which tenant a cell serves (sprint 8.3, section 5.1). The zero value is a pool cell: it
// allows every tenant. A pin made by PinTo allows one tenant only. It is built once from the
// configuration and handed to the store, the authenticator and the administration server.
type Pin struct {
	id     ID
	pinned bool
}

// PinTo returns the pin that allows id and no other tenant.
func PinTo(id ID) Pin { return Pin{id: id, pinned: true} }

// Pinned reports whether the cell serves one tenant only.
func (p Pin) Pinned() bool { return p.pinned }

// ID returns the tenant the cell is pinned to; the zero ID for a pool cell.
func (p Pin) ID() ID { return p.id }

// Allows reports whether the cell may serve the tenant id: always for a pool cell, only for the
// pinned tenant otherwise.
func (p Pin) Allows(id ID) bool { return !p.pinned || p.id == id }

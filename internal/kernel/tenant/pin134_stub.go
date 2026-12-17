//go:build sprint134

package tenant

import "github.com/pandokos/pandokos/internal/kernel/organization"

// Part B stub of sprint 13.4: part C1 replaces this file with the real contract in pin.go and deletes it.

type PinKind int

const (
	PinNone PinKind = iota
	PinOrganization
	PinTenant
)

func PinToOrganization(organization.ID) Pin { return Pin{} }

func (p Pin) Kind() PinKind { return PinNone }

func (p Pin) Organization() organization.ID { return organization.ID{} }

func (p Pin) AllowsOrganization(organization.ID) (allowed, decided bool) { return true, true }

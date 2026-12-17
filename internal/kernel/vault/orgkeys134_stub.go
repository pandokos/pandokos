//go:build sprint134

package vault

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// Part B stub of sprint 13.4: part C2 replaces it with the real service and deletes this file.

// OrganizationKeyService creates, uses and destroys the transit key of one organization.
type OrganizationKeyService interface {
	KeyName(org organization.ID) string
	EnsureKey(ctx context.Context, name string) (created bool, err error)
	WrapWith(ctx context.Context, name string, plain, aad []byte) ([]byte, error)
	UnwrapWith(ctx context.Context, name string, wrapped, aad []byte) ([]byte, error)
	DestroyKey(ctx context.Context, name string) error
}

// OrganizationKeys is the service of the keys of organizations; nil when the setting is off.
func (p *TransitProvider) OrganizationKeys() OrganizationKeyService { return nil }

// DestroyOrganizationTransitKeys destroys the transit keys of erased organizations.
func (k *Keyring) DestroyOrganizationTransitKeys(ctx context.Context, limit int) (int, error) {
	return 0, nil
}

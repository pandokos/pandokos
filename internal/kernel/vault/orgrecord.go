package vault

// The secrets of an organization that a module owns: one table, pandokos.organization_secret, sealed in the form of
// orgsecret.go with the record in the associated data.

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
)

var errOrganizationRecord = errors.New("vault: not implemented")

// PutOrganizationSecret seals plaintext under the active key of the organization of tx (an organization session)
// and inserts the record id, or replaces its sealed value. purpose is "<module>/<purpose>". The organization must
// have an active key (EnsureOrganizationKey, in a transaction of the platform, before).
func (k *Keyring) PutOrganizationSecret(context.Context, store.Tx, organization.ID, string, string, secret.Secret) error {
	return errOrganizationRecord
}

// OpenTenantOrganizationSecret opens a record, of the purpose given, of the organization of the tenant of tx (a
// tenant session). Errors carry no detail, as the keyring's.
func (k *Keyring) OpenTenantOrganizationSecret(context.Context, store.Tx, string, string) (secret.Secret, error) {
	return secret.Secret{}, errOrganizationRecord
}

// ResealOrganizationSecrets seals again the records of the organization of tx that are under another version than
// the active one; it returns how many it sealed.
func (k *Keyring) ResealOrganizationSecrets(context.Context, store.Tx, organization.ID) (int, error) {
	return 0, errOrganizationRecord
}

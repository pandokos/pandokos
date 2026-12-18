package vault

import (
	"context"
	"crypto/subtle"
	"encoding/binary"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// ArchivedOrganizationKey is a row of organization_kek as a bundle of the move of an organization holds it: the key
// of the organization in a version, wrapped by the installation's key version KEKVersion of the cell that exported
// it, or by the organization's own key in the key service (the form 0x05).
type ArchivedOrganizationKey struct {
	Organization organization.ID
	Version      int32
	KEKVersion   string
	Wrapped      []byte
}

// MoveKeys holds, for the offline steps of the move of an organization, the live versions of its keys opened in memory:
// what proves that the data keys and the secrets a bundle carries open with the keys it carries. The keys never leave
// it; Close clears them.
type MoveKeys struct {
	org  organization.ID
	keys map[int32][]byte
}

// NewMoveKeys returns an empty set of the keys of org.
func NewMoveKeys(org organization.ID) *MoveKeys {
	return &MoveKeys{org: org, keys: map[int32][]byte{}}
}

// Close clears the keys.
func (m *MoveKeys) Close() {
	for v, k := range m.keys {
		clear(k)
		delete(m.keys, v)
	}
}

var errMoveKeyForm = errors.New("vault: an organization key of the bundle is not in a form this cell reads")

// openArchived opens a key of a bundle as the cell that wrapped it does: the form 0x05 with the key service of the
// organization (service, which is nil when the configuration does not give organizations a key of their own), any
// other with the provider and the version of the installation key.
func openArchived(ctx context.Context, p KeyProvider, service OrganizationKeyService, k ArchivedOrganizationKey) ([]byte, error) {
	aad := OrganizationKeyAAD(k.Organization, k.Version)
	if IsOrganizationTransitForm(k.Wrapped) {
		if service == nil {
			return nil, errMoveKeyForm
		}
		return service.UnwrapWith(ctx, service.KeyName(k.Organization), k.Wrapped, aad)
	}
	return p.Unwrap(ctx, k.KEKVersion, k.Wrapped, aad)
}

// Open opens a key with the provider that wrapped it and keeps it.
func (m *MoveKeys) Open(ctx context.Context, p KeyProvider, k ArchivedOrganizationKey) error {
	key, err := openArchived(ctx, p, nil, k)
	if err != nil {
		return ErrUnwrap
	}
	m.keep(k.Version, key)
	return nil
}

// Rewrap opens a key with the source (from, and service for the form 0x05), wraps it with the destination's
// installation provider under the same associated data, proves that what the destination wrapped opens to the same
// key, and keeps the key. It returns the version of the installation key the destination wrapped it under and the
// wrapped key.
func (m *MoveKeys) Rewrap(ctx context.Context, from KeyProvider, service OrganizationKeyService, to KeyProvider, k ArchivedOrganizationKey) (kekVersion string, wrapped []byte, err error) {
	key, err := openArchived(ctx, from, service, k)
	if err != nil {
		return "", nil, errors.New("vault: an organization key does not open with the source's keys")
	}
	aad := OrganizationKeyAAD(k.Organization, k.Version)
	kekVersion, wrapped, err = to.Wrap(ctx, key, aad)
	if err != nil {
		clear(key)
		return "", nil, errors.New("vault: the destination's provider cannot wrap an organization key")
	}
	back, err := to.Unwrap(ctx, kekVersion, wrapped, aad)
	same := err == nil && subtle.ConstantTimeCompare(back, key) == 1
	clear(back)
	if !same {
		clear(key)
		return "", nil, errors.New("vault: a re-wrapped organization key does not open with the destination's provider")
	}
	m.keep(k.Version, key)
	return kekVersion, wrapped, nil
}

func (m *MoveKeys) keep(version int32, key []byte) {
	clear(m.keys[version])
	m.keys[version] = key
}

// DataKey opens a data key of a tenant of the organization, in the organization form, with the key version it names, and
// returns it in the domain d. The version is the one of the data key.
func (m *MoveKeys) DataKey(d Domain, id tenant.ID, version int32, wrapped []byte) (*DataKey, error) {
	ov, err := organizationFormVersion(wrapped)
	if err != nil {
		return nil, err
	}
	key, ok := m.keys[ov]
	if !ok {
		return nil, ErrKeyVersionUnknown
	}
	raw, err := openOrganizationForm(key, wrapped, OrganizationDataAAD(m.org, id, version))
	if err != nil {
		return nil, ErrUnwrap
	}
	defer clear(raw)
	return NewDataKey(raw, d, id, version)
}

// CheckSecret proves that a secret the organization owns, sealed under its key in version for a purpose, opens. The
// plaintext is cleared before it returns.
func (m *MoveKeys) CheckSecret(purpose string, version int32, sealed []byte) error {
	if len(sealed) <= orgSecretHeader || sealed[0] != formatOrganizationSecret || version < 1 ||
		binary.BigEndian.Uint32(sealed[1:orgSecretHeader]) != uint32(version) { //nolint:gosec // a bit pattern
		return errOrganizationSecret
	}
	key, ok := m.keys[version]
	if !ok {
		return ErrKeyVersionUnknown
	}
	aead, err := organizationAEAD(key)
	if err != nil {
		return err
	}
	plain, err := aead.Open(nil, nil, sealed[orgSecretHeader:], organizationSecretAAD(m.org, purpose, version))
	if err != nil {
		return ErrUnwrap
	}
	clear(plain)
	return nil
}

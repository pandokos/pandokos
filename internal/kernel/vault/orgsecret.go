package vault

import (
	"context"
	"encoding/binary"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

const (
	// formatOrganizationSecret is the first byte of a secret that an organization owns, sealed under its key.
	formatOrganizationSecret byte = 0x04
	// labelOsecAAD starts the associated data of such a secret.
	labelOsecAAD    = "pandokos/osec/v1"
	orgSecretHeader = 1 + 4
)

var errOrganizationSecret = errors.New("vault: not a secret of an organization")

// organizationSecretAAD returns "pandokos/osec/v1", 0x00, the 16 bytes of the organization ID, the purpose, 0x00 and the
// version as four big-endian bytes.
func organizationSecretAAD(org organization.ID, purpose string, version int32) []byte {
	b := make([]byte, 0, len(labelOsecAAD)+1+16+len(purpose)+1+4)
	b = append(b, labelOsecAAD...)
	b = append(b, 0)
	b = append(b, org[:]...)
	b = append(b, purpose...)
	b = append(b, 0)
	return binary.BigEndian.AppendUint32(b, uint32(version)) // #nosec G115 -- a bit pattern, fixed by the format
}

// SealOrganizationSecret seals plaintext under the active key version of the organization of the transaction (an
// organization session): 0x04, the version (four bytes, big endian), the nonce, the ciphertext and the tag, AES-256-GCM,
// with the associated data of organizationSecretAAD. The organization must have an active key (EnsureOrganizationKey).
func (k *Keyring) SealOrganizationSecret(ctx context.Context, tx store.Tx, org organization.ID, purpose string, plaintext secret.Secret) (sealed []byte, version int32, err error) {
	row, err := organizationSessionKEK(ctx, tx, org, nil)
	if err != nil {
		return nil, 0, err
	}
	sealed, err = k.sealUnder(ctx, row, purpose, plaintext)
	if err != nil {
		return nil, 0, err
	}
	return sealed, row.version, nil
}

// sealUnder is SealOrganizationSecret with the key version already read.
func (k *Keyring) sealUnder(ctx context.Context, row orgKEK, purpose string, plaintext secret.Secret) ([]byte, error) {
	key, err := k.organizationKey(ctx, row)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	aead, err := organizationAEAD(key)
	if err != nil {
		return nil, &KeyringError{Organization: row.org, Version: row.version, Step: "wrap", err: err}
	}
	out := make([]byte, orgSecretHeader)
	out[0] = formatOrganizationSecret
	binary.BigEndian.PutUint32(out[1:], uint32(row.version)) // #nosec G115 -- a bit pattern
	return aead.Seal(out, nil, []byte(plaintext.Reveal()), organizationSecretAAD(row.org, purpose, row.version)), nil
}

// OpenOrganizationSecret opens a secret that SealOrganizationSecret sealed under version of the organization's key.
func (k *Keyring) OpenOrganizationSecret(ctx context.Context, tx store.Tx, org organization.ID, purpose string, version int32, sealed []byte) (secret.Secret, error) {
	if !isOrganizationSecret(sealed, version) {
		return secret.Secret{}, &KeyringError{Organization: org, Version: version, Step: "open", err: errOrganizationSecret}
	}
	row, err := organizationSessionKEK(ctx, tx, org, &version)
	if err != nil {
		return secret.Secret{}, err
	}
	return k.openUnder(ctx, row, purpose, sealed)
}

// isOrganizationSecret reports whether sealed has the form of a secret sealed under version.
func isOrganizationSecret(sealed []byte, version int32) bool {
	return len(sealed) > orgSecretHeader && sealed[0] == formatOrganizationSecret &&
		binary.BigEndian.Uint32(sealed[1:orgSecretHeader]) == uint32(version) //nolint:gosec // a bit pattern
}

// openUnder opens a sealed secret with the key version it names, already read.
func (k *Keyring) openUnder(ctx context.Context, row orgKEK, purpose string, sealed []byte) (secret.Secret, error) {
	if !isOrganizationSecret(sealed, row.version) {
		return secret.Secret{}, &KeyringError{Organization: row.org, Version: row.version, Step: "open", err: errOrganizationSecret}
	}
	key, err := k.organizationKey(ctx, row)
	if err != nil {
		return secret.Secret{}, err
	}
	defer clear(key)
	aead, err := organizationAEAD(key)
	if err != nil {
		return secret.Secret{}, &KeyringError{Organization: row.org, Version: row.version, Step: "open", err: err}
	}
	plain, err := aead.Open(nil, nil, sealed[orgSecretHeader:], organizationSecretAAD(row.org, purpose, row.version))
	if err != nil {
		return secret.Secret{}, &KeyringError{Organization: row.org, Version: row.version, Step: "open", err: ErrUnwrap}
	}
	defer clear(plain)
	return secret.New(string(plain)), nil
}

// organizationSessionKEK reads one version of the key of the organization of the transaction, or the active one.
func organizationSessionKEK(ctx context.Context, tx store.Tx, org organization.ID, version *int32) (orgKEK, error) {
	r, err := queries.New(tx).GetOrganizationSessionKEK(ctx, version)
	if errors.Is(err, store.ErrNoRows) {
		var v int32
		if version != nil {
			v = *version
		}
		return orgKEK{}, &KeyringError{Organization: org, Version: v, Step: "load", err: ErrKeyVersionUnknown}
	}
	if err != nil {
		return orgKEK{}, &KeyringError{Organization: org, Step: "load", err: err}
	}
	id, err := organization.ParseID(r.OrganizationID)
	if err != nil || id != org {
		return orgKEK{}, &KeyringError{Organization: org, Version: r.Version, Step: "load", err: ErrKeyVersionUnknown}
	}
	return orgKEK{org: id, version: r.Version, state: r.State, kekVersion: r.KekVersion, wrapped: r.WrappedKey}, nil
}

// EnsureOrganizationKey makes sure that org has an active key version, creating the first one as the worker does for an
// organization that was adopted without one (13.1). It runs in a platform transaction of its own; two callers that race
// end in one key. A closed organization gets none and the error says so.
func (k *Keyring) EnsureOrganizationKey(ctx context.Context, org organization.ID) error {
	if k.db == nil {
		return &KeyringError{Organization: org, Step: "create", err: errors.New("no database")}
	}
	id := org.String()
	err := k.db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		rows, err := queries.New(tx).ListOrganizationKEKs(c, &id)
		if err != nil {
			return &KeyringError{Organization: org, Step: "load", err: err}
		}
		for _, r := range rows {
			if r.State == stateActive {
				return nil
			}
		}
		_, err = k.CreateOrganizationKey(c, tx, org)
		return err
	})
	if err != nil && isKeyCreationRace(err) {
		return nil
	}
	return err
}

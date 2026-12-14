package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The formats of the organization key and of a data key wrapped by it (ADR 0090). The labels never change:
// wrapped keys are stored under them.
const (
	// formatOrganization is the first byte of a data key in the organization form; the v0.4 forms are 0x01
	// (local) and 0x02 (transit), written by the providers.
	formatOrganization byte = 0x03
	// labelOrganizationKeyAAD starts the associated data of an organization key wrapped by the installation's provider.
	labelOrganizationKeyAAD = "pandokos/okek/v1"
	// labelDataAADv2 starts the associated data of a data key in the organization form.
	labelDataAADv2 = "pandokos/dek/v2"

	organizationKeyLen = 32
	// orgFormHeader is the form byte and the version of the organization key, four bytes big endian.
	orgFormHeader = 1 + 4
	// orgFormLen is the length of a data key of 32 bytes in the organization form: the header, the nonce of
	// 12 bytes, the key and the tag of 16 bytes.
	orgFormLen = orgFormHeader + 12 + dataKeyLen + 16
)

var errOrganizationForm = errors.New("vault: not a data key in the organization form")

// OrganizationKeyAAD returns the associated data of the organization key of org in version: "pandokos/okek/v1",
// 0x00, the 16 bytes of the organization ID and the version as four big-endian bytes.
func OrganizationKeyAAD(org organization.ID, version int32) []byte {
	b := make([]byte, 0, len(labelOrganizationKeyAAD)+1+16+4)
	b = append(b, labelOrganizationKeyAAD...)
	b = append(b, 0)
	b = append(b, org[:]...)
	return binary.BigEndian.AppendUint32(b, uint32(version)) // #nosec G115 -- a bit pattern, fixed by the format
}

// OrganizationDataAAD returns the associated data of a data key in the organization form: "pandokos/dek/v2", 0x00,
// the organization ID, the tenant ID (16 bytes each) and the version of the data key as four big-endian bytes.
func OrganizationDataAAD(org organization.ID, id tenant.ID, version int32) []byte {
	b := make([]byte, 0, len(labelDataAADv2)+1+16+16+4)
	b = append(b, labelDataAADv2...)
	b = append(b, 0)
	b = append(b, org[:]...)
	b = append(b, id[:]...)
	return binary.BigEndian.AppendUint32(b, uint32(version)) // #nosec G115 -- a bit pattern, fixed by the format
}

// IsOrganizationForm reports whether a wrapped data key is in the organization form (its first byte).
func IsOrganizationForm(wrapped []byte) bool {
	return len(wrapped) > 0 && wrapped[0] == formatOrganization
}

// organizationFormVersion returns the version of the organization key a data key in the organization form names. It
// refuses any other first byte and any length but the one of a data key of 32 bytes.
func organizationFormVersion(wrapped []byte) (int32, error) {
	if !IsOrganizationForm(wrapped) || len(wrapped) != orgFormLen {
		return 0, errOrganizationForm
	}
	v := binary.BigEndian.Uint32(wrapped[1:orgFormHeader])
	if v == 0 || v > 1<<31-1 {
		return 0, errOrganizationForm
	}
	return int32(v), nil // #nosec G115 -- bounded above
}

// organizationAEAD returns AES-256-GCM on an organization key, with a random nonce put in front of the ciphertext.
func organizationAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != organizationKeyLen {
		return nil, errors.New("vault: an organization key is 32 bytes")
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("vault: cipher")
	}
	return cipher.NewGCMWithRandomNonce(blk)
}

// sealOrganizationForm wraps a data key under the organization key in version: 0x03, the version, the nonce, the
// encrypted data key and the tag. The key is not retained.
func sealOrganizationForm(key []byte, version int32, dataKey, aad []byte) ([]byte, error) {
	aead, err := organizationAEAD(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, orgFormHeader, orgFormLen)
	out[0] = formatOrganization
	binary.BigEndian.PutUint32(out[1:], uint32(version)) // #nosec G115 -- a bit pattern
	return aead.Seal(out, nil, dataKey, aad), nil
}

// openOrganizationForm opens a data key in the organization form with the organization key. The result is the
// caller's to clear. The version of the key is not checked here: the caller chose the key by it.
func openOrganizationForm(key, wrapped, aad []byte) ([]byte, error) {
	if _, err := organizationFormVersion(wrapped); err != nil {
		return nil, err
	}
	aead, err := organizationAEAD(key)
	if err != nil {
		return nil, err
	}
	out, err := aead.Open(nil, nil, wrapped[orgFormHeader:], aad)
	if err != nil {
		return nil, ErrUnwrap
	}
	return out, nil
}

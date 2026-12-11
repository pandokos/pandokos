package vault

import (
	"context"
	"crypto/subtle"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// UnwrapDataKey opens a stored data key of a tenant with the provider: the data key of the version in the domain d, wrapped by
// the key-encryption key version kekVersion. The result is the data key; the clear bytes are cleared before
// it returns. It is what the move of a tenant uses to know that a cell holds the key a bundle was wrapped by.
func UnwrapDataKey(ctx context.Context, p KeyProvider, d Domain, id tenant.ID, version int32, kekVersion string, wrapped []byte) (*DataKey, error) {
	raw, err := p.Unwrap(ctx, kekVersion, wrapped, DataAAD(id, version))
	if err != nil {
		return nil, errors.New("vault: a data key does not unwrap with the provider")
	}
	defer clear(raw)
	return NewDataKey(raw, d, id, version)
}

// RewrapDataKey moves a stored data key of a tenant from one provider to another: it unwraps it with from,
// wraps it with to under the same associated data, and proves that what to wrapped unwraps to the same key.
// It returns the key-encryption key version to records and the wrapped key, and the data key, which the caller
// uses to open the secrets sealed under it. Nothing but the new wrapping leaves the function in clear.
func RewrapDataKey(ctx context.Context, from, to KeyProvider, d Domain, id tenant.ID, version int32, kekVersion string, wrapped []byte) (newVersion string, newWrapped []byte, dk *DataKey, err error) {
	aad := DataAAD(id, version)
	raw, err := from.Unwrap(ctx, kekVersion, wrapped, aad)
	if err != nil {
		return "", nil, nil, errors.New("vault: a data key does not unwrap with the source's provider")
	}
	defer clear(raw)
	newVersion, newWrapped, err = to.Wrap(ctx, raw, aad)
	if err != nil {
		return "", nil, nil, errors.New("vault: the destination's provider cannot wrap a data key")
	}
	back, err := to.Unwrap(ctx, newVersion, newWrapped, aad)
	if err != nil || subtle.ConstantTimeCompare(back, raw) != 1 {
		clear(back)
		return "", nil, nil, errors.New("vault: a re-wrapped data key does not unwrap with the destination's provider")
	}
	clear(back)
	dk, err = NewDataKey(raw, d, id, version)
	if err != nil {
		return "", nil, nil, err
	}
	return newVersion, newWrapped, dk, nil
}

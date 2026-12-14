package vault

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// dataKeyVersion is the only version of a tenant's data key this sprint creates.
const dataKeyVersion int32 = 1

// Sealer is the administration side of the vault: it creates the data key of a tenant and seals
// credentials under it. It never reads a sealed secret and keeps no data key in memory beyond
// one call.
type Sealer struct {
	kr *Keyring
	d  Domain
}

// Sealed is what Seal returns: the sealed secret and the metadata derived from it. It prints
// nothing but the redaction marker.
type Sealed struct {
	// KeyVersion is the version of the data key the secret was sealed under.
	KeyVersion int32
	// Secret is the sealed secret: 0x01, nonce, ciphertext, tag.
	Secret []byte
	// Fingerprint and Hint identify the secret without revealing it.
	Fingerprint, Hint string
	// DataKeyCreated reports whether this call created the data key of the tenant.
	DataKeyCreated bool
	// KEKVersion is the version of the key-encryption key that wraps the data key.
	KEKVersion string
}

// NewSealer returns a Sealer that wraps data keys with the keyring kr and seals in the domain d.
func NewSealer(kr *Keyring, d Domain) (*Sealer, error) {
	if kr == nil {
		return nil, errors.New("vault: a sealer needs a keyring")
	}
	if d.zero() {
		return nil, errNoDomain
	}
	return &Sealer{kr: kr, d: d}, nil
}

// EnsureDataKey creates version 1 of the data key of tenant id if it is missing. tx is a
// session of that tenant (or the provisioning transaction after bind). It reports whether this
// call created the key and the version of the key-encryption key that wraps it. Two concurrent
// first calls both wrap a fresh key; one row wins and the loser reads it back.
func (s *Sealer) EnsureDataKey(ctx context.Context, tx store.Tx, id tenant.ID) (created bool, kekVersion string, err error) {
	q := queries.New(tx)
	row, err := q.GetDataKey(ctx, dataKeyVersion)
	if err == nil {
		return false, row.KekVersion, nil
	}
	if !errors.Is(err, store.ErrNoRows) {
		return false, "", err
	}
	raw := make([]byte, dataKeyLen)
	defer clear(raw)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return false, "", fmt.Errorf("vault: no random bytes: %w", err)
	}
	var version string
	var n int64
	for attempt := 0; ; attempt++ {
		var wrapped []byte
		version, wrapped, err = s.kr.WrapDataKey(ctx, tx, id, dataKeyVersion, raw)
		if err != nil {
			return false, "", &SealError{Cause: sealCause(err), TenantID: id, DataKeyVersion: dataKeyVersion, msg: "the data key cannot be wrapped", err: err}
		}
		n, err = createDataKey(ctx, tx, queries.CreateDataKeyParams{
			TenantID: id.String(), Version: dataKeyVersion, KekVersion: version, WrappedKey: wrapped,
		})
		if err == nil {
			break
		}
		_, name, ok := store.ConstraintViolation(err)
		switch {
		case ok && name == "tenant_data_key_kek_active":
			// Another instance activated another key: this one must not create a data key (§5.8).
			return false, "", &SealError{Cause: "kek_replaced", TenantID: id, KEKVersion: version, DataKeyVersion: dataKeyVersion, msg: "the key-encryption key of this instance was replaced", err: ErrKeyReplaced}
		case ok && name == "tenant_data_key_organization_kek_active":
			// The key of the organization was rotated or wrapped again between the read and the insert: read it
			// again once; a second change is a failure that passes (kek_unavailable).
			if attempt == 0 {
				continue
			}
			return false, "", &SealError{Cause: "kek_unavailable", TenantID: id, KEKVersion: version, DataKeyVersion: dataKeyVersion, msg: "the key of the organization changed while the data key was written", err: ErrKeyVersionUnknown}
		}
		return false, "", err
	}
	if n == 1 {
		return true, version, nil
	}
	row, err = q.GetDataKey(ctx, dataKeyVersion)
	if err != nil {
		return false, "", err
	}
	return false, row.KekVersion, nil
}

// SealError is the failure of Seal when the key material is at fault. It is an ErrUnavailable
// (the administration API answers 503) and it keeps the class of the cause and the identifiers
// known at write time, so the log line can say what §5.10 says for a read. The text of the
// provider error is kept for errors.Is, never for a log: it can carry paths.
type SealError struct {
	// Cause is "data_key_unwrap" (the stored data key does not unwrap), "kek_unavailable"
	// (the key-encryption key version is unknown or the provider cannot answer), "kek_provider_unavailable"
	// (a key provider is out of reach or refuses, for a reason that may pass) or "kek_replaced"
	// (another instance activated another version, so this one creates no data key).
	Cause string
	// TenantID, CredentialID, KEKVersion and DataKeyVersion are empty or zero when not known.
	TenantID       tenant.ID
	CredentialID   string
	KEKVersion     string
	DataKeyVersion int32
	msg            string
	err            error
}

func (e *SealError) Error() string { return fmt.Sprintf("%s: %s: %v", ErrUnavailable, e.msg, e.err) }

// Unwrap reports ErrUnavailable and the provider error.
func (e *SealError) Unwrap() []error {
	if e.err == nil {
		return []error{ErrUnavailable}
	}
	return []error{ErrUnavailable, e.err}
}

// sealCause classes a provider error the way the opener does.
func sealCause(err error) string {
	if errors.Is(err, ErrUnwrap) {
		return "data_key_unwrap"
	}
	if errors.Is(err, ErrProviderUnavailable) {
		return "kek_provider_unavailable"
	}
	return "kek_unavailable"
}

// Seal ensures the data key of the tenant, unwraps it, seals plaintext for credentialID and
// computes the fingerprint and the hint. A data key that does not unwrap is ErrUnavailable.
func (s *Sealer) Seal(ctx context.Context, tx store.Tx, id tenant.ID, credentialID string, plaintext secret.Secret) (Sealed, error) {
	created, _, err := s.EnsureDataKey(ctx, tx, id)
	if err != nil {
		return Sealed{}, err
	}
	row, err := queries.New(tx).GetDataKey(ctx, dataKeyVersion)
	if err != nil {
		return Sealed{}, err
	}
	raw, err := s.kr.UnwrapDataKey(ctx, tx, id, row.Version, row.KekVersion, row.WrappedKey)
	if err != nil {
		return Sealed{}, &SealError{
			Cause: sealCause(err), TenantID: id, CredentialID: credentialID, KEKVersion: row.KekVersion, DataKeyVersion: row.Version,
			msg: "the data key of the tenant does not unwrap", err: err,
		}
	}
	defer clear(raw)
	dk, err := NewDataKey(raw, s.d, id, row.Version)
	if err != nil {
		return Sealed{}, err
	}
	plain := []byte(plaintext.Reveal())
	defer clear(plain)
	sealed, err := dk.Seal(credentialID, plain)
	if err != nil {
		return Sealed{}, err
	}
	fp, err := dk.Fingerprint(plain)
	if err != nil {
		return Sealed{}, err
	}
	return Sealed{
		KeyVersion:     row.Version,
		Secret:         sealed,
		Fingerprint:    fp,
		Hint:           Hint(plaintext.Reveal()),
		DataKeyCreated: created,
		KEKVersion:     row.KekVersion,
	}, nil
}

// String returns the redaction marker.
func (Sealed) String() string { return secret.Redacted }

// GoString returns the redaction marker.
func (Sealed) GoString() string { return secret.Redacted }

// Format writes the redaction marker for every verb.
func (Sealed) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, secret.Redacted) }

// LogValue returns the redaction marker as a log value.
func (Sealed) LogValue() slog.Value { return slog.StringValue(secret.Redacted) }

// MarshalJSON returns the redaction marker as a JSON string.
func (Sealed) MarshalJSON() ([]byte, error) { return []byte(`"` + secret.Redacted + `"`), nil }

// MarshalText returns the redaction marker.
func (Sealed) MarshalText() ([]byte, error) { return []byte(secret.Redacted), nil }

// createDataKey is CreateDataKey inside a savepoint: a refused insert leaves the transaction usable, so that the
// caller can read the keys again and write once more.
func createDataKey(ctx context.Context, tx store.Tx, p queries.CreateDataKeyParams) (int64, error) {
	if _, err := tx.Exec(ctx, "SAVEPOINT data_key"); err != nil {
		return 0, err
	}
	n, err := queries.New(tx).CreateDataKey(ctx, p)
	if err != nil {
		if _, rerr := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT data_key"); rerr != nil {
			return 0, rerr
		}
		return 0, err
	}
	_, err = tx.Exec(ctx, "RELEASE SAVEPOINT data_key")
	return n, err
}

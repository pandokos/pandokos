package vault

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Value is one value to seal. Index, when not nil, is a message to fingerprint with the same data key.
// A Value with a nil Plaintext is not sealed: only its Index is fingerprinted. It prints nothing but the
// redaction marker.
type Value struct {
	RecordID         string
	Plaintext, Index []byte
}

// SealedValue is what SealMany returns for one Value: Sealed is nil without a Plaintext; Fingerprint is the
// 16 bytes of the fingerprint of Index, nil without one.
type SealedValue struct{ Sealed, Fingerprint []byte }

// Batch is what SealMany returns. Its first three fields are those of Sealed.
type Batch struct {
	KeyVersion     int32
	DataKeyCreated bool
	KEKVersion     string
	Values         []SealedValue // in the order given
}

// SealMany seals values of one tenant in the sealer's domain with one unwrap of its data key, which it creates
// in tx when the tenant has none, as Seal does. A data key that does not unwrap is ErrUnavailable. An empty list
// and a value with neither a plaintext nor an index are errors. The plaintexts stay the caller's to clear.
func (s *Sealer) SealMany(ctx context.Context, tx store.Tx, id tenant.ID, values []Value) (Batch, error) {
	if len(values) == 0 {
		return Batch{}, errors.New("vault: nothing to seal")
	}
	for _, v := range values {
		if v.Plaintext == nil && v.Index == nil {
			return Batch{}, errors.New("vault: a value has neither a plaintext nor an index")
		}
	}
	created, _, err := s.EnsureDataKey(ctx, tx, id)
	if err != nil {
		return Batch{}, err
	}
	row, err := queries.New(tx).GetDataKey(ctx, dataKeyVersion)
	if err != nil {
		return Batch{}, err
	}
	raw, err := s.kr.UnwrapDataKey(ctx, tx, id, row.Version, row.KekVersion, row.WrappedKey)
	if err != nil {
		return Batch{}, &SealError{
			Cause: sealCause(err), TenantID: id, KEKVersion: row.KekVersion, DataKeyVersion: row.Version,
			msg: "the data key of the tenant does not unwrap", err: err,
		}
	}
	defer clear(raw)
	dk, err := NewDataKey(raw, s.d, id, row.Version)
	if err != nil {
		return Batch{}, err
	}
	out := Batch{KeyVersion: row.Version, DataKeyCreated: created, KEKVersion: row.KekVersion, Values: make([]SealedValue, len(values))}
	for i, v := range values {
		if v.Plaintext != nil {
			if out.Values[i].Sealed, err = dk.Seal(v.RecordID, v.Plaintext); err != nil {
				return Batch{}, err
			}
		}
		if v.Index != nil {
			if out.Values[i].Fingerprint, err = dk.fingerprint(v.Index); err != nil {
				return Batch{}, err
			}
		}
	}
	return out, nil
}

// String returns the redaction marker.
func (Value) String() string { return secret.Redacted }

// GoString returns the redaction marker.
func (Value) GoString() string { return secret.Redacted }

// Format writes the redaction marker for every verb.
func (Value) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, secret.Redacted) }

// LogValue returns the redaction marker as a log value.
func (Value) LogValue() slog.Value { return slog.StringValue(secret.Redacted) }

// MarshalJSON returns the redaction marker as a JSON string.
func (Value) MarshalJSON() ([]byte, error) { return []byte(`"` + secret.Redacted + `"`), nil }

// MarshalText returns the redaction marker.
func (Value) MarshalText() ([]byte, error) { return []byte(secret.Redacted), nil }

// String returns the redaction marker.
func (SealedValue) String() string { return secret.Redacted }

// GoString returns the redaction marker.
func (SealedValue) GoString() string { return secret.Redacted }

// Format writes the redaction marker for every verb.
func (SealedValue) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, secret.Redacted) }

// LogValue returns the redaction marker as a log value.
func (SealedValue) LogValue() slog.Value { return slog.StringValue(secret.Redacted) }

// MarshalJSON returns the redaction marker as a JSON string.
func (SealedValue) MarshalJSON() ([]byte, error) { return []byte(`"` + secret.Redacted + `"`), nil }

// MarshalText returns the redaction marker.
func (SealedValue) MarshalText() ([]byte, error) { return []byte(secret.Redacted), nil }

// String returns the redaction marker.
func (Batch) String() string { return secret.Redacted }

// GoString returns the redaction marker.
func (Batch) GoString() string { return secret.Redacted }

// Format writes the redaction marker for every verb.
func (Batch) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, secret.Redacted) }

// LogValue returns the redaction marker as a log value.
func (Batch) LogValue() slog.Value { return slog.StringValue(secret.Redacted) }

// MarshalJSON returns the redaction marker as a JSON string.
func (Batch) MarshalJSON() ([]byte, error) { return []byte(`"` + secret.Redacted + `"`), nil }

// MarshalText returns the redaction marker.
func (Batch) MarshalText() ([]byte, error) { return []byte(secret.Redacted), nil }

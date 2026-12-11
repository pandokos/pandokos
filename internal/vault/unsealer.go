package vault

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/pandokos/pandokos/internal/secret"
	"github.com/pandokos/pandokos/internal/store"
	"github.com/pandokos/pandokos/internal/tenant"
)

// MaxDataKeys is the bound of the Unsealer's cache: a full map is emptied.
const MaxDataKeys = 10000

// DataKeyRow is a stored data key of a tenant as the Unsealer reads it.
type DataKeyRow struct {
	Version    int32
	KEKVersion string
	Wrapped    []byte
}

// DataKeySource reads the data key of a tenant in that tenant's session. A row that does not exist is
// store.ErrNoRows.
type DataKeySource interface {
	DataKey(ctx context.Context, id tenant.ID, version int32) (DataKeyRow, error)
}

// UnsealerOptions are the arguments of NewUnsealer.
type UnsealerOptions struct {
	DB         *store.DB        // the pool the data keys are read on
	Source     DataKeySource    // instead of DB, for the tests of the packages that use an Unsealer; exactly one of the two
	Provider   KeyProvider      // unwraps the data keys
	Logger     *slog.Logger     // the debug line "vault cache flushed" (reason "full")
	Now        func() time.Time // time.Now when nil
	DataKeyTTL time.Duration    // 1 s to 15 m
}

// Unsealer opens the values a Sealer sealed. It reads the data key of the tenant, unwraps it with the key
// provider, and keeps the derived key in a bounded cache; concurrent first calls of a tenant share one load.
// A caller never receives a key. Every formatting path prints the redaction marker.
type Unsealer struct{}

var errNotImplemented = errors.New("vault: not implemented")

// NewUnsealer returns an Unsealer. It refuses neither or both of DB and Source, a nil provider, a nil
// logger and a lifetime outside 1 s to 15 m.
func NewUnsealer(_ UnsealerOptions) (*Unsealer, error) { return nil, errNotImplemented }

// Unseal opens the sealed value of credentialID of tenant id, sealed under the data key keyVersion.
// When the key material is at fault the error is an *UnsealError; when the database is out of reach or
// ctx ends it is an ErrUnavailable that is not an *UnsealError.
func (*Unsealer) Unseal(_ context.Context, _ tenant.ID, _ string, _ int32, _ []byte) (secret.Secret, error) {
	return secret.Secret{}, errNotImplemented
}

// Invalidate forgets the data keys of one tenant. It logs nothing.
func (*Unsealer) Invalidate(_ tenant.ID) {}

// Flush forgets every data key. It logs nothing.
func (*Unsealer) Flush() {}

// UnsealError is the failure of Unseal when the key material is at fault. Its text is the text of Err.
type UnsealError struct {
	Cause      string // data_key_missing, data_key_unwrap, kek_unavailable, kek_provider_unavailable, authentication
	KEKVersion string // empty when the data key row was not read
	Err        error  // what Open returned before the split: ErrUndecryptable or ErrUnavailable, wrapped as today
}

// Error returns the text of Err.
func (e *UnsealError) Error() string { return e.Err.Error() }

// Unwrap returns Err.
func (e *UnsealError) Unwrap() error { return e.Err }

// The six methods below have pointer receivers: the Unsealer holds locks and is never copied.

// String returns the redaction marker.
func (*Unsealer) String() string { return secret.Redacted }

// GoString returns the redaction marker.
func (*Unsealer) GoString() string { return secret.Redacted }

// Format writes the redaction marker for every verb.
func (*Unsealer) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, secret.Redacted) }

// LogValue returns the redaction marker as a log value.
func (*Unsealer) LogValue() slog.Value { return slog.StringValue(secret.Redacted) }

// MarshalJSON returns the redaction marker as a JSON string.
func (*Unsealer) MarshalJSON() ([]byte, error) { return []byte(`"` + secret.Redacted + `"`), nil }

// MarshalText returns the redaction marker.
func (*Unsealer) MarshalText() ([]byte, error) { return []byte(secret.Redacted), nil }

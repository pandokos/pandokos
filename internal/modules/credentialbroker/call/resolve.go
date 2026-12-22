package call

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/connection"
)

// Connections returns the connection a call is made through.
type Connections interface {
	Resolve(ctx context.Context, p authz.Principal, requestID, name string) (Resolved, error)
}

// Resolved is a connection ready for a call.
type Resolved struct {
	ID, Name string
	Base     *url.URL
	Private  bool
	Scheme   connection.Scheme
	Secret   secret.Secret
}

// The errors of Resolve; anything else wraps vault.ErrUnavailable.
var (
	ErrNotFound     = errors.New("call: no such connection") // also: the account is not admitted
	ErrDisabled     = errors.New("call: the connection is disabled")
	ErrNoCredential = errors.New("call: the connection has no credential")
)

// ErrNotAdmitted is ErrNotFound for a connection that exists and does not admit the account: the caller is told
// the same, the operator's line tells them apart.
var ErrNotAdmitted = fmt.Errorf("%w: the account is not admitted", ErrNotFound)

// NotAdmitted reports whether err is ErrNotAdmitted.
func NotAdmitted(err error) bool { return errors.Is(err, ErrNotAdmitted) }

// maxCacheEntries bounds the cache of a resolver; a full one is emptied.
const maxCacheEntries = 10000

// ResolverOptions are the arguments of NewResolver.
type ResolverOptions struct {
	DB            *store.DB // the gateway pool
	Keyring       *vault.Keyring
	Logger        *slog.Logger
	Now           func() time.Time
	CredentialTTL time.Duration // cache.credential_ttl
	DataKeyTTL    time.Duration // cache.data_key_ttl
}

// Resolver reads the connection of a call in the session of the principal's tenant, opens its credential and keeps
// the result in a bounded cache.
type Resolver struct {
	maxEntries int // maxCacheEntries
}

var _ Connections = (*Resolver)(nil)

// NewResolver returns a resolver.
func NewResolver(ResolverOptions) (*Resolver, error) {
	return &Resolver{maxEntries: maxCacheEntries}, nil
}

// Resolve returns the connection called name of the principal's tenant, ready for a call.
func (*Resolver) Resolve(context.Context, authz.Principal, string, string) (Resolved, error) {
	return Resolved{}, errors.New("not implemented")
}

// Invalidate applies a notification payload of the channel pandokos_cache.
func (*Resolver) Invalidate(string) {}

// Flush empties the cache.
func (*Resolver) Flush() {}

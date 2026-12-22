package call

// The sender of revocations (sprint 15.3, section 5.5): what the administration queued when a consent was revoked
// is told to the service by the gateway role, which alone opens a token.

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
)

// RevocationOutcomes are how a queued revocation ends.
var RevocationOutcomes []string

// RevokerOptions are the arguments of NewRevoker.
type RevokerOptions struct {
	DB           *store.DB
	Unsealer     *vault.Unsealer
	Applications Applications
	OAuth        *oauth.Client
	Logger       *slog.Logger
	Every        time.Duration // between two passes; 15 s
}

// Revoker sends the queued revocations.
type Revoker struct{ o RevokerOptions }

// NewRevoker returns a sender of revocations.
func NewRevoker(o RevokerOptions) *Revoker { return &Revoker{o: o} }

// Run makes a pass every o.Every until ctx ends.
func (r *Revoker) Run(ctx context.Context) { <-ctx.Done() }

// Pass takes and finishes the due rows one after the other, at most sixteen, and returns how many it took.
func (r *Revoker) Pass(context.Context) (int, error) { return 0, errors.New("call: not implemented") }

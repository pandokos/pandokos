package call

// The return of a consent (sprint 15.3, section 5.6): the one target under /-/ that takes no Pandokos credential.

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
)

// Applications opens the client secret of an application of the organization of the tenant of tx (a tenant
// session).
type Applications interface {
	OpenSecret(ctx context.Context, tx store.Tx, applicationID string) (secret.Secret, error)
}

// ConsentMetrics counts the returns of consents (M89).
type ConsentMetrics interface {
	Consent(ctx context.Context, outcome string)
}

// ConsentOutcomes are how a return ends once its state is known.
var ConsentOutcomes []string

// CallbackOptions are the arguments of NewCallback.
type CallbackOptions struct {
	DB           *store.DB // the gateway role's, as the resolver's
	Unsealer     *vault.Unsealer
	Sealer       Sealer
	Applications Applications
	OAuth        *oauth.Client
	Logger       *slog.Logger
	Metrics      ConsentMetrics
	Invalidate   func(tid tenant.ID)
}

// NewCallback returns the handler of the return of a consent.
func NewCallback(CallbackOptions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotImplemented)
	})
}

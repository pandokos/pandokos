package call

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/oauth"
)

// ConsentMetrics counts the returns of consents.
type ConsentMetrics interface{ Consent(outcome string) }

// CallbackOptions are the arguments of NewCallback.
type CallbackOptions struct {
	DB          *store.DB // the gateway pool
	Unsealer    *vault.Unsealer
	Sealer      *vault.Sealer
	OAuth       *oauth.Client
	RedirectURI string
	Now         func() time.Time // time.Now when nil
	Logger      *slog.Logger
	Metrics     ConsentMetrics // optional
	Invalidate  func(tid tenant.ID)
}

// ConsentOutcomes are what the return of a consent can end with.
var ConsentOutcomes []string

// NewCallback returns the handler of the return of a consent.
func NewCallback(CallbackOptions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotImplemented) })
}

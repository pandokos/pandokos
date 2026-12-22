package call

import (
	"context"
	"crypto/x509"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/trace"

	"github.com/pandokos/pandokos/internal/kernel/authz"
)

// Authenticator turns the presented credential into a principal. It returns an error that wraps
// authz.ErrUnauthenticated or authz.ErrUnavailable.
type Authenticator interface {
	Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error)
}

// AuthFailure is a failed authentication to audit.
type AuthFailure struct{ RequestID, Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject string }

// FailureRecorder audits a failed authentication.
type FailureRecorder interface {
	Record(ctx context.Context, f AuthFailure) (audited bool)
}

// Options configure a Handler.
type Options struct {
	Logger              *slog.Logger         // required
	Authenticator       Authenticator        // required
	Failures            FailureRecorder      // optional
	Connections         Connections          // required
	Recorder            Recorder             // required
	Public, Private     http.RoundTripper    // required: Guard.Transport(false), Guard.Within(networks)
	Timeout             time.Duration        // to the answer headers; positive
	MaxDuration         time.Duration        // the whole call; not below Timeout
	MaxRequestBodyBytes int64                // positive
	MaxConcurrent       int                  // positive
	Tracer              trace.TracerProvider // required
	PropagateTrace      bool
	Metrics             Metrics          // optional
	Now                 func() time.Time // optional
}

// Handler serves brokered calls.
type Handler struct{}

// New validates the options and returns a Handler.
func New(Options) (*Handler, error) { return &Handler{}, nil }

// ServeHTTP handles one brokered call.
func (*Handler) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNotImplemented)
}

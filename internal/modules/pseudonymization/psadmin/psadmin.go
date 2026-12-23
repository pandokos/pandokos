package psadmin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Owner is the owner label of the operations of this package in the API document (x-pandokos-owner).
const Owner = "pseudonymization"

// gateSchema is the schema whose upgrade must be declared complete before the module is used: a worker of an
// earlier release does not erase the module's rows with a tenant.
const gateSchema = 40

// operationTimeout bounds one operation as a whole.
const operationTimeout = 30 * time.Second

// Options configure the handlers.
type Options struct {
	Logger *slog.Logger
	// Store is the storage of the vault. Without one every operation answers that it is unavailable.
	Store      Store
	Recognizer *recognizer.Client // nil: none is configured
	Lists      *names.Lists
	// Upgraded reports whether the upgrade to a schema was declared complete (store.DB.UpgradeCompleted).
	Upgraded func(ctx context.Context, schema int) (bool, error)
	// InTenant runs fn in a transaction of the tenant (store.DB.WithTenant).
	InTenant func(ctx context.Context, t tenant.ID, fn func(ctx context.Context, tx store.Tx) error) error
	// Record writes a row of the tenant's audit log; nil is audit.RecordTenant.
	Record func(ctx context.Context, tx store.Tx, t tenant.ID, e audit.Event) error
}

// Server serves the operations of pseudonymization.
type Server struct {
	o        Options
	pipeline detect.Pipeline
	// complete keeps a true answer of the gate for the life of the process.
	complete atomic.Bool
}

var _ adminapi.PseudonymizationServer = (*Server)(nil)

// New returns the handlers.
func New(o Options) *Server {
	if o.Record == nil {
		o.Record = audit.RecordTenant
	}
	return &Server{o: o, pipeline: detect.Pipeline{Recognizer: o.Recognizer, Lists: o.Lists}}
}

// Part is what the module registers with the administration API.
func (s *Server) Part() admin.Part {
	return admin.Part{Owner: Owner, Routes: adminapi.PseudonymizationRoutes(s)}
}

func (s *Server) gate(ctx context.Context) error {
	if s.complete.Load() {
		return nil
	}
	done, err := s.o.Upgraded(ctx, gateSchema)
	if err != nil {
		return err
	}
	if !done {
		return refusal(http.StatusConflict, adminapi.ProblemCodeUpgradePending)
	}
	s.complete.Store(true)
	return nil
}

// run is what every operation does around its own work: the gate, the tenant, the bound of time, the answer for an
// error and the line of a refusal.
func run[T any](ctx context.Context, s *Server, operation, tenantText string,
	fn func(ctx context.Context, t tenant.ID) (*T, error)) (*T, error) {
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	out, err := func() (*T, error) {
		if err := s.gate(ctx); err != nil {
			return nil, err
		}
		t, err := admin.TenantID(tenantText)
		if err != nil {
			return nil, err
		}
		if s.o.Store == nil {
			return nil, unavailable()
		}
		return fn(ctx, t)
	}()
	if err == nil {
		return out, nil
	}
	return nil, s.refused(ctx, operation, err)
}

// refused gives the answer for the error of an operation and writes its line. No field of a line holds a text of
// the request.
func (s *Server) refused(ctx context.Context, operation string, err error) error {
	var unreadable *UnreadableError
	if errors.As(err, &unreadable) {
		s.o.Logger.ErrorContext(ctx, "pseudonymization entry unreadable",
			"request_id", admin.RequestID(ctx), "cause", unreadable.Cause)
		return err // an internal error
	}
	outcome := ""
	var de *detect.Error
	if errors.As(err, &de) {
		outcome = de.Outcome
	}
	answer := problemOf(err)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		answer = unavailable()
	}
	var re *adminapi.RequestError
	if errors.As(answer, &re) {
		s.o.Logger.WarnContext(ctx, "pseudonymization refused", "request_id", admin.RequestID(ctx),
			"operation", operation, "code", string(re.Code), "recognizer_outcome", outcome)
	}
	return answer
}

// repeats is how often a call is computed again from its read because the scope changed under it.
const repeats = 3

// again runs a call that reads and then writes until it no longer finds the scope changed: a change is computed
// again three times at most, a unique constraint that fires is answered once with another run.
func (s *Server) again(ctx context.Context, call func() error) error {
	changed, conflicted := 0, false
	for {
		err := call()
		var repeated *RepeatedError
		switch {
		case errors.Is(err, ErrChanged):
			if changed++; changed < repeats {
				continue
			}
		case errors.As(err, &repeated):
			if !conflicted {
				conflicted = true
				continue
			}
			s.o.Logger.WarnContext(ctx, "pseudonymization write repeated",
				"request_id", admin.RequestID(ctx), "constraint", repeated.Constraint)
			return busy()
		}
		return err
	}
}

// record writes one audit row of a success by the caller.
func (s *Server) record(ctx context.Context, tx store.Tx, t tenant.ID, action, resourceType, resourceID string, detail map[string]any) error {
	return s.o.Record(ctx, tx, t, admin.TenantEvent(ctx, action, resourceType, resourceID, detail))
}

// The resources of the audit rows.
const (
	resourceScope    = "pseudonymization_scope"
	resourceSettings = "pseudonymization_settings"
)

// nearOf says which labels make a near miss of a token: the reserved ones and those given.
func nearOf(labels []string) func(string) bool {
	own := map[string]bool{}
	for _, l := range labels {
		own[l] = true
	}
	return func(label string) bool {
		_, reserved := token.Reserved(label)
		return reserved || own[label]
	}
}

// nonNil gives an empty list for none: a required list of an answer is never null.
func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

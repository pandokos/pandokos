package psadmin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// Owner is the owner label of the operations of this package in the API document (x-pandokos-owner).
const Owner = "pseudonymization"

// gateSchema is the schema whose upgrade must be declared complete before the module is used: a worker of an
// earlier release does not erase the module's rows with a tenant.
const gateSchema = 40

// PolicyGateSchema is the schema whose upgrade must be declared complete before a policy or a binding is written, or
// arrives with the move of an organization: a process of an earlier release does not apply them.
const PolicyGateSchema = 43

// operationTimeout bounds one operation as a whole.
const operationTimeout = 30 * time.Second

// Options configure the handlers.
type Options struct {
	Logger     *slog.Logger
	Store      Store
	Recognizer *recognizer.Client // nil: none is configured
	Lists      *names.Lists       // nil: the built-in ones, loaded by the first call that needs them
	// Upgraded reports whether the upgrade to a schema was declared complete (store.DB.UpgradeCompleted).
	Upgraded func(ctx context.Context, schema int) (bool, error)
	// Record writes a row of the tenant's audit log; nil is audit.RecordTenant.
	Record func(ctx context.Context, tx store.Tx, t tenant.ID, e audit.Event) error
	// Metrics gives what records the operations, asked at each of them; nil, or a nil answer, records nothing.
	Metrics func() *telemetry.Metrics
}

// Server serves the operations of pseudonymization.
type Server struct {
	o Options
	// complete keeps a true answer of the gate for the life of the process.
	complete atomic.Bool
	// policiesComplete does so for the gate of the writes of the policies.
	policiesComplete atomic.Bool
	// newFinder makes what finds the values of a call; nil is a detect.Pipeline. A test sets it to count the calls.
	newFinder func() finder
}

// finder is what a call of protect asks of package detect.
type finder interface {
	Recognize(ctx context.Context, mode detect.Mode, views []jsontext.View, options ...recognizer.AnalyzeOption) (detect.Spans, error)
	Scan(views []jsontext.View, rules *policy.Compiled) (detect.Scanned, error)
	Find(views []jsontext.View, spans detect.Spans, scanned detect.Scanned, known scope.Known, near func(string) bool) ([][]scope.Found, []jsontext.View, detect.Report)
}

var _ adminapi.PseudonymizationServer = (*Server)(nil)

// New returns the handlers.
func New(o Options) *Server {
	if o.Record == nil {
		o.Record = audit.RecordTenant
	}
	if o.Metrics == nil {
		o.Metrics = func() *telemetry.Metrics { return nil }
	}
	return &Server{o: o}
}

// lists are the name lists. An installation that never calls the module never loads them.
func (s *Server) lists() *names.Lists {
	if s.o.Lists != nil {
		return s.o.Lists
	}
	return names.Load()
}

func (s *Server) pipeline() finder {
	if s.newFinder != nil {
		return s.newFinder()
	}
	return &detect.Pipeline{Recognizer: s.o.Recognizer, Lists: s.lists()}
}

// Part is what the module registers with the administration API.
func (s *Server) Part() admin.Part {
	return admin.Part{Owner: Owner, Routes: adminapi.PseudonymizationRoutes(s)}
}

// gate refuses until the upgrade to a schema was declared complete; complete keeps a true answer.
func (s *Server) gate(ctx context.Context, schema int, complete *atomic.Bool) error {
	if complete.Load() {
		return nil
	}
	done, err := s.o.Upgraded(ctx, schema)
	if err != nil {
		return err
	}
	if !done {
		return refusal(http.StatusConflict, adminapi.ProblemCodeUpgradePending)
	}
	complete.Store(true)
	return nil
}

// run is what every operation on the vault does around its own work: the gate, the tenant, the bound of time, the
// answer for an error and the line of a refusal.
func run[T any](ctx context.Context, s *Server, operation, tenantText string,
	fn func(ctx context.Context, t tenant.ID) (*T, error)) (*T, error) {
	return serve(ctx, s, operation, tenantText, func(ctx context.Context) error {
		return s.gate(ctx, gateSchema, &s.complete)
	}, fn)
}

// Whether an operation on the policies reads or writes them.
const (
	reads  = false
	writes = true
)

// runPolicy is run for an operation on the policies and the bindings: only a write waits for an upgrade.
func runPolicy[T any](ctx context.Context, s *Server, operation, tenantText string, write bool,
	fn func(ctx context.Context, t tenant.ID) (*T, error)) (*T, error) {
	return serve(ctx, s, operation, tenantText, func(ctx context.Context) error {
		if !write {
			return nil
		}
		return s.gate(ctx, PolicyGateSchema, &s.policiesComplete)
	}, fn)
}

func serve[T any](ctx context.Context, s *Server, operation, tenantText string, gate func(context.Context) error,
	fn func(ctx context.Context, t tenant.ID) (*T, error)) (*T, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	out, err := func() (*T, error) {
		if err := gate(ctx); err != nil {
			return nil, err
		}
		t, err := admin.TenantID(tenantText)
		if err != nil {
			return nil, err
		}
		return fn(ctx, t)
	}()
	if err != nil {
		err = s.refused(ctx, operation, err)
	}
	// The direct API is these seven operations; the management of scopes, settings and policies is not counted.
	if slices.Contains(telemetry.PseudonymizationOperations, operation) {
		s.o.Metrics().ObservePseudonymizationRequest(operation, outcomeOf(err), time.Since(start))
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// refused gives the answer for the error of an operation and writes its line. No field of a line holds a text of
// the request. An error that is no refusal, a stored value that does not open among them, stays an internal one.
func (s *Server) refused(ctx context.Context, operation string, err error) error {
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

// outcomeOf is the outcome of an operation in the metrics.
func outcomeOf(err error) string {
	var re *adminapi.RequestError
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, admin.ErrNotFound):
		return "refused"
	case !errors.As(err, &re):
		return "error"
	}
	switch re.Code {
	case adminapi.ProblemCodeInvalidRequest, adminapi.ProblemCodeJsonNotPreserved:
		return "invalid"
	case adminapi.ProblemCodeScopeBusy:
		return "busy"
	case adminapi.ProblemCodeScopeLimitReached, adminapi.ProblemCodeTenantScopeLimitReached, adminapi.ProblemCodeRecognizerTooLarge:
		return "limit"
	case adminapi.ProblemCodeUnavailable, adminapi.ProblemCodeRecognizerUnavailable, adminapi.ProblemCodeRecognizerTimeout:
		return "error"
	}
	return "refused"
}

// repeats is how often a call is computed again from its read because an entry it used was deleted.
const repeats = 3

// again runs a call that reads and then writes until it no longer finds an entry gone.
func again(call func() error) error {
	for tried := 1; ; tried++ {
		if err := call(); !errors.Is(err, psstore.ErrChanged) || tried == repeats {
			return err
		}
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

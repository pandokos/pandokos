// Package gwadmin is the llm-gateway's part of the administration API (sprint 14.3, section 5.5): the
// handlers of the 72 operations that the document gives to the owner llm-gateway, their four hooks into
// the kernel's own operations, and the adapter of the gateway's calendar to the kernel's Zones port.
// internal/kernel/admin keeps the other 107 operations and the kit that both sides use.
package gwadmin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/catalog"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/credentials"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/governance"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// Owner is the owner label of the operations of this package in the API document (x-pandokos-owner).
const Owner = "llm-gateway"

var (
	// errCredentialRejected: the provider answered 401 or 403 to a credential presented with validate.
	errCredentialRejected = errors.New("admin: the provider rejected the credential")
	// errValidationUnavailable: the provider could not confirm the credential.
	errValidationUnavailable = errors.New("admin: the provider could not confirm the credential")
)

// RefreshOptions say whether and from where the price dataset may be downloaded.
type RefreshOptions struct {
	Enabled bool
	// URL is the only address that is ever downloaded; a request never names one.
	URL string
	// Fetch downloads url. It returns a *catalog.FetchError for a failure; any other error is
	// treated as an unreachable source. It runs before, never inside, a transaction.
	Fetch func(ctx context.Context, url string) ([]byte, error)
}

// Options configure the handlers.
type Options struct {
	// Base is the kit of the administration API (required): the handlers share its pool, clock, pin and
	// counters with the kernel's.
	Base *admin.Base
	// Sealer seals the secrets of credentials, in the gateway's key domain (required).
	Sealer *vault.Sealer
	// Validator presents a credential to its provider for `validate: true`; nil refuses `validate`.
	Validator credentials.Validator
	// Snapshot is the embedded price dataset (genaiprices.Snapshot), the source of an import with
	// source embedded (required).
	Snapshot []byte
	// Refresh configures the download of the price dataset; an import with source remote is refused
	// unless Refresh.Enabled.
	Refresh RefreshOptions
	// OnUnknownPrice is limits.on_unknown_price: "refuse", the default, or "allow".
	OnUnknownPrice string
	// Zones gives the calendar of each tenant's zone: it validates a time zone, computes the instant of a
	// change and gives the capability check the periods of the tenant (required).
	Zones *limits.Zones
	// Ledger reads the usage of the current periods for the capability check; the composition root builds
	// it over the admin role's pool, which holds SELECT on usage_record, in every topology (required).
	Ledger limits.Ledger
	// OrganizationLedger reads the sum of the usage of the tenants of an organization, for the ceilings the platform
	// sets on it: the composition root builds it over the admin role's pool (required).
	OrganizationLedger limits.Ledger
}

type server struct {
	*admin.Base
	// log, db and now are the logger, the pool and the clock of the Base, as the handlers name them.
	log *slog.Logger
	db  *store.DB
	now func() time.Time
	// defaultCurrency is the active currency of a tenant that chose none.
	defaultCurrency string
	sealer          *vault.Sealer
	validator       credentials.Validator
	snapshot        []byte
	refresh         RefreshOptions
	// gate holds the writes of grants and ceilings until the conversion of governance is complete.
	gate   *governance.Gate
	limits struct {
		OnUnknownPrice string
		Zones          *limits.Zones
		Ledger         limits.Ledger
		// OrganizationLedger is the ledger of the organization's counters.
		OrganizationLedger limits.Ledger
	}
}

// Handlers are the llm-gateway's handlers of the administration API.
type Handlers struct{ s *server }

// New builds the handlers over the kit.
func New(o Options) (*Handlers, error) {
	switch {
	case o.Base == nil:
		return nil, errors.New("gwadmin: Base is required")
	case o.Sealer == nil:
		return nil, errors.New("gwadmin: Sealer is required")
	case len(o.Snapshot) == 0:
		return nil, errors.New("gwadmin: Snapshot is required")
	case o.Refresh.Enabled && (o.Refresh.URL == "" || o.Refresh.Fetch == nil):
		return nil, errors.New("gwadmin: Refresh needs a URL and a Fetch function when enabled")
	case o.Zones == nil:
		return nil, errors.New("gwadmin: Zones is required")
	case o.Ledger == nil:
		return nil, errors.New("gwadmin: Ledger is required")
	case o.OrganizationLedger == nil:
		return nil, errors.New("gwadmin: OrganizationLedger is required")
	}
	s := &server{Base: o.Base, log: o.Base.Logger(), db: o.Base.DB(), now: o.Base.Now, defaultCurrency: o.Base.DefaultCurrency(),
		sealer: o.Sealer, validator: o.Validator, snapshot: o.Snapshot, refresh: o.Refresh,
		gate: governance.NewGate(o.Base.DB())}
	s.limits.OnUnknownPrice, s.limits.Zones, s.limits.Ledger, s.limits.OrganizationLedger = o.OnUnknownPrice, o.Zones, o.Ledger, o.OrganizationLedger
	return &Handlers{s: s}, nil
}

// Part is the part the llm-gateway registers with the administration API: its routes, with the errors of its
// handlers mapped to their problem codes, and its four hooks.
func (h *Handlers) Part() admin.Part {
	return admin.Part{
		Owner:  Owner,
		Routes: adminapi.LlmGatewayRoutes(h.s).MapErrors(mapError),
		Hooks: admin.Hooks{
			CheckVirtualKey:  h.s.checkVirtualKey,
			VirtualKeyDetail: h.s.virtualKeyDetail,
			SubjectRemoving:  h.s.subjectRemoving,
			SubjectRemoved:   h.s.subjectRemoved,
		},
	}
}

// mapError turns the errors that only a gateway handler returns into the problems the kernel's error hook
// answers: the code, the status, the headers and the log lines stay what they were when the hook named them.
func mapError(err error) error {
	var fe *catalog.FetchError
	switch {
	case errors.Is(err, errCredentialRejected):
		return &adminapi.RequestError{Status: http.StatusUnprocessableEntity, Code: adminapi.ProblemCodeCredentialRejected}
	case errors.Is(err, errValidationUnavailable):
		return &adminapi.RequestError{Status: http.StatusBadGateway, Code: adminapi.ProblemCodeValidationUnavailable}
	case errors.As(err, &fe):
		return &adminapi.RequestError{Status: http.StatusBadGateway, Code: adminapi.ProblemCodePriceSourceUnavailable}
	case errors.Is(err, catalog.ErrDatasetInvalid):
		return &adminapi.RequestError{Status: http.StatusUnprocessableEntity, Code: adminapi.ProblemCodePriceDatasetInvalid}
	}
	return err
}

// checkVirtualKey is admin.Hooks.CheckVirtualKey: the credential a key is pinned to is one of the tenant and
// not revoked (a missing one, one of another tenant and a revoked one are one answer), and the models it
// names are available to the tenant.
func (s *server) checkVirtualKey(ctx context.Context, tx store.Tx, _ tenant.ID, credentialID string, models []string) error {
	q := queries.New(tx)
	if credentialID != "" {
		c, err := q.GetCredential(ctx, credentialID)
		if err != nil && !admin.IsNoRowsErr(err) {
			return err
		}
		if err != nil || c.State == "revoked" {
			return admin.ErrPinInvalid
		}
	}
	if len(models) > 0 {
		if err := checkVisibleRefs(ctx, q, models); err != nil {
			return err
		}
	}
	return nil
}

// virtualKeyDetail is admin.Hooks.VirtualKeyDetail: the models of a key restricted to some.
func (s *server) virtualKeyDetail(_ context.Context, _ store.Tx, detail map[string]any, models []string) error {
	if len(models) > 0 {
		addRefs(detail, "models", models)
	}
	return nil
}

// subjectRemoving is admin.Hooks.SubjectRemoving: the lock of createLimit, taken at the point where the kernel
// used to take it, so that no rule is created for the subject between its removal and the commit.
func (s *server) subjectRemoving(ctx context.Context, tx store.Tx) error {
	return queries.New(tx).LockLimitRules(ctx)
}

// subjectRemoved is admin.Hooks.SubjectRemoved: the limit rules of the subject go with it, each with its
// limit.delete row; the number is the detail of the removal.
func (s *server) subjectRemoved(ctx context.Context, tx store.Tx, r admin.SubjectRemoval) (map[string]any, error) {
	var subj subjectOfRules
	switch r.Cause {
	case admin.CauseKeyRevoked:
		subj.keyID = r.CauseID
	case admin.CauseMappingDeleted:
		subj.mappingID = r.CauseID
	case admin.CauseTokenIssuerDeleted:
		subj.issuerID = r.CauseID
	default:
		return nil, fmt.Errorf("gwadmin: the removal of a subject has the unknown cause %q", r.Cause)
	}
	rules, err := deleteSubjectRules(ctx, tx, queries.New(tx), r.TenantID, subj, r.Cause, r.CauseID, r.Reason)
	if err != nil {
		return nil, err
	}
	return map[string]any{"limit_rules_deleted": rules}, nil
}

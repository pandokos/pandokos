package gateway

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
)

// Target is where an authorized call goes. Every field comes from the catalogue.
type Target struct {
	Provider, Endpoint string // names
	ProviderID         string // catalogue ID of the provider (sprint 5.3, C3)
	ModelID, Model     string // catalogue ID and public name
	UpstreamModel      string // what the provider receives as model
	BaseURL            *url.URL
	Private            bool
	Address            Address           // BaseURL and Private as the catalogue has them, to compare with a credential's
	Prices             []pricing.Version // the model's price versions, from the snapshot that resolved it; read-only
	StreamUsage        bool              // the provider's stream_usage_option is "add"
	MaxOutputTokens    int64             // the model's max_output_tokens; 0 when the catalogue has none
	ContextWindow      int64             // the model's context window in tokens; 0 when the catalogue has none
	// DefaultOutputTokens is the output reservation per choice of a request that sets no output
	// limit; 0 when the model has none and the configured default applies.
	DefaultOutputTokens int64
	// Currency is the active currency of the tenant; the zero value prices from the catalogue
	// whatever its currency.
	Currency pricing.Active
	// TenantPrices holds the tenant's price versions of the model, of the currencies of Currency;
	// read-only.
	TenantPrices []pricing.Version
	// MetadataKeys is the set of caller metadata keys the tenant accepts; nil: no policy.
	MetadataKeys map[string]bool
}

// Address is where a provider is reached: the base URL of an endpoint, as the catalogue writes it, and whether the
// endpoint is private. A credential is sent to the address it was entered for and to no other.
type Address struct {
	BaseURL string // "" for a credential entered while the provider had no endpoint; no endpoint has it
	Private bool
}

// PriceList is the price list of the tenant for the model: its currency, the catalogue's versions
// and its own.
func (t Target) PriceList() pricing.List {
	return pricing.List{Currency: t.Currency, Catalogue: t.Prices, Tenant: t.TenantPrices}
}

// Recorder receives the usage record of every admitted request.
type Recorder interface {
	// Admit reserves room for the record of one request of a tenant. When it returns an error, usage.ErrBufferFull or
	// usage.ErrTenantShare, the request is refused and Record is not called.
	Admit(t tenant.ID) error
	// Record takes the record of an admitted request. It does not block.
	Record(r usage.Record)
}

// Catalogue is the gateway's view of the catalogue.
type Catalogue interface {
	// Provider returns the API family of an enabled provider; ok is false for a name that is
	// unknown or disabled. An error means the catalogue could not be read.
	Provider(ctx context.Context, name string) (family string, ok bool, err error)
	// Resolve returns the target for a model. ErrModelNotAllowed and ErrProviderUnavailable are
	// refusals; any other error means the decision could not be taken.
	Resolve(ctx context.Context, p authz.Principal, provider, model string) (Target, error)
}

// LimitEstimate is what a call is expected to consume (sprint 5.1 section 5.3).
type LimitEstimate struct {
	RequestID                 string
	InputTokens, OutputTokens int64
	Cost                      pricing.Cost
	Provider, Model           string    // names of the target
	ProviderID, ModelID       string    // identifiers of the target (sprint 5.3, C3)
	Start                     time.Time // start of the request: the period its amounts belong to
}

// LimitUsage is what a call consumed: the figures of its usage record.
type LimitUsage struct {
	Tokens int64
	Cost   pricing.Cost
}

// LimitRefusal is a refusal of the limits, in plain values.
type LimitRefusal struct {
	Code                   string // "rate_limited", "quota_exceeded" or "no_price"
	Level, Subject, Metric string
	Scope, Currency        string // how narrow the rule is (all, provider, model); the currency of a budget
	PriceCurrency          string // with code no_price: the currency of the estimate's price, empty without one (sprint 5.3, C3)
	PriceSource            string // with code no_price: the list the estimate's price came from, empty without one
	Limit, Remaining       int64
	RetryAfter, Reset      time.Duration
	OverLimit              bool
}

// LimitState is how the limits treated a request (sprint 5.3, section 5.5): the value of
// usage_record.limit_state.
type LimitState string

// The states of a request.
const (
	LimitStateNotEvaluated LimitState = "not_evaluated" // the request ended before the limits, or there is no limiter
	LimitStateUnlimited    LimitState = "unlimited"     // no rule matched the request
	LimitStateLimited      LimitState = "limited"       // every matching limit was evaluated
	LimitStateUnverified   LimitState = "unverified"    // a matching limit could not be evaluated
)

// Metrics receives one observation per request of the inference listener, at its end.
// Observe does not block and does not fail.
type Metrics interface {
	Observe(o RequestObservation)
}

// ProtectionObservation is what the gateway measures of the protection of one call. It holds counts and words of
// closed lists.
type ProtectionObservation struct {
	State        string        // the protection of the usage record
	Code, Reason string        // of a refusal
	Begin        time.Duration // the time of Begin
	Stream       bool
	// Of a protected call. Record is "written" or "failed" when the call had a restoration to record. StreamError
	// says that an error event ended its stream.
	ValuesProtected, Restored, NotRestored, Held int
	Record                                       string
	StreamError                                  bool
}

// ProtectionMetrics is what a Metrics port also implements when it measures the protection of calls: it is told
// once for each call that reached that step.
type ProtectionMetrics interface {
	ObserveProtection(o ProtectionObservation)
}

// RequestObservation is what the gateway measures of one request of the inference listener.
// It holds no identifier of a tenant, caller, key, request or trace (ADR 0055, ADR 0062).
type RequestObservation struct {
	Method     string        // http.request.method: the method, or "_OTHER" (logMethod's set)
	Scheme     string        // "http" or "https"
	Route      string        // the route label "/{provider}/v1/…" when matched; "" otherwise
	Status     int           // the status written; 0 when none
	Outcome    string        // the request line's outcome
	ErrorCode  string        // the Pandokos error code; "" when none
	LimitState string        // not_evaluated, unlimited, limited, unverified
	Provider   string        // catalogue provider name; "" when the route did not match
	Family     string        // API family; "" when the route did not match
	Operation  string        // gen_ai.operation.name of the matched operation; ""
	Model      string        // catalogue model name of the resolved target; "" when not resolved
	Duration   time.Duration // the whole request, start to finish

	Forwarded      bool          // step 9 ran: the call was handed to the provider
	Call           time.Duration // from the start of step 9 to the end of the response body
	FirstChunk     time.Duration // stream calls with a first body byte: step 9 to that byte; else 0
	Stream         bool
	CallError      string // error.type of the provider call; "" when not in error
	UpstreamStatus int    // 0 when none
	CredentialID   string // set only when UpstreamStatus == 429

	InputTokens, OutputTokens int64  // the usage record's figures, provider or estimated
	InputSource, OutputSource string // "provider", "estimated" or "none"
	CostKnown                 bool
	CostAmount                float64 // the record's cost, when known
	CostCurrency              string  // ISO 4217, when known
	CostReason                string  // no_price, category_unpriced, inconsistent_usage, when not known

	Refusal  *LimitRefusalObservation // a refusal of the limits; nil otherwise
	Estimate *EstimateObservation     // a settled reservation; nil otherwise
}

// LimitRefusalObservation names the kind of limit that refused, never the rule or its subject.
type LimitRefusalObservation struct{ Code, Metric, Level, SubjectKind, Scope string }

// EstimateObservation compares what was reserved with what was settled.
type EstimateObservation struct {
	ReservedTokens, SettledTokens int64
	ReservedCost, SettledCost     float64 // same currency (one cost per request); 0 when unknown
	CostComparable                bool
}

// Limits reserves capacity for a call. A nil Limits enforces nothing.
type Limits interface {
	// Reserve returns the reservation of an admitted call (never nil then), a refusal, or an
	// error when the limits of the tenant cannot be verified now; with each the state the limits
	// found the request in.
	Reserve(ctx context.Context, p authz.Principal, e LimitEstimate) (Reservation, *LimitRefusal, LimitState, error)
}

// Reservation is settled or released exactly once by the gateway. Neither method blocks or
// returns an error: the implementation logs what fails.
type Reservation interface {
	Settle(u LimitUsage)
	Release()
}

// Credential is an opened provider credential.
type Credential struct {
	ID      string
	Pinned  bool
	Address Address // what the secret was entered for
	Secret  secret.Secret
}

// Credentials opens the credential a call is made with.
type Credentials interface {
	// Open returns ErrNoCredential, ErrCredentialDenied, or another error when the credential
	// cannot be verified now.
	Open(ctx context.Context, p authz.Principal, requestID, provider string) (Credential, error)
}

// AuthFailure is a refused credential that names a key of a tenant or a registration of an issuer. IssuerID,
// IssuerScope ("organization", "platform") and Subject are set for a token only; Subject only when its signature was
// verified; TenantID is empty when the identity of the token is no tenant's.
type AuthFailure struct {
	RequestID, Reason, KeyID, TenantID, IssuerID, IssuerScope, Subject, OrganizationID string
}

// FailureRecorder records authentication failures; it reports whether a record was written.
type FailureRecorder interface {
	Record(ctx context.Context, f AuthFailure) bool
}

// The refusals the gateway distinguishes.
var (
	ErrModelNotAllowed     = errors.New("gateway: model not allowed")
	ErrProviderUnavailable = errors.New("gateway: provider unavailable")
	ErrNoCredential        = errors.New("gateway: no usable credential")
	ErrCredentialDenied    = errors.New("gateway: the principal may not use a credential")
)

// ProtectionState says how a call is treated with respect to the personal data of its texts.
type ProtectionState string

// The states of a call that is not refused.
const (
	ProtectionNone          ProtectionState = "none"           // no policy applies: the call is not looked at
	ProtectionProtected     ProtectionState = "protected"      // the texts are protected and the answer restored
	ProtectionExemptAccount ProtectionState = "exempt_account" // the account is exempt: the call is not looked at
	ProtectionExemptModel   ProtectionState = "exempt_model"   // the policy exempts the model: not looked at
)

// Pseudonymizer replaces the personal values of a call with tokens and puts them back into the answer. It is
// declared here and implemented outside the gateway.
type Pseudonymizer interface {
	// Begin decides how a call is treated and, when it is protected, protects its texts. An error is a refusal:
	// a *ProtectionRefusal, which never holds a text.
	Begin(ctx context.Context, c ProtectedCall) (Protection, error)
	// MayProtect reports whether a policy may apply to a call of p. It is asked only for a call that ends before
	// Begin has answered and that has metadata to record: false only when it is known that none applies.
	MayProtect(ctx context.Context, p authz.Principal) bool
}

// ProtectedCall is what is known of a call before it is forwarded.
type ProtectedCall struct {
	Principal       authz.Principal
	RequestID       string
	Provider, Model string // what the call resolved to in the catalogue, never what the caller wrote
	Operation       string
	Scope, Marker   string // two of the headers; "" when absent
	// Language and Country are the other two headers, as the caller wrote them; "" when absent. The port checks
	// them, and names the header as the member of its refusal.
	Language, Country string
	Texts             []family.Text       // the texts of the request, in the order of the body
	Unreadable        int                 // parts that cannot be read: images, audio, files
	KeptAtProvider    bool                // the request points at text that the provider holds
	Reasoning         bool                // the request holds a reasoning block of any kind
	Searched          []string            // never changed but searched: readable reasoning, and numbers in members nobody knows
	Metadata          []string            // the values of the metadata headers, searched like Searched
	Identifiers       []family.Identifier // values that cannot be replaced, searched for names too
	Fallbacks         bool                // the request lets other models than the one it names answer
	Unprotectable     bool                // the body could not be read for protection: refused unless the call is not looked at
	Stream            bool
}

// Protection is what Begin decided for one call.
type Protection interface {
	State() ProtectionState
	// Texts are the texts of the request to send, in the number and order given; nil when not protected.
	Texts() []string
	// NewText restores one text of the answer; nil when not protected. echo marks a text of the request that
	// the answer repeats: what is restored in it is neither counted nor audited.
	NewText(kind family.TextKind, echo bool) family.TextRestorer
	// Report is what the call has protected and restored so far.
	Report() ProtectionReport
	// End records what was restored and is called once. delivered says that the caller was sent the whole
	// answer. An error means that the record of a restoration could not be written.
	End(ctx context.Context, delivered bool) error
}

// ProtectionReport counts what protection did to one call. It holds tokens and never a value.
type ProtectionReport struct {
	ValuesProtected                   int // tokens written into the request
	TokensRestored, TokensNotRestored int
	NotRestored                       []string // at most 16 distinct tokens left, as the answer wrote them
	Held                              int      // the most bytes of documents that were held at once
}

// ProtectionRefusal is the error of Begin.
type ProtectionRefusal struct {
	Code   family.ErrorCode
	Reason string // a word of a closed list, for the metrics and the log
	Member string // the member of the request it is about, as the table of its family names it; "" for none
}

// Error holds no text of the call.
func (e *ProtectionRefusal) Error() string { return "gateway: protection refused: " + string(e.Code) }

// Route is one route of the gateway and the permissions it requires.
type Route struct {
	Method      string
	Path        string // "/{provider}" + native path
	Permissions []string
}

// Routes lists, for every operation of every family, the route and its permissions.
func Routes() []Route {
	var routes []Route
	adapters := Families()
	names := make([]string, 0, len(adapters))
	for name := range adapters {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, op := range adapters[name].Operations() {
			routes = append(routes, Route{Method: op.Method, Path: "/{provider}" + op.Path, Permissions: []string{perm.ModelInvoke, perm.CredentialUse}})
		}
	}
	return routes
}

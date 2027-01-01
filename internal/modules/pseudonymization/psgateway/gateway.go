package psgateway

import (
	"context"
	"regexp"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/detect"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// The values of Options that are zero.
const (
	defaultMaxCharacters  = 1_000_000
	defaultMaxNewValues   = 2_000
	defaultProtectTimeout = 20 * time.Second
	defaultPolicyTTL      = 30 * time.Second // cache.principal_ttl
)

// Options configure a Gateway.
type Options struct {
	Store      Store
	Recognizer *recognizer.Client // nil: none is configured
	// Asks, when given, is how Recognizer is asked, shared with the rest of the process; Concurrency, CacheBytes,
	// CacheAge and Counted are then its own.
	Asks *Recognizer
	// MaxCharacters bounds the analysed characters of one call, MaxNewValues the values that one call adds to a
	// scope, and ProtectTimeout the time of Begin.
	MaxCharacters, MaxNewValues int
	ProtectTimeout              time.Duration
	PolicyTTL                   time.Duration // how long the policy of an account is kept
	// Concurrency, CacheBytes, CacheAge and Counted are those of RecognizerOptions.
	Concurrency, CacheBytes int
	CacheAge                time.Duration
	Counted                 func(hits, misses int)
}

// Gateway protects the calls of the inference gateway. A process has one. It holds no text of a call.
type Gateway struct {
	store      Store
	recognizer *Recognizer
	// catalogue is what the recognizer in use finds, false when none is held; nil when none is configured.
	catalogue func() (recognizer.Catalogue, bool)
	policies  policies

	maxCharacters, maxNewValues int
	protectTimeout              time.Duration

	mu     sync.Mutex
	day    string // of the rows of exempt traffic that are remembered
	exempt map[exemptKey]bool
}

type exemptKey struct {
	tenant                   tenant.ID
	account, provider, model string
}

// New returns a Gateway.
func New(o Options) *Gateway {
	if o.MaxCharacters <= 0 {
		o.MaxCharacters = defaultMaxCharacters
	}
	if o.MaxNewValues <= 0 {
		o.MaxNewValues = defaultMaxNewValues
	}
	if o.ProtectTimeout <= 0 {
		o.ProtectTimeout = defaultProtectTimeout
	}
	if o.PolicyTTL <= 0 {
		o.PolicyTTL = defaultPolicyTTL
	}
	var catalogue func() (recognizer.Catalogue, bool)
	if o.Recognizer != nil {
		catalogue = o.Recognizer.Catalogue
	}
	// The options are not kept: the client holds, in the buffers of its connections, the texts last sent.
	asks := o.Asks
	if asks == nil {
		asks = NewRecognizer(RecognizerOptions{Client: o.Recognizer, Concurrency: o.Concurrency,
			CacheBytes: o.CacheBytes, MaxAge: o.CacheAge, Counted: o.Counted})
	}
	return &Gateway{
		store: o.Store, catalogue: catalogue,
		recognizer:     asks,
		policies:       policies{store: o.Store, age: o.PolicyTTL, now: time.Now, entries: map[accountKey]known{}},
		maxCharacters:  o.MaxCharacters,
		maxNewValues:   o.MaxNewValues,
		protectTimeout: o.ProtectTimeout,
		exempt:         map[exemptKey]bool{},
	}
}

// Input is one text of a request.
type Input struct{ Value string }

// Identifier is a value of the request that cannot be replaced, and the member it is in.
type Identifier struct{ Member, Value string }

// Call is what is known of a call before it is forwarded.
type Call struct {
	Tenant          tenant.ID
	Account         string // the service account, "" for a principal that is none
	RequestID       string
	Provider, Model string // what the catalogue resolved, never what the caller wrote
	Operation       string
	Scope, Marker   string // the two headers, "" when absent
	// Language and Country are those of the two headers, as written; "" when absent.
	Language, Country string
	Texts             []Input
	Unreadable        int
	KeptAtProvider    bool
	Reasoning         bool
	Searched          []string // never changed, searched: readable reasoning, and numbers in members nobody knows
	Metadata          []string // the values of the metadata headers, searched as Searched
	Identifiers       []Identifier
	Fallbacks         bool // other models than the one named may answer
	Unprotectable     bool // the body could not be read for protection
}

// The operations whose texts are known.
var operations = map[string]bool{
	"chat.completions": true, "responses": true, operationEmbeddings: true, "messages": true,
	"messages.count_tokens": true,
}

const operationEmbeddings = "embeddings"

// scopeName is the form of the name of a scope, that of the direct API.
var scopeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// Begin decides how a call is treated and protects its texts. An error is a *Refusal, which holds no text: then
// nothing is to be forwarded.
func (g *Gateway) Begin(ctx context.Context, c Call) (s *Session, err error) {
	ctx, cancel := context.WithTimeout(ctx, g.protectTimeout)
	defer cancel()
	defer func() {
		if recover() != nil { // the value may hold anything: it is dropped
			s, err = nil, refuse(codeUnavailable, reasonPanic)
		}
	}()
	k, err := g.policies.get(ctx, c.Tenant, c.Account)
	if err != nil {
		// Not knowing the policy is not having none.
		if r := refusalOf(ctx, err); ctx.Err() != nil {
			return nil, r
		}
		return nil, refuse(codeUnavailable, "policy")
	}
	p := k.applied.Policy
	switch {
	case k.applied.Source == sourceExempt:
		return unprotected(StateExemptAccount), nil
	case k.applied.Source == sourceNone:
		return unprotected(StateNone), nil
	case p == nil:
		return nil, refuse(codeUnavailable, "policy")
	case !c.Fallbacks && p.Exempts(c.Provider, c.Model):
		// Text does not leave in clear without its record.
		if err := g.recordExempt(ctx, c); err != nil {
			return nil, refuse(codeUnavailable, "exempt_record")
		}
		return unprotected(StateExemptModel), nil
	}
	marking := p.Analyse == analyseMarked
	switch {
	case c.Unprotectable:
		return nil, refuse(codeNotProtectable, "body")
	case !operations[c.Operation]:
		return nil, refuse(codeNotProtectable, "operation")
	case c.KeptAtProvider:
		return nil, refuse(codeNotProtectable, "kept_at_provider")
	// Numbers in the place of the texts of embeddings are texts already counted: they never pass.
	case c.Unreadable > 0 && (c.Operation == operationEmbeddings || !marking && p.Unreadable != unreadableAllowed):
		return nil, refuse(codeNotProtectable, "unreadable")
	case c.Scope != "" && !scopeName.MatchString(c.Scope):
		return nil, refuse(codeInvalidRequest, "scope_name")
	}
	if err := g.headers(c); err != nil {
		return nil, err
	}
	switch {
	case c.Scope == "" && (p.ScopeRequired || c.Operation == operationEmbeddings || c.Reasoning):
		return nil, refuse(codeScopeRequired, "scope_required")
	}
	s, err = g.protect(ctx, c, k)
	if err != nil {
		return nil, refusalOf(ctx, err)
	}
	return s, nil
}

// MayProtect reports whether a policy may apply to the calls of an account: false only when the policy read for
// it says that none does or that it is exempt. It takes no text of any call.
func (g *Gateway) MayProtect(ctx context.Context, t tenant.ID, account string) (may bool) {
	may = true
	defer func() { _ = recover() }()
	k, err := g.policies.get(ctx, t, account)
	if err != nil {
		return true
	}
	return k.applied.Source != sourceNone && k.applied.Source != sourceExempt
}

// recordExempt writes the row of a day of exempt traffic, unless this process has written it already.
func (g *Gateway) recordExempt(ctx context.Context, c Call) error {
	key := exemptKey{c.Tenant, c.Account, c.Provider, c.Model}
	day := g.policies.now().UTC().Format(time.DateOnly)
	g.mu.Lock()
	if g.day != day {
		g.day = day
		clear(g.exempt)
	}
	done := g.exempt[key]
	g.mu.Unlock()
	if done {
		return nil
	}
	if err := g.store.RecordExemptTraffic(ctx, c.Tenant, c.Account, c.Provider, c.Model); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.day == day {
		g.exempt[key] = true
	}
	return nil
}

// pipeline is what finds the values of the calls of a tenant.
func (g *Gateway) pipeline(t tenant.ID) *detect.Pipeline {
	return &detect.Pipeline{Recognizer: g.recognizer.Of(t)}
}

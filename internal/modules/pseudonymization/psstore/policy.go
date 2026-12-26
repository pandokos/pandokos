package psstore

// The policies of a tenant and the bindings of its service accounts: what is read, what is written, what a change
// weakens, and the sealed content.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// maxPolicies is the number of policies a tenant may hold.
const maxPolicies = 50

// How the policy that applies to an account was reached.
const (
	SourceBinding = "binding"
	SourceDefault = "default"
	SourceExempt  = "exempt"
	SourceNone    = "none"
)

// Why the content of a policy cannot be read.
const (
	causeAuthentication = "authentication"
	causeFormat         = "format"
	causeLost           = "lost"
)

// The refusals about policies. None of them holds a value, an expression or a term.
var (
	// ErrPolicyInUse is a policy that accounts are bound to.
	ErrPolicyInUse = errors.New("psstore: accounts are bound to the policy")
	// ErrPolicyLimit is a tenant that holds its maximum number of policies.
	ErrPolicyLimit = errors.New("psstore: the tenant holds its maximum number of policies")
	// ErrPolicyUnusable is a policy whose content cannot be read; the error is an UnusableError.
	ErrPolicyUnusable = errors.New("psstore: the policy cannot be applied")
	// ErrContentTooLarge is a content that no policy can hold.
	ErrContentTooLarge = errors.New("psstore: the content of the policy is too large")
)

// WeakeningError is a change that protects less than what it replaces, from a caller that may not do that. Words
// say in what, as policy.Weaker names it.
type WeakeningError struct{ Words []string }

// Error holds the fixed words alone.
func (e *WeakeningError) Error() string {
	return "psstore: the change weakens " + strings.Join(e.Words, ", ")
}

// UnusableError is a policy whose content cannot be read. Cause is authentication, format or lost.
type UnusableError struct{ Cause string }

// Error holds the fixed word of the cause alone.
func (e *UnusableError) Error() string { return ErrPolicyUnusable.Error() + ": " + e.Cause }

// Is makes errors.Is(err, ErrPolicyUnusable) true.
func (*UnusableError) Is(target error) bool { return target == ErrPolicyUnusable }

// Applied is the policy that applies to an account, and how it was reached.
type Applied struct {
	Source  string // "binding", "default", "exempt", "none"
	ID      string // of the policy; empty with none and exempt
	Version int64
	Policy  *policy.Policy // nil with none and exempt
}

// Counts are how many patterns, term values and allow values the content of a policy has.
type Counts struct{ Patterns, Terms, Allow int }

// PolicyRow is a stored policy as it is shown. Its content is there only where it was asked for.
type PolicyRow struct {
	ID            string
	Policy        policy.Policy
	Counts        Counts
	ContentLost   bool
	Version       int64
	BoundAccounts int
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Binding is the row of an account that does not follow the default.
type Binding struct {
	Account, AccountName string
	Policy               string // empty for an exempt account
	Exempt               bool
	UpdatedAt            time.Time
}

// AccountPolicy is the binding of an account and what applies to it.
type AccountPolicy struct {
	Exempt  bool
	Bound   string // the policy the account is bound to, empty when it is bound to none
	Source  string // as Applied.Source
	Applies string // the policy that applies, empty with none and exempt
}

// Change is what a write of a policy or a binding did, for the audit row and the answer.
type Change struct {
	Created, Changed bool
	Before, After    *policy.Policy // of the policy written, or of the account's protection
	Weakened         []string
	DefaultMovedFrom string // the name of the policy that lost the default, if any

	// ID and Version are those of the policy written or deleted; DefaultMovedFromID that of DefaultMovedFrom.
	ID                 string
	Version            int64
	DefaultMovedFromID string
	// BeforeCounts are those of the row before the write, also where its content could not be read.
	BeforeCounts Counts
	// From and To are the protection of an account: "policy:<name>", "exempt", "default:<name>" or "none".
	From, To string
}

// Target is what an account is bound to: a policy by name, or exempt; the zero value clears the binding.
type Target struct {
	Policy string
	Exempt bool
}

// Record writes the audit rows of a change, in its transaction. It is called only when something was written.
type Record func(ctx context.Context, tx store.Tx, c Change) error

// words is the order of what policy.Weaker says, for the changes that compare more than two policies.
var words = []string{"removed", "kinds", "patterns", "terms", "allow", "ordinary_words", "unreadable", "exempt_models", "analyse",
	"scope_required", "content_unknown"}

// union is the words of both lists, each once, in their order.
func union(a, b []string) (out []string) {
	for _, w := range words {
		if slices.Contains(a, w) || slices.Contains(b, w) {
			out = append(out, w)
		}
	}
	return out
}

// policyRow is a row without its content.
func policyRow(r queries.ListPoliciesRow) PolicyRow {
	kinds := make([]canon.Kind, len(r.Kinds)) // never nil: a policy with no kind is not one with all of them
	for i, k := range r.Kinds {
		kinds[i] = canon.Kind(k)
	}
	return PolicyRow{
		ID: r.ID.String(),
		Policy: policy.Policy{Name: r.Name, Description: r.Description, Default: r.IsDefault, Kinds: kinds,
			OrdinaryWords: r.OrdinaryWords, Labels: token.Language(r.Labels), Unreadable: r.Unreadable,
			ExemptModels: append([]string{}, r.ExemptModels...), Analyse: r.Analyse, ScopeRequired: r.ScopeRequired},
		Counts:      Counts{Patterns: int(r.Patterns), Terms: int(r.Terms), Allow: int(r.Allowed)},
		ContentLost: r.ContentLost, Version: r.Version, BoundAccounts: int(r.BoundAccounts),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// openContent opens the sealed content of the policy with that identifier. cause is not empty when the content cannot
// be read; a key that cannot be had now is an error, and the content may be read later.
func (s *Store) openContent(ctx context.Context, t tenant.ID, id string, keyVersion *int32, sealed []byte, lost bool) (c policy.Content, cause string, err error) {
	switch {
	case lost:
		return c, causeLost, nil
	case sealed == nil || keyVersion == nil:
		return c, "", nil
	case s.keysErr != nil:
		return c, "", s.keysErr
	}
	value, err := s.unsealer.Unseal(ctx, t, id, *keyVersion, sealed)
	if err != nil {
		var ue *vault.UnsealError
		if errors.As(err, &ue) {
			switch ue.Cause {
			case "authentication":
				return c, causeAuthentication, nil
			case "data_key_missing":
				return c, causeLost, nil
			}
		}
		return c, "", errors.Join(ErrUnavailable, err)
	}
	if c, err = policy.Decode([]byte(value.Reveal())); err != nil {
		return policy.Content{}, causeFormat, nil //nolint:nilerr // that it cannot be read is the answer
	}
	return c, "", nil
}

// unusable says in the log, with the cause alone, that a policy cannot be applied.
func (s *Store) unusable(ctx context.Context, cause string) error {
	s.log.ErrorContext(ctx, "pseudonymization policy unusable", "request_id", admin.RequestID(ctx), "cause", cause)
	return &UnusableError{Cause: cause}
}

// stored is the policy of an identifier with its content, marked ContentUnknown when that cannot be read.
func (s *Store) stored(ctx context.Context, q *queries.Queries, t tenant.ID, r queries.ListPoliciesRow) (*policy.Policy, error) {
	sealed, err := q.GetSealed(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	p := policyRow(r).Policy
	content, cause, err := s.openContent(ctx, t, r.ID.String(), sealed.KeyVersion, sealed.Sealed, sealed.ContentLost)
	if err != nil {
		return nil, err
	}
	p.Content, p.ContentUnknown = content, cause != ""
	return &p, nil
}

// applied reads in one statement the binding of an account and the policy that applies to it: one statement is of one
// moment, so that no half of a change is ever seen.
func (s *Store) applied(ctx context.Context, t tenant.ID, account string) (row queries.AppliedPolicyRow, source string, err error) {
	var id queries.UUID
	if account != "" {
		if id = uuidOf(account); !id.Valid {
			return row, "", ErrNotFound // never the default for an account that was not looked up
		}
	}
	lctx, done := lookup.Bound(ctx) // a call of the gateway waits for this before it is admitted
	defer done()
	err = s.db.TenantStatement(lctx, t, func(ctx context.Context, q store.Statement) (err error) {
		row, err = queries.New(q).AppliedPolicy(ctx, id)
		return err
	})
	switch {
	case err != nil:
		return row, "", translate(err)
	case row.Exempt:
		return row, SourceExempt, nil
	case !row.ID.Valid:
		return row, SourceNone, nil
	case row.Bound:
		return row, SourceBinding, nil
	}
	return row, SourceDefault, nil
}

func deref[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// AppliedPolicy reads the policy of an account, with its content opened, in one statement. account is empty for a
// principal that is no service account. A content that cannot be opened is an UnusableError.
func (s *Store) AppliedPolicy(ctx context.Context, t tenant.ID, account string) (Applied, error) {
	r, source, err := s.applied(ctx, t, account)
	if err != nil || source == SourceExempt || source == SourceNone {
		return Applied{Source: source}, err
	}
	p := policyRow(queries.ListPoliciesRow{ID: r.ID, Name: deref(r.Name), Description: deref(r.Description),
		IsDefault: deref(r.IsDefault), Kinds: r.Kinds, OrdinaryWords: deref(r.OrdinaryWords), Labels: deref(r.Labels),
		Unreadable: deref(r.Unreadable), ExemptModels: r.ExemptModels, Analyse: deref(r.Analyse),
		ScopeRequired: deref(r.ScopeRequired)}).Policy
	lookup.EndStage(ctx) // the load of the data key has a bound of its own
	content, cause, err := s.openContent(ctx, t, r.ID.String(), r.KeyVersion, r.Sealed, deref(r.ContentLost))
	if err != nil {
		return Applied{}, err
	}
	if cause != "" {
		return Applied{}, s.unusable(ctx, cause)
	}
	p.Content = content
	return Applied{Source: source, ID: r.ID.String(), Version: deref(r.Version), Policy: &p}, nil
}

// ServiceAccount is nil when the account is a service account of the tenant, and ErrNotFound otherwise.
func (s *Store) ServiceAccount(ctx context.Context, t tenant.ID, account string) error {
	if !uuidOf(account).Valid {
		return ErrNotFound
	}
	err := s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		_, err := kqueries.New(tx).GetServiceAccount(ctx, account)
		return err
	})
	if errors.Is(err, store.ErrNoRows) {
		return ErrNotFound
	}
	return translate(err)
}

// Account gives the binding of an account and what applies to it, without opening any content.
func (s *Store) Account(ctx context.Context, t tenant.ID, account string) (AccountPolicy, error) {
	r, source, err := s.applied(ctx, t, account)
	if err != nil {
		return AccountPolicy{}, err
	}
	out := AccountPolicy{Exempt: source == SourceExempt, Source: source, Applies: deref(r.Name)}
	if source == SourceBinding {
		out.Bound = out.Applies
	}
	return out, nil
}

// Policy gives the policy of a name, with its content where it is asked for.
func (s *Store) Policy(ctx context.Context, t tenant.ID, name string, content bool) (PolicyRow, error) {
	var got queries.GetPolicyRow
	err := s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) (err error) {
		got, err = queries.New(tx).GetPolicy(ctx, name)
		return err
	})
	if errors.Is(err, store.ErrNoRows) {
		return PolicyRow{}, ErrNotFound
	}
	if err != nil {
		return PolicyRow{}, translate(err)
	}
	r := got.PandokosPseudonymizationPolicy
	out := policyRow(queries.ListPoliciesRow{ID: r.ID, Name: r.Name, Description: r.Description, IsDefault: r.IsDefault,
		Kinds: r.Kinds, OrdinaryWords: r.OrdinaryWords, Labels: r.Labels, Unreadable: r.Unreadable,
		ExemptModels: r.ExemptModels, Analyse: r.Analyse, ScopeRequired: r.ScopeRequired, Patterns: r.Patterns, Terms: r.Terms, Allowed: r.Allowed, ContentLost: r.ContentLost,
		Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, BoundAccounts: got.BoundAccounts})
	if !content {
		return out, nil
	}
	c, cause, err := s.openContent(ctx, t, out.ID, r.KeyVersion, r.Sealed, r.ContentLost)
	if err != nil {
		return PolicyRow{}, err
	}
	if cause != "" {
		return PolicyRow{}, s.unusable(ctx, cause)
	}
	out.Policy.Content = c
	return out, nil
}

// Policies gives at most limit policies after the name after, "" for the first, in the order of the names.
func (s *Store) Policies(ctx context.Context, t tenant.ID, after string, limit int) (out []PolicyRow, err error) {
	err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		list, err := queries.New(tx).ListPolicies(ctx)
		for _, r := range list {
			if r.Name > after && len(out) < limit {
				out = append(out, policyRow(r))
			}
		}
		return err
	})
	return out, translate(err)
}

// Bindings gives at most limit bindings after the account after, "" for the first, in the order of the accounts.
func (s *Store) Bindings(ctx context.Context, t tenant.ID, after string, limit int) (out []Binding, err error) {
	var from queries.UUID
	if after != "" {
		from = uuidOf(after)
	}
	err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		list, err := queries.New(tx).ListBindings(ctx, queries.ListBindingsParams{After: from, PageSize: int32(limit)}) //nolint:gosec // bounded by the API
		if err != nil {
			return err
		}
		// The names of the accounts are the kernel's, read with the kernel's statement.
		accounts := kqueries.New(tx)
		for _, r := range list {
			a, err := accounts.GetServiceAccount(ctx, r.ServiceAccountID.String())
			if err != nil {
				return err
			}
			out = append(out, Binding{Account: r.ServiceAccountID.String(), AccountName: a.Name,
				Policy: deref(r.PolicyName), Exempt: r.Exempt, UpdatedAt: r.UpdatedAt})
		}
		return nil
	})
	return out, translate(err)
}

// changing runs a write of the policies or the bindings of a tenant, one at a time: under the lock every statement
// sees what the write before committed.
func (s *Store) changing(ctx context.Context, t tenant.ID, fn func(ctx context.Context, tx store.Tx, q *queries.Queries, list []queries.ListPoliciesRow) error) error {
	s.Warm(ctx, t)
	return translate(s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		if err := q.SetLockTimeout(ctx); err != nil {
			return err
		}
		if err := q.LockPolicies(ctx, uuidOf(t.String())); err != nil {
			return err
		}
		list, err := q.ListPolicies(ctx)
		if err != nil {
			return err
		}
		return fn(ctx, tx, q, list)
	}))
}

// ensureKey makes the data key of the tenant where it is missing, with the audit row of its creation. A write of
// a policy or a binding does it, whatever it writes: the role of the gateway, which seals the values of the calls
// that follow, cannot.
func (s *Store) ensureKey(ctx context.Context, tx store.Tx, t tenant.ID) error {
	if s.keysErr != nil {
		return s.keysErr
	}
	created, kek, err := s.sealer.EnsureDataKey(ctx, tx, t)
	if err != nil {
		if errors.Is(err, vault.ErrUnavailable) {
			err = errors.Join(ErrUnavailable, err)
		}
		return err
	}
	// A tenant has one version of its data key.
	return admin.RecordDataKey(ctx, tx, t, vault.Sealed{DataKeyCreated: created, KeyVersion: 1, KEKVersion: kek})
}

// samePolicy reports whether two normalized policies are stored alike.
func samePolicy(a, b policy.Policy) bool {
	return !a.ContentUnknown && a.Name == b.Name && a.Description == b.Description && a.Default == b.Default &&
		slices.Equal(a.Kinds, b.Kinds) && a.OrdinaryWords == b.OrdinaryWords && a.Labels == b.Labels &&
		a.Unreadable == b.Unreadable && slices.Equal(a.ExemptModels, b.ExemptModels) &&
		a.Analyse == b.Analyse && a.ScopeRequired == b.ScopeRequired &&
		slices.Equal(a.Content.Encode(), b.Content.Encode())
}

func countsOf(c policy.Content) Counts {
	n := Counts{Patterns: len(c.Patterns), Allow: len(c.Allow)}
	for _, l := range c.Terms {
		n.Terms += len(l.Values)
	}
	return n
}

// sealContent seals a content as the value of the policy, with no fingerprint and no hint of it. A content with
// nothing in it is stored as nothing.
func (s *Store) sealContent(ctx context.Context, tx store.Tx, t tenant.ID, id string, c policy.Content) (*int32, []byte, error) {
	if len(c.Patterns)+len(c.Terms)+len(c.Allow) == 0 {
		return nil, nil, nil
	}
	plain := c.Encode()
	defer clear(plain)
	if len(plain) > policy.MaxContentBytes {
		return nil, nil, ErrContentTooLarge
	}
	batch, err := s.seal(ctx, tx, t, []vault.Value{{RecordID: id, Plaintext: plain}})
	if err != nil {
		return nil, nil, err
	}
	return &batch.KeyVersion, batch.Values[0].Sealed, nil
}

// PutPolicy creates or replaces a policy. mayWeaken says that the caller holds the permission; without it a change
// that weakens is a WeakeningError and nothing is written. The content of before is opened to compare it; when it
// cannot be read the policy is replaced all the same, which weakens, since nobody can say what it protected.
func (s *Store) PutPolicy(ctx context.Context, t tenant.ID, p policy.Policy, mayWeaken bool, record Record) (out Change, err error) {
	p = policy.Normalize(p)
	p.ContentUnknown = false
	err = s.changing(ctx, t, func(ctx context.Context, tx store.Tx, q *queries.Queries, list []queries.ListPoliciesRow) error {
		if err := s.ensureKey(ctx, tx, t); err != nil {
			return err
		}
		var old, def *queries.ListPoliciesRow // def is another policy that is the default
		for i := range list {
			switch {
			case list[i].Name == p.Name:
				old = &list[i]
			case list[i].IsDefault:
				def = &list[i]
			}
		}
		after := p
		c := Change{Created: old == nil, Changed: true, After: &after}
		if old == nil {
			c.Weakened = policy.Created(&after)
		}
		if old != nil {
			before, err := s.stored(ctx, q, t, *old)
			if err != nil {
				return err
			}
			c.ID, c.Version, c.Before, c.BeforeCounts = old.ID.String(), old.Version, before, policyRow(*old).Counts
			if samePolicy(*before, p) {
				c.Changed = false
				out = c
				return nil
			}
			c.Weakened = policy.Weaker(before, &after)
			if before.Default && !p.Default {
				c.Weakened = union(c.Weakened, policy.Weaker(before, nil))
			}
		}
		// The accounts that follow the default go from the policy that had it, or from none, to this one.
		if p.Default && (old == nil || !old.IsDefault) {
			var was *policy.Policy
			if def != nil {
				var err error
				if was, err = s.stored(ctx, q, t, *def); err != nil {
					return err
				}
				c.DefaultMovedFrom, c.DefaultMovedFromID = def.Name, def.ID.String()
			}
			c.Weakened = union(c.Weakened, policy.Weaker(was, &after))
		}
		if len(c.Weakened) > 0 && !mayWeaken {
			return &WeakeningError{Words: c.Weakened}
		}
		if old == nil && len(list) >= maxPolicies {
			return ErrPolicyLimit
		}
		var id queries.UUID
		if old != nil {
			id = old.ID
		} else {
			ids, err := q.NewIDs(ctx, 1)
			if err != nil {
				return err
			}
			id, c.ID = ids[0], ids[0].String()
		}
		keyVersion, sealed, err := s.sealContent(ctx, tx, t, id.String(), p.Content)
		if err != nil {
			return err
		}
		if c.DefaultMovedFrom != "" {
			if err := q.ClearDefault(ctx, def.ID); err != nil {
				return err
			}
		}
		kinds := make([]string, len(p.Kinds))
		for i, k := range p.Kinds {
			kinds[i] = string(k)
		}
		n := countsOf(p.Content)
		//nolint:gosec // the counts are bounded by the table
		patterns, terms, allowed := int32(n.Patterns), int32(n.Terms), int32(n.Allow)
		if old == nil {
			c.Version, err = q.InsertPolicy(ctx, queries.InsertPolicyParams{TenantID: uuidOf(t.String()), ID: id, Name: p.Name,
				Description: p.Description, IsDefault: p.Default, Kinds: kinds, OrdinaryWords: p.OrdinaryWords,
				Labels: string(p.Labels), Unreadable: p.Unreadable, ExemptModels: p.ExemptModels,
				Analysis: p.Analyse, ScopeRequired: p.ScopeRequired,
				Patterns: patterns, Terms: terms, Allowed: allowed, KeyVersion: keyVersion, Sealed: sealed})
		} else {
			c.Version, err = q.UpdatePolicy(ctx, queries.UpdatePolicyParams{ID: id, Description: p.Description,
				IsDefault: p.Default, Kinds: kinds, OrdinaryWords: p.OrdinaryWords, Labels: string(p.Labels),
				Unreadable: p.Unreadable, ExemptModels: p.ExemptModels, Analysis: p.Analyse, ScopeRequired: p.ScopeRequired,
				Patterns: patterns, Terms: terms, Allowed: allowed,
				KeyVersion: keyVersion, Sealed: sealed})
		}
		if err != nil {
			return err
		}
		out = c
		if record != nil {
			return record(ctx, tx, c)
		}
		return nil
	})
	if err != nil {
		return Change{}, err
	}
	return out, nil
}

// DeletePolicy deletes a policy that no account is bound to; deleting the default weakens.
func (s *Store) DeletePolicy(ctx context.Context, t tenant.ID, name string, mayWeaken bool, record Record) (out Change, err error) {
	err = s.changing(ctx, t, func(ctx context.Context, tx store.Tx, q *queries.Queries, list []queries.ListPoliciesRow) error {
		i := slices.IndexFunc(list, func(r queries.ListPoliciesRow) bool { return r.Name == name })
		if i < 0 {
			return ErrNotFound
		}
		row := policyRow(list[i])
		c := Change{Changed: true, ID: row.ID, Version: row.Version, Before: &row.Policy, BeforeCounts: row.Counts}
		if row.Policy.Default {
			before, err := s.stored(ctx, q, t, list[i])
			if err != nil {
				return err
			}
			c.Before, c.Weakened = before, policy.Weaker(before, nil)
		}
		if len(c.Weakened) > 0 && !mayWeaken {
			return &WeakeningError{Words: c.Weakened}
		}
		if err := q.DeletePolicy(ctx, list[i].ID); err != nil {
			if kind, constraint, ok := store.ConstraintViolation(err); ok && kind == "foreign_key" && constraint == "pseudonymization_binding_policy_fkey" {
				return ErrPolicyInUse
			}
			return err
		}
		out = c
		if record != nil {
			return record(ctx, tx, c)
		}
		return nil
	})
	if err != nil {
		return Change{}, err
	}
	return out, nil
}

// protection is what an account is under: an index in the list of policies, -1 when it is under none, and the word
// the audit writes for it.
type protection struct {
	at   int
	word string
}

// protectionOf is the protection that a binding gives by the rule that serves a call: the policy it names, none for
// an exemption, and without a binding the default.
func protectionOf(list []queries.ListPoliciesRow, bound, exempt bool, id queries.UUID) protection {
	switch {
	case exempt:
		return protection{-1, SourceExempt}
	case bound:
		i := slices.IndexFunc(list, func(r queries.ListPoliciesRow) bool { return r.ID == id })
		if i >= 0 {
			return protection{i, "policy:" + list[i].Name}
		}
	default:
		if i := slices.IndexFunc(list, func(r queries.ListPoliciesRow) bool { return r.IsDefault }); i >= 0 {
			return protection{i, SourceDefault + ":" + list[i].Name}
		}
	}
	return protection{-1, SourceNone}
}

// SetBinding binds an account to a policy, exempts it, or clears its binding. A policy that is not there, and an
// account that is not of the tenant, are ErrNotFound; an account with no binding to clear is left as it is.
func (s *Store) SetBinding(ctx context.Context, t tenant.ID, account string, to Target, mayWeaken bool, record Record) (out Change, err error) {
	id := uuidOf(account)
	if !id.Valid {
		return Change{}, ErrNotFound
	}
	if to.Exempt && to.Policy != "" {
		return Change{}, ErrInvalidState
	}
	err = s.changing(ctx, t, func(ctx context.Context, tx store.Tx, q *queries.Queries, list []queries.ListPoliciesRow) error {
		if err := s.ensureKey(ctx, tx, t); err != nil {
			return err
		}
		had, err := q.GetBinding(ctx, id)
		bound := err == nil
		if err != nil && !errors.Is(err, store.ErrNoRows) {
			return err
		}
		var target queries.UUID
		if to.Policy != "" {
			i := slices.IndexFunc(list, func(r queries.ListPoliciesRow) bool { return r.Name == to.Policy })
			if i < 0 {
				return ErrNotFound
			}
			target = list[i].ID
		}
		binds := to.Exempt || to.Policy != ""
		before := protectionOf(list, bound, bound && had.Exempt, had.PolicyID)
		after := protectionOf(list, binds, to.Exempt, target)
		c := Change{Created: binds && !bound, From: before.word, To: after.word}
		if binds == bound && (!binds || had.Exempt == to.Exempt && had.PolicyID == target) {
			out = c
			return nil
		}
		c.Changed = true
		var policies [2]*policy.Policy
		for i, p := range []protection{before, after} {
			if p.at >= 0 {
				if policies[i], err = s.stored(ctx, q, t, list[p.at]); err != nil {
					return err
				}
			}
		}
		c.Before, c.After = policies[0], policies[1]
		if c.Weakened = policy.Weaker(c.Before, c.After); len(c.Weakened) > 0 && !mayWeaken {
			return &WeakeningError{Words: c.Weakened}
		}
		if binds {
			err = q.UpsertBinding(ctx, queries.UpsertBindingParams{TenantID: uuidOf(t.String()), Account: id, PolicyID: target, Exempt: to.Exempt})
		} else {
			err = q.DeleteBinding(ctx, id)
		}
		if kind, constraint, ok := store.ConstraintViolation(err); ok && kind == "foreign_key" && constraint == "pseudonymization_binding_account_fkey" {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		out = c
		if record != nil {
			return record(ctx, tx, c)
		}
		return nil
	})
	if err != nil {
		return Change{}, err
	}
	return out, nil
}

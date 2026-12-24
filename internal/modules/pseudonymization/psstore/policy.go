package psstore

// The policies of a tenant and the bindings of its service accounts: what is read, what is written, what a change
// weakens, and the sealed content.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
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

var errNotBuilt = errors.New("psstore: not built")

// AppliedPolicy reads the policy of an account, with its content opened, in one statement. account is empty for a
// principal that is no service account. A content that cannot be opened is an UnusableError.
func (s *Store) AppliedPolicy(ctx context.Context, t tenant.ID, account string) (Applied, error) {
	return Applied{}, errNotBuilt
}

// PutPolicy creates or replaces a policy. mayWeaken says that the caller holds the permission; without it a change
// that weakens is a WeakeningError and nothing is written.
func (s *Store) PutPolicy(ctx context.Context, t tenant.ID, p policy.Policy, mayWeaken bool, record Record) (Change, error) {
	return Change{}, errNotBuilt
}

// DeletePolicy deletes a policy that no account is bound to; deleting the default weakens.
func (s *Store) DeletePolicy(ctx context.Context, t tenant.ID, name string, mayWeaken bool, record Record) (Change, error) {
	return Change{}, errNotBuilt
}

// SetBinding binds an account to a policy, exempts it, or clears its binding.
func (s *Store) SetBinding(ctx context.Context, t tenant.ID, account string, to Target, mayWeaken bool, record Record) (Change, error) {
	return Change{}, errNotBuilt
}

// Policy gives the policy of a name, with its content where it is asked for.
func (s *Store) Policy(ctx context.Context, t tenant.ID, name string, content bool) (PolicyRow, error) {
	return PolicyRow{}, errNotBuilt
}

// Policies gives at most limit policies after the name after, "" for the first, in the order of the names.
func (s *Store) Policies(ctx context.Context, t tenant.ID, after string, limit int) ([]PolicyRow, error) {
	return nil, errNotBuilt
}

// Bindings gives at most limit bindings after the account after, "" for the first, in the order of the accounts.
func (s *Store) Bindings(ctx context.Context, t tenant.ID, after string, limit int) ([]Binding, error) {
	return nil, errNotBuilt
}

// Account gives the binding of an account and what applies to it, without opening any content.
func (s *Store) Account(ctx context.Context, t tenant.ID, account string) (AccountPolicy, error) {
	return AccountPolicy{}, errNotBuilt
}

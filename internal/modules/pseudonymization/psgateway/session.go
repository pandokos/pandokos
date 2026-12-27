package psgateway

import (
	"context"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
)

// The states of a call.
const (
	StateNone          = "none"
	StateProtected     = "protected"
	StateExemptAccount = "exempt_account"
	StateExemptModel   = "exempt_model"
)

// The time to write the audit rows, which the end of the request does not cancel: recordTimeout for the first and
// recordEach more for each other one, at most recordMost. The database checks and seals each row.
const (
	recordTimeout = 5 * time.Second
	recordEach    = 500 * time.Millisecond
	recordMost    = 30 * time.Second
)

// record is what the audit row of a call says besides its tokens.
type record struct {
	store                                Store
	tenant                               tenant.ID
	requestID, account, scope, operation string
	done                                 bool
}

// unprotected is the session of a call that is not protected: no token was issued for it.
func unprotected(state string) *Session {
	s := newSession(nil)
	s.state = state
	return s
}

// State is how the call is treated.
func (s *Session) State() string { return s.state }

// Texts are the texts of the request to send, in the number and order given; nil when the call is not protected.
func (s *Session) Texts() []string { return slices.Clone(s.texts) }

// End writes the audit row of what was restored; a call that restored no token writes none. The row is written
// also when the caller has gone, since what was restored may have been sent: whether all was delivered changes
// nothing of it. A second call does nothing. It is not for use beside a Text of the session.
func (s *Session) End(ctx context.Context, _ bool) (err error) {
	r := s.record
	if r == nil || r.done {
		return nil
	}
	r.done = true
	if len(s.written) == 0 {
		return nil
	}
	tokens := slices.Clone(s.written)
	slices.Sort(tokens)
	tokens = slices.Compact(tokens)
	allowed := min(recordTimeout+recordEach*time.Duration(psstore.RestorationRows(tokens)-1), recordMost)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), allowed)
	defer cancel()
	defer func() {
		if recover() != nil { // the value may hold anything: it is dropped
			err = &Refusal{Code: codeUnavailable, Reason: reasonPanic}
		}
	}()
	return r.store.RecordRestoration(ctx, r.tenant, r.requestID, r.account, r.scope, r.operation, tokens)
}

package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/lookup"
)

// noPolicy answers that no policy applies, when its context still lets it read.
type noPolicy struct{ Pseudonymizer }

func (noPolicy) MayProtect(ctx context.Context, _ authz.Principal) bool {
	ctx, done := lookup.Bound(ctx)
	defer done()
	return ctx.Err() != nil
}

// The question asked when a call has ended does not depend on what the admission of the call had left to read.
func TestMayProtectAfterASpentStage(t *testing.T) {
	t.Parallel()
	ctx := lookup.Start(context.Background())
	_, done := lookup.Bound(ctx)
	time.Sleep(lookup.Timeout)
	done()
	h := &Handler{protector: noPolicy{}}
	if h.mayProtect(&reqState{callerCx: ctx, principal: &authz.Principal{}}) {
		t.Error("the read was not made: the metadata of the call would be withheld")
	}
}

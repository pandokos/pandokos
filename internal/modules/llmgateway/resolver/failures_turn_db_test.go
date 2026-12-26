package resolver_test

import (
	"context"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/lookup"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/resolver"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// The record of an authentication failure is no read that admits a call: it is written when every place among the
// calls that read the database is held, and it is not counted as a call that was refused its turn.
func TestAFailureIsRecordedWithoutAPlace(t *testing.T) {
	d := dbtest.NewMigrated(t)
	gw := d.Open(t, store.RoleGateway)
	a := d.SeedTenant(t, "tenant-a")
	au := resolver.NewFailureAuditor(gw, telemetry.NewLogger(&testutil.LogBuffer{}, "debug"), nil)
	g := lookup.NewGate(1)
	holder, leaveHolder := g.Enter(lookup.Start(context.Background()))
	defer leaveHolder()
	if err := lookup.Take(holder); err != nil {
		t.Fatal(err)
	}

	// A call whose key was cached and whose secret is wrong: it never took a place.
	ctx, leave := g.Enter(lookup.Start(context.Background()))
	defer leave()
	if !au.Record(ctx, gateway.AuthFailure{RequestID: requestIDFor(1), Reason: "wrong_secret", KeyID: "tabcdefghijklmnop", TenantID: a.String()}) {
		t.Error("the failure was not recorded while the only place was held")
	}
	if n := g.Refused(); n != 0 {
		t.Errorf("%d calls counted as refused their turn, want none", n)
	}
}

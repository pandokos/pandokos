package limits_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestOwnerLedgerOnTheDatabase is the ledger of the counters of either owner on the real database: an organization's
// owner reads the sum of what its tenants' ledgers hold, a tenant's owner its own, and the check of the kind asks only for
// an identifier that is an organization's.
func TestOwnerLedgerOnTheDatabase(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	org := dbtest.NewOrganization(t, d)
	a, b := d.SeedOrganizationTenant(t, org, "owner-a"), d.SeedOrganizationTenant(t, org, "owner-b")
	other := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "owner-other")
	now := time.Now().UTC()
	rows := func(tokens int64) []dbtest.UsageRow {
		return []dbtest.UsageRow{{StartedAt: now.Add(-3 * time.Hour), InputTokens: tokens}, {StartedAt: now.Add(-30 * time.Minute), InputTokens: tokens}}
	}
	d.SeedUsage(t, a, rows(10)...)
	d.SeedUsage(t, b, rows(100)...)
	d.SeedUsage(t, other, rows(1000)...)

	worker := d.Open(t, store.RoleWorker)
	l := &limits.OwnerLedger{Tenant: limits.NewLedger(worker), Organization: limits.NewOrganizationLedger(worker), Known: limits.OrganizationKnown(worker)}
	from, to := now.Add(-6*time.Hour), now.Add(time.Minute)
	sum := func(owner tenant.ID) (requests, tokens int64) {
		t.Helper()
		gs, err := l.Usage(ctx, owner, from, to, to)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range gs {
			requests, tokens = requests+g.Requests, tokens+g.Tokens
		}
		return requests, tokens
	}
	if r, tk := sum(tenant.ID(org)); r != 4 || tk != 220 {
		t.Errorf("the organization: %d requests, %d tokens, want 4 and 220 (its two tenants, not the other organization's)", r, tk)
	}
	if r, tk := sum(a); r != 2 || tk != 20 {
		t.Errorf("a tenant: %d requests, %d tokens, want 2 and 20", r, tk)
	}
	if r, tk := sum(tenant.ID(org)); r != 4 || tk != 220 { // the kind of an owner is remembered
		t.Errorf("the organization again: %d requests, %d tokens", r, tk)
	}
}

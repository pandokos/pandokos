package resolver_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/resolver"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestFailuresOfOneOrganizationLeaveRoom: an issuer whose tokens are refused without end, whatever tenant they are for, leaves
// room in the audit log to the failures of another tenant.
func TestFailuresOfOneOrganizationLeaveRoom(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	a, b := d.SeedTenant(t, "tenant-a"), d.SeedTenant(t, "tenant-b")
	org := d.OrganizationOf(t, a)
	issuers := []string{d.SeedOrganizationIssuer(t, org).ID, d.SeedOrganizationIssuer(t, org).ID}
	clock := &fakeClock{t: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	au := resolver.NewFailureAuditor(d.Open(t, store.RoleGateway), telemetry.NewLogger(&testutil.LogBuffer{}, "debug"), clock.now)
	var account string
	if err := d.Super(t).QueryRow(ctx(t), `INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, 'bot') RETURNING id::text`, b.String()).Scan(&account); err != nil {
		t.Fatal(err)
	}
	key := func() string {
		_, id, hash, err := authn.Generate(authn.KindTenant)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Super(t).Exec(ctx(t), `INSERT INTO pandokos.virtual_key (tenant_id, service_account_id, key_id, secret_hash) VALUES ($1::uuid, $2::uuid, $3, $4)`, b.String(), account, id, hash[:]); err != nil {
			t.Fatal(err)
		}
		return id
	}
	n, own, other := 0, 0, 0
	refused := func() {
		n++
		f := gateway.AuthFailure{RequestID: requestIDFor(n), Reason: "subject_not_mapped", IssuerID: issuers[n%2], IssuerScope: "organization",
			OrganizationID: org.String(), Subject: fmt.Sprint("subject-", n)}
		if n%3 == 0 {
			f.TenantID = a.String()
		}
		if au.Record(ctx(t), f) {
			own++
		}
	}
	for range 80 {
		refused()
	}
	for s := range 600 {
		clock.t = clock.t.Add(time.Second)
		refused()
		if s%30 == 15 {
			n++
			if au.Record(ctx(t), gateway.AuthFailure{RequestID: requestIDFor(n), Reason: "wrong_secret", TenantID: b.String(), KeyID: key()}) {
				other++
			}
		}
	}
	if other != 20 {
		t.Errorf("%d of 20 failures of another tenant were recorded", other)
	}
	if own < 500 {
		t.Errorf("%d failures of the organization were recorded in ten minutes, want what the other leaves", own)
	}
}

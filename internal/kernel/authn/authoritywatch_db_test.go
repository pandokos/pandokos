package authn_test

import (
	"context"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testcert"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestAuthorityWatch: the worker counts, for each scope, the enabled issuers with an authority that ends within 30 days
// and those with one that ended or with a bundle that does not parse; the warning has the numbers and names nobody.
func TestAuthorityWatch(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	org := dbtest.NewOrganization(t, d)
	const day = 24 * time.Hour
	authority := func(validFor time.Duration) *testcert.CA {
		t.Helper()
		ca, err := testcert.NewCA(validFor)
		if err != nil {
			t.Fatal(err)
		}
		return ca
	}
	issuer := func(bundle string) dbtest.OrganizationIssuerSeed {
		t.Helper()
		o := d.SeedOrganizationIssuer(t, org)
		setBinding(t, d, false, o.ID, bundle != "", bundle)
		return o
	}
	broken := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("ABC")}))
	at29, at31, ended := authority(29*day), authority(31*day), authority(-30*time.Second)

	logs := &testutil.LogBuffer{}
	w := &authn.AuthorityWatch{DB: d.Open(t, store.RoleWorker), Logger: telemetry.NewLogger(logs, "debug")}
	pass := func(want authn.AuthorityStats) {
		t.Helper()
		if err := w.Pass(ctx(t)); err != nil {
			t.Fatal(err)
		}
		if got, ok := w.Stats(); !ok || got != want {
			t.Errorf("Stats() = %+v, %v; want %+v", got, ok, want)
		}
	}
	const line = "issuer authorities near expiry"

	if _, ok := w.Stats(); ok {
		t.Error("there are numbers before the first pass")
	}
	issuer("")
	issuer(bundleOf(at31))
	pass(authn.AuthorityStats{})
	if n := len(logs.Find(t, line)); n != 0 {
		t.Errorf("%q logged %d times with nothing near its end", line, n)
	}

	near := issuer(bundleOf(at31, at29))
	pass(authn.AuthorityStats{Organization: authn.AuthorityCounts{Expiring: 1}})
	issuer(bundleOf(ended))
	issuer(bundleOf(ended, at29)) // in both numbers, once in each
	issuer(broken)
	off := issuer(bundleOf(ended))
	if _, err := d.Super(t).Exec(ctx(t), `UPDATE pandokos.organization_issuer SET enabled = false WHERE id = $1::uuid`, off.ID); err != nil {
		t.Fatal(err)
	}
	setBinding(t, d, true, d.SeedPlatformIssuer(t, "watch-near"), true, bundleOf(at29))
	setBinding(t, d, true, d.SeedPlatformIssuer(t, "watch-near-too"), true, bundleOf(at29))
	setBinding(t, d, true, d.SeedPlatformIssuer(t, "watch-ended"), true, bundleOf(ended))
	want := authn.AuthorityStats{Platform: authn.AuthorityCounts{Expiring: 2, Expired: 1}, Organization: authn.AuthorityCounts{Expiring: 2, Expired: 3}}
	pass(want)

	found := logs.Find(t, line)
	if len(found) != 2 {
		t.Fatalf("%q logged %d times, want one for each pass that found something", line, len(found))
	}
	for k, n := range map[string]float64{"platform_expiring": 2, "platform_expired": 1, "organization_expiring": 2, "organization_expired": 3} {
		if found[1][k] != n {
			t.Errorf("%s is %v, want %v", k, found[1][k], n)
		}
	}
	for _, s := range []string{near.ID, near.Name, near.Issuer, org.String(), "watch-near", "CERTIFICATE"} {
		if strings.Contains(logs.String(), s) {
			t.Errorf("the log holds %q", s)
		}
	}

	// The clock moves, the rows do not.
	w.Now = func() time.Time { return time.Now().Add(2 * day) }
	want.Organization.Expiring = 3 // the authority of 31 days ends within 30 now
	pass(want)
}

// TestAuthorityWatchFailure: a pass that fails keeps the numbers of the one before, says its class and is tried again
// before the hour is over.
func TestAuthorityWatchFailure(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	ca, err := testcert.NewCA(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	setBinding(t, d, true, d.SeedPlatformIssuer(t, "watch-failure"), true, bundleOf(ca))
	logs := &testutil.LogBuffer{}
	w := &authn.AuthorityWatch{DB: d.Open(t, store.RoleWorker), Logger: telemetry.NewLogger(logs, "debug"), Interval: 20 * time.Millisecond}
	if err := w.Pass(ctx(t)); err != nil {
		t.Fatal(err)
	}
	before, _ := w.Stats()
	if before.Platform.Expiring != 1 {
		t.Fatalf("Stats() = %+v, want one issuer of the platform", before)
	}
	const revoked = `REVOKE EXECUTE ON FUNCTION pandokos.issuer_authority_bundles() FROM pandokos_worker`
	if _, err := d.Super(t).Exec(ctx(t), revoked); err != nil {
		t.Fatal(err)
	}
	run, cancel := context.WithCancel(ctx(t))
	done := make(chan struct{})
	go func() { defer close(done); w.Run(run) }()
	deadline := time.Now().Add(20 * time.Second)
	for len(logs.Find(t, "issuer authority check failing")) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the failing pass was not tried again")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got, ok := w.Stats(); !ok || got != before {
		t.Errorf("Stats() = %+v, %v after a failure, want %+v", got, ok, before)
	}
	if l := logs.Find(t, "issuer authority check failing")[0]; l["error_class"] != "database" {
		t.Errorf("error_class is %v, want database", l["error_class"])
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not end with its context")
	}
}

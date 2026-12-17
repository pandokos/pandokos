//go:build sprint134

package vault_test

import (
	"context"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestResealOfTheSigninProvider is T-1635: after a rotation of the organization's key the worker seals the client secret
// of the provider again under the new version, says so in both logs, leaves the time of the secret as it was, and the old
// version retires.
func TestResealOfTheSigninProvider(t *testing.T) {
	k := newKWorld(t)
	org := k.d.NewOrganization(t)
	k.orgKey(t, org)
	idp := dbtest.FakeOrganizationIDP(t, nil)
	k.d.SeedSigninProvider(t, k.kr, org, idp)
	k.d.CompleteUpgrade(t)

	read := func() queries.GetOrganizationSigninProviderSecretRow {
		t.Helper()
		var row queries.GetOrganizationSigninProviderSecretRow
		err := k.worker.WithOrganization(context.Background(), org, func(c context.Context, tx store.Tx) error {
			var err error
			row, err = queries.New(tx).GetOrganizationSigninProviderSecret(c, org.String())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	before := read()
	if before.ClientSecretKeyVersion != 1 {
		t.Fatalf("the secret is sealed under version %d, want 1", before.ClientSecretKeyVersion)
	}

	// While version 1 seals the secret it is not retired.
	next := k.rotateOrganization(t, org, 1)
	if next != 2 {
		t.Fatalf("the next version is %d", next)
	}
	logs := &testutil.LogBuffer{}
	rw := &vault.Rewrapper{DB: k.worker, Keyring: k.kr, Logger: telemetry.NewLogger(logs, "info")}
	var state string
	k.d.SuperQueryRow(t, `SELECT state FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, &state, org.String())
	if state == "retired" {
		t.Fatal("version 1 retired before the pass")
	}
	if err := rw.Pass(context.Background()); err != nil {
		t.Fatalf("the pass: %v", err)
	}

	after := read()
	if after.ClientSecretKeyVersion != 2 || !after.ClientSecretSetAt.Equal(before.ClientSecretSetAt) || string(after.ClientSecret) == string(before.ClientSecret) {
		t.Errorf("after the pass: version %d, set at %v (was %v)", after.ClientSecretKeyVersion, after.ClientSecretSetAt, before.ClientSecretSetAt)
	}
	err := k.worker.WithOrganization(context.Background(), org, func(c context.Context, tx store.Tx) error {
		plain, err := k.kr.OpenOrganizationSecret(c, tx, org, "signin-provider", after.ClientSecretKeyVersion, after.ClientSecret)
		if err != nil {
			return err
		}
		if plain.Reveal() != idp.ClientSecret() {
			t.Error("the secret that opens is not the one that was sealed")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("open after the reseal: %v", err)
	}
	var resealed bool
	k.d.SuperQueryRow(t, `SELECT resealed_at IS NOT NULL FROM pandokos.organization_signin_provider WHERE organization_id = $1::uuid`, &resealed, org.String())
	if !resealed {
		t.Error("resealed_at is not set")
	}
	k.d.SuperQueryRow(t, `SELECT state FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, &state, org.String())
	if state != "retired" {
		t.Errorf("the old version is %s, want retired", state)
	}

	if !strings.Contains(logs.String(), "organization signin secret resealed") {
		t.Errorf("no line says that the secret was resealed:\n%s", logs.String())
	}
	if strings.Contains(logs.String(), idp.ClientSecret()) {
		t.Error("the secret is in the log")
	}
	var inOrg, inPlatform int
	for _, r := range k.d.OrganizationAuditRows(t, org.String()) {
		if r.Action == "organization_signin_provider.reseal" {
			inOrg++
		}
	}
	for _, r := range k.d.PlatformAuditRows(t) {
		if r.Action == "organization_signin_provider.reseal" {
			inPlatform++
		}
	}
	if inOrg != 1 || inPlatform != 1 {
		t.Errorf("reseal rows: organization %d, platform %d, want 1 and 1", inOrg, inPlatform)
	}

	// A second pass changes nothing.
	if err := rw.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again := read(); string(again.ClientSecret) != string(after.ClientSecret) {
		t.Error("a second pass sealed the secret again")
	}
}

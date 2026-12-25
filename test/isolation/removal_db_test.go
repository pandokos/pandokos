package isolation

import (
	"net/http"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestUpgradedInstallationLosesNoAccess is T-2105: on a database migrated from the schema of the previous release,
// every caller of a converted installation is the same principal as before, read by this tree's statements, and the
// users sign in through this tree's API.
func TestUpgradedInstallationLosesNoAccess(t *testing.T) {
	t.Parallel()
	d := dbtest.New(t)
	d.MigrateTo(t, 44)
	w := d.SeedConvertedWorld(t)
	before := d.Observe(t, w)
	d.Migrate(t)
	if after := d.Observe(t, w); !slices.Equal(before, after) {
		t.Errorf("the callers are not the same after the upgrade:\nbefore %q\nafter  %q", before, after)
	}

	api := apitest.NewPeopleOn(t, d, apitest.PeopleConfig{})
	organizationName := dbText(t, d, `SELECT name FROM pandokos.organization WHERE id = $1::uuid`, w.OrgA.String())
	for who, body := range map[string]map[string]any{
		"the user of the organization": {"organization": organizationName, "username": w.OrganizationUser.Username, "password": w.OrganizationUser.Password},
		"the user of the tenant":       {"username": w.TenantUser.Username, "password": w.TenantUser.Password},
	} {
		b := api.NewBrowser()
		if r := b.Do(t, http.MethodPost, "/v1/auth/sign-in", body, nil); r.Status != http.StatusOK {
			t.Errorf("%s does not sign in: %d %s", who, r.Status, r.Body)
			continue
		}
		// Both are members of A1 with the role of a tenant administrator.
		if r := b.Do(t, http.MethodGet, "/v1/tenants/"+w.A1.String()+"/members", nil, nil); r.Status != http.StatusOK {
			t.Errorf("%s does not read the members of the tenant: %d %s", who, r.Status, r.Body)
		}
	}
}

// TestOwnerHasNoAccessToWhatWentAway is T-2106: after the removal, pandokos_owner outside a function reads no
// platform key, writes no platform issuer and records no audit action but a failed authentication.
func TestOwnerHasNoAccessToWhatWentAway(t *testing.T) {
	t.Parallel()
	d := dbtest.NewMigrated(t)
	super := d.Super(t)
	for _, sql := range []string{
		`INSERT INTO pandokos.platform_key (key_id, secret_hash) VALUES ('pownerremovalaaaa', sha256('x'))`,
		`INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ('owner-removal', 'https://owner-removal.example.test', 'a')`,
		`SET ROLE pandokos_owner`,
	} {
		if _, err := super.Exec(ctx(t), sql); err != nil {
			t.Fatalf("%v\n%s", err, sql)
		}
	}
	platform := []setting{{"app.scope", "platform"}}
	for _, scope := range [][]setting{nil, platform} {
		rows, _, err := attempt(t, super, scope, `SELECT key_id FROM pandokos.platform_key`)
		if err != nil || len(rows) != 0 {
			t.Errorf("the owner reads platform keys %v (%v)", rows, err)
		}
		if _, n, err := attempt(t, super, scope, `UPDATE pandokos.platform_issuer SET description = 'taken'`); err != nil || n != 0 {
			t.Errorf("the owner's update of a platform issuer: %d rows, %v", n, err)
		}
		if _, _, err := attempt(t, super, scope, `INSERT INTO pandokos.platform_issuer (name, issuer, audience) VALUES ('owner-made', 'https://owner-made.example.test', 'a')`); sqlstate(err) != insufficientPrivilege {
			t.Errorf("the owner's insert of a platform issuer: %v, want SQLSTATE %s", err, insufficientPrivilege)
		}
		audit := `INSERT INTO pandokos.platform_audit_event (actor_type, actor_name, action, resource_type, outcome) VALUES ('host', 'x', $1, 'x', 'success')`
		if _, _, err := attempt(t, super, scope, audit, "identity.convert"); sqlstate(err) != insufficientPrivilege {
			t.Errorf("the owner records identity.convert: %v, want SQLSTATE %s", err, insufficientPrivilege)
		}
		if _, _, err := attempt(t, super, scope, audit, "organization.adopt"); sqlstate(err) != insufficientPrivilege {
			t.Errorf("the owner records organization.adopt: %v, want SQLSTATE %s", err, insufficientPrivilege)
		}
		if _, _, err := attempt(t, super, scope, audit, "auth.failure"); err != nil {
			t.Errorf("the owner records auth.failure: %v", err)
		}
	}
	if _, err := super.Exec(ctx(t), `RESET ROLE`); err != nil {
		t.Fatal(err)
	}
	findings, err := Lint(ctx(t), super, DefaultSpec())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Errorf("lint %s %s: %s", f.Rule, f.Object, f.Detail)
	}
}

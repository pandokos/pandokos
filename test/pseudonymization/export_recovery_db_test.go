package pseudonymization_test

// The destination of the text export under writes that race its read, and after the loss of a key.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

// T-2073: the address and the headers of the destination of an organization that the gateway reads are of one
// write, whatever is written meanwhile: the headers of one destination never go to another.
func TestExportOfOneWrite(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	d.CompleteUpgrade(t)
	over := overRole(t, d)
	admin, gateway := over(store.RoleAdmin), over(store.RoleGateway)
	ctx, cancel := context.WithTimeout(asPlatform(t), 2*time.Minute)
	defer cancel()
	org := dbtest.NewOrganization(t, d)
	tid := d.SeedOrganizationTenant(t, org, "one-write")
	put := func(i int) error {
		h := map[string]string{"X-Key": headerValue(fmt.Sprintf("n%d", i))}
		_, err := admin.PutOrganizationExport(ctx, org, psstore.DestinationChange{
			Endpoint: fmt.Sprintf("https://c%d.example.com", i), Headers: &h}, nil)
		return err
	}
	if err := put(0); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.UpdateSettings(ctx, tid, exportOn("", nil), nil); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	written := make(chan error, 1)
	go func() {
		for i := 1; !stop.Load(); i++ {
			if err := put(i); err != nil {
				written <- err
				return
			}
		}
		written <- nil
	}()
	mixed, reads := 0, 1500
	for range reads {
		on, endpoint, headers, err := gateway.ExportSettings(ctx, tid)
		if !on || err != nil {
			t.Fatalf("enabled %v, %v", on, err)
		}
		var i int
		if _, err := fmt.Sscanf(endpoint, "https://c%d.example.com", &i); err != nil {
			t.Fatal(err)
		}
		if headers["X-Key"] != headerValue(fmt.Sprintf("n%d", i)) {
			mixed++
		}
	}
	stop.Store(true)
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	if mixed > 0 {
		t.Errorf("%d of %d reads have the headers of another destination", mixed, reads)
	}
}

// After the loss of a key the recovery script removes the headers of a tenant that cannot be opened and turns its
// export off, removes the destination of an organization whose record cannot be opened, and counts both. The export
// of a tenant that has no header stays on.
func TestRecoveryOfTheExportFromALostKey(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	d.CompleteUpgrade(t)
	over := overRole(t, d)
	admin, gateway := over(store.RoleAdmin), over(store.RoleGateway)
	ctx, cancel := context.WithTimeout(asPlatform(t), time.Minute)
	defer cancel()
	org := dbtest.NewOrganization(t, d)
	own, bare := d.SeedOrganizationTenant(t, org, "lost-own"), d.SeedOrganizationTenant(t, org, "lost-bare")
	inherits := d.SeedOrganizationTenant(t, org, "lost-inherits")
	const at, orgAt = "https://collector.example.com", "https://organization.example.com"
	headers := map[string]string{"Authorization": headerValue("lost")}
	if _, err := admin.PutOrganizationExport(ctx, org, psstore.DestinationChange{Endpoint: orgAt, Headers: &headers}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.UpdateSettings(ctx, own, exportOn(at, headers), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.UpdateSettings(ctx, bare, exportOn(at, nil), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.UpdateSettings(ctx, inherits, exportOn("", nil), nil); err != nil {
		t.Fatal(err)
	}

	script, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "deploy", "postgres", "recover-lost-kek.sql"))
	if err != nil {
		t.Fatal(err)
	}
	results, err := d.Super(t).PgConn().Exec(ctx, strings.ReplaceAll(string(script), ":'kek_version'", "'"+d.KEKVersion(t)+"'")).ReadAll()
	if err != nil {
		t.Fatalf("the recovery script: %v", err)
	}
	report := map[string]string{}
	for _, row := range results[len(results)-1].Rows {
		report[string(row[0])] = string(row[1])
	}
	for _, what := range []string{"pseudonymization exports turned off", "pseudonymization export destinations of organizations removed"} {
		if report[what] != "1" {
			t.Errorf("%s: %q, want 1 (%v)", what, report[what], report)
		}
	}

	for _, c := range []struct {
		what    string
		id      tenant.ID
		enabled bool
		at      string
	}{{"own headers", own, false, ""}, {"no header", bare, true, at}, {"the organization's", inherits, false, ""}} {
		on, endpoint, got, err := gateway.ExportSettings(ctx, c.id)
		if on != c.enabled || endpoint != c.at || len(got) != 0 || err != nil {
			t.Errorf("%s: enabled %v, endpoint %q, %d headers, %v", c.what, on, endpoint, len(got), err)
		}
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_settings
		WHERE export_headers IS NOT NULL OR export_headers_key_version IS NOT NULL`); n != 0 {
		t.Errorf("%d tenants still hold headers", n)
	}
	if n := d.Count(t, `SELECT (SELECT count(*) FROM pandokos.pseudonymization_organization_export)::int
		+ (SELECT count(*) FROM pandokos.organization_secret)::int`); n != 0 {
		t.Errorf("%d rows of the destination of the organization are left", n)
	}
}

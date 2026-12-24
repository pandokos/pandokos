package pseudonymization_test

// The settings of the export of the text of protected calls as the gateway reads them: T-2073.

import (
	"bytes"
	"context"
	"maps"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/test/dbtest"
)

// headerValue is a value of a header, made in pieces so that no line holds one.
func headerValue(n string) string { return "Bearer " + "test-" + "collector-" + n }

func exportOn(endpoint string, headers map[string]string) psstore.SettingsChange {
	on := true
	c := psstore.SettingsChange{Export: psstore.ExportChange{Enabled: &on}}
	if endpoint != "" {
		c.Export.Endpoint = &endpoint
	}
	if headers != nil {
		c.Export.Headers = &headers
	}
	return c
}

// T-2073: the headers are sealed, the role of the gateway reads the export of its tenant only, and a change tells
// the processes. A tenant without a destination of its own takes that of its organization.
func TestExportSettings(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	d.CompleteUpgrade(t)
	over := overRole(t, d)
	admin, gateway := over(store.RoleAdmin), over(store.RoleGateway)
	ctx, cancel := context.WithTimeout(asPlatform(t), time.Minute)
	defer cancel()

	org := dbtest.NewOrganization(t, d)
	own, inherits := d.SeedOrganizationTenant(t, org, "export-own"), d.SeedOrganizationTenant(t, org, "export-inherits")
	other := d.SeedOrganizationTenant(t, dbtest.NewOrganization(t, d), "export-other")

	off := func(what string, got bool, endpoint string, headers map[string]string, err error) {
		t.Helper()
		if got || endpoint != "" || headers != nil || err != nil {
			t.Errorf("%s: enabled %v, endpoint %q, %d headers, %v, want nothing", what, got, endpoint, len(headers), err)
		}
	}
	on, endpoint, headers, err := gateway.ExportSettings(ctx, own)
	off("a tenant that wrote nothing", on, endpoint, headers, err)

	listener := d.Connect(t, "gateway")
	if _, err := listener.Exec(ctx, "LISTEN pandokos_cache"); err != nil {
		t.Fatal(err)
	}
	told := func(what string, want string) {
		t.Helper()
		wait, stop := context.WithTimeout(ctx, 10*time.Second)
		defer stop()
		for {
			n, err := listener.WaitForNotification(wait)
			if err != nil {
				t.Fatalf("%s: no notification: %v", what, err)
			}
			if n.Payload == want {
				return
			}
		}
	}

	const ownAt, orgAt = "https://collector.example.com/v1/traces", "https://organization.example.com/v1/traces"
	want := map[string]string{"Authorization": headerValue("own")}
	if _, err := admin.UpdateSettings(ctx, own, exportOn(ownAt, want), nil); err != nil {
		t.Fatal(err)
	}
	told("a tenant turns the export on", "pseudonymization:"+own.String())
	on, endpoint, headers, err = gateway.ExportSettings(ctx, own)
	if !on || endpoint != ownAt || !maps.Equal(headers, want) || err != nil {
		t.Fatalf("own destination: enabled %v, endpoint %q, %d headers, %v", on, endpoint, len(headers), err)
	}
	var sealed []byte
	if err := d.Super(t).QueryRow(ctx, `SELECT export_headers FROM pandokos.pseudonymization_settings WHERE tenant_id = $1::uuid`,
		own.String()).Scan(&sealed); err != nil || len(sealed) == 0 || bytes.Contains(sealed, []byte(headerValue("own"))) {
		t.Errorf("the headers are not sealed: %d bytes, %v", len(sealed), err)
	}
	on, endpoint, headers, err = gateway.ExportSettings(ctx, other)
	off("another tenant", on, endpoint, headers, err)

	// The administration writes the headers and reads none of them.
	if _, err := d.Connect(t, "admin").Exec(ctx, `SELECT export_headers FROM pandokos.pseudonymization_settings`); store.SQLState(err) != "42501" {
		t.Errorf("the role of the administration reads the sealed headers: %v", err)
	}
	// The worker removes the row of a deleted tenant and reads its retention; it has no use for the headers.
	if _, err := d.Connect(t, "worker").Exec(ctx, `SELECT export_headers FROM pandokos.pseudonymization_settings`); store.SQLState(err) != "42501" {
		t.Errorf("the role of the worker reads the sealed headers: %v", err)
	}

	// The destination of the organization is used by a tenant that turned the export on and named none.
	orgHeaders := map[string]string{"X-Collector-Key": headerValue("org")}
	if _, err := admin.PutOrganizationExport(ctx, org, psstore.DestinationChange{Endpoint: orgAt, Headers: &orgHeaders}, nil); err != nil {
		t.Fatal(err)
	}
	told("the organization sets a destination", "pseudonymization:"+inherits.String())
	on, endpoint, headers, err = gateway.ExportSettings(ctx, inherits)
	off("a tenant that did not turn it on", on, endpoint, headers, err)
	if _, err := admin.UpdateSettings(ctx, inherits, exportOn("", nil), nil); err != nil {
		t.Fatal(err)
	}
	on, endpoint, headers, err = gateway.ExportSettings(ctx, inherits)
	if !on || endpoint != orgAt || !maps.Equal(headers, orgHeaders) || err != nil {
		t.Errorf("the organization's destination: enabled %v, endpoint %q, %d headers, %v", on, endpoint, len(headers), err)
	}
	on, endpoint, headers, err = gateway.ExportSettings(ctx, own)
	if !on || endpoint != ownAt || !maps.Equal(headers, want) || err != nil {
		t.Errorf("a destination of its own stays: enabled %v, endpoint %q, %d headers, %v", on, endpoint, len(headers), err)
	}
	on, endpoint, headers, err = gateway.ExportSettings(ctx, other)
	off("a tenant of another organization", on, endpoint, headers, err)

	// The role of the gateway reads the rows of its tenant and of its organization, and no other.
	err = d.Open(t, store.RoleGateway).WithTenant(ctx, other, func(ctx context.Context, tx store.Tx) error {
		var n int
		err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM pandokos.pseudonymization_settings WHERE export_endpoint IS NOT NULL)
			+ (SELECT count(*) FROM pandokos.pseudonymization_organization_export)`).Scan(&n)
		if err == nil && n != 0 {
			t.Errorf("the gateway of another tenant reads %d rows", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := admin.DeleteOrganizationExport(ctx, org, nil); err != nil {
		t.Fatal(err)
	}
	told("the organization removes its destination", "pseudonymization:"+inherits.String())
	on, endpoint, headers, err = gateway.ExportSettings(ctx, inherits)
	off("on, with no destination left", on, endpoint, headers, err)
	if n := d.Count(t, `SELECT count(*) FROM pandokos.organization_secret WHERE organization_id = $1::uuid`, org.String()); n != 0 {
		t.Errorf("%d secrets of the organization are left", n)
	}

	disabled := false
	if _, err := admin.UpdateSettings(ctx, own, psstore.SettingsChange{Export: psstore.ExportChange{Enabled: &disabled}}, nil); err != nil {
		t.Fatal(err)
	}
	told("a tenant turns the export off", "pseudonymization:"+own.String())
	on, endpoint, headers, err = gateway.ExportSettings(ctx, own)
	off("turned off", on, endpoint, headers, err)
}

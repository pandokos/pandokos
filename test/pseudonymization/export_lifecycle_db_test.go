package pseudonymization_test

// The export of the text of protected calls in the move of an organization and in the deletion.

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/test/dbtest"
)

// T-2073, the move: the destination of a tenant travels with its sealed headers, which CheckSecrets opens, and
// that of the organization as a record beside its secret.
func TestMoveCarriesTheExport(t *testing.T) {
	t.Parallel()
	part := vaultLifecycle(t).Move
	d := newDB(t)
	d.CompleteUpgrade(t)
	org := dbtest.NewOrganization(t, d)
	id := d.SeedOrganizationTenant(t, org, "moved-export")
	s, ctx := adminStore(t, d), asPlatform(t)
	if _, err := s.UpdateSettings(ctx, id, exportOn("https://collector.example.com", map[string]string{"Authorization": headerValue("api")}), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutOrganizationExport(ctx, org, psstore.DestinationChange{Endpoint: "https://organization.example.com",
		Headers: &map[string]string{"X-Key": headerValue("org")}}, nil); err != nil {
		t.Fatal(err)
	}

	var tables []move.Table
	for _, tb := range append(slices.Clone(part.Tables), part.OrganizationTables...) {
		if tb.Name == "pseudonymization_settings" || tb.Name == "pseudonymization_organization_export" {
			tables = append(tables, tb)
		}
	}
	if len(tables) != 2 || tables[1].Order <= 840 {
		t.Fatalf("the move has %d tables of the export", len(tables))
	}
	dst := d.Copy(t)
	for _, tb := range tables {
		dst.SuperExecReplica(t, "empty "+tb.Name, `DELETE FROM pandokos.`+tb.Name)
	}
	files := map[string][]byte{}
	for _, tb := range tables {
		var buf bytes.Buffer
		for i, db := range []*dbtest.Database{d, dst} {
			tx, err := db.Super(t).Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{`SELECT pg_catalog.set_config('app.tenant_id', '` + id.String() + `', true)`,
				`SELECT pg_catalog.set_config('app.organization_id', '` + org.String() + `', true)`, `SET LOCAL session_replication_role = replica`} {
				if _, err := tx.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			if i == 0 {
				_, err = tx.Conn().PgConn().CopyTo(ctx, &buf, tb.Export)
				files[tb.Name] = slices.Clone(buf.Bytes())
			} else {
				_, err = tx.Conn().PgConn().CopyFrom(ctx, &buf, tb.Import)
			}
			if err != nil {
				t.Fatalf("copy %s: %v", tb.Name, err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	enabled, endpoint, headers, err := overRole(t, dst)(store.RoleGateway).ExportSettings(ctx, id)
	if err != nil || !enabled || endpoint != "https://collector.example.com" || headers["Authorization"] != headerValue("api") {
		t.Errorf("at the destination: enabled %v, %q, %d headers, %v", enabled, endpoint, len(headers), err)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_organization_export`); n != 1 ||
		dst.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_organization_export WHERE headers_set`) != 1 {
		t.Error("the destination of the organization did not move")
	}

	open := bundleKeys(t, d, id)
	const tbl = "pseudonymization_settings"
	alone := map[string][]byte{tbl: files[tbl]}
	for _, tb := range part.Tables {
		if tb.Name != tbl {
			alone[tb.Name] = nil
		}
	}
	if n, err := part.CheckSecrets(writeBundle(t, id.String(), alone), id.String(), open); err != nil || n != 1 {
		t.Errorf("CheckSecrets opens %d values: %v", n, err)
	}
	at := slices.Index(part.Columns[tbl], "export_headers")
	row := strings.Split(strings.TrimRight(string(files[tbl]), "\n"), "\t")
	if at < 0 || len(row) != len(part.Columns[tbl]) || len(row[at]) < 8 {
		t.Fatalf("the row of the settings has %d fields", len(row))
	}
	// The last byte of the sealed headers changed.
	last := "00"
	if strings.HasSuffix(row[at], last) {
		last = "01"
	}
	row[at] = row[at][:len(row[at])-2] + last
	alone[tbl] = []byte(strings.Join(row, "\t") + "\n")
	if _, err := part.CheckSecrets(writeBundle(t, id.String(), alone), id.String(), open); err == nil {
		t.Error("CheckSecrets accepts changed headers")
	}

	// The erasure of the organization's secrets, the kernel's, takes the destination with it.
	if _, err := d.Super(t).Exec(ctx, `DELETE FROM pandokos.organization_secret WHERE organization_id = $1::uuid`, org.String()); err != nil {
		t.Fatal(err)
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_organization_export`); n != 0 {
		t.Errorf("%d destinations left after the secrets are erased", n)
	}
}

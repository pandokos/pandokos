package migrations_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/module"
	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0024 is the upgrade test of the rolling rule for the gateway's first migration (sprint 13.2, section
// 13): on a database at 23 with a limit rule on a mapping of v0.4, migration 0024 keeps the rule; the key
// limit_rule_subject_mapping_fkey is now constraint triggers of the same name, which still refuse to delete the
// mapping; the ledger row declares compatible-from 20; a second run applies nothing; the lint of rule L-24 accepts
// the file.
func TestUpgrade0024(t *testing.T) {
	// The binary's list: the kernel numbers a file above another module's, so the gateway alone has a gap.
	ms, err := module.Migrations(composition.Declared())
	if err != nil {
		t.Fatal(err)
	}
	d := dbtest.New(t)
	d.MigrateTo(t, 23)
	super := d.Super(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	tid := d.SeedTenant(t, "up23").String()
	var mapping string
	if err := super.QueryRow(ctx, `
		WITH sa AS (INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, 'up23') RETURNING id),
		     ti AS (INSERT INTO pandokos.trusted_issuer (tenant_id, name, issuer, audience)
		            VALUES ($1::uuid, 'up23', 'https://up23.example.test', 'up23') RETURNING id)
		INSERT INTO pandokos.subject_mapping (tenant_id, trusted_issuer_id, subject, service_account_id)
		SELECT $1::uuid, ti.id, 'up23', sa.id FROM sa, ti RETURNING id::text`, tid).Scan(&mapping); err != nil {
		t.Fatal(err)
	}
	if _, err := super.Exec(ctx, `INSERT INTO pandokos.limit_rule (tenant_id, subject_kind, subject_mapping_id, metric, limit_value)
		VALUES ($1::uuid, 'key', $2::uuid, 'requests_per_minute', 10)`, tid, mapping); err != nil {
		t.Fatal(err)
	}

	res, err := migrate.Apply(ctx, d.Connect(t, "owner"), ms[:24], "v-test")
	if err != nil || len(res.Applied) != 1 || res.Applied[0].Version != 24 {
		t.Fatalf("the upgrade: %+v %v", res, err)
	}

	t.Run("the rule stays and the mapping it names cannot go", func(t *testing.T) {
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.limit_rule WHERE subject_mapping_id = $1::uuid`, mapping); n != 1 {
			t.Fatalf("%d rules on the mapping, want 1", n)
		}
		_, err := super.Exec(ctx, `DELETE FROM pandokos.subject_mapping WHERE id = $1::uuid`, mapping)
		if err == nil || !strings.Contains(err.Error(), `violates foreign key constraint "limit_rule_subject_mapping_fkey"`) || !strings.Contains(err.Error(), "23503") {
			t.Fatalf("deleting the mapping a rule names: %v, want a refusal on limit_rule_subject_mapping_fkey", err)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pg_catalog.pg_constraint WHERE conname = 'limit_rule_subject_mapping_fkey' AND contype = 'f'`); n != 0 {
			t.Errorf("the foreign key is still there")
		}
	})

	t.Run("the ledger declares the upgrade as rolling and a second run applies nothing", func(t *testing.T) {
		var row string
		if err := super.QueryRow(ctx, `SELECT name || ':' || compatible_from FROM pandokos.schema_migration WHERE version = 24`).Scan(&row); err != nil || row != "limit_identity:20" {
			t.Errorf("row 24 is %q (%v), want limit_identity:20", row, err)
		}
		res, err := migrate.Apply(ctx, d.Connect(t, "owner"), ms[:24], "v-test")
		if err != nil || len(res.Applied) != 0 {
			t.Fatalf("a second run: %+v %v, want nothing applied", res, err)
		}
	})

	t.Run("the lint accepts the file (L-24)", func(t *testing.T) {
		var earlier []string
		for _, m := range ms {
			if m.Version == 24 {
				if m.CompatibleFrom != 20 {
					t.Errorf("0024 declares compatible-from %d, want 20", m.CompatibleFrom)
				}
				if fs := isolation.LintRollingMigration(m.Version, m.CompatibleFrom, m.SQL, earlier); len(fs) != 0 {
					t.Errorf("L-24 findings: %+v", fs)
				}
			}
			earlier = append(earlier, m.SQL)
		}
	})
}

package pseudonymization_test

// The gate of the writes of policies and bindings and of an import, with the schema of the gateway's protection:
// while a process that does not protect calls may still run, no account can be bound.

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fixture"
)

// completedAt makes the database say that its upgrade was declared complete for an earlier schema: the one of the
// release before the gateway protected calls.
func completedAt(t testing.TB, d *dbtest.Database, schema int) {
	t.Helper()
	d.CompleteUpgrade(t)
	d.SuperExecReplica(t, "an earlier completion", `UPDATE pandokos.upgrade_completed SET schema_version = $1`, schema)
}

// gatewaySchema is the schema at which a gateway protects calls.
const gatewaySchema = 43

// vaultSchema is the schema at which the vault is used.
const vaultSchema = 41

// T-2068, the writes: before the upgrade is complete at the schema of the gateway's protection, every write of a
// policy and of a binding is refused.
func TestGatewayGateOfTheWrites(t *testing.T) {
	t.Parallel()
	d := newDB(t)
	w := worldOn(t, d, newServer(t, d, newRecognizer(t)))
	account := w.newAccount(t, "program")
	completedAt(t, d, gatewaySchema-1)
	writes := []struct {
		name, method, sub string
		body              any
	}{
		{"putPolicy", "PUT", "/policies/main", obj{"default": true, "kinds": []string{"email"}}},
		{"setAccountPolicy", "PUT", "/accounts/" + account, obj{"exempt": true}},
		{"clearAccountPolicy", "DELETE", "/accounts/" + account, nil},
		{"deletePolicy", "DELETE", "/policies/main", nil},
	}
	for _, op := range writes {
		refused(t, op.name+" before the completion", w.send(t, op.method, op.sub, op.body), http.StatusConflict, "upgrade_pending")
	}
	if n := w.count(t, `SELECT (SELECT count(*) FROM pandokos.pseudonymization_policy) +
		(SELECT count(*) FROM pandokos.pseudonymization_binding)`); n != 0 {
		t.Errorf("%d rows were written before the completion", n)
	}
}

// cell is a database of a move with its transfer user. The source has a tenant of an organization, both suspended.
type cell struct {
	d        *dbtest.Database
	user, pw string
}

func newCell(t *testing.T) *cell {
	t.Helper()
	d := newDB(t)
	user, file := dbtest.TransferUser(t, d)
	return &cell{d: d, user: user, pw: fixture.ReadTrim(file)}
}

func (c *cell) target(name string) move.Target {
	return move.Target{Conn: store.ConnOptions{Host: c.d.Host, Port: c.d.Port, Database: c.d.Name, User: c.user,
		Password: secret.New(c.pw), TLSMode: "disable"}, CellName: name}
}

func (c *cell) config(t *testing.T) *config.Config {
	t.Helper()
	cfg, _, err := config.Load(config.Source{Environ: c.d.Env(t), Purpose: config.PurposeServe})
	if err != nil {
		t.Fatalf("the configuration of the cell: %v", err)
	}
	return cfg
}

// T-2068, the import: a bundle with a policy or a binding is refused by a destination whose upgrade is not complete
// at the schema of the gateway's protection, and a bundle with a vault by one not complete at the schema of the
// vault; without any of them it passes; analyse and scope_required arrive with a move.
func TestGatewayGateOfTheImport(t *testing.T) {
	t.Parallel()
	var parts []move.Part
	for _, m := range composition.Declared() {
		if p := m.Lifecycle().Move; p.Owner != "" {
			parts = append(parts, p)
		}
	}
	for name, held := range map[string]string{"with a policy": "policy", "with a binding": "binding", "with a vault": "vault", "with none": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			src, dst := newCell(t), newCell(t)
			src.d.CompleteUpgrade(t)
			rec := newRecognizer(t)
			w := worldOn(t, src.d, newServer(t, src.d, rec))
			if held == "vault" {
				rec.people("Mario")
				w.protected(t, "one", "Mario")
			}
			org := w.api.TenantsOrganization(t)
			platform := w.api.Client(w.api.PlatformKey())
			if _, err := platform.SuspendTenant(ctx, adminapi.SuspendTenantInput{Tenant: w.tid, Body: adminapi.RequiredReason{Reason: "move"}}); err != nil {
				t.Fatalf("suspend the tenant: %v", err)
			}
			if _, err := platform.SuspendOrganization(ctx, adminapi.SuspendOrganizationInput{Organization: org.ID, Body: adminapi.RequiredReason{Reason: "move"}}); err != nil {
				t.Fatalf("suspend the organization: %v", err)
			}
			super := src.d.Super(t)
			exec := func(sql string, args ...any) error { _, err := super.Exec(ctx, sql, args...); return err }
			switch held {
			case "policy":
				if err := exec(`INSERT INTO pandokos.pseudonymization_policy (tenant_id, name, kinds) VALUES ($1::uuid, 'main', '{email}')`, w.tid); err != nil {
					t.Fatal(err)
				}
				if err := exec(`UPDATE pandokos.pseudonymization_policy SET "analyse" = 'marked', scope_required = true`); err != nil {
					t.Error("the policy has no columns analyse and scope_required")
				}
			case "binding":
				var sa string
				if err := super.QueryRow(ctx, `INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, 'program') RETURNING id::text`, w.tid).Scan(&sa); err != nil {
					t.Fatal(err)
				}
				if err := exec(`INSERT INTO pandokos.pseudonymization_binding (tenant_id, service_account_id, exempt) VALUES ($1::uuid, $2::uuid, true)`, w.tid, sa); err != nil {
					t.Fatal(err)
				}
			}
			orgID, err := organization.ParseID(org.ID)
			if err != nil {
				t.Fatal(err)
			}
			provider, err := vault.NewLocalProvider(secret.New(fixture.ReadTrim(src.d.KEKFile(t))))
			if err != nil {
				t.Fatal(err)
			}
			keys, err := vault.NewKeyring(vault.KeyringOptions{DB: src.d.Open(t, store.RoleAdmin), Provider: provider})
			if err != nil {
				t.Fatal(err)
			}
			if err := keys.EnsureOrganizationKey(ctx, orgID); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(t.TempDir(), "bundle")
			if _, err := move.Export(ctx, move.ExportOptions{Parts: parts, Target: src.target("source"), Organization: orgID, OutDir: dir, Version: "test"}); err != nil {
				t.Fatalf("export: %v", err)
			}
			digest := func() string {
				_, sum, err := move.ReadManifest(dir)
				if err != nil {
					t.Fatal(err)
				}
				return sum
			}
			if _, err := move.Rewrap(ctx, move.RewrapOptions{Parts: parts, From: src.config(t), To: dst.config(t), FromCell: "source",
				ToCell: "destination", BundleDir: dir, ManifestSHA256: digest()}); err != nil {
				t.Fatalf("rewrap: %v", err)
			}
			imported := func() error {
				_, err := move.Import(ctx, move.ImportOptions{Parts: parts, Target: dst.target("destination"), BundleDir: dir,
					ManifestSHA256: digest(), Version: "test"})
				return err
			}
			before := gatewaySchema - 1
			if held == "vault" {
				before = vaultSchema - 1
			}
			completedAt(t, dst.d, before)
			if held == "" {
				if err := imported(); err != nil {
					t.Errorf("a bundle with no vault, no policy and no binding: %v", err)
				}
				return
			}
			if err := imported(); err == nil {
				t.Fatal("imported into a destination that may still run a process of an earlier release")
			}
			dst.d.SuperExecReplica(t, "the completion", `UPDATE pandokos.upgrade_completed
				SET schema_version = (SELECT max(version) FROM pandokos.schema_migration)`)
			if err := imported(); err != nil {
				t.Fatalf("after the completion: %v", err)
			}
			if held == "policy" {
				if n := dst.d.Count(t, `SELECT count(*)::int FROM pandokos.pseudonymization_policy
					WHERE "analyse" = 'marked' AND scope_required`); n != 1 {
					t.Error("analyse and scope_required did not arrive with the move")
				}
			}
		})
	}
}

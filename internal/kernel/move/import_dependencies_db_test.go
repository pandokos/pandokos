package move_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// TestOrganizationImportDependencies: dependencies that the destination lacks are inserted with their IDs; equal rows
// are left alone; a conflict is refused; a platform-managed user absent at the destination loses its membership, and
// the report counts it.
func TestOrganizationImportDependencies(t *testing.T) {
	src := newCell(t)
	org := src.organization(t, "deps-a")
	tn := org.Tenants[0]
	pristine := src.exportOrganization(t, org)
	ids := func(c *cell) map[string]string {
		out := map[string]string{}
		rows, err := c.w.DB.Super(t).Query(context.Background(), `SELECT p.name || '/' || m.name, m.id::text FROM pandokos.model m JOIN pandokos.provider p ON p.id = m.provider_id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var k, v string
			_ = rows.Scan(&k, &v)
			out[k] = v
		}
		return out
	}
	want := ids(src)
	if len(want) == 0 {
		t.Fatal("the source has no model")
	}

	t.Run("absent rows are inserted with their identifiers", func(t *testing.T) {
		dst := newCell(t)
		dst.w.DB.CompleteUpgrade(t)
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		rep, err := dst.importOrganization(t, dir, tenant.Pin{})
		if err != nil {
			t.Fatal(err)
		}
		if got := ids(dst); !reflect.DeepEqual(got, want) {
			t.Errorf("models at the destination %v, want %v", got, want)
		}
		if rep.Dropped["memberships"] == 0 {
			t.Errorf("the platform-managed member of the fixture should be dropped (no such user at the destination): %+v", rep.Dropped)
		}
	})
	t.Run("equal rows are left alone", func(t *testing.T) {
		dst := newCell(t)
		dst.w.DB.CompleteUpgrade(t)
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		for _, tb := range []string{"provider", "provider_endpoint", "model"} {
			copySuper(t, src, dst, tb)
		}
		before := ids(dst)
		if _, err := dst.importOrganization(t, dir, tenant.Pin{}); err != nil {
			t.Fatalf("an import over equal dependencies: %v", err)
		}
		if !reflect.DeepEqual(ids(dst), before) {
			t.Error("equal dependencies were changed")
		}
	})
	t.Run("a conflict of identifier is refused", func(t *testing.T) {
		dst := newCell(t)
		dst.w.DB.CompleteUpgrade(t)
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		for _, tb := range []string{"provider", "provider_endpoint", "model"} {
			copySuper(t, src, dst, tb)
		}
		dst.w.DB.SuperExecReplica(t, "rename", `UPDATE pandokos.model SET name = name || '-x', upstream_id = upstream_id || '-x'`)
		_, err := dst.importOrganization(t, dir, tenant.Pin{})
		_ = refusal(t, err)
		if holds(t, dst, tn) != 0 {
			t.Error("rows were written")
		}
	})
	t.Run("a platform registration that differs is refused", func(t *testing.T) {
		dst := newCell(t)
		dst.w.DB.CompleteUpgrade(t)
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		copySuper(t, src, dst, "platform_issuer")
		dashes := strings.Repeat("-", 5)
		dst.w.DB.SuperExecReplica(t, "flag", `UPDATE pandokos.platform_issuer SET require_certificate_binding = true,
			client_certificate_authorities = $1`, dashes+"BEGIN CERTIFICATE"+dashes+"\nAAAA\n"+dashes+"END CERTIFICATE"+dashes+"\n")
		_, err := dst.importOrganization(t, dir, tenant.Pin{})
		r := refusal(t, err)
		if !strings.Contains(joined(r), "platform_issuer") {
			t.Errorf("the refusal %q does not name the registration", joined(r))
		}
		if holds(t, dst, tn) != 0 {
			t.Error("rows were written")
		}
	})
}

// copySuper copies the whole table of the source cell to the destination as the superuser, with its IDs.
func copySuper(t *testing.T, from, to *cell, table string) {
	t.Helper()
	ctx := context.Background()
	rows, err := from.w.DB.Super(t).Query(ctx, fmt.Sprintf(`SELECT to_jsonb(x) FROM pandokos.%s x`, table))
	if err != nil {
		t.Fatal(err)
	}
	var docs []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		docs = append(docs, d)
	}
	rows.Close()
	for _, d := range docs {
		to.w.DB.SuperExecReplica(t, "copy "+table, fmt.Sprintf(`INSERT INTO pandokos.%s SELECT * FROM jsonb_populate_record(NULL::pandokos.%s, $1::jsonb) ON CONFLICT (id) DO NOTHING`, table, table), d)
	}
}

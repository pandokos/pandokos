package tenantmove_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/tenantmove"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/topology"
)

func copyDir(t *testing.T, from string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), "bundle")
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return to
}

// holds is the number of rows any table of the destination holds for the tenant.
func holds(t *testing.T, c *cell, tn *topology.Tenant) int {
	t.Helper()
	return c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.service_account WHERE tenant_id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.virtual_key WHERE tenant_id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.audit_event WHERE tenant_id = $1::uuid`, tn.ID) +
		c.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid`, tn.ID)
}

// TestImportPreflight is T-1304: each refusal of the table of section 5.6, with its line and with nothing
// written: another schema, a cell pinned to another tenant, the tenant or its name present, a dependency that
// conflicts, a user that exists, a data key that this cell does not hold.
func TestImportPreflight(t *testing.T) {
	src := newCell(t)
	tn := src.tenant(t, "preflight")
	pristine := src.exportTo(t, tn)

	cases := []struct {
		name   string
		want   string
		pin    tenant.Pin
		rewrap bool
		setup  func(t *testing.T, dst *cell, dir string)
	}{
		{name: "another schema", want: "schema differs", rewrap: true, setup: func(t *testing.T, _ *cell, dir string) {
			m, _, err := tenantmove.ReadManifest(dir)
			if err != nil {
				t.Fatal(err)
			}
			m.Source.Schema[len(m.Source.Schema)-1].Checksum = strings.Repeat("0", 64)
			if _, err := tenantmove.WriteManifest(dir, m); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "a cell pinned to another tenant", want: "the cell is pinned to another tenant", rewrap: true,
			pin: tenant.PinTo(tenant.ID{9, 9, 9})},
		{name: "the name is taken", want: "the name is taken", rewrap: true, setup: func(t *testing.T, dst *cell, _ string) {
			dst.w.DB.SeedTenant(t, tn.Name)
		}},
		{name: "the tenant is here", want: "the tenant exists here", rewrap: true, setup: func(t *testing.T, dst *cell, _ string) {
			dst.w.DB.SuperExecReplica(t, "the tenant", `INSERT INTO pandokos.tenant (id, name, state) VALUES ($1::uuid, 'elsewhere', 'suspended')`, tn.ID)
		}},
		{name: "a dependency that conflicts", want: "provider", rewrap: true, setup: func(t *testing.T, dst *cell, _ string) {
			// The migrations seed the provider openai, and the cells of the tests share its identifier: here it has
			// the identifier of the bundle's provider and another name (a conflict of the same kind as the name
			// with another identifier, which a name that is unique could not be inserted for).
			dst.w.DB.SuperExecReplica(t, "provider", `UPDATE pandokos.provider SET name = 'openai-renamed' WHERE name = 'openai'`)
		}},
		{name: "a user that exists", want: "user", rewrap: true, setup: func(t *testing.T, dst *cell, _ string) {
			var name string
			if err := src.w.DB.Super(t).QueryRow(context.Background(), `SELECT username FROM pandokos.local_account l JOIN pandokos.app_user u ON u.id = l.user_id WHERE u.tenant_id = $1::uuid LIMIT 1`, tn.ID).Scan(&name); err != nil {
				t.Fatal(err)
			}
			dst.w.DB.PlatformUser(t, name, []string{"platform-admin"})
		}},
		{name: "a data key this cell does not hold", want: "tenant-move rewrap", rewrap: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dst := newCell(t)
			dir := copyDir(t, pristine)
			if tc.rewrap {
				dst.rewrapTo(t, src, dir)
			}
			if tc.setup != nil {
				tc.setup(t, dst, dir)
			}
			before := dst.w.DB.TableDigests(t, tn.UUID)
			_, err := tenantmove.Import(context.Background(), tenantmove.ImportOptions{Parts: moveParts(), Target: dst.target("destination", tc.pin), BundleDir: dir, Version: "test"})
			var r *tenantmove.Refusal
			if !errors.As(err, &r) {
				t.Fatalf("the import returned %v, want a refusal", err)
			}
			if !strings.Contains(joined(r), tc.want) {
				t.Errorf("the refusal %q does not say %q", joined(r), tc.want)
			}
			if tc.name != "the tenant is here" && holds(t, dst, tn) != 0 {
				t.Error("a refused import wrote rows of the tenant")
			}
			if after := dst.w.DB.TableDigests(t, tn.UUID); !reflect.DeepEqual(before, after) {
				t.Error("a refused import changed the cell")
			}
			if _, err := os.Stat(filepath.Join(dir, "receipt.json")); err == nil {
				t.Error("a refused import wrote a receipt")
			}
		})
	}
}

// TestImportIsVerbatim is T-1305: every moved table of the destination equals the source's column by column,
// identifiers and times included; the copy made no outbox event and no audit row; the directories equal the
// source's; the partitions of the old months of the usage exist and are protected.
func TestImportIsVerbatim(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "verbatim")
	src.w.DB.SeedUsage(t, tn.UUID, dbtest.UsageRow{StartedAt: monthsAgo(5), Provider: "openai", InputTokens: 1})
	before := src.w.DB.TableDigests(t, tn.UUID)
	outboxBefore, auditBefore := src.w.DB.OutboxEvents(t, tn.UUID), src.w.DB.AuditRows(t, tn.UUID)

	dir := src.exportTo(t, tn)
	dst.rewrapTo(t, src, dir)
	rep, err := dst.importFrom(t, dir, false)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	after := dst.w.DB.TableDigests(t, tn.UUID)
	byName := map[string]tenantmove.Table{}
	for _, tb := range tenantmove.Inventory(moveParts()) {
		byName[tb.Name] = tb
	}
	for table, d := range before {
		tb, ok := byName[table]
		if !ok || (tb.Class != tenantmove.ClassRecord && tb.Class != tenantmove.ClassState) {
			continue
		}
		switch table {
		case "tenant_data_key": // wrapped under the destination's key
			continue
		case "audit_event", "audit_chain", "outbox_event", "outbox_stream":
			continue // the move's own row: compared below
		case "local_account", "user_identity", "membership", "membership_role":
			continue // not scoped by a tenant_id (or holding a user of the platform): compared below
		}
		if after[table] != d {
			t.Errorf("table %s differs between the source and the destination", table)
		}
	}
	// The tables of the users have no tenant_id (the cell's own accounts are in them too), and the platform's
	// user of the fixture does not exist at the destination, so its membership is dropped (T-1310): what is
	// compared is the rows of the tenant's own users, and of the memberships the users that arrived.
	own := `SELECT COALESCE(md5(string_agg(row_to_json(x)::text, E'\n' ORDER BY row_to_json(x)::text)), '') FROM pandokos.%s x WHERE x.%s IN (SELECT id FROM pandokos.app_user WHERE tenant_id = $1::uuid)`
	for _, tc := range [][2]string{{"local_account", "user_id"}, {"membership", "user_id"}, {"membership_role", "user_id"}, {"membership_directory", "user_id"}} {
		digest := func(c *cell) string {
			var d string
			if err := c.w.DB.Super(t).QueryRow(context.Background(), fmt.Sprintf(own, tc[0], tc[1]), tn.ID).Scan(&d); err != nil {
				t.Fatal(err)
			}
			return d
		}
		if digest(src) != digest(dst) || digest(src) == "" {
			t.Errorf("table %s: the rows of the tenant's users differ between the source and the destination", tc[0])
		}
	}
	// The copy made no event and no audit row of its own: the destination's rows are the source's, plus
	// the one tenant.move_in the command writes after the commit.
	outboxAfter, auditAfter := dst.w.DB.OutboxEvents(t, tn.UUID), dst.w.DB.AuditRows(t, tn.UUID)
	if len(outboxAfter) != len(outboxBefore) {
		t.Errorf("%d outbox events at the destination, %d at the source: the copy made events", len(outboxAfter), len(outboxBefore))
	}
	if len(auditAfter) != len(auditBefore)+1 || auditAfter[len(auditAfter)-1].Action != "tenant.move_in" {
		t.Errorf("the destination's log has %d rows (the source's %d): want the same and one tenant.move_in", len(auditAfter), len(auditBefore))
	}
	for _, dir := range []string{"virtual_key_directory", "issuer_directory", "event_destination_directory"} {
		if src.w.DB.Count(t, fmt.Sprintf(`SELECT count(*)::int FROM pandokos.%s WHERE tenant_id = $1::uuid`, dir), tn.ID) != dst.w.DB.Count(t, fmt.Sprintf(`SELECT count(*)::int FROM pandokos.%s WHERE tenant_id = $1::uuid`, dir), tn.ID) {
			t.Errorf("the directory %s differs from the source's", dir)
		}
	}
	// Partitions of the old months: the one of the oldest usage record exists, and it has the protection the
	// others have (it is a partition of usage_record, with its tenant policy through the parent).
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE tenant_id = $1::uuid AND started_at < now() - interval '4 months'`, tn.ID); n == 0 {
		t.Error("the usage of five months ago did not arrive")
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pg_catalog.pg_inherits i JOIN pg_catalog.pg_class p ON p.oid = i.inhparent WHERE p.relname = 'usage_record'`); n < 6 {
		t.Errorf("%d partitions of usage_record: the months of the history are not all there", n)
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pg_catalog.pg_class c JOIN pg_catalog.pg_inherits i ON i.inhrelid = c.oid JOIN pg_catalog.pg_class p ON p.oid = i.inhparent
		WHERE p.relname = 'usage_record' AND NOT c.relrowsecurity`); n != 0 {
		t.Errorf("%d partitions of usage_record do not enforce row security", n)
	}
	var total int64
	for _, tc := range rep.Tables {
		total += tc.Rows
	}
	if total == 0 || rep.AuditHead.Seq == 0 {
		t.Errorf("the report is empty: %+v", rep)
	}
}

// TestImportIsAtomic is T-1306: a failure injected after each table, and a difference found by the comparison
// with the manifest, leave no row of the tenant at the destination, and no partition made visible to it.
func TestImportIsAtomic(t *testing.T) {
	src := newCell(t)
	tn := src.tenant(t, "atomic")
	pristine := src.exportTo(t, tn)
	var tables []string
	for _, tb := range tenantmove.Inventory(moveParts()) {
		if tb.Class == tenantmove.ClassRecord || tb.Class == tenantmove.ClassState || tb.Class == tenantmove.ClassDependency {
			tables = append(tables, tb.Name)
		}
	}
	if len(tables) < 20 {
		t.Fatalf("the inventory has %d tables that move", len(tables))
	}
	dst := newCell(t)
	dir := copyDir(t, pristine)
	dst.rewrapTo(t, src, dir)
	deps := func() map[string]int {
		out := map[string]int{}
		for _, tb := range []string{"provider", "provider_endpoint", "model", "platform_issuer"} {
			out[tb] = dst.w.DB.Count(t, fmt.Sprintf(`SELECT count(*)::int FROM pandokos.%s`, tb))
		}
		return out
	}
	depsBefore := deps()
	for _, table := range tables {
		boom := errors.New("injected after " + table)
		_, err := tenantmove.Import(context.Background(), tenantmove.ImportOptions{Parts: moveParts(), Target: dst.target("destination", tenant.Pin{}), BundleDir: dir, Version: "test",
			Hooks: &tenantmove.Hooks{AfterTable: func(done string) error {
				if done == table {
					return boom
				}
				return nil
			}}})
		if !errors.Is(err, boom) {
			t.Fatalf("after %s: the import returned %v, want the injected failure", table, err)
		}
		if n := holds(t, dst, tn); n != 0 {
			t.Fatalf("after a failure injected after %s, %d rows of the tenant remain", table, n)
		}
		if !reflect.DeepEqual(depsBefore, deps()) {
			t.Fatalf("after a failure injected after %s, dependencies were left behind", table)
		}
		if _, err := os.Stat(filepath.Join(dir, "receipt.json")); err == nil {
			t.Fatalf("after a failure injected after %s, a receipt exists", table)
		}
	}
	// A digest that does not match: the last table changed after the export.
	bad := copyDir(t, dir)
	b, _ := os.ReadFile(tableFile(bad, "usage_record"))
	if len(b) == 0 {
		src.w.DB.SeedUsageRecords(t, tn.UUID, 1)
		t.Skip("the fixture has no usage record")
	}
	if err := os.WriteFile(tableFile(bad, "usage_record"), append(b, b...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.importFrom(t, bad, false); err == nil {
		t.Fatal("a bundle whose file does not match its digest was imported")
	}
	if n := holds(t, dst, tn); n != 0 {
		t.Errorf("%d rows of the tenant remain after a digest mismatch", n)
	}
	// And the bundle is fine after all this: the import now succeeds.
	if _, err := dst.importFrom(t, dir, false); err != nil {
		t.Fatalf("the import after the failures: %v", err)
	}
}

// TestImportWithoutSecrets is T-1307: with --without-secrets no data key, destination or dead letter arrives;
// every credential is revoked and has no secret, and the report lists them; a virtual key still authenticates
// (its row is the same and the hash is the same).
func TestImportWithoutSecrets(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "nosecrets")
	dir := src.exportTo(t, tn) // no rewrap: the destination does not hold the key
	rep, err := dst.importFrom(t, dir, true)
	if err != nil {
		t.Fatalf("import --without-secrets: %v", err)
	}
	for _, table := range []string{"tenant_data_key", "event_destination", "outbox_dead_letter"} {
		if n := dst.w.DB.Count(t, fmt.Sprintf(`SELECT count(*)::int FROM pandokos.%s WHERE tenant_id = $1::uuid`, table), tn.ID); n != 0 {
			t.Errorf("%d rows of %s arrived without their secrets", n, table)
		}
	}
	creds := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.provider_credential WHERE tenant_id = $1::uuid`, tn.ID)
	revoked := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.provider_credential WHERE tenant_id = $1::uuid AND state = 'revoked'
		AND state_changed_by = 'platform' AND state_reason = 'moved without its secret'`, tn.ID)
	if creds == 0 || creds != revoked {
		t.Errorf("%d credentials, %d revoked with the reason", creds, revoked)
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.provider_credential WHERE tenant_id = $1::uuid AND octet_length(secret) > 0`, tn.ID); n != 0 {
		t.Errorf("%d credentials kept a secret", n)
	}
	if len(rep.LeftBehind) == 0 {
		t.Error("the report lists nothing that was left behind")
	}
	for _, l := range rep.LeftBehind {
		if strings.Contains(l, tn.Credential) {
			t.Errorf("the report holds a secret: %s", l)
		}
	}
	var a, b string
	_ = src.w.DB.Super(t).QueryRow(context.Background(), `SELECT encode(secret_hash, 'hex') FROM pandokos.virtual_key WHERE tenant_id = $1::uuid AND key_id = $2`, tn.ID, tn.KeyID).Scan(&a)
	_ = dst.w.DB.Super(t).QueryRow(context.Background(), `SELECT encode(secret_hash, 'hex') FROM pandokos.virtual_key WHERE tenant_id = $1::uuid AND key_id = $2`, tn.ID, tn.KeyID).Scan(&b)
	if a == "" || a != b {
		t.Error("the virtual key of the tenant did not arrive as it was")
	}
}

// TestImportWithoutSecretsIsProvedWithTheMask: the credentials are revoked before the comparison, as in v0.4, so the
// proof covers the final state and needs the part's mask: with a part that leaves nothing out, the import of a bundle
// without secrets finds the revoked credentials different from the bundle's and rolls back.
func TestImportWithoutSecretsIsProvedWithTheMask(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "nomask")
	dir := src.exportTo(t, tn)
	parts := moveParts()
	for i := range parts {
		parts[i].Masked = func(string, bool) []string { return nil }
	}
	_, err := tenantmove.Import(context.Background(), tenantmove.ImportOptions{Parts: parts, Target: dst.target("destination", tenant.Pin{}),
		BundleDir: dir, WithoutSecrets: true, Version: "test"})
	if err == nil || !strings.Contains(err.Error(), "not the bundle's") {
		t.Fatalf("an import without secrets and without the mask gave %v, want the refusal of the comparison", err)
	}
	if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, tn.ID); n != 0 {
		t.Errorf("the tenant arrived although the proof failed")
	}
}

// TestImportDependencies is T-1310: dependencies that the destination lacks are inserted with their IDs; equal
// rows are left alone; a conflict is refused; a platform-managed user absent at the destination loses its
// membership, and the report counts it.
func TestImportDependencies(t *testing.T) {
	src := newCell(t)
	tn := src.tenant(t, "deps")
	pristine := src.exportTo(t, tn)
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
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		rep, err := dst.importFrom(t, dir, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := ids(dst); !reflect.DeepEqual(got, want) {
			t.Errorf("models at the destination %v, want %v", got, want)
		}
		if rep.Dropped["memberships"] == 0 {
			t.Errorf("the platform-managed member of the fixture should be dropped (no such user at the destination): %+v", rep.Dropped)
		}
		if n := dst.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.membership WHERE tenant_id = $1::uuid`, tn.ID); n == 0 {
			t.Error("the managed user's membership went with the platform user's")
		}
	})
	t.Run("equal rows are left alone", func(t *testing.T) {
		dst := newCell(t)
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		// The destination already holds the provider, the endpoint and the models, with the same IDs.
		for _, tb := range []string{"provider", "provider_endpoint", "model"} {
			copySuper(t, src, dst, tb)
		}
		before := ids(dst)
		if _, err := dst.importFrom(t, dir, false); err != nil {
			t.Fatalf("an import over equal dependencies: %v", err)
		}
		if !reflect.DeepEqual(ids(dst), before) {
			t.Error("equal dependencies were changed")
		}
	})
	t.Run("a conflict of identifier is refused", func(t *testing.T) {
		dst := newCell(t)
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		for _, tb := range []string{"provider", "provider_endpoint", "model"} {
			copySuper(t, src, dst, tb)
		}
		dst.w.DB.SuperExecReplica(t, "rename", `UPDATE pandokos.model SET name = name || '-x', upstream_id = upstream_id || '-x'`)
		_, err := dst.importFrom(t, dir, false)
		_ = refusal(t, err)
		if holds(t, dst, tn) != 0 {
			t.Error("rows were written")
		}
	})
	t.Run("a platform registration that differs in a column of sprint 8.4 is refused", func(t *testing.T) {
		dbtest.Need0020(t)
		dst := newCell(t)
		dir := copyDir(t, pristine)
		dst.rewrapTo(t, src, dir)
		// The destination holds the registration of the bundle (same identifier, same name), and it differs in
		// the flag and the authorities the bundle does not carry (a registration that requires binding names an
		// authority, by the constraint of the table): an import that compared only the identifier and the name
		// would leave the destination with a registration that does not bind tokens as the source's did.
		copySuper(t, src, dst, "platform_issuer")
		dashes := strings.Repeat("-", 5)
		dst.w.DB.SuperExecReplica(t, "flag", `UPDATE pandokos.platform_issuer SET require_certificate_binding = true,
			client_certificate_authorities = $1`, dashes+"BEGIN CERTIFICATE"+dashes+"\nAAAA\n"+dashes+"END CERTIFICATE"+dashes+"\n")
		_, err := dst.importFrom(t, dir, false)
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

// TestVerifyWritesALostReceipt is the recovery of a receipt that was not written (the import committed and the
// write of receipt.json failed): verify, at the destination, writes it again when the cell holds a tenant.move_in
// row of this manifest and the comparison passes, so that release is possible without SQL. It writes nothing at
// the source (no such row), nor when the copy differs from the bundle.
func TestVerifyWritesALostReceipt(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "lost-receipt")
	dir := moved(t, src, dst, tn)
	_, sum, err := tenantmove.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := tenantmove.ReadReceipt(dir)
	if err != nil {
		t.Fatal(err)
	}
	receipt := filepath.Join(dir, "receipt.json")
	if err := os.Remove(receipt); err != nil {
		t.Fatal(err)
	}
	lost := copyDir(t, dir) // for the case of a copy that differs, below
	verify := func(c *cell, name, bundle string) *tenantmove.VerifyReport {
		t.Helper()
		rep, err := tenantmove.Verify(context.Background(), tenantmove.VerifyOptions{Parts: moveParts(), Target: c.target(name, tenant.Pin{}), BundleDir: bundle, Version: "test"})
		if err != nil {
			t.Fatalf("verify: %v", err)
		}
		return rep
	}

	if _, err := src.releaseOf(t, dir, tn.Name); err == nil {
		t.Fatal("release without a receipt succeeded")
	}
	// At the source the copy equals the bundle, and no row says it was imported there: no receipt.
	if rep := verify(src, "source", dir); len(rep.Differences) != 0 || rep.ReceiptWritten {
		t.Errorf("verify at the source: %+v", rep)
	}
	if _, err := os.Stat(receipt); err == nil {
		t.Fatal("verify at the source wrote a receipt")
	}

	rep := verify(dst, "destination", dir)
	if len(rep.Differences) != 0 || !rep.ReceiptWritten {
		t.Fatalf("verify at the destination: %+v", rep)
	}
	got, err := tenantmove.ReadReceipt(dir)
	if err != nil {
		t.Fatalf("the receipt written again is not valid: %v", err)
	}
	if got.ManifestSHA256 != sum || got.Destination.CellName != "destination" || !got.Recreated ||
		got.AuditHead.Seq != kept.AuditHead.Seq || got.AuditHead.Hash != kept.AuditHead.Hash {
		t.Errorf("the receipt written again is %+v, the one lost was %+v", got, kept)
	}
	if st, err := os.Stat(receipt); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the receipt: %v, %v; want mode 0600", st, err)
	}
	if _, err := src.releaseOf(t, dir, tn.Name); err != nil {
		t.Fatalf("release with the receipt written again: %v", err)
	}

	// A copy that is not the bundle's: the comparison fails and no receipt is written.
	dst.w.DB.SuperExecReplica(t, "change a limit rule", `DELETE FROM pandokos.limit_rule WHERE tenant_id = $1::uuid`, tn.ID)
	if rep := verify(dst, "destination", lost); len(rep.Differences) == 0 || rep.ReceiptWritten {
		t.Errorf("verify of a changed copy: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(lost, "receipt.json")); err == nil {
		t.Error("a receipt was written for a copy that is not the bundle's")
	}
}

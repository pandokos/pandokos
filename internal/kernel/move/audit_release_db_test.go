//go:build legacytenantmove

// The test of a tenant-move that part C3 to C6 ports to an organization (the tag is never set until then).

package move_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/topology"
)

// TestAuditContinuity is T-1308: the moved chain verifies from its anchor at the destination; tenant.move_in is
// the row after the moved head, at head plus one, over the moved head; the three rows of the platform's logs
// (export, move in, move out) carry one digest, the manifest's; a head saved before the move still verifies.
func TestAuditContinuity(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "chain")
	_, headSrc := src.w.DB.VerifyAuditChain(t, "tenant:"+tn.ID)
	dir := moved(t, src, dst, tn)
	m, sum, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.AuditHead.Seq != headSrc.Seq || m.AuditHead.Hash != hex.EncodeToString(headSrc.Hash) {
		t.Errorf("the manifest's head %+v is not the source's (%d)", m.AuditHead, headSrc.Seq)
	}
	res, head := dst.w.DB.VerifyAuditChain(t, "tenant:"+tn.ID)
	if len(res.Breaks) != 0 || res.LinkUnverified {
		t.Errorf("the moved chain does not verify at the destination: %+v", res)
	}
	if head.Seq != headSrc.Seq+1 {
		t.Errorf("the head at the destination is %d, want the source's %d plus the move row", head.Seq, headSrc.Seq)
	}
	// The row is the next of the moved chain, over its head.
	var action, prev string
	if err := dst.w.DB.Super(t).QueryRow(context.Background(), `SELECT action, encode(prev_hash, 'hex') FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND seq = $2`,
		tn.ID, headSrc.Seq+1).Scan(&action, &prev); err != nil {
		t.Fatal(err)
	}
	if action != "tenant.move_in" || prev != m.AuditHead.Hash {
		t.Errorf("row %d is %s over %s, want tenant.move_in over the moved head %s", headSrc.Seq+1, action, prev, m.AuditHead.Hash)
	}
	// A head saved before the move: its row is in the destination's chain, with the same hash.
	var saved string
	if err := dst.w.DB.Super(t).QueryRow(context.Background(), `SELECT encode(hash, 'hex') FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND seq = $2`,
		tn.ID, headSrc.Seq).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if saved != m.AuditHead.Hash {
		t.Errorf("the row of the saved head has the hash %s at the destination, want %s", saved, m.AuditHead.Hash)
	}

	// Release at the source: the third row. The digest is the same in the three.
	src.release(t, dir, tn)
	digest := func(c *cell, action string) string {
		for _, r := range c.w.DB.PlatformAuditRows(t) {
			if r.Action == action {
				return r.Raw
			}
		}
		return ""
	}
	// The export row was written before the re-wrap and carries the digest of the manifest as exported, which the
	// manifest keeps as data_keys.source_sha256 (or the manifest's own digest when nothing was re-wrapped). The
	// rows of the two moves carry the digest of the manifest they read, and, as source_manifest_sha256, the
	// digest the export row carries: the two cells' logs are matched by it.
	exported := sum
	if m.DataKeys.SourceSHA256 != "" {
		exported = m.DataKeys.SourceSHA256
	}
	detail := func(c *cell, action string) map[string]any {
		var row struct {
			Detail map[string]any `json:"detail"`
		}
		raw := digest(c, action)
		if raw == "" {
			t.Errorf("the platform's log has no %s row", action)
			return nil
		}
		if err := json.Unmarshal([]byte(raw), &row); err != nil {
			t.Fatal(err)
		}
		return row.Detail
	}
	if got := detail(src, "tenant.export_for_move")["manifest_sha256"]; got != exported {
		t.Errorf("tenant.export_for_move carries the manifest digest %v, want %s", got, exported)
	}
	for _, r := range []struct {
		c      *cell
		action string
	}{{src, "tenant.move_out"}, {dst, "tenant.move_in"}} {
		d := detail(r.c, r.action)
		if d["manifest_sha256"] != sum {
			t.Errorf("%s carries the manifest digest %v, want %s", r.action, d["manifest_sha256"], sum)
		}
		if d["source_manifest_sha256"] != exported {
			t.Errorf("%s carries source_manifest_sha256 %v, want the digest of the export row, %s", r.action, d["source_manifest_sha256"], exported)
		}
	}
	// The row of the tenant's own log at the destination names it too.
	var inTenant string
	if err := dst.w.DB.Super(t).QueryRow(context.Background(), `SELECT detail->>'source_manifest_sha256' FROM pandokos.audit_event WHERE tenant_id = $1::uuid AND action = 'tenant.move_in'`, tn.ID).Scan(&inTenant); err != nil {
		t.Fatal(err)
	}
	if inTenant != exported {
		t.Errorf("the tenant's move_in row carries source_manifest_sha256 %q, want %s", inTenant, exported)
	}
	if res, _ := dst.w.DB.VerifyAuditChain(t, "platform"); len(res.Breaks) != 0 {
		t.Errorf("the platform's chain at the destination breaks: %+v", res.Breaks)
	}
}

// release releases the tenant at the cell, as the last step of a move.
func (c *cell) release(t *testing.T, dir string, tn *topology.Tenant) {
	t.Helper()
	if _, err := c.releaseOf(t, dir, tn.Name); err != nil {
		t.Fatalf("release: %v", err)
	}
}

// exportDestination exports the tenant at the destination cell after the move, to bring it back (the
// destination's tenant is suspended as the source's was).
func (c *cell) exportDestination(t *testing.T, dst *cell, tn *topology.Tenant) string {
	t.Helper()
	return dst.exportTo(t, tn)
}

// releaseOf runs release with the options.
func (c *cell) releaseOf(t *testing.T, dir, confirm string) (*move.ReleaseReport, error) {
	t.Helper()
	return move.Release(context.Background(), move.ReleaseOptions{Parts: moveParts(), Target: c.target("source", tenant.Pin{}), BundleDir: dir, Confirm: confirm})
}

// TestRelease is T-1309: release is refused without a receipt, with the receipt of another manifest, for a
// tenant that was resumed, for a record that changed since the export, and with a wrong name; the audit rows
// after the head are saved as the tail; after it no row of any table names the tenant, other tenants and the
// dependencies are untouched, and the tenant can be imported there again.
func TestRelease(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "released")
	bystander := src.w.DB.PopulatedTenant(t)
	// A platform event that names the tenant, made before the bystander's digests are taken: the stream's
	// counter is a table of the whole platform.
	if _, err := src.w.DB.Super(t).Exec(context.Background(), `SELECT pandokos.platform_outbox_append('io.pandokos.tenant.deletion_cancelled.v1', $1::uuid, $1::text, '{}'::jsonb)`, tn.ID); err != nil {
		t.Fatal(err)
	}
	dir := moved(t, src, dst, tn)
	otherBefore := src.w.DB.TableDigests(t, bystander)
	const ownRows = `SELECT (SELECT count(*) FROM pandokos.tenant WHERE id = $1::uuid)
		+ (SELECT count(*) FROM pandokos.local_account l JOIN pandokos.app_user u ON u.id = l.user_id WHERE u.tenant_id = $1::uuid)::int`
	bystanderRows := src.w.DB.Count(t, ownRows, bystander.String())

	refused := func(t *testing.T, what, bundle, confirm string) {
		t.Helper()
		before := src.w.DB.TableDigests(t, tn.UUID)
		_, err := src.releaseOf(t, bundle, confirm)
		if err == nil {
			t.Fatalf("%s: release succeeded", what)
		}
		if !reflect.DeepEqual(before, src.w.DB.TableDigests(t, tn.UUID)) {
			t.Errorf("%s: a refused release changed the source", what)
		}
	}
	t.Run("without a receipt", func(t *testing.T) {
		bare := copyDir(t, dir)
		if err := os.Remove(filepath.Join(bare, "receipt.json")); err != nil {
			t.Fatal(err)
		}
		refused(t, "no receipt", bare, tn.Name)
	})
	t.Run("with the receipt of another manifest", func(t *testing.T) {
		other := copyDir(t, dir)
		b, _ := os.ReadFile(filepath.Join(other, "receipt.json"))
		forged := strings.Replace(string(b), `"manifest_sha256": "`, `"manifest_sha256": "0`, 1)
		forged = strings.Replace(forged, `"manifest_sha256":"`, `"manifest_sha256":"0`, 1)
		if forged == string(b) {
			t.Fatal("the receipt has no manifest_sha256")
		}
		if err := os.WriteFile(filepath.Join(other, "receipt.json"), []byte(forged), 0o600); err != nil {
			t.Fatal(err)
		}
		refused(t, "another manifest's receipt", other, tn.Name)
	})
	t.Run("with a wrong name", func(t *testing.T) { refused(t, "a wrong name", dir, tn.Name+"x") })
	t.Run("a record changed since the export", func(t *testing.T) {
		src.w.DB.SeedUsageRecords(t, tn.UUID, 1)
		refused(t, "a usage record written after the export", dir, tn.Name)
		src.w.DB.SuperExecReplica(t, "undo", `DELETE FROM pandokos.usage_record WHERE tenant_id = $1::uuid AND id = (SELECT id FROM pandokos.usage_record WHERE tenant_id = $1::uuid ORDER BY recorded_at DESC LIMIT 1)`, tn.ID)
	})
	t.Run("a tenant that was resumed", func(t *testing.T) {
		src.w.DB.SuperExecReplica(t, "resume", `UPDATE pandokos.tenant SET state = 'active' WHERE id = $1::uuid`, tn.ID)
		refused(t, "a resumed tenant", dir, tn.Name)
		src.w.DB.SuperExecReplica(t, "suspend", `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, tn.ID)
	})

	// A platform event that names the tenant (the platform's log is pulled, and no cursor says that a consumer
	// has read it): release refuses, and says what to do; with the flag it removes the rows, which a foreign
	// key forces, and saves them in the bundle.
	t.Run("a platform event a consumer may not have read", func(t *testing.T) {
		_, err := src.releaseOf(t, dir, tn.Name)
		r := refusal(t, err)
		if got := joined(r); !strings.Contains(got, "platform event") || !strings.Contains(got, "--discard-platform-events") {
			t.Errorf("the refusal does not name the platform events and the flag: %s", got)
		}
		if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.platform_outbox_event WHERE tenant_id = $1::uuid`, tn.ID); n != 1 {
			t.Errorf("a refused release left %d platform events, want the 1 it found", n)
		}
		refused(t, "a platform event", dir, tn.Name)
	})

	// A refused credential of the suspended tenant still writes a row after the head.
	src.w.DB.SealedRow(t, tn.UUID, time.Now().UTC(), "auth.failure")
	rep, err := move.Release(context.Background(), move.ReleaseOptions{Parts: moveParts(), Target: src.target("source", tenant.Pin{}), BundleDir: dir,
		Confirm: tn.Name, DiscardPlatformEvents: true})
	if err != nil {
		t.Fatalf("release: %v", err)
	}
	if rep.PlatformEvents != 1 {
		t.Errorf("the release reports %d platform events removed, want 1", rep.PlatformEvents)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "tail", "platform_outbox_event.copy")); err != nil || !strings.Contains(string(b), "deletion_cancelled") {
		t.Errorf("the platform events were not saved before they were removed: %v", err)
	}
	if n := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.platform_outbox_event WHERE tenant_id = $1::uuid`, tn.ID); n != 0 {
		t.Errorf("%d platform events of the tenant remain", n)
	}
	if rep.TailRows != 1 {
		t.Errorf("the tail has %d rows, want the 1 written after the head", rep.TailRows)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "tail", "audit_event.copy")); err != nil || !strings.Contains(string(b), "auth.failure") {
		t.Errorf("the tail was not saved: %v", err)
	}
	for table, n := range tenantTables(t, src) {
		if table == "organization_outbox_event" {
			continue // the log of an organization keeps what it recorded
		}
		if c := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.`+table+` WHERE tenant_id = $1::uuid`, tn.ID); c != 0 {
			t.Errorf("%s still holds %d rows of the tenant", table, c)
		}
		_ = n
	}
	if c := src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.tenant WHERE id = $1::uuid`, tn.ID); c != 0 {
		t.Error("the tenant row remains")
	}
	// The digests of the tables without a tenant_id column are those of the whole table, which holds the
	// released tenant's rows too (and, for the platform's log, the row of the release): for those tables what
	// is compared is the bystander's own rows, through the tenant.
	after := src.w.DB.TableDigests(t, bystander)
	for _, table := range []string{"platform_audit_event", "platform_audit_chain", "tenant", "local_account", "user_session"} {
		delete(after, table)
		delete(otherBefore, table)
	}
	if !reflect.DeepEqual(otherBefore, after) {
		t.Error("release changed another tenant")
	}
	if n := src.w.DB.Count(t, ownRows, bystander.String()); n != bystanderRows || n == 0 {
		t.Errorf("the bystander's tenant and local accounts: %d rows, want the %d it had", n, bystanderRows)
	}
	if src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.provider`) == 0 || src.w.DB.Count(t, `SELECT count(*)::int FROM pandokos.model`) == 0 {
		t.Error("release removed dependencies")
	}
	// Moved, not deleted: it can come back.
	back := src.exportDestination(t, dst, tn)
	src.rewrapTo(t, dst, back)
	if _, err := src.importFrom(t, back, false); err != nil {
		t.Fatalf("importing the tenant again at the source: %v", err)
	}
	_ = dbtest.Need0019
}

// tenantTables are the tables of the schema that have a tenant_id column.
func tenantTables(t *testing.T, c *cell) map[string]bool {
	t.Helper()
	rows, err := c.w.DB.Super(t).Query(context.Background(), `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped
		WHERE n.nspname = 'pandokos' AND c.relkind IN ('r','p') AND NOT c.relispartition`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		out[n] = true
	}
	return out
}

// TestMoveNotifiesTheCaches is the notification of the processes of a cell: the import and the release each send
// the tenant's own notice and the one that drops the cached scopes of the token issuers and of the platform
// issuers (a source gateway keeps a released tenant's scope up to the principal lifetime otherwise, and a
// destination one does not know the imported tenant's issuers).
func TestMoveNotifiesTheCaches(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	tn := src.tenant(t, "notified")
	listen := func(c *cell) (got func() []string) {
		conn := c.w.DB.Super(t)
		if _, err := conn.Exec(context.Background(), "LISTEN pandokos_cache"); err != nil {
			t.Fatal(err)
		}
		return func() []string {
			var out []string
			for {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				n, err := conn.WaitForNotification(ctx)
				cancel()
				if err != nil {
					return out
				}
				out = append(out, n.Payload)
			}
		}
	}
	has := func(got []string, want string) bool {
		for _, g := range got {
			if g == want {
				return true
			}
		}
		return false
	}
	atDst, atSrc := listen(dst), listen(src)
	dir := moved(t, src, dst, tn)
	if got := atDst(); !has(got, "tenant:"+tn.ID) || !has(got, "issuers") {
		t.Errorf("the import notified %v, want the tenant and issuers", got)
	}
	atSrc() // what the export and the rewrap sent, if anything
	src.release(t, dir, tn)
	if got := atSrc(); !has(got, "tenant:"+tn.ID) || !has(got, "issuers") {
		t.Errorf("the release notified %v, want the tenant and issuers", got)
	}
}

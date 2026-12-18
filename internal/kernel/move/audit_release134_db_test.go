package move_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/move"
)

// TestOrganizationAuditContinuity is T-1308 for an organization: each moved chain continues at the destination (the
// move row is the next, over the moved head, and a head saved before the move is still a row of the chain); the rows of
// the platform's logs (export, move in, move out) carry the manifest's digests, and the move rows of the chains the
// digest the export row carries.
func TestOrganizationAuditContinuity(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "chain-a", "chain-b")
	dst.w.DB.CompleteUpgrade(t)
	dir := movedOrganization(t, src, dst, org)
	m, sum, err := move.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}

	next := func(c *cell, table, column, id string, seq int64) (action, prev, detail string) {
		t.Helper()
		if err := c.w.DB.Super(t).QueryRow(context.Background(), `SELECT action, encode(prev_hash, 'hex'), detail->>'source_manifest_sha256' FROM pandokos.`+table+` WHERE `+column+` = $1::uuid AND seq = $2`,
			id, seq).Scan(&action, &prev, &detail); err != nil {
			t.Fatal(err)
		}
		return action, prev, detail
	}
	saved := func(c *cell, table, column, id string, seq int64) (hash string) {
		t.Helper()
		if err := c.w.DB.Super(t).QueryRow(context.Background(), `SELECT encode(hash, 'hex') FROM pandokos.`+table+` WHERE `+column+` = $1::uuid AND seq = $2`, id, seq).Scan(&hash); err != nil {
			t.Fatal(err)
		}
		return hash
	}
	exported := sum
	if m.Keys.SourceSHA256 != "" {
		exported = m.Keys.SourceSHA256
	}

	head := m.Organization.AuditHead
	if action, prev, source := next(dst, "organization_audit_event", "organization_id", org.ID.String(), head.Seq+1); action != "organization.move_in" || prev != head.Hash || source != exported {
		t.Errorf("the organization's row %d is %s over %s with the source digest %q, want organization.move_in over the moved head %s and %s", head.Seq+1, action, prev, source, head.Hash, exported)
	}
	if got := saved(dst, "organization_audit_event", "organization_id", org.ID.String(), head.Seq); got != head.Hash {
		t.Errorf("the row of the organization's saved head has the hash %s at the destination, want %s", got, head.Hash)
	}
	if n := dst.chainBreaks(t, org.ID); n != 0 {
		t.Errorf("the organization's chain has %d breaks at the destination", n)
	}
	for _, tf := range m.Tenants {
		res, h := dst.w.DB.VerifyAuditChain(t, "tenant:"+tf.TenantID)
		if len(res.Breaks) != 0 || res.LinkUnverified {
			t.Errorf("the chain of tenant %s does not verify at the destination: %+v", tf.TenantName, res)
		}
		if h.Seq != tf.AuditHead.Seq+1 {
			t.Errorf("tenant %s: the head at the destination is %d, want the source's %d plus the move row", tf.TenantName, h.Seq, tf.AuditHead.Seq)
		}
		if action, prev, source := next(dst, "audit_event", "tenant_id", tf.TenantID, tf.AuditHead.Seq+1); action != "tenant.move_in" || prev != tf.AuditHead.Hash || source != exported {
			t.Errorf("tenant %s: row %d is %s over %s with the source digest %q, want tenant.move_in over %s and %s", tf.TenantName, tf.AuditHead.Seq+1, action, prev, source, tf.AuditHead.Hash, exported)
		}
	}

	if _, err := src.releaseOrganization(t, dir, org.Name, true); err != nil {
		t.Fatalf("release: %v", err)
	}
	detail := func(c *cell, action string) map[string]any {
		t.Helper()
		for _, r := range c.w.DB.PlatformAuditRows(t) {
			if r.Action != action {
				continue
			}
			var row struct {
				Detail map[string]any `json:"detail"`
			}
			if err := json.Unmarshal([]byte(r.Raw), &row); err != nil {
				t.Fatal(err)
			}
			return row.Detail
		}
		t.Errorf("the platform's log has no %s row", action)
		return nil
	}
	if got := detail(src, "organization.export_for_move")["manifest_sha256"]; got != exported {
		t.Errorf("organization.export_for_move carries the manifest digest %v, want %s", got, exported)
	}
	for _, r := range []struct {
		c      *cell
		action string
	}{{src, "organization.move_out"}, {dst, "organization.move_in"}} {
		d := detail(r.c, r.action)
		if d["manifest_sha256"] != sum {
			t.Errorf("%s carries the manifest digest %v, want %s", r.action, d["manifest_sha256"], sum)
		}
		if d["source_manifest_sha256"] != exported {
			t.Errorf("%s carries source_manifest_sha256 %v, want the digest of the export row, %s", r.action, d["source_manifest_sha256"], exported)
		}
	}
	if res, _ := dst.w.DB.VerifyAuditChain(t, "platform"); len(res.Breaks) != 0 {
		t.Errorf("the platform's chain at the destination breaks: %+v", res.Breaks)
	}
}

// TestOrganizationMoveNotifiesTheCaches is the notification of the processes of a cell: the import and the release each
// send the organization's notice, each tenant's, and the one that drops the cached scopes of the token issuers and of the
// platform issuers (a source gateway keeps a released organization's scope up to the principal lifetime otherwise, and a
// destination one does not know the imported issuers).
func TestOrganizationMoveNotifiesTheCaches(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	org := src.organization(t, "notified-a", "notified-b")
	dst.w.DB.CompleteUpgrade(t)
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
	want := []string{"organization:" + org.ID.String(), "issuers"}
	for _, tn := range org.Tenants {
		want = append(want, "tenant:"+tn.ID)
	}
	atDst, atSrc := listen(dst), listen(src)
	dir := movedOrganization(t, src, dst, org)
	got := atDst()
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("the import notified %v, want %s among them", got, w)
		}
	}
	atSrc() // what the export and the rewrap sent, if anything
	if _, err := src.releaseOrganization(t, dir, org.Name, true); err != nil {
		t.Fatalf("release: %v", err)
	}
	got = atSrc()
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("the release notified %v, want %s among them", got, w)
		}
	}
}

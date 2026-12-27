package move_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/internal/kernel/move"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// A release holds the rows of the tenants from before its comparison until it ends: whoever writes a record of a tenant
// meanwhile waits and gets an error, so a row that was accepted is in the bundle, in its tail or in a cell.
func TestReleaseHoldsTheTenants(t *testing.T) {
	src, dst := newCell(t), newCell(t)
	dst.w.DB.CompleteUpgrade(t)
	org := src.organization(t, "held")
	tn := org.Tenants[0]
	dir := movedOrganization(t, src, dst, org)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// The release stops at its first DELETE, after the comparison: another session holds a row that it removes early.
	hold, err := src.w.DB.Super(t).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	var held int
	if err := hold.QueryRow(ctx, `WITH l AS (SELECT 1 FROM pandokos.usage_rollup_state WHERE tenant_id = $1::uuid FOR UPDATE) SELECT count(*)::int FROM l`, tn.ID).Scan(&held); err != nil || held != 1 {
		t.Fatalf("%d rows held: %v", held, err)
	}
	monitor := src.w.DB.Super(t)
	waits := func(what, query string) {
		t.Helper()
		for ctx.Err() == nil {
			var n int
			if err := monitor.QueryRow(ctx, `SELECT count(*)::int FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE $1`, query).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s does not wait", what)
	}
	released := make(chan error, 1)
	go func() {
		_, err := move.Release(ctx, move.ReleaseOptions{Parts: moveParts(), Target: src.target("source", tenant.Pin{}), BundleDir: dir, ReceiptSHA256: receiptDigest(t, dir), Confirm: org.Name, DiscardPlatformEvents: true})
		released <- err
	}()
	waits("the release", "DELETE%")

	writers := map[string]string{
		"a usage record": `INSERT INTO pandokos.usage_record SELECT r.* FROM (SELECT to_jsonb(x) AS row FROM pandokos.usage_record x WHERE tenant_id = $1::uuid LIMIT 1) u,
			jsonb_populate_record(NULL::pandokos.usage_record, u.row || jsonb_build_object('id', gen_random_uuid())) r`,
		"an audit row": `INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_name, action, resource_type, resource_id, outcome)
			VALUES ($1::uuid, 'platform', 'late', 'late.row', 'test', '', 'success')`,
	}
	type result struct {
		what string
		err  error
	}
	wrote := make(chan result, len(writers))
	for what, sql := range writers {
		conn := src.w.DB.Super(t)
		go func() {
			err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, sql, tn.ID)
				if err == nil && tag.RowsAffected() != 1 {
					t.Errorf("%s: %d rows written", what, tag.RowsAffected())
				}
				return err
			})
			wrote <- result{what, err}
		}()
	}
	// Each writer either waits for the release or, without the locks, commits at once.
	deadline := time.After(3 * time.Second)
	var results []result
collect:
	for len(results) < len(writers) {
		select {
		case r := <-wrote:
			results = append(results, r)
		case <-deadline:
			break collect
		}
	}
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-released; err != nil {
		t.Fatalf("release: %v", err)
	}
	for len(results) < len(writers) {
		results = append(results, <-wrote)
	}
	for _, r := range results {
		var refused *pgconn.PgError
		if r.err == nil {
			t.Errorf("%s was accepted while the release ran", r.what)
		} else if !errors.As(r.err, &refused) || (refused.Code != "23503" && refused.Code != "23502") {
			// The tenant is gone, or the head of its audit chain, which gives the row its number.
			t.Errorf("%s: %v, want the refusal of a row whose tenant is gone", r.what, r.err)
		}
	}
}

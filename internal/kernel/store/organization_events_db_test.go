package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

type logged struct {
	Type, Subject, Tenant string
	Seq                   *int64
}

// logOf is the event log of an organization in the order recorded, read as the owner.
func logOf(t *testing.T, d *dbtest.Database, org organization.ID) []logged {
	t.Helper()
	rows, err := d.Super(t).Query(ctx(t), `SELECT type, subject, COALESCE(tenant_id::text, ''), seq FROM pandokos.organization_outbox_event
		WHERE organization_id = $1::uuid ORDER BY recorded_at, id`, org.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []logged
	for rows.Next() {
		var e logged
		if err := rows.Scan(&e.Type, &e.Subject, &e.Tenant, &e.Seq); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func typesOf(es []logged) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Type)
	}
	return out
}

const eventPrefix = "io.pandokos.organization."

func sameTypes(t *testing.T, what string, got []logged, want ...string) {
	t.Helper()
	have := typesOf(got)
	if len(have) != len(want) {
		t.Errorf("%s: %v, want %v", what, have, want)
		return
	}
	for i := range want {
		if have[i] != eventPrefix+want[i] {
			t.Errorf("%s: %v, want %v", what, have, want)
			return
		}
	}
}

// T-1541 is the lifecycle events of an organization: created, suspended and reactivated by the platform, by the
// organization and by a statement of a binary of v0.4.1, deletion requested, cancelled and completed; none for a tenant
// without an organization; and organization_tenant_event refuses a call that no trigger makes.
func TestOrganizationLifecycleEvents(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	d := e.d
	org := dbtest.NewOrganization(t, d)
	tn := e.createTenant(org, "life")

	sameTypes(t, "after creation", logOf(t, d, org), "tenant_created.v1")
	first := logOf(t, d, org)[0]
	if first.Subject != tn.String() || first.Tenant != tn.String() {
		t.Errorf("the creation names %q and %q, want the tenant %s", first.Subject, first.Tenant, tn)
	}
	var data string
	d.SuperQueryRow(t, `SELECT data::text FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid`, &data, org.String())
	if want := `{"name": "life", "tenant_id": "` + tn.String() + `"}`; data != want {
		t.Errorf("data %s, want %s", data, want)
	}

	setByPlatform := func(state string) {
		t.Helper()
		err := e.inPlatform(e.admin, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			_, err := tx.Exec(c, `UPDATE pandokos.tenant SET state = $2 WHERE id = $1::uuid`, tn.String(), state)
			return err
		})
		if err != nil {
			t.Fatalf("the platform sets %s: %v", state, err)
		}
	}
	setByOrganization := func(state string) {
		t.Helper()
		err := e.inOrg(e.admin, org, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			_, err := tx.Exec(c, `SELECT pandokos.organization_tenant_set_state($1::uuid, $2)`, tn.String(), state)
			return err
		})
		if err != nil {
			t.Fatalf("the organization sets %s: %v", state, err)
		}
	}
	setByPlatform("suspended")
	setByPlatform("active")
	setByOrganization("suspended")
	setByOrganization("active")
	mustExec(t, d, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, tn.String())
	// The statement a binary of v0.4.1 runs: the owner of the tables changes the state without any function of v0.5.
	mustExec(t, d, `UPDATE pandokos.tenant SET state = 'active' WHERE id = $1::uuid`, tn.String())
	sameTypes(t, "suspensions and reactivations", logOf(t, d, org)[1:], "tenant_suspended.v1", "tenant_reactivated.v1", "tenant_suspended.v1", "tenant_reactivated.v1", "tenant_suspended.v1", "tenant_reactivated.v1")

	d.RequestDeletion(t, tn, time.Now().Add(time.Hour))
	mustExec(t, d, `DELETE FROM pandokos.tenant_deletion WHERE tenant_id = $1::uuid`, tn.String())
	d.RequestDeletion(t, tn, time.Now().Add(-time.Minute))
	d.CompleteDeletion(t, tn)
	all := logOf(t, d, org)
	var tail []logged
	for _, ev := range all[7:] {
		if ev.Type != eventPrefix+"tenant_suspended.v1" && ev.Type != eventPrefix+"tenant_reactivated.v1" {
			tail = append(tail, ev)
		}
	}
	sameTypes(t, "deletion", tail, "tenant_deletion_requested.v1", "tenant_deletion_cancelled.v1", "tenant_deletion_requested.v1", "tenant_deleted.v1")
	for _, ev := range tail {
		if ev.Subject != tn.String() {
			t.Errorf("%s names %q", ev.Type, ev.Subject)
		}
	}
	var requested string
	d.SuperQueryRow(t, `SELECT data::text FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid AND type = $2 ORDER BY recorded_at LIMIT 1`, &requested,
		org.String(), eventPrefix+"tenant_deletion_requested.v1")
	for _, key := range []string{`"requested_at"`, `"not_before"`, `"tenant_id"`} {
		if !contains(requested, key) {
			t.Errorf("tenant_deletion_requested lacks %s: %s", key, requested)
		}
	}

	t.Run("a tenant without an organization writes no event", func(t *testing.T) {
		before := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_outbox_event`)
		lone := d.SeedTenantBare(t, "no-organization")
		mustExec(t, d, `UPDATE pandokos.tenant SET state = 'suspended' WHERE id = $1::uuid`, lone.String())
		mustExec(t, d, `UPDATE pandokos.tenant SET state = 'active' WHERE id = $1::uuid`, lone.String())
		if after := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_outbox_event`); after != before {
			t.Errorf("%d events written for a tenant without an organization", after-before)
		}
	})
	t.Run("organization_tenant_event refuses a direct call", func(t *testing.T) {
		for _, db := range []*store.DB{e.admin, e.worker} {
			err := db.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
				_, err := tx.Exec(c, `SELECT pandokos.organization_tenant_event($1::uuid, 'suspended', 'x', '')`, tn.String())
				return err
			})
			wantDBError(t, "direct call as "+string(db.Role()), err, "42501", "")
		}
	})
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func appendEvent(t *testing.T, tx pgx.Tx, org organization.ID, subject string) {
	t.Helper()
	if _, err := tx.Exec(ctx(t), `SELECT pandokos.organization_outbox_append($1::uuid, 'io.pandokos.organization.limit_exhausted.v1', NULL, $2, NULL, '', '{}'::jsonb)`,
		org.String(), subject); err != nil {
		t.Fatal(err)
	}
}

// T-1542 is the sequencer: events are numbered in the order they were recorded; two writers in open transactions do not
// wait for each other; a row committed after a call gets a higher number; a reader after a call misses none; a second
// call numbers nothing; and it needs the session of an organization.
func TestOrganizationEventSequencer(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	d := e.d
	org := dbtest.NewOrganization(t, d)
	sequence := func() (int64, error) {
		var last int64
		err := e.inOrg(e.worker, org, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			return tx.QueryRow(c, `SELECT pandokos.organization_outbox_sequence()`).Scan(&last)
		})
		return last, err
	}
	seqs := func() []string {
		var out []string
		rows, err := d.Super(t).Query(ctx(t), `SELECT subject || ':' || COALESCE(seq::text, 'NULL') FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid ORDER BY recorded_at, id`, org.String())
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	for _, s := range []string{"one", "two", "three"} {
		mustExec(t, d, `SELECT pandokos.organization_outbox_append($1::uuid, 'io.pandokos.organization.limit_exhausted.v1', NULL, $2, NULL, '', '{}'::jsonb)`, org.String(), s)
	}
	if last, err := sequence(); err != nil || last != 3 {
		t.Fatalf("the first call: %d %v, want 3", last, err)
	}
	if got := seqs(); len(got) != 3 || got[0] != "one:1" || got[1] != "two:2" || got[2] != "three:3" {
		t.Errorf("numbers: %v, want the order of recording", got)
	}
	if last, err := sequence(); err != nil || last != 3 {
		t.Errorf("a second call: %d %v, want 3 and nothing renumbered", last, err)
	}

	t.Run("writers do not wait for each other, and a row committed later is numbered later", func(t *testing.T) {
		c1, c2 := d.Connect(t, "owner"), d.Connect(t, "owner")
		tx1, err := c1.Begin(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx1.Rollback(ctx(t)) }()
		tx2, err := c2.Begin(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx2.Rollback(ctx(t)) }()
		appendEvent(t, tx1, org, "slow")
		time.Sleep(10 * time.Millisecond)
		done := make(chan struct{})
		go func() {
			appendEvent(t, tx2, org, "fast")
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("a writer waits for another writer that has not committed")
		}
		if err := tx2.Commit(ctx(t)); err != nil {
			t.Fatal(err)
		}
		if last, err := sequence(); err != nil || last != 4 {
			t.Fatalf("a call while the older writer is open: %d %v, want 4 (only the committed row)", last, err)
		}
		if err := tx1.Commit(ctx(t)); err != nil {
			t.Fatal(err)
		}
		if last, err := sequence(); err != nil || last != 5 {
			t.Fatalf("a call after the older writer committed: %d %v, want 5", last, err)
		}
		got := seqs()
		if got[3] != "slow:5" || got[4] != "fast:4" && got[3] != "fast:4" {
			t.Errorf("numbers after the two writers: %v, want the row committed later to have the higher number", got)
		}
		// A reader that asks for the rows after number 3 after the call misses none of them.
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid AND seq > 3`, org.String()); n != 2 {
			t.Errorf("%d rows after number 3, want 2", n)
		}
	})
	t.Run("it needs the session of an organization", func(t *testing.T) {
		for _, run := range []func(fn func(c context.Context, tx store.Tx) error) error{
			func(fn func(c context.Context, tx store.Tx) error) error { return e.admin.Platform(ctx(t), fn) },
			func(fn func(c context.Context, tx store.Tx) error) error {
				return e.admin.WithTenant(ctx(t), d.SeedTenant(t, "sequencer-tenant"), fn)
			},
		} {
			err := run(func(c context.Context, tx store.Tx) error {
				var n int64
				return tx.QueryRow(c, `SELECT pandokos.organization_outbox_sequence()`).Scan(&n)
			})
			wantDBError(t, "sequencer outside an organization session", err, "42501", "")
		}
	})
}

// T-1543 is the append-only log: no runtime role changes or removes a row, with or without the retention setting; the
// owner cannot renumber; retention removes; TRUNCATE is refused.
func TestOrganizationEventLogIsAppendOnly(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	d := e.d
	org := dbtest.NewOrganization(t, d)
	for _, s := range []string{"a", "b"} {
		mustExec(t, d, `SELECT pandokos.organization_outbox_append($1::uuid, 'io.pandokos.organization.limit_exhausted.v1', NULL, $2, NULL, '', '{}'::jsonb)`, org.String(), s)
	}
	if err := e.inOrg(e.worker, org, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		var n int64
		return tx.QueryRow(c, `SELECT pandokos.organization_outbox_sequence()`).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`UPDATE pandokos.organization_outbox_event SET subject = 'x'`,
		`UPDATE pandokos.organization_outbox_event SET seq = seq + 10`,
		`DELETE FROM pandokos.organization_outbox_event`,
		`INSERT INTO pandokos.organization_outbox_event (organization_id, type, data) VALUES ('` + org.String() + `', 'io.pandokos.organization.limit_exhausted.v1', '{}')`,
		`TRUNCATE pandokos.organization_outbox_event`,
		`UPDATE pandokos.organization_outbox_stream SET last_seq = 0`,
	}
	for _, role := range []store.Role{store.RoleAdmin, store.RoleWorker} {
		for _, retention := range []bool{false, true} {
			for _, sql := range statements {
				err := d.Open(t, role).WithOrganization(ctx(t), org, func(c context.Context, tx store.Tx) error {
					if retention {
						if _, err := tx.Exec(c, `SELECT pg_catalog.set_config('pandokos.retention', 'on', true)`); err != nil {
							return err
						}
					}
					_, err := tx.Exec(c, sql)
					return err
				})
				if err == nil || pgErr(err) == nil || (pgErr(err).Code != "42501" && pgErr(err).Code != "23001") {
					t.Errorf("%s as %s with retention %v: %v, want it refused", sql, role, retention, err)
				}
			}
		}
	}
	if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid AND subject IN ('a', 'b') AND seq IN (1, 2)`, org.String()); n != 2 {
		t.Fatalf("the log changed: %d rows intact", n)
	}

	t.Run("the owner cannot renumber or rewrite", func(t *testing.T) {
		for _, sql := range []string{
			`UPDATE pandokos.organization_outbox_event SET seq = seq + 10`,
			`UPDATE pandokos.organization_outbox_event SET seq = NULL`,
			`UPDATE pandokos.organization_outbox_event SET subject = 'x'`,
			`DELETE FROM pandokos.organization_outbox_event`,
			`TRUNCATE pandokos.organization_outbox_event`,
		} {
			_, err := d.Super(t).Exec(ctx(t), sql)
			if code := "42501"; strings.HasPrefix(sql, "TRUNCATE") {
				wantDBError(t, sql, err, "23001", "")
			} else {
				wantDBError(t, sql, err, code, "")
			}
		}
	})
	t.Run("retention removes what it should and only that", func(t *testing.T) {
		d.SuperExecReplica(t, "age the first event", `UPDATE pandokos.organization_outbox_event SET recorded_at = now() - interval '40 days' WHERE organization_id = $1::uuid AND subject = 'a'`, org.String())
		var removed int64
		err := e.inPlatform(e.worker, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			return tx.QueryRow(c, `SELECT pandokos.organization_outbox_retention(now() - interval '30 days')`).Scan(&removed)
		})
		if err != nil || removed != 1 {
			t.Fatalf("retention: %d %v, want 1", removed, err)
		}
		if n := d.Count(t, `SELECT count(*)::int FROM pandokos.organization_outbox_event WHERE organization_id = $1::uuid AND subject = 'b'`, org.String()); n != 1 {
			t.Errorf("retention removed a recent event")
		}
		err = e.inPlatform(e.worker, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			return tx.QueryRow(c, `SELECT pandokos.organization_outbox_retention(now() + interval '1 day')`).Scan(&removed)
		})
		wantDBError(t, "retention in the future", err, "23514", "")
		err = e.inPlatform(e.admin, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			return tx.QueryRow(c, `SELECT pandokos.organization_outbox_retention(now() - interval '1 day')`).Scan(&removed)
		})
		wantDBError(t, "retention as the admin role", err, "42501", "")
	})
}

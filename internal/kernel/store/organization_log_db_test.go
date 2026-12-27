package store_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/auditchain"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// orgChain reads the log of an organization as the owner, oldest first, and its head.
func orgChain(t *testing.T, super *pgx.Conn, org organization.ID) ([]auditchain.Row, auditchain.Head) {
	t.Helper()
	rows, err := super.Query(ctx(t), `SELECT seq, id::text, occurred_at, actor_type, actor_id, actor_name, key_id, action, resource_type, resource_id, outcome,
		request_id, reason, '', detail::text, prev_hash, hash FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid ORDER BY seq`, org.String())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditchain.Row
	for rows.Next() {
		r := auditchain.Row{Scope: "organization:" + org.String()}
		var detail string
		if err := rows.Scan(&r.Seq, &r.ID, &r.OccurredAt, &r.ActorType, &r.ActorID, &r.ActorName, &r.KeyID, &r.Action, &r.ResourceType, &r.ResourceID,
			&r.Outcome, &r.RequestID, &r.Reason, &r.SupportActionID, &detail, &r.PrevHash, &r.Hash); err != nil {
			t.Fatal(err)
		}
		r.Detail = []byte(detail)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var head auditchain.Head
	err = super.QueryRow(ctx(t), `SELECT seq, hash, anchor_seq, anchor_hash FROM pandokos.organization_audit_chain WHERE organization_id = $1::uuid`, org.String()).Scan(&head.Seq, &head.Hash, &head.AnchorSeq, &head.AnchorHash)
	if errors.Is(err, pgx.ErrNoRows) {
		head = auditchain.Head{Hash: make([]byte, 32), AnchorSeq: 1, AnchorHash: make([]byte, 32)}
	} else if err != nil {
		t.Fatal(err)
	}
	return out, head
}

// verifyChain runs the offline verifier over rows under the scope they name, with the head.
func verifyChain(rows []auditchain.Row, head auditchain.Head) auditchain.Result {
	return auditchain.Verify(func(yield func(auditchain.Row, error) bool) {
		for _, r := range rows {
			if !yield(r, nil) {
				return
			}
		}
	}, &head, nil)
}

// insertOrgEvent writes one row of the log of org in the scope that the role has for it.
func (e *orgEnv) insertOrgEvent(org organization.ID, action string) error {
	return e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		return q.InsertOrganizationAuditEvent(c, queries.InsertOrganizationAuditEventParams{
			OrganizationID: org.String(), ActorType: "service_account", ActorName: "test", KeyID: "o", Action: action,
			ResourceType: "organization", ResourceID: org.String(), Outcome: "success", Detail: "{}"})
	})
}

// TestOrganizationErasureAndWriters is the erasure of an organization next to others that write in it: it never waits for
// the head of the organization's log, whose holder may be waiting for the organization (a deadlock, issue 199), and
// comes back later; it does wait for an account that is being added, which it would otherwise leave behind.
func TestOrganizationErasureAndWriters(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org := dbtest.NewOrganization(t, e.d)
	e.d.SeedOrganizationKey(t, org)
	if err := e.insertOrgEvent(org, "test.first"); err != nil {
		t.Fatal(err)
	}
	if err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.SetOrganizationState(c, queries.SetOrganizationStateParams{Organization: org.String(), ToState: "deleting"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	erase := func() (out string, err error) {
		err = e.inPlatform(e.worker, func(c context.Context, tx store.Tx, q *queries.Queries) error {
			if _, err := tx.Exec(c, `SET LOCAL lock_timeout = '1s'`); err != nil {
				return err
			}
			out, err = q.EraseOrganization(c, org.String())
			return err
		})
		return out, err
	}
	accounts := func() int {
		return e.d.Count(t, "SELECT count(*)::int FROM pandokos.organization_service_account WHERE organization_id = '"+org.String()+"'")
	}

	before := accounts()
	if before == 0 {
		t.Fatal("no account to erase")
	}

	// A writer of the log between the lock of the head and its foreign key.
	writer, err := e.d.Super(t).Begin(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(ctx(t), `SELECT 1 FROM pandokos.organization_audit_chain WHERE organization_id = $1::uuid FOR UPDATE`, org.String()); err != nil {
		t.Fatal(err)
	}
	if got, err := erase(); err != nil || got != "pending" {
		t.Errorf("erase while the log is written: %q, %v, want pending", got, err)
	}
	if n := accounts(); n != before {
		t.Errorf("a pending erasure left %d accounts of %d", n, before)
	}
	if err := writer.Rollback(ctx(t)); err != nil {
		t.Fatal(err)
	}

	// An account that is being added: only its foreign key to the organization makes the erasure wait.
	adder, err := e.d.Super(t).Begin(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adder.Exec(ctx(t), `INSERT INTO pandokos.organization_service_account (organization_id, name, description, roles)
		VALUES ($1::uuid, 'late', '', '{organization-auditor}')`, org.String()); err != nil {
		t.Fatal(err)
	}
	_, err = erase()
	wantDBError(t, "erase while an account is added", err, "55P03", "")
	if err := adder.Commit(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if got, err := erase(); err != nil || got != "erased" {
		t.Errorf("erase: %q, %v, want erased", got, err)
	}
	if n := accounts(); n != 0 {
		t.Errorf("an erased organization has %d accounts", n)
	}
}

// TestOrganizationErasure is T-1415: an organization is deleted only when every tenant is being deleted, the
// worker's erase answers pending until the last tenant is deleted, then destroys every key version, deletes the
// keys and writes the completion in both logs; a second call changes nothing.
func TestOrganizationErasure(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	org := dbtest.NewOrganization(t, e.d)
	one, two := e.createTenant(org, "erase-one"), e.createTenant(org, "erase-two")
	e.d.SeedOrganizationKEK(t, org)
	e.d.SeedOrganizationKey(t, org)
	e.d.SeedOrganizationKey(t, org, "organization-auditor")

	setState := func(to string) error {
		return e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			_, err := q.SetOrganizationState(c, queries.SetOrganizationStateParams{Organization: org.String(), ToState: to})
			return err
		})
	}
	erase := func() string {
		var out string
		if err := e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			out, err = q.EraseOrganization(c, org.String())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	wantDBError(t, "deleting with live tenants", setState("deleting"), statePrerequisite, "organization_has_tenants")
	if got := erase(); got != "active" {
		t.Errorf("erase of an active organization answered %q, want its state", got)
	}
	e.d.BeginDeletion(t, one)
	wantDBError(t, "deleting with one live tenant", setState("deleting"), statePrerequisite, "organization_has_tenants")
	e.d.BeginDeletion(t, two)
	if err := setState("deleting"); err != nil {
		t.Fatalf("deleting with every tenant being deleted: %v", err)
	}
	if got := erase(); got != "pending" {
		t.Errorf("erase with tenants being deleted answered %q, want pending", got)
	}
	e.d.CompleteDeletion(t, one)
	if got := erase(); got != "pending" {
		t.Errorf("erase with one tenant left answered %q, want pending", got)
	}
	e.d.CompleteDeletion(t, two)
	if got := erase(); got != "erased" {
		t.Fatalf("erase answered %q, want erased", got)
	}
	var state string
	var live, nulled, keys int
	if err := super.QueryRow(ctx(t), `SELECT (SELECT state FROM pandokos.organization WHERE id = $1::uuid),
		(SELECT count(*) FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND state <> 'retired'),
		(SELECT count(*) FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND state = 'retired' AND wrapped_key IS NULL AND kek_version IS NULL AND retired_at IS NOT NULL),
		(SELECT count(*) FROM pandokos.organization_key WHERE organization_id = $1::uuid)`, org.String()).Scan(&state, &live, &nulled, &keys); err != nil {
		t.Fatal(err)
	}
	if state != "deleted" || live != 0 || nulled != 1 || keys != 0 {
		t.Errorf("state %s, %d key versions alive, %d destroyed, %d keys, want deleted, 0, 1, 0", state, live, nulled, keys)
	}
	count := func() (orgLog, platformLog int) {
		if err := super.QueryRow(ctx(t), `SELECT (SELECT count(*) FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = 'organization.delete_complete'),
			(SELECT count(*) FROM pandokos.platform_audit_event WHERE action = 'organization.delete_complete' AND resource_id = $1::uuid::text)`, org.String()).Scan(&orgLog, &platformLog); err != nil {
			t.Fatal(err)
		}
		return
	}
	if o, p := count(); o != 1 || p != 1 {
		t.Errorf("the completion is in the organization's log %d times and in the platform's %d, want once each", o, p)
	}
	if got := erase(); got != "deleted" {
		t.Errorf("a second erase answered %q, want deleted", got)
	}
	if o, p := count(); o != 1 || p != 1 {
		t.Errorf("a second erase wrote again: %d and %d", o, p)
	}
	var detail string
	if err := super.QueryRow(ctx(t), `SELECT detail::text FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = 'organization.delete_complete'`, org.String()).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"keys_removed": 2`, `"key_versions_destroyed": 1`, `"kek_versions": ["`} {
		if !bytes.Contains([]byte(detail), []byte(want)) {
			t.Errorf("the completion row %s lacks %s", detail, want)
		}
	}
}

// TestOrganizationAuditChain is T-1416: the database seals the log of an organization (the sealed fields cannot
// be supplied), numbers it without a gap under concurrency, a row checked under the scope of another organization
// fails, and an update, a delete and a truncate are refused.
func TestOrganizationAuditChain(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	orgA, orgB := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)

	t.Run("the sealed fields cannot be supplied", func(t *testing.T) {
		for _, col := range []string{"seq", "hash", "prev_hash", "id", "occurred_at"} {
			val := map[string]string{"seq": "99", "hash": "sha256('x')", "prev_hash": "sha256('x')", "id": "pandokos.uuid_v7()", "occurred_at": "now()"}[col]
			err := e.inOrg(e.admin, orgA, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
				_, err := tx.Exec(c, fmt.Sprintf(`INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, action, resource_type, outcome, %s)
					VALUES ($1::uuid, 'platform', 'test.supplied', 'test', 'success', %s)`, col, val), orgA.String())
				return err
			})
			wantDBError(t, "supplying "+col, err, stateInsufficientPrivilege, "")
		}
		// Even the owner, who may write the columns, gets the database's values.
		owner := e.d.Connect(t, "owner")
		var seq int64
		var occurred time.Time
		if err := owner.QueryRow(ctx(t), `INSERT INTO pandokos.organization_audit_event (organization_id, actor_type, action, resource_type, outcome, seq, occurred_at, prev_hash, hash)
			VALUES ($1::uuid, 'platform', 'test.supplied', 'test', 'success', 99, '2001-01-01', sha256('x'), sha256('y')) RETURNING seq, occurred_at`, orgA.String()).Scan(&seq, &occurred); err != nil {
			t.Fatal(err)
		}
		if seq != 1 || time.Since(occurred) > time.Minute {
			t.Errorf("the owner supplied the seal: seq %d, time %v", seq, occurred)
		}
	})

	t.Run("gapless under concurrency", func(t *testing.T) {
		const writers, each = 8, 6
		var wg sync.WaitGroup
		errs := make(chan error, writers*each)
		for w := 0; w < writers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < each; i++ {
					if err := e.insertOrgEvent(orgB, "test.concurrent"); err != nil {
						errs <- err
					}
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		rows, head := orgChain(t, super, orgB)
		if len(rows) != writers*each || head.Seq != int64(writers*each) {
			t.Fatalf("%d rows and a head at %d, want %d", len(rows), head.Seq, writers*each)
		}
		for i, r := range rows {
			if r.Seq != int64(i+1) {
				t.Fatalf("row %d has seq %d", i, r.Seq)
			}
		}
		if res := verifyChain(rows, head); len(res.Breaks) != 0 || res.Rows != int64(len(rows)) {
			t.Errorf("verify: %+v", res)
		}
	})

	t.Run("a row checked under another organization's scope fails", func(t *testing.T) {
		rows, head := orgChain(t, super, orgB)
		for i := range rows {
			rows[i].Scope = "organization:" + orgA.String()
		}
		if res := verifyChain(rows, head); len(res.Breaks) == 0 {
			t.Error("the chain of B verified under the scope of A")
		}
		for i := range rows {
			rows[i].Scope = "tenant:" + orgB.String()
		}
		if res := verifyChain(rows, head); len(res.Breaks) == 0 {
			t.Error("the chain of an organization verified under a tenant's scope")
		}
	})

	t.Run("update, delete and truncate are refused", func(t *testing.T) {
		owner := e.d.Connect(t, "owner")
		for _, sql := range []string{
			`UPDATE pandokos.organization_audit_event SET reason = 'x'`,
			`DELETE FROM pandokos.organization_audit_event`,
			`TRUNCATE pandokos.organization_audit_event`,
		} {
			_, err := owner.Exec(ctx(t), sql)
			wantDBError(t, sql, err, stateRestrict, "")
		}
		err := e.inOrg(e.admin, orgB, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			_, err := tx.Exec(c, `UPDATE pandokos.organization_audit_event SET reason = 'x'`)
			return err
		})
		wantDBError(t, "update by the admin role", err, stateInsufficientPrivilege, "")
		err = e.inOrg(e.admin, orgB, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			_, err := tx.Exec(c, `DELETE FROM pandokos.organization_audit_event`)
			return err
		})
		wantDBError(t, "delete by the admin role", err, stateInsufficientPrivilege, "")
		// The head is written by the seal and the retention only.
		err = e.inOrg(e.admin, orgB, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			_, err := tx.Exec(c, `UPDATE pandokos.organization_audit_chain SET seq = 0`)
			return err
		})
		wantDBError(t, "the head moved by the admin role", err, stateInsufficientPrivilege, "")
	})
}

// TestOrganizationRetention is T-1417: organization_retention removes whole months of an organization's log
// before the cut, moves the anchor, says so in the log and leaves a chain that verifies; only the worker role
// calls it, in an organization scope.
func TestOrganizationRetention(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	org, other := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)
	now := time.Now().UTC()
	month := func(back int) time.Time {
		return time.Date(now.Year(), now.Month()-time.Month(back), 15, 12, 0, 0, 0, time.UTC)
	}
	for _, back := range []int{24, 18, 14, 20, 1} { // the fourth is later than the third in sequence and earlier than the cut
		e.d.SealedOrganizationRow(t, org, month(back), "old.row")
	}
	e.d.SealedOrganizationRow(t, other, month(30), "other.org")
	before, _ := orgChain(t, super, org)
	if len(before) != 5 {
		t.Fatalf("the helper wrote %d rows, want 5", len(before))
	}
	retain := func(db *store.DB, o organization.ID, months int32) (int64, error) {
		var n int64
		err := e.inOrg(db, o, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			n, err = q.OrganizationRetention(c, months)
			return err
		})
		return n, err
	}
	if n, err := retain(e.worker, org, 12); err != nil || n != 4 {
		t.Fatalf("retention of 12 months: %d rows, %v, want 4", n, err)
	}
	rows, head := orgChain(t, super, org)
	if head.AnchorSeq != 5 || !bytes.Equal(head.AnchorHash, before[3].Hash) {
		t.Errorf("anchor %d %x, want 5 and the hash of seq 4", head.AnchorSeq, head.AnchorHash)
	}
	if len(rows) != 2 || rows[0].Seq != 5 || rows[1].Action != "audit.retention" || rows[1].ActorType != "platform" {
		t.Fatalf("the log holds %d rows: %+v", len(rows), rows)
	}
	if res := verifyChain(rows, head); len(res.Breaks) != 0 || res.Rows != 2 {
		t.Errorf("verify: %+v", res)
	}
	var detail map[string]any
	if err := super.QueryRow(ctx(t), `SELECT detail FROM pandokos.organization_audit_event WHERE organization_id = $1::uuid AND action = 'audit.retention'`, org.String()).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if detail["deleted"] != float64(4) || detail["first_seq"] != float64(1) || detail["last_seq"] != float64(4) {
		t.Errorf("audit.retention detail: %v", detail)
	}
	if rows, _ := orgChain(t, super, other); len(rows) != 1 {
		t.Errorf("the other organization holds %d rows, want 1", len(rows))
	}
	if n, err := retain(e.worker, org, 12); err != nil || n != 0 {
		t.Errorf("a second run: %d rows, %v, want none", n, err)
	}
	if n, err := retain(e.worker, org, 0); err != nil || n != 0 {
		t.Errorf("retention of 0 months: %d rows, %v, want none", n, err)
	}
	_, err := retain(e.worker, org, 1201)
	wantDBError(t, "1201 months", err, stateCheck, "")
	_, err = retain(e.admin, org, 12)
	wantDBError(t, "the admin role", err, stateInsufficientPrivilege, "")
	err = e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.OrganizationRetention(c, 12)
		return err
	})
	wantDBError(t, "the platform scope", err, stateInsufficientPrivilege, "")
}

// TestOrganizationRetentionStopsAtTheFirstRowToKeep: retention removes the rows before the first one that is not old. An
// old row after it stays with every row before it, and goes when they are old too.
func TestOrganizationRetentionStopsAtTheFirstRowToKeep(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	org := dbtest.NewOrganization(t, e.d)
	now := time.Now().UTC()
	for _, back := range []int{40, 30, 5, 36, 0} { // months; the fourth row has the time of a clock that was years behind
		e.d.SealedOrganizationRow(t, org, time.Date(now.Year(), now.Month()-time.Month(back), 1, 0, 0, 0, 0, time.UTC), "a.row")
	}
	for _, step := range []struct {
		months  int32
		removed int64
		first   int64
	}{{24, 2, 3}, {24, 0, 3}, {2, 2, 5}} {
		var n int64
		err := e.inOrg(e.worker, org, func(c context.Context, _ store.Tx, q *queries.Queries) (err error) {
			n, err = q.OrganizationRetention(c, step.months)
			return err
		})
		if err != nil || n != step.removed {
			t.Fatalf("retention of %d months: %d rows, %v, want %d", step.months, n, err, step.removed)
		}
		rows, head := orgChain(t, super, org)
		if res := verifyChain(rows, head); rows[0].Seq != step.first || head.AnchorSeq != step.first || len(res.Breaks) != 0 {
			t.Errorf("after %d months: the first row is %d, the anchor %d, want %d; %+v", step.months, rows[0].Seq, head.AnchorSeq, step.first, res)
		}
	}
}

// TestOrganizationLogPlatformWrites is T-1418: the platform scope inserts into an organization's log (what it does
// to an organization is in both logs) and selects no row of it; an organization reads its own log and no other.
func TestOrganizationLogPlatformWrites(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	orgA, orgB := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)
	err := e.inPlatform(e.admin, func(c context.Context, tx store.Tx, q *queries.Queries) error {
		if err := q.InsertOrganizationAuditEvent(c, queries.InsertOrganizationAuditEventParams{
			OrganizationID: orgA.String(), ActorType: "platform", ActorName: "operator", Action: "organization.update", ResourceType: "organization",
			ResourceID: orgA.String(), Outcome: "success", Detail: `{"changed":["max_tenants"]}`}); err != nil {
			return fmt.Errorf("insert: %w", err)
		}
		var n int
		if err := tx.QueryRow(c, `SELECT count(*) FROM pandokos.organization_audit_event`).Scan(&n); err != nil || n != 0 {
			t.Errorf("the platform scope reads %d rows of organizations' logs, %v, want none", n, err)
		}
		if err := tx.QueryRow(c, `SELECT count(*) FROM pandokos.organization_audit_chain`).Scan(&n); err != nil || n != 0 {
			t.Errorf("the platform scope reads %d heads, %v, want none", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	read := func(org organization.ID) (n int, head int64) {
		err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			rows, err := q.ListOrganizationAuditEvents(c, queries.ListOrganizationAuditEventsParams{BeforeSeq: 1 << 60, PageSize: 100})
			n = len(rows)
			if err != nil {
				return err
			}
			h, err := q.GetOrganizationAuditHead(c)
			if errors.Is(err, store.ErrNoRows) {
				return nil
			}
			head = h.Seq
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if n, head := read(orgA); n != 1 || head != 1 {
		t.Errorf("organization A reads %d rows and a head at %d, want 1 and 1", n, head)
	}
	if n, head := read(orgB); n != 0 || head != 0 {
		t.Errorf("organization B reads %d rows and a head at %d, want none", n, head)
	}
	// A key may not write for another organization.
	err = e.inOrg(e.admin, orgA, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		return q.InsertOrganizationAuditEvent(c, queries.InsertOrganizationAuditEventParams{
			OrganizationID: orgB.String(), ActorType: "platform", Action: "organization.update", ResourceType: "organization", Outcome: "success", Detail: "{}"})
	})
	wantDBError(t, "a row for another organization", err, stateInsufficientPrivilege, "")
}

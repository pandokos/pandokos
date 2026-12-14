package gwadmin_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

// TestSubjectRemovingTakesTheRuleLock is part of T-1389: revoking a key and deleting a subject mapping take
// the lock of the limit rules of the tenant first (the gateway's SubjectRemoving hook), the lock that
// creating a rule takes, so that no rule is created for a subject while it is removed. With that lock held by
// another transaction each operation waits for it, and completes when it is released.
func TestSubjectRemovingTakesTheRuleLock(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "removing")
	tid := w.tenant.ID
	base := "/v1/tenants/" + tid
	cases := []struct {
		name    string
		subject func() (method, path string, body any)
	}{
		{"revoke a key", func() (string, string, any) {
			k := decodeInto[adminapi.VirtualKeyCreated](t, w.api.Do(t, "POST", base+"/virtual-keys", w.adminKey, map[string]any{"service_account_id": w.sa.ID}, nil), 201)
			return "POST", base + "/virtual-keys/" + k.Key.ID + "/revoke", map[string]any{"reason": "by a test"}
		}},
		{"delete a mapping", func() (string, string, any) {
			// A mapping of a platform issuer that lists the tenant: the one of the old table that is deleted here (a
			// mapping of a tenant issuer of v0.4 waits for the upgrade, 409 upgrade_pending).
			id, err := tenant.ParseID(tid)
			if err != nil {
				t.Fatal(err)
			}
			m := w.api.DB.SeedLegacyMapping(t, w.api.DB.SeedLegacyIssuer(t, dbtest.LegacyPlatformIssuer, id), id, w.sa.ID, "removing-subject")
			return "DELETE", base + "/subject-mappings/" + m, nil
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			method, path, body := c.subject()
			holder := w.api.DB.Super(t)
			tx, err := holder.Begin(ctx(t))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			const key = `pg_catalog.hashtextextended('pandokos.limit_rule:' || $1::text, 0)`
			if _, err := tx.Exec(ctx(t), `SELECT pg_catalog.pg_advisory_xact_lock(`+key+`)`, tid); err != nil {
				t.Fatal(err)
			}

			done := make(chan *apitest.Response, 1)
			go func() { done <- w.api.Do(t, method, path, w.adminKey, body, nil) }()

			// The operation waits for the lock: the database shows a request for it that is not granted.
			waiting := func() bool {
				var n int
				err := w.api.Super(t).QueryRow(ctx(t), `SELECT count(*) FROM pg_catalog.pg_locks
					WHERE locktype = 'advisory' AND NOT granted AND ((classid::bigint << 32) | objid::bigint) = `+key, tid).Scan(&n)
				if err != nil {
					t.Fatal(err)
				}
				return n > 0
			}
			deadline := time.After(15 * time.Second)
			for !waiting() {
				select {
				case r := <-done:
					t.Fatalf("the operation completed (%d) without waiting for the lock of the limit rules", r.Status)
				case <-deadline:
					t.Fatal("the operation does not wait for the lock of the limit rules")
				case <-time.After(20 * time.Millisecond):
				}
			}
			select {
			case r := <-done:
				t.Fatalf("the operation completed (%d) while the lock was held", r.Status)
			default:
			}

			if err := tx.Commit(ctx(t)); err != nil {
				t.Fatal(err)
			}
			select {
			case r := <-done:
				if r.Status != 200 {
					t.Fatalf("status %d\n%s", r.Status, r.Body)
				}
			case <-time.After(15 * time.Second):
				t.Fatal("the operation did not complete after the lock was released")
			}
		})
	}
}

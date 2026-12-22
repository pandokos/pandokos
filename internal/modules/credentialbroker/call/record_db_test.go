package call_test

// The record of a call in the database (sprint 15.2, section 5.9): T-1735.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
)

// T-1735: one row with the actor of audit.ActorOf, written in the tenant's session; a failure is returned, and a
// write that cannot go through ends at the deadline.
func TestRecorder(t *testing.T) {
	t.Parallel()
	w := newDBWorld(t)
	tid := w.d.SeedTenant(t, "rec-a")
	p := principalOf(tid, w.d.SeedServiceAccount(t, tid, "caller"))
	rec := call.NewRecorder(w.gw)
	c := call.Call{Tenant: tid, RequestID: strings.Repeat("0123456789abcdef", 2), ConnectionID: "0192f0f0-0000-7000-8000-0000000000c1",
		ConnectionName: "crm", Actor: audit.ActorOf(p), Method: "PATCH"}
	if err := rec.Record(dbCtx(t), c); err != nil {
		t.Fatalf("Record: %v", err)
	}
	var got call.Call
	var tenantID, id string
	var started time.Time
	err := w.d.Super(t).QueryRow(dbCtx(t), `SELECT tenant_id::text, id::text, started_at, request_id, connection_id::text, connection_name,
		actor_id, actor_name, key_id, method FROM pandokos.connection_call`).Scan(&tenantID, &id, &started, &got.RequestID,
		&got.ConnectionID, &got.ConnectionName, &got.Actor.ID, &got.Actor.Name, &got.Actor.KeyID, &got.Method)
	if err != nil {
		t.Fatal(err)
	}
	if tenantID != tid.String() || id == "" || time.Since(started) > time.Minute {
		t.Errorf("tenant %s, id %s, started %v", tenantID, id, started)
	}
	if got.RequestID != c.RequestID || got.ConnectionID != c.ConnectionID || got.ConnectionName != c.ConnectionName ||
		got.Actor.ID != c.Actor.ID || got.Actor.Name != c.Actor.Name || got.Actor.KeyID != c.Actor.KeyID || got.Method != c.Method {
		t.Errorf("the row %+v, want %+v", got, c)
	}
	if n := w.d.Count(t, `SELECT count(*)::int FROM pandokos.connection_call`); n != 1 {
		t.Errorf("%d rows, want 1", n)
	}

	t.Run("the deadline", func(t *testing.T) {
		release := w.d.LockTable(t, "connection_call")
		defer release()
		start := time.Now()
		err := rec.Record(context.Background(), c)
		if took := time.Since(start); err == nil || took < 4*time.Second || took > 30*time.Second {
			t.Errorf("a write that cannot go through ended after %v with %v, want an error after 5 s", took, err)
		}
	})

	t.Run("a failure is returned", func(t *testing.T) {
		w.d.BeginDeletion(t, tid)
		if err := rec.Record(dbCtx(t), c); err == nil {
			t.Error("a record of a tenant being deleted was accepted")
		}
	})
}

package admin_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/apitest"
)

// hookLog records what the hooks of a second part were given and fails on request.
type hookLog struct {
	mu        sync.Mutex
	checked   []string // credential ids given to CheckVirtualKey
	detailed  int      // calls of VirtualKeyDetail
	removed   []admin.SubjectRemoval
	failCheck bool
	failGone  bool

	removing     int                                          // calls of SubjectRemoving
	failRemoving bool                                         // SubjectRemoving fails
	whenRemoving func(ctx context.Context, tx store.Tx) error // looks at the transaction when SubjectRemoving runs
}

func (h *hookLog) part() admin.Part {
	return admin.Part{Owner: "probe", Hooks: admin.Hooks{
		CheckVirtualKey: func(_ context.Context, _ store.Tx, _ tenant.ID, credentialID string, _ []string) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.checked = append(h.checked, credentialID)
			if h.failCheck {
				return admin.Invalid("credential_id", "refused by the hook")
			}
			return nil
		},
		VirtualKeyDetail: func(_ context.Context, _ store.Tx, detail map[string]any, _ []string) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.detailed++
			detail["probe_detail"] = "seen"
			return nil
		},
		SubjectRemoving: func(ctx context.Context, tx store.Tx) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.removing++
			if h.whenRemoving != nil {
				if err := h.whenRemoving(ctx, tx); err != nil {
					return err
				}
			}
			if h.failRemoving {
				return errors.New("the removing hook failed")
			}
			return nil
		},
		SubjectRemoved: func(_ context.Context, _ store.Tx, r admin.SubjectRemoval) (map[string]any, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.removed = append(h.removed, r)
			if h.failGone {
				return nil, errors.New("the hook failed")
			}
			return map[string]any{"probe_removed": r.Cause}, nil
		},
	}}
}

func (h *hookLog) reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.checked, h.detailed, h.removed, h.failCheck, h.failGone = nil, 0, nil, false, false
	h.removing, h.failRemoving, h.whenRemoving = 0, false, nil
}

// TestAdminHooks is T-1389: with recording hooks in a second part, CheckVirtualKey and VirtualKeyDetail run
// in the transaction of createVirtualKey (an error rolls the key back and is the response); SubjectRemoved
// runs for a revoked key, a deleted mapping and a deleted token issuer with the identifiers and the cause,
// its detail is in the audit record, and its error leaves the subject in place; SubjectRemoving runs first in
// the same three transactions, while the subject is still in place, and its error leaves the subject in place
// and keeps SubjectRemoved from running; with no hooks the three
// operations succeed; an unknown zone is refused with the field error of v0.4.
func TestAdminHooks(t *testing.T) {
	t.Parallel()
	h := &hookLog{}
	w := &world{api: apitest.New(t, func(o *admin.Options) { o.Parts = append(o.Parts, h.part()) })}
	w.fill(t, "hooks")
	h.reset() // fill made a key
	super := w.api.Super(t)
	tid := w.tenant.ID
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := super.QueryRow(ctx(t), q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	newKey := func(body map[string]any) *apitest.Response {
		body["service_account_id"] = w.sa.ID
		return w.api.Do(t, "POST", "/v1/tenants/"+tid+"/virtual-keys", w.adminKey, body, nil)
	}

	t.Run("the hooks of a new key", func(t *testing.T) {
		seen := seenIDs(t, w.api)
		before := count(`SELECT count(*) FROM pandokos.virtual_key WHERE tenant_id = $1::uuid`, tid)
		k := decodeInto[adminapi.VirtualKeyCreated](t, newKey(map[string]any{"credential_id": w.cred.ID}), 201)
		if len(h.checked) != 1 || h.checked[0] != w.cred.ID || h.detailed != 1 {
			t.Fatalf("checked %v, detailed %d; want the credential once and one detail", h.checked, h.detailed)
		}
		rows := newRows(t, w.api, seen)
		if len(rows) != 1 || rows[0].Action != "virtual_key.create" || rows[0].ResourceID != k.Key.ID || rows[0].Detail["probe_detail"] != "seen" {
			t.Fatalf("audit rows %+v, want the key's with the hook's detail", rows)
		}
		if n := count(`SELECT count(*) FROM pandokos.virtual_key WHERE tenant_id = $1::uuid`, tid); n != before+1 {
			t.Fatalf("%d keys, want %d", n, before+1)
		}

		h.reset()
		h.failCheck = true
		seen = seenIDs(t, w.api)
		p := expect(t, newKey(map[string]any{"credential_id": w.cred.ID}), 400, adminapi.ProblemCodeInvalidRequest)
		if !namesMember(p, "credential_id") {
			t.Errorf("the hook's error is not the response: %+v", p)
		}
		if n := count(`SELECT count(*) FROM pandokos.virtual_key WHERE tenant_id = $1::uuid`, tid); n != before+1 {
			t.Errorf("a refused key was kept: %d keys, want %d", n, before+1)
		}
		if rows := newRows(t, w.api, seen); len(rows) != 0 {
			t.Errorf("a refused key wrote %+v", rows)
		}
	})

	t.Run("the hook of a removed subject", func(t *testing.T) {
		for _, c := range []struct {
			name, cause string
			subject     func() (id, path string)
			gone        func(id string) int
			present     string // counts the subject by $1, as the subject stands before the operation changes it
			resource    string
		}{
			{"a revoked key", "key_revoked", func() (string, string) {
				k := decodeInto[adminapi.VirtualKeyCreated](t, newKey(map[string]any{}), 201)
				return k.Key.ID, "/v1/tenants/" + tid + "/virtual-keys/" + k.Key.ID + "/revoke"
			}, func(id string) int {
				return count(`SELECT count(*) FROM pandokos.virtual_key WHERE key_id = $1 AND revoked_at IS NULL`, id)
			}, `SELECT count(*) FROM pandokos.virtual_key WHERE key_id = $1 AND revoked_at IS NULL`, "virtual_key"},
			{"a deleted mapping", "subject_mapping_deleted", func() (string, string) {
				iss := w.api.SeedTokenIssuer(t, tid)
				m := w.api.SeedSubjectMapping(t, tid, iss, w.sa.ID)
				return m, "/v1/tenants/" + tid + "/subject-mappings/" + m
			}, func(id string) int {
				return count(`SELECT count(*) FROM pandokos.subject_mapping WHERE id = $1::uuid`, id)
			}, `SELECT count(*) FROM pandokos.subject_mapping WHERE id = $1::uuid`, "subject_mapping"},
			{"a deleted token issuer", "token_issuer_deleted", func() (string, string) {
				iss := w.api.SeedTokenIssuer(t, tid)
				return iss, "/v1/tenants/" + tid + "/token-issuers/" + iss
			}, func(id string) int {
				return count(`SELECT count(*) FROM pandokos.trusted_issuer WHERE id = $1::uuid`, id)
			}, `SELECT count(*) FROM pandokos.trusted_issuer WHERE id = $1::uuid`, "token_issuer"},
		} {
			t.Run(c.name, func(t *testing.T) {
				do := func(path string) *apitest.Response {
					if c.cause == "key_revoked" {
						return w.api.Do(t, "POST", path, w.adminKey, map[string]any{"reason": "by a test"}, nil)
					}
					return w.api.Do(t, "DELETE", path, w.adminKey, nil, nil)
				}
				// SubjectRemoving fails: the subject stays, SubjectRemoved does not run, nothing is audited.
				h.reset()
				rid, rpath := c.subject()
				h.reset()
				h.failRemoving = true
				seen := seenIDs(t, w.api)
				if r := do(rpath); r.Status < 400 {
					t.Fatalf("the removing hook failed and the response is %d", r.Status)
				}
				if c.gone(rid) == 0 {
					t.Fatal("the subject was removed although SubjectRemoving failed")
				}
				if h.removing != 1 || len(h.removed) != 0 {
					t.Fatalf("SubjectRemoving ran %d times and SubjectRemoved %+v, want once and never", h.removing, h.removed)
				}
				if rows := newRows(t, w.api, seen); len(rows) != 0 {
					t.Fatalf("a refused removal wrote %+v", rows)
				}
				// SubjectRemoving runs once, before the subject is changed: in its own transaction the subject is still there.
				h.reset()
				var inPlace int
				h.whenRemoving = func(ctx context.Context, tx store.Tx) error {
					return tx.QueryRow(ctx, c.present, rid).Scan(&inPlace)
				}
				if r := do(rpath); r.Status != 200 {
					t.Fatalf("status %d\n%s", r.Status, r.Body)
				}
				if h.removing != 1 || inPlace != 1 {
					t.Fatalf("SubjectRemoving ran %d times and saw %d subjects, want once and the subject in place", h.removing, inPlace)
				}
				if c.gone(rid) != 0 {
					t.Fatal("the subject is still there after the removal")
				}

				// The hook fails: the subject stays, nothing is audited.
				h.reset() // before the subject: a key made here is checked by the hooks too
				id, path := c.subject()
				h.reset()
				h.failGone = true
				seen = seenIDs(t, w.api)
				if r := do(path); r.Status < 400 {
					t.Fatalf("the hook failed and the response is %d", r.Status)
				}
				if c.gone(id) == 0 {
					t.Fatal("the subject was removed although the hook failed")
				}
				if rows := newRows(t, w.api, seen); len(rows) != 0 {
					t.Fatalf("a failed removal wrote %+v", rows)
				}
				// The hook answers: it saw the cause and the identifier, its detail is in the record.
				h.reset()
				if r := do(path); r.Status != 200 {
					t.Fatalf("status %d\n%s", r.Status, r.Body)
				}
				if len(h.removed) != 1 || h.removed[0].Cause != c.cause || h.removed[0].CauseID != id || h.removed[0].TenantID.String() != tid {
					t.Fatalf("the hook saw %+v, want cause %s on %s", h.removed, c.cause, id)
				}
				found := false
				for _, row := range newRows(t, w.api, seen) {
					if row.ResourceID == id && row.Detail["probe_removed"] == c.cause {
						found = true
					}
				}
				if !found {
					t.Errorf("no audit record of %s holds the hook's detail", id)
				}
			})
		}
	})

	t.Run("an unknown zone is refused", func(t *testing.T) {
		r := w.api.Do(t, "PUT", "/v1/tenants/"+tid+"/time-zone", w.adminKey, map[string]any{"time_zone": "Mars/Olympus"}, nil)
		if p := expect(t, r, 400, adminapi.ProblemCodeInvalidRequest); !namesMember(p, "time_zone") {
			t.Errorf("%+v", p)
		}
	})
}

// TestAdminWithoutHooks is part of T-1389: with no part that has hooks, revoking a key and deleting a
// mapping and a token issuer succeed.
func TestAdminWithoutHooks(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "nohooks")
	tid := w.tenant.ID
	k := decodeInto[adminapi.VirtualKeyCreated](t, w.api.Do(t, "POST", "/v1/tenants/"+tid+"/virtual-keys", w.adminKey, map[string]any{"service_account_id": w.sa.ID}, nil), 201)
	if r := w.api.Do(t, "POST", "/v1/tenants/"+tid+"/virtual-keys/"+k.Key.ID+"/revoke", w.adminKey, map[string]any{"reason": "by a test"}, nil); r.Status != 200 {
		t.Errorf("revoke: %d\n%s", r.Status, r.Body)
	}
	if r := w.api.Do(t, "DELETE", "/v1/tenants/"+tid+"/subject-mappings/"+w.mapping, w.adminKey, nil, nil); r.Status != 200 {
		t.Errorf("delete mapping: %d\n%s", r.Status, r.Body)
	}
	if r := w.api.Do(t, "DELETE", "/v1/tenants/"+tid+"/token-issuers/"+w.tokenIssuer, w.adminKey, nil, nil); r.Status != 200 {
		t.Errorf("delete issuer: %d\n%s", r.Status, r.Body)
	}
}

package store_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// activeKEK returns the identifier of the active version of the installation's key.
func activeKEK(t *testing.T, super *pgx.Conn) string {
	t.Helper()
	var id string
	if err := super.QueryRow(ctx(t), `SELECT id FROM pandokos.kek_version WHERE state = 'active'`).Scan(&id); err != nil {
		t.Fatalf("the active key version: %v", err)
	}
	return id
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// orgFormKey is a wrapped data key in the organization form of ADR 0090 as far as the database looks at it: 0x03,
// the version of the organization key, then bytes.
func orgFormKey(t *testing.T, version uint32) []byte {
	t.Helper()
	b := randomBytes(t, 65)
	b[0], b[1], b[2], b[3], b[4] = 3, byte(version>>24), byte(version>>16), byte(version>>8), byte(version)
	return b
}

func v04FormKey(t *testing.T) []byte {
	t.Helper()
	b := randomBytes(t, 61)
	b[0] = 1
	return b
}

// TestOrganizationKEK is T-1419: the versions of an organization's key are numbered in order, one is active, they
// move active, retiring, retired and never back, they are wrapped under the active installation version only, a
// retired one has lost its key, and no organization scope sees any of it.
func TestOrganizationKEK(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	org, other := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)
	old := activeKEK(t, super)
	insert := func(o organization.ID, version int32, label string, wrapped []byte) error {
		return e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			_, err := q.InsertOrganizationKEK(c, queries.InsertOrganizationKEKParams{OrganizationID: o.String(), Version: version, KekVersion: label, WrappedKey: wrapped})
			return err
		})
	}
	setState := func(version int32, state string) error {
		return e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			n, err := q.SetOrganizationKEKState(c, queries.SetOrganizationKEKStateParams{OrganizationID: org.String(), Version: version, State: state})
			if err == nil && n != 1 {
				return fmt.Errorf("%d rows", n)
			}
			return err
		})
	}
	wrapped := randomBytes(t, 61)
	wantDBError(t, "version 2 first", insert(org, 2, old, wrapped), stateCheck, "organization_kek_version_order")
	wantDBError(t, "version 0", insert(org, 0, old, wrapped), stateCheck, "")
	wantDBError(t, "a short key", insert(org, 1, old, randomBytes(t, 31)), stateCheck, "organization_kek_wrapped_key_length")
	wantDBError(t, "no such installation version", insert(org, 1, "local-nothing", wrapped), stateRestrict, "organization_kek_kek_active")
	if err := insert(org, 1, old, wrapped); err != nil {
		t.Fatal(err)
	}
	wantDBError(t, "a second active version", insert(org, 2, old, wrapped), stateUnique, "organization_kek_active_key")
	if err := insert(other, 1, old, wrapped); err != nil {
		t.Errorf("version 1 of another organization: %v", err)
	}
	// Transitions.
	if err := setState(1, "retiring"); err != nil {
		t.Fatal(err)
	}
	wantDBError(t, "retiring back to active", setState(1, "active"), stateCheck, "")
	if err := insert(org, 2, old, wrapped); err != nil {
		t.Fatalf("a new active version while the old one retires: %v", err)
	}
	if err := setState(9, "retiring"); err == nil {
		t.Error("a version that does not exist was changed")
	}
	if err := setState(2, "retired"); err != nil { // active to retired directly
		t.Fatalf("active to retired: %v", err)
	}
	wantDBError(t, "retired to retiring", setState(2, "retiring"), stateCheck, "")
	wantDBError(t, "retired to active", setState(2, "active"), stateCheck, "")
	var keys []queries.PandokosOrganizationKek
	if err := e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		keys, err = q.ListOrganizationKEKs(c, ptr(org.String()))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0].State != "retiring" || keys[1].State != "retired" {
		t.Fatalf("the versions: %+v", keys)
	}
	if r := keys[1]; r.WrappedKey != nil || r.KekVersion != nil || r.RetiredAt == nil {
		t.Errorf("a retired version keeps its key: %+v", r)
	}
	var kv *string
	var wk []byte
	if err := super.QueryRow(ctx(t), `SELECT kek_version, wrapped_key FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 2`, org.String()).Scan(&kv, &wk); err != nil || kv != nil || wk != nil {
		t.Errorf("a retired version has kek_version %v and %d bytes (%v)", kv, len(wk), err)
	}
	// Wrapped under the active installation version only.
	e.d.ActivateKEK(t, "local-0000000000000001")
	next := activeKEK(t, super)
	if next == old {
		t.Fatal("the installation version did not change")
	}
	wantDBError(t, "a version wrapped under a retiring installation version", insert(org, 3, old, wrapped), stateRestrict, "organization_kek_kek_active")
	if err := insert(org, 3, next, wrapped); err != nil {
		t.Fatalf("under the active installation version: %v", err)
	}
	rewrap := func(version int32, label string) (int64, error) {
		var n int64
		err := e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			n, err = q.RewrapOrganizationKEK(c, queries.RewrapOrganizationKEKParams{OrganizationID: org.String(), Version: version, KekVersion: label, WrappedKey: randomBytes(t, 61)})
			return err
		})
		return n, err
	}
	if n, err := rewrap(1, next); err != nil || n != 1 {
		t.Errorf("rewrap of a retiring version under the active installation version: %d, %v", n, err)
	}
	_, err := rewrap(3, old)
	wantDBError(t, "a rewrap under a retiring installation version", err, stateRestrict, "organization_kek_kek_active")
	if n, err := rewrap(2, next); err != nil || n != 0 {
		t.Errorf("rewrap of a retired version: %d, %v, want nothing", n, err)
	}
	// An organization session sees none of it and changes none of it.
	for _, o := range []organization.ID{org, other} {
		for _, db := range []*store.DB{e.admin, e.worker} {
			err := e.inOrg(db, o, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
				var n int
				if err := tx.QueryRow(c, `SELECT count(*) FROM pandokos.organization_kek`).Scan(&n); err != nil || n != 0 {
					t.Errorf("an organization session reads %d key versions, %v", n, err)
				}
				tag, err := tx.Exec(c, `UPDATE pandokos.organization_kek SET state = 'retiring'`)
				if err != nil || tag.RowsAffected() != 0 {
					t.Errorf("an organization session changed %d key versions, %v", tag.RowsAffected(), err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

// insertDataKey writes a data key row in the session of the tenant, as the sealer does.
func (e *orgEnv) insertDataKey(tid tenant.ID, version int32, label string, wrapped []byte) error {
	return e.admin.WithTenant(ctx(e.t), tid, func(c context.Context, tx store.Tx) error {
		n, err := queries.New(tx).CreateDataKey(c, queries.CreateDataKeyParams{TenantID: tid.String(), Version: version, KekVersion: label, WrappedKey: wrapped})
		if err == nil && n != 1 {
			return fmt.Errorf("%d rows", n)
		}
		return err
	})
}

// TestOrganizationDataKeyGuard is T-1420: a data key in the v0.4 form is judged as before; one in the
// organization form names the active version of the organization of its own tenant and the installation version
// that wraps that key; a tenant without an organization is refused the form; a tenant reads the key row of its
// own organization only.
func TestOrganizationDataKeyGuard(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	orgA, orgB := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)
	a := e.d.SeedOrganizationTenant(t, orgA, "guard-a")
	b := e.d.SeedOrganizationTenant(t, orgB, "guard-b")
	free := e.d.SeedTenantBare(t, "guard-free") // no organization
	label := activeKEK(t, super)
	e.d.SeedOrganizationKEK(t, orgA)
	e.d.SeedOrganizationKEK(t, orgB)

	if err := e.insertDataKey(a, 1, label, v04FormKey(t)); err != nil {
		t.Errorf("the v0.4 form: %v", err)
	}
	if err := e.insertDataKey(free, 1, label, v04FormKey(t)); err != nil {
		t.Errorf("the v0.4 form of a tenant without organization: %v", err)
	}
	if err := e.insertDataKey(a, 2, label, orgFormKey(t, 1)); err != nil {
		t.Errorf("the organization form under the active version: %v", err)
	}
	const guard = "tenant_data_key_organization_kek_active"
	wantDBError(t, "a version that does not exist", e.insertDataKey(a, 3, label, orgFormKey(t, 2)), stateRestrict, guard)
	wantDBError(t, "version 0", e.insertDataKey(a, 3, label, orgFormKey(t, 0)), stateRestrict, guard)
	wantDBError(t, "a tenant without organization", e.insertDataKey(free, 2, label, orgFormKey(t, 1)), stateRestrict, guard)
	wantDBError(t, "the label of another installation version", e.insertDataKey(a, 3, "local-nothing", orgFormKey(t, 1)), stateRestrict, "tenant_data_key_kek_active")

	// The key of another organization is not the tenant's: B's tenant names version 2, which B does not have.
	wantDBError(t, "a version of another organization", e.insertDataKey(b, 3, label, orgFormKey(t, 2)), stateRestrict, guard)

	// A retiring version takes no new data key.
	if err := e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.SetOrganizationKEKState(c, queries.SetOrganizationKEKStateParams{OrganizationID: orgB.String(), Version: 1, State: "retiring"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wantDBError(t, "a retiring version", e.insertDataKey(b, 1, label, orgFormKey(t, 1)), stateRestrict, guard)

	// A label that is not the one that wraps the organization key.
	e.d.ActivateKEK(t, "local-0000000000000002")
	next := activeKEK(t, super)
	wantDBError(t, "the active label, the key wrapped under another", e.insertDataKey(a, 3, next, orgFormKey(t, 1)), stateRestrict, guard)
	if err := e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		n, err := q.RewrapOrganizationKEK(c, queries.RewrapOrganizationKEKParams{OrganizationID: orgA.String(), Version: 1, KekVersion: next, WrappedKey: randomBytes(t, 61)})
		if err == nil && n != 1 {
			err = fmt.Errorf("%d rows", n)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.insertDataKey(a, 3, next, orgFormKey(t, 1)); err != nil {
		t.Errorf("after the organization key was wrapped again: %v", err)
	}

	// A tenant reads the key row of its own organization: the active one, or the version it names.
	read := func(tid tenant.ID, version *int32) []queries.TenantOrganizationKEKRow {
		var rows []queries.TenantOrganizationKEKRow
		err := e.admin.WithTenant(ctx(t), tid, func(c context.Context, tx store.Tx) error {
			var err error
			rows, err = queries.New(tx).TenantOrganizationKEK(c, version)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rows := read(a, nil); len(rows) != 1 || rows[0].OrganizationID != orgA.String() || rows[0].Version != 1 || rows[0].State != "active" || len(rows[0].WrappedKey) == 0 {
		t.Errorf("the active key of A's tenant: %+v", rows)
	}
	if rows := read(a, ptr(int32(1))); len(rows) != 1 || rows[0].KekVersion != next {
		t.Errorf("version 1 of A's tenant: %+v", rows)
	}
	if rows := read(a, ptr(int32(9))); len(rows) != 0 {
		t.Errorf("a version that does not exist: %+v", rows)
	}
	if rows := read(b, ptr(int32(2))); len(rows) != 0 {
		t.Errorf("B's tenant reads version 2, which only A has: %+v", rows)
	}
	if rows := read(free, nil); len(rows) != 0 {
		t.Errorf("a tenant without organization reads a key: %+v", rows)
	}
	// The gateway reads it too, in a tenant session, and nothing outside one.
	gw := e.d.Open(t, store.RoleGateway)
	err := gw.WithTenant(ctx(t), a, func(c context.Context, tx store.Tx) error {
		rows, err := queries.New(tx).TenantOrganizationKEK(c, nil)
		if err == nil && len(rows) != 1 {
			t.Errorf("the gateway reads %d rows", len(rows))
		}
		return err
	})
	if err != nil {
		t.Errorf("the gateway: %v", err)
	}
	err = gw.Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
		_, err := queries.New(tx).TenantOrganizationKEK(c, nil)
		return err
	})
	wantDBError(t, "a read without a tenant", err, stateInsufficientPrivilege, "")
}

// TestOrganizationKEKUsage is T-1421: organization_kek_usage counts the data keys per version (0 for the
// installation's form); organization_kek_retire retires the retiring versions that wrap nothing, keeps one that
// is in use, and writes a row in the platform's log and in the organization's.
func TestOrganizationKEKUsage(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	org := dbtest.NewOrganization(t, e.d)
	a := e.d.SeedOrganizationTenant(t, org, "usage-a")
	b := e.d.SeedOrganizationTenant(t, org, "usage-b")
	label := activeKEK(t, super)
	setState := func(version int32, state string) {
		t.Helper()
		if err := e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			_, err := q.SetOrganizationKEKState(c, queries.SetOrganizationKEKStateParams{OrganizationID: org.String(), Version: version, State: state})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	e.d.SeedOrganizationKEK(t, org) // 1
	if err := e.insertDataKey(a, 1, label, orgFormKey(t, 1)); err != nil {
		t.Fatal(err)
	}
	if err := e.insertDataKey(b, 1, label, orgFormKey(t, 1)); err != nil {
		t.Fatal(err)
	}
	if err := e.insertDataKey(a, 2, label, v04FormKey(t)); err != nil {
		t.Fatal(err)
	}
	setState(1, "retiring")
	e.d.SeedOrganizationKEK(t, org) // 2, no data key
	setState(2, "retiring")
	e.d.SeedOrganizationKEK(t, org) // 3, active
	usage := func() map[int32]int64 {
		out := map[int32]int64{}
		if err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			rows, err := q.OrganizationKEKUsage(c, org.String())
			for _, r := range rows {
				out[r.Version] = r.DataKeys
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := usage(); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("usage %v, want version 0: 1 and version 1: 2", got)
	}
	retire := func() int32 {
		var n int32
		if err := e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			n, err = q.RetireOrganizationKEKs(c, org.String())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := retire(); n != 1 {
		t.Errorf("%d versions retired, want 1 (the one that wraps nothing)", n)
	}
	states := func() string {
		var s string
		if err := super.QueryRow(ctx(t), `SELECT string_agg(version || ':' || state, ',' ORDER BY version) FROM pandokos.organization_kek WHERE organization_id = $1::uuid`, org.String()).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if got := states(); got != "1:retiring,2:retired,3:active" {
		t.Errorf("states %s", got)
	}
	var platform, orgLog int
	if err := super.QueryRow(ctx(t), `SELECT (SELECT count(*) FROM pandokos.platform_audit_event WHERE action = 'organization_kek.retire' AND resource_id = $1::uuid::text AND detail ->> 'version' = '2'),
		(SELECT count(*) FROM pandokos.organization_audit_event WHERE action = 'organization_kek.retire' AND organization_id = $1::uuid AND detail ->> 'version' = '2')`, org.String()).Scan(&platform, &orgLog); err != nil {
		t.Fatal(err)
	}
	if platform != 1 || orgLog != 1 {
		t.Errorf("the retirement is in the platform's log %d times and in the organization's %d, want once each", platform, orgLog)
	}
	if n := retire(); n != 0 {
		t.Errorf("a second pass retired %d versions", n)
	}
	// The data keys leave version 1 (the rewrap): it can go.
	e.d.SuperExecReplica(t, "move the data keys", `UPDATE pandokos.tenant_data_key SET wrapped_key = $1 WHERE tenant_id = ANY($2::uuid[]) AND get_byte(wrapped_key, 0) = 3`, orgFormKey(t, 3), []string{a.String(), b.String()})
	if n := retire(); n != 1 || states() != "1:retired,2:retired,3:active" {
		t.Errorf("after the rewrap: %d retired, states %s", n, states())
	}
	// The count is numbers only and refuses the wrong scope.
	err := e.inOrg(e.admin, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.OrganizationKEKUsage(c, org.String())
		return err
	})
	wantDBError(t, "usage in an organization scope", err, stateInsufficientPrivilege, "")
}

// TestOrganizationKeyTable is T-1422: the table of the keys of an organization: its constraints, a revoked key
// stays revoked, the lookup returns one organization ID and cannot list, and a failed authentication is written
// for a known key ID only.
func TestOrganizationKeyTable(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	orgA, orgB := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)
	hash := randomBytes(t, 32)
	accounts := 0
	insert := func(keyID string, roles []string, h []byte) error {
		return e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			accounts++
			a, err := q.CreateOrganizationServiceAccount(c, queries.CreateOrganizationServiceAccountParams{OrganizationID: orgA.String(), Name: fmt.Sprint("account-", accounts), Roles: roles})
			if err != nil {
				return err
			}
			_, err = q.InsertOrganizationKey(c, queries.InsertOrganizationKeyParams{OrganizationID: orgA.String(), KeyID: keyID, Description: "d", ServiceAccountID: a.ID, SecretHash: h})
			return err
		})
	}
	good := "oabcdefghijklmnop"
	if err := insert(good, []string{"organization-admin", "organization-auditor"}, hash); err != nil {
		t.Fatalf("a key: %v", err)
	}
	wantDBError(t, "the same key ID", insert(good, []string{"organization-admin"}, hash), stateUnique, "organization_key_key_id_key")
	for _, id := range []string{"pabcdefghijklmnop", "oabcdefghijklmno", "oABCDEFGHIJKLMNOP", "oabcdefghijklm018", "o"} {
		wantDBError(t, "key ID "+id, insert(id, []string{"organization-admin"}, hash), stateCheck, "organization_key_key_id_format")
	}
	for _, roles := range [][]string{{}, {"owner"}, {"platform-admin"}, {"organization-admin", "tenant-admin"}, {"organization-admin", "organization-auditor", "organization-billing", "organization-admin"}} {
		wantDBError(t, fmt.Sprint("roles ", roles), insert("oqrstuvwxyz234567", roles, hash), stateCheck, "organization_service_account_roles_valid")
	}
	if err := insert("oqrstuvwxyz234567", []string{"organization-billing"}, hash); err != nil {
		t.Errorf("the billing role: %v", err)
	}
	wantDBError(t, "a short hash", insert("oaaaaaaaaaaaaaaaa", []string{"organization-admin"}, hash[:16]), stateCheck, "organization_key_secret_hash_length")

	// Read, revoke, and a revocation stays.
	var row queries.GetOrganizationKeyByKeyIDRow
	err := e.inOrg(e.admin, orgA, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		if row, err = q.GetOrganizationKeyByKeyID(c, good); err != nil {
			return err
		}
		listed, err := q.ListOrganizationKeys(c, queries.ListOrganizationKeysParams{Sort: "created_at", AfterID: "00000000-0000-0000-0000-000000000000", PageSize: 10})
		if err != nil || len(listed) != 2 {
			t.Errorf("list: %d keys, %v", len(listed), err)
		}
		return nil
	})
	if err != nil || string(row.SecretHash) != string(hash) || row.State != "active" || row.OrganizationID != orgA.String() {
		t.Fatalf("the key: %+v %v", row, err)
	}
	err = e.inOrg(e.admin, orgB, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.GetOrganizationKeyByKeyID(c, good)
		return err
	})
	if !errors.Is(err, store.ErrNoRows) {
		t.Errorf("a key of A read by B: %v, want no row", err)
	}
	for i, want := range []int64{1, 0} {
		err = e.inOrg(e.admin, orgA, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			n, err := q.RevokeOrganizationKey(c, good)
			if err == nil && n != want {
				t.Errorf("revocation %d changed %d rows, want %d", i+1, n, want)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err = e.inOrg(e.admin, orgA, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, `UPDATE pandokos.organization_key SET revoked_at = NULL WHERE key_id = $1`, good)
		return err
	})
	wantDBError(t, "un-revoking a key", err, stateCheck, "")
	err = e.inOrg(e.admin, orgA, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, `UPDATE pandokos.organization_key SET key_id = 'oaaaaaaaaaaaaaaab' WHERE key_id = $1`, good)
		return err
	})
	wantDBError(t, "changing a key ID", err, stateInsufficientPrivilege, "")
	owner := e.d.Connect(t, "owner")
	_, err = owner.Exec(ctx(t), `UPDATE pandokos.organization_key SET secret_hash = sha256('x') WHERE key_id = $1`, good)
	wantDBError(t, "changing a hash", err, stateCheck, "")

	// The lookup: one organization, or nothing; no scope is needed.
	lookup := func(keyID string) string {
		var org string
		if err := e.admin.Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
			var err error
			org, err = queries.New(tx).LookupOrganizationKey(c, keyID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return org
	}
	if got := lookup(good); got != orgA.String() {
		t.Errorf("lookup of a known key: %q, want %s", got, orgA)
	}
	if got := lookup("ozzzzzzzzzzzzzzzz"); got != "" {
		t.Errorf("lookup of an unknown key: %q, want none", got)
	}
	err = e.admin.Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
		var n int
		if err := tx.QueryRow(c, `SELECT count(*) FROM pandokos.organization_key`).Scan(&n); err != nil || n != 0 {
			t.Errorf("a session without scope reads %d keys, %v", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A failure is written for a known key ID only.
	record := func(keyID string) bool {
		var ok bool
		if err := e.admin.Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
			var err error
			ok, err = queries.New(tx).RecordOrganizationAuthFailure(c, queries.RecordOrganizationAuthFailureParams{KeyID: keyID, Reason: "bad_secret", RequestID: strings.Repeat("ab", 16)})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !record(good) || record("ozzzzzzzzzzzzzzzz") {
		t.Error("the record of a failure answered wrongly")
	}
	rows, _ := orgChain(t, super, orgA)
	if len(rows) != 1 || rows[0].Action != "auth.failure" || rows[0].ActorType != "anonymous" || rows[0].KeyID != good || rows[0].Outcome != "failure" {
		t.Errorf("the log of A after the failure: %+v", rows)
	}
	if rows, _ := orgChain(t, super, orgB); len(rows) != 0 {
		t.Errorf("the log of B holds %d rows", len(rows))
	}
	var n int
	if err := super.QueryRow(ctx(t), `SELECT count(*) FROM pandokos.organization_audit_event`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d rows in all, %v: an unknown key ID writes nothing", n, err)
	}
	requestID := strings.Repeat("ab", 16)
	for _, args := range [][3]string{{"bad", "bad_secret", requestID}, {good, "Bad Reason", requestID}, {good, "bad_secret", "short"}} {
		err := e.admin.Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
			_, err := queries.New(tx).RecordOrganizationAuthFailure(c, queries.RecordOrganizationAuthFailureParams{KeyID: args[0], Reason: args[1], RequestID: args[2]})
			return err
		})
		wantDBError(t, fmt.Sprint(args), err, stateCheck, "")
	}
}

// TestOrganizationIdempotencyRows is T-1423: the idempotency rows of an organization's create operations (no
// tenant, an organization) are invisible to another organization and to tenant sessions.
func TestOrganizationIdempotencyRows(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	orgA, orgB := dbtest.NewOrganization(t, e.d), dbtest.NewOrganization(t, e.d)
	tenant := e.d.SeedOrganizationTenant(t, orgA, "idem-a")
	insert := `INSERT INTO pandokos.idempotency_key (organization_id, principal_kind, principal_id, key, operation, salt, request_hash, locked_until, expires_at)
		VALUES ($1::uuid, 'service_account', 'okey', 'idem-1', 'createOrganizationTenant', $2, $3, now() + interval '1 minute', now() + interval '1 day')`
	err := e.inOrg(e.admin, orgA, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, insert, orgA.String(), randomBytes(t, 16), randomBytes(t, 32))
		return err
	})
	if err != nil {
		t.Fatalf("A writes its row: %v", err)
	}
	err = e.inOrg(e.admin, orgB, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, insert, orgA.String(), randomBytes(t, 16), randomBytes(t, 32))
		return err
	})
	wantDBError(t, "B writes a row for A", err, stateInsufficientPrivilege, "")
	count := func(scope func(func(context.Context, store.Tx) error) error) int {
		n := -1
		if err := scope(func(c context.Context, tx store.Tx) error {
			return tx.QueryRow(c, `SELECT count(*) FROM pandokos.idempotency_key WHERE organization_id IS NOT NULL`).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	inOrg := func(o organization.ID) func(func(context.Context, store.Tx) error) error {
		return func(fn func(context.Context, store.Tx) error) error {
			return e.admin.WithOrganization(ctx(t), o, fn)
		}
	}
	if n := count(inOrg(orgA)); n != 1 {
		t.Errorf("A reads %d rows, want 1", n)
	}
	if n := count(inOrg(orgB)); n != 0 {
		t.Errorf("B reads %d rows, want none", n)
	}
	if n := count(func(fn func(context.Context, store.Tx) error) error { return e.admin.WithTenant(ctx(t), tenant, fn) }); n != 0 {
		t.Errorf("a tenant session reads %d rows, want none", n)
	}
	if n := count(func(fn func(context.Context, store.Tx) error) error { return e.admin.Platform(ctx(t), fn) }); n != 1 {
		t.Errorf("the platform scope reads %d rows, want the row that the v0.4 policy shows it", n)
	}
	// The row of a tenant is not the organization's.
	err = e.inOrg(e.admin, orgA, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
		_, err := tx.Exec(c, `INSERT INTO pandokos.idempotency_key (tenant_id, organization_id, principal_kind, principal_id, key, operation, salt, request_hash, locked_until, expires_at)
			VALUES ($1::uuid, $2::uuid, 'service_account', 'okey', 'idem-2', 'x', $3, $4, now(), now() + interval '1 day')`, tenant.String(), orgA.String(), randomBytes(t, 16), randomBytes(t, 32))
		return err
	})
	wantDBError(t, "a row with a tenant in an organization scope", err, stateInsufficientPrivilege, "")
}

// TestUpgradeComplete is T-1424: upgrade_complete refuses another version than the schema's, answers unchanged the
// second time, and writes one row in the platform's log; migrate records completion on an empty database and not
// on a schema that was at 20.
func TestUpgradeComplete(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	super := e.d.Super(t)
	var version int32
	if err := super.QueryRow(ctx(t), `SELECT max(version) FROM pandokos.schema_migration`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	completed := func() int32 {
		var v int32
		if err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			v, err = q.UpgradeCompleted(c)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return v
	}
	complete := func(v int32, actor string) (string, error) {
		var out string
		err := e.inPlatform(e.admin, func(c context.Context, _ store.Tx, q *queries.Queries) error {
			var err error
			out, err = q.CompleteUpgrade(c, queries.CompleteUpgradeParams{SchemaVersion: v, Actor: actor})
			return err
		})
		return out, err
	}
	if got := completed(); got != 0 {
		t.Fatalf("a database that the test migrated holds completion %d: the test harness completes nothing", got)
	}
	_, err := complete(version-1, "test")
	wantDBError(t, "the wrong version", err, statePrerequisite, "upgrade_completed_schema")
	_, err = complete(version+1, "test")
	wantDBError(t, "a later version", err, statePrerequisite, "upgrade_completed_schema")
	_, err = complete(version, "Bad Actor")
	wantDBError(t, "an invalid actor", err, stateCheck, "")
	if got := completed(); got != 0 {
		t.Errorf("a refused call left completion %d", got)
	}
	if got, err := complete(version, "cli"); err != nil || got != "completed" {
		t.Fatalf("complete: %q %v", got, err)
	}
	if got, err := complete(version, "cli"); err != nil || got != "unchanged" {
		t.Errorf("the second call: %q %v, want unchanged", got, err)
	}
	if got := completed(); got != version {
		t.Errorf("completion %d, want %d", got, version)
	}
	var n int
	if err := super.QueryRow(ctx(t), `SELECT count(*) FROM pandokos.platform_audit_event WHERE action = 'upgrade.complete' AND resource_id = $1::int::text AND actor_name = 'cli' AND actor_type = 'host'`, version).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d rows in the platform's log, %v, want 1", n, err)
	}
	// Only the admin role completes, and only in the platform scope.
	err = e.inOrg(e.admin, dbtest.NewOrganization(t, e.d), func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.CompleteUpgrade(c, queries.CompleteUpgradeParams{SchemaVersion: version, Actor: "x"})
		return err
	})
	wantDBError(t, "completion in an organization scope", err, stateInsufficientPrivilege, "")
	err = e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.CompleteUpgrade(c, queries.CompleteUpgradeParams{SchemaVersion: version, Actor: "x"})
		return err
	})
	wantDBError(t, "completion by the worker role", err, stateInsufficientPrivilege, "")
	for _, role := range []store.Role{store.RoleGateway, store.RoleWorker} {
		if err := e.d.Open(t, role).Unscoped(ctx(t), func(c context.Context, tx store.Tx) error {
			v, err := queries.New(tx).UpgradeCompleted(c)
			if err == nil && v != version {
				t.Errorf("%s reads completion %d", role, v)
			}
			return err
		}); err != nil {
			t.Errorf("%s reads completion: %v", role, err)
		}
	}
}

// TestOrganizationDataKeyHoldOnUpdate: the hold of a retiring organization key version applies to a change of
// wrapped_key alone, not only to one of kek_version.
func TestOrganizationDataKeyHoldOnUpdate(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	org := dbtest.NewOrganization(t, e.d)
	a := e.d.SeedOrganizationTenant(t, org, "hold-a")
	label := activeKEK(t, e.d.Super(t))
	e.d.SeedOrganizationKEK(t, org) // 1
	if err := e.insertDataKey(a, 1, label, orgFormKey(t, 1)); err != nil {
		t.Fatal(err)
	}
	if err := e.inPlatform(e.worker, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.SetOrganizationKEKState(c, queries.SetOrganizationKEKStateParams{OrganizationID: org.String(), Version: 1, State: "retiring"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.d.SeedOrganizationKEK(t, org) // 2, active
	update := func(wrapped []byte) error {
		return e.worker.WithTenant(ctx(t), a, func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `UPDATE pandokos.tenant_data_key SET wrapped_key = $1 WHERE version = 1`, wrapped)
			return err
		})
	}
	wantDBError(t, "wrapped_key alone, under a retiring version", update(orgFormKey(t, 1)), stateRestrict, "tenant_data_key_organization_kek_active")
	if err := update(orgFormKey(t, 2)); err != nil {
		t.Errorf("wrapped_key alone, under the active version: %v", err)
	}
}

package queries_test

import (
	"context"
	"crypto/rand"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	gwqueries "github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// movedStatements covers the statements of the kernel that sat in the SQL files of the gateway before sprint 14.3
// (the settings of a tenant that the gateway reads, the pin of a key, the data keys, the lists of the worker) and
// the audit reads that the test of the reports used to call: the blocks are those of the tests that moved to
// llmgateway/queries with the gateway's statements.
func movedStatements(c context.Context, t *testing.T, d *dbtest.Database, admin *store.DB, tid tenant.ID, tenantID, serviceAccountID string, hash []byte, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	random := func(n int) []byte {
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			t.Fatal(err)
		}
		b[0], b[1], b[2] = 0x00, '\\', '\'' // bytes that text protocols mangle
		return b
	}

	// The key versions, the data key and the pin of a key to a credential.
	wrapped := random(61)
	must("vault statements", admin.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ListKEKVersions")
		versions, err := q.ListKEKVersions(c)
		if err != nil || len(versions) != 1 || versions[0].State != "active" || versions[0].Provider != "local" || versions[0].RetiredAt != nil ||
			versions[0].CreatedAt.IsZero() || versions[0].ActivatedAt.IsZero() {
			t.Fatalf("ListKEKVersions: %+v %v, want the one active version dbtest activated", versions, err)
		}
		kek := versions[0].ID
		mark("CreateDataKey")
		if n, err := q.CreateDataKey(c, queries.CreateDataKeyParams{TenantID: tenantID, Version: 1, KekVersion: kek, WrappedKey: wrapped}); err != nil || n != 1 {
			t.Errorf("CreateDataKey: %d %v", n, err)
		}
		if n, err := q.CreateDataKey(c, queries.CreateDataKeyParams{TenantID: tenantID, Version: 1, KekVersion: kek, WrappedKey: random(61)}); err != nil || n != 0 {
			t.Errorf("a second CreateDataKey of the same version: %d %v, want 0 rows and no error", n, err)
		}
		mark("GetDataKey")
		dk, err := q.GetDataKey(c, 1)
		if err != nil || dk.Version != 1 || dk.KekVersion != kek || !reflect.DeepEqual(dk.WrappedKey, wrapped) {
			t.Errorf("GetDataKey: %+v %v (the first writer wins and the bytes come back unchanged)", dk, err)
		}
		if _, err := q.GetDataKey(c, 2); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("GetDataKey of a version that does not exist: %v", err)
		}

		// A credential is a row of the gateway: the pin of a key points at it.
		gq := gwqueries.New(tx)
		id, err := gq.NewCredentialID(c)
		if err != nil {
			return err
		}
		if _, err := gq.CreateCredential(c, gwqueries.CreateCredentialParams{TenantID: tenantID, KeyVersion: 1, ID: id, Provider: "openai", Label: "pinned",
			Secret: random(48), Fingerprint: "0123456789abcdef0123456789abcdef"}); err != nil {
			return err
		}
		mark("CountUsablePins")
		if n, err := q.CountUsablePins(c, id); err != nil || n != 0 {
			t.Errorf("CountUsablePins with no key: %d %v", n, err)
		}
		pin := id
		if _, err := q.CreateVirtualKey(c, queries.CreateVirtualKeyParams{TenantID: tenantID, ServiceAccountID: serviceAccountID, KeyID: "tpinnedkeyaaaaaaa", SecretHash: hash, CredentialID: &pin}); err != nil {
			return err
		}
		if n, err := q.CountUsablePins(c, id); err != nil || n != 1 {
			t.Errorf("CountUsablePins with a usable key: %d %v, want 1", n, err)
		}
		if n, err := q.RevokeVirtualKey(c, "tpinnedkeyaaaaaaa"); err != nil || n != 1 {
			t.Fatalf("revoke: %d %v", n, err)
		}
		if n, err := q.CountUsablePins(c, id); err != nil || n != 0 {
			t.Errorf("CountUsablePins with a revoked key: %d %v, want 0", n, err)
		}
		return nil
	}))

	// The time zone and the active currency of a tenant, the subject of a limit.
	must("settings of the tenant", admin.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("GetTenantTimeZone")
		z, err := q.GetTenantTimeZone(c)
		if err != nil || z.TimeZone != "" || z.TimeZonePrevious != "" || z.TimeZoneEffectiveFrom != nil {
			t.Errorf("GetTenantTimeZone: %+v %v", z, err)
		}
		mark("LockTenantTimeZone")
		lock, err := q.LockTenantTimeZone(c, tid.String())
		if err != nil || lock.ID != tid.String() || lock.DbNow.IsZero() {
			t.Errorf("LockTenantTimeZone: %+v %v", lock, err)
		}
		mark("SetTenantTimeZone")
		set, err := q.SetTenantTimeZone(c, queries.SetTenantTimeZoneParams{ID: tid.String(), TimeZone: "", TimeZonePrevious: ""})
		if err != nil || set.TimeZone != "" {
			t.Errorf("SetTenantTimeZone: %+v %v", set, err)
		}
		mark("GetTenantActiveCurrency")
		cur, err := q.GetTenantActiveCurrency(c)
		if err != nil || cur.ActiveCurrency != "" || cur.ActiveCurrencyPrevious != "" || cur.ActiveCurrencyEffectiveFrom != nil {
			t.Errorf("GetTenantActiveCurrency: %+v %v", cur, err)
		}
		mark("LockTenantActiveCurrency")
		lockCur, err := q.LockTenantActiveCurrency(c, tid.String())
		if err != nil || lockCur.ID != tid.String() || lockCur.DbNow.IsZero() {
			t.Errorf("LockTenantActiveCurrency: %+v %v", lockCur, err)
		}
		mark("SetTenantActiveCurrency")
		setCur, err := q.SetTenantActiveCurrency(c, queries.SetTenantActiveCurrencyParams{ID: tid.String()})
		if err != nil || setCur.ActiveCurrency != "" || setCur.ActiveCurrencyEffectiveFrom != nil {
			t.Errorf("SetTenantActiveCurrency: %+v %v", setCur, err)
		}
		mark("ResolveLimitSubject")
		if r, err := q.ResolveLimitSubject(c, queries.ResolveLimitSubjectParams{SubjectKind: "tenant"}); err != nil || r != (queries.ResolveLimitSubjectRow{}) {
			t.Errorf("the tenant subject: %+v %v", r, err)
		}
		if r, err := q.ResolveLimitSubject(c, queries.ResolveLimitSubjectParams{SubjectKind: "service_account", SubjectID: "0192f0f0-0000-7000-8000-000000000001"}); err != nil || r != (queries.ResolveLimitSubjectRow{}) {
			t.Errorf("a missing service account: %+v %v", r, err)
		}
		if r, err := q.ResolveLimitSubject(c, queries.ResolveLimitSubjectParams{SubjectKind: "key", SubjectID: "tmissingkeyid00000"}); err != nil || r != (queries.ResolveLimitSubjectRow{}) {
			t.Errorf("a missing key: %+v %v", r, err)
		}
		return nil
	}))
	must("platform issuer rules", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		mark("DeletePlatformIssuerLimitRules")
		n, err := queries.New(tx).DeletePlatformIssuerLimitRules(c, queries.DeletePlatformIssuerLimitRulesParams{
			IssuerID: "0192f0f0-0000-7000-8000-0000000000ff", ActorID: "a", ActorName: "a", KeyID: "k", RequestID: strings.Repeat("0", 32)})
		if err != nil || n != 0 {
			t.Errorf("DeletePlatformIssuerLimitRules: %d %v", n, err)
		}
		return nil
	}))

	// The audit reads: three rows of the tenant's log, written as the owner (sealed by the trigger).
	const firstPage = int64(1<<63 - 1) // before_seq is exclusive: the first page asks for everything below the largest number
	audited := d.SeedTenant(t, "audit-reads")
	for i := 0; i < 3; i++ {
		if _, err := d.Super(t).Exec(c, `INSERT INTO pandokos.audit_event (tenant_id, actor_type, actor_name, action, resource_type, resource_id, outcome)
			VALUES ($1::uuid, 'platform', 'statements', 'test.read', 'test', $2, 'success')`, audited.String(), string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	must("audit read statements", admin.WithTenant(c, audited, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("GetAuditHead")
		head, err := q.GetAuditHead(c)
		if err != nil || head.Seq < 3 || len(head.Hash) != 32 || head.AnchorSeq != 1 || len(head.AnchorHash) != 32 {
			t.Fatalf("GetAuditHead: %+v %v", head, err)
		}
		mark("ListAuditEvents")
		list, err := q.ListAuditEvents(c, queries.ListAuditEventsParams{PageSize: 100, BeforeSeq: firstPage})
		if err != nil || int64(len(list)) != head.Seq || list[0].Seq != head.Seq || list[len(list)-1].Seq != 1 {
			t.Errorf("ListAuditEvents: %d rows, %v, want %d, newest first", len(list), err, head.Seq)
		}
		filtered, err := q.ListAuditEvents(c, queries.ListAuditEventsParams{PageSize: 100, BeforeSeq: firstPage, Action: "test.read", ResourceID: "b"})
		if err != nil || len(filtered) != 1 {
			t.Errorf("ListAuditEvents filtered: %d rows, %v, want 1", len(filtered), err)
		}
		page, err := q.ListAuditEvents(c, queries.ListAuditEventsParams{PageSize: 100, BeforeSeq: head.Seq})
		if err != nil || len(page) != len(list)-1 {
			t.Errorf("ListAuditEvents before the head: %d rows, %v", len(page), err)
		}
		mark("ExportAuditEvents")
		exp, err := q.ExportAuditEvents(c, queries.ExportAuditEventsParams{AfterSeq: 0, ToSeq: head.Seq, PageSize: 2})
		if err != nil || len(exp) != 2 || exp[0].Seq != 1 || exp[1].Seq != 2 {
			t.Errorf("ExportAuditEvents: %d rows, %v, want seq 1 and 2", len(exp), err)
		}
		return nil
	}))
	must("platform statements", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("GetPlatformAuditHead")
		head, err := q.GetPlatformAuditHead(c)
		if err != nil || head.Seq < 1 || len(head.Hash) != 32 {
			t.Fatalf("GetPlatformAuditHead: %+v %v", head, err)
		}
		mark("ListPlatformAuditEvents")
		list, err := q.ListPlatformAuditEvents(c, queries.ListPlatformAuditEventsParams{PageSize: 1000, BeforeSeq: firstPage})
		if err != nil || int64(len(list)) != head.Seq-head.AnchorSeq+1 || list[0].Seq != head.Seq {
			t.Errorf("ListPlatformAuditEvents: %d rows, %v, head %+v", len(list), err, head)
		}
		mark("ExportPlatformAuditEvents")
		exp, err := q.ExportPlatformAuditEvents(c, queries.ExportPlatformAuditEventsParams{AfterSeq: 0, ToSeq: head.Seq, PageSize: 1000})
		if err != nil || len(exp) != len(list) || exp[0].Seq != head.AnchorSeq {
			t.Errorf("ExportPlatformAuditEvents: %d rows, %v", len(exp), err)
		}
		return nil
	}))
	worker := d.Open(t, store.RoleWorker)
	must("worker platform statements", worker.Platform(c, func(c context.Context, tx store.Tx) error {
		mark("ListTenantsForWorker")
		ids, err := queries.New(tx).ListTenantsForWorker(c)
		found := false
		for _, id := range ids {
			found = found || id == audited.String()
		}
		if err != nil || !found {
			t.Errorf("ListTenantsForWorker: %v %v, want the tenant of the test among the identifiers", ids, err)
		}
		return nil
	}))
}

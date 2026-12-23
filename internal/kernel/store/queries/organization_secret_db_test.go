package queries_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// organizationSecretStatements exercises the statements of the secrets of an organization that modules own
// (migration 0033): written by the administration in the organization's session, read by the gateway role in the
// session of one of its tenants, sealed again by the worker.
func organizationSecretStatements(c context.Context, t *testing.T, d *dbtest.Database, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	admin, gateway, worker := d.Open(t, store.RoleAdmin), d.Open(t, store.RoleGateway), d.Open(t, store.RoleWorker)
	org := d.NewOrganization(t)
	d.SeedOrganizationKEK(t, org)
	tid := d.SeedOrganizationTenant(t, org, "secret-statements")
	const id, purpose = "0192f0f0-6666-7000-8000-000000000001", "statements/secret"
	sealed := make([]byte, 40)

	err := admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		mark("PutOrganizationSecretRecord")
		n, err := queries.New(tx).PutOrganizationSecretRecord(c, queries.PutOrganizationSecretRecordParams{
			Organization: org.String(), ID: id, Purpose: purpose, Sealed: sealed, KeyVersion: 1})
		if err != nil || n != 1 {
			t.Errorf("PutOrganizationSecretRecord: %d %v", n, err)
		}
		return err
	})
	if err != nil {
		t.Fatalf("the statement of the administration: %v", err)
	}
	err = gateway.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		mark("TenantOrganizationSecret")
		rows, err := queries.New(tx).TenantOrganizationSecret(c, queries.TenantOrganizationSecretParams{ID: id, Purpose: purpose})
		if err != nil || len(rows) != 1 || rows[0].OrganizationID != org.String() || rows[0].KeyVersion != 1 || len(rows[0].Sealed) != 40 {
			t.Errorf("TenantOrganizationSecret: %+v %v", rows, err)
		}
		return err
	})
	if err != nil {
		t.Fatalf("the statement of the gateway: %v", err)
	}
	err = worker.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ListStaleOrganizationSecrets")
		rows, err := q.ListStaleOrganizationSecrets(c, queries.ListStaleOrganizationSecretsParams{Organization: org.String(), KeyVersion: 2})
		if err != nil || len(rows) != 1 || rows[0].ID != id || rows[0].Purpose != purpose || time.Since(rows[0].SetAt) > time.Minute {
			t.Errorf("ListStaleOrganizationSecrets: %+v %v", rows, err)
			return err
		}
		mark("ResealOrganizationSecretRecord")
		n, err := q.ResealOrganizationSecretRecord(c, queries.ResealOrganizationSecretRecordParams{
			Organization: org.String(), ID: id, Sealed: sealed, KeyVersion: 1, SetAt: rows[0].SetAt})
		if err != nil || n != 1 {
			t.Errorf("ResealOrganizationSecretRecord: %d %v", n, err)
		}
		return err
	})
	if err != nil {
		t.Fatalf("the statements of the worker: %v", err)
	}
	err = admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ListOrganizationSecretTimes")
		times, err := q.ListOrganizationSecretTimes(c, queries.ListOrganizationSecretTimesParams{Organization: org.String(), Purpose: purpose})
		if err != nil || len(times) != 1 || times[0].ID != id {
			t.Errorf("ListOrganizationSecretTimes: %+v %v", times, err)
			return err
		}
		mark("DeleteOrganizationSecretRecord")
		n, err := q.DeleteOrganizationSecretRecord(c, queries.DeleteOrganizationSecretRecordParams{Organization: org.String(), ID: id, Purpose: purpose})
		if err != nil || n != 1 {
			t.Errorf("DeleteOrganizationSecretRecord: %d %v", n, err)
		}
		return err
	})
	if err != nil {
		t.Fatalf("the statements of the administration: %v", err)
	}
}

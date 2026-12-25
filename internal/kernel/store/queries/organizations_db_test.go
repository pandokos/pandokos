package queries_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/test/dbtest"
)

// organizationStatements is the part of T-230 that sprint 13.1 adds: each of the thirty-six statements of
// organizations.sql is called, in the scope its comment names, and what it returns is compared with what the
// others wrote.
func organizationStatements(c context.Context, t *testing.T, d *dbtest.Database, admin *store.DB, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	worker := d.Open(t, store.RoleWorker)
	super := d.Super(t)
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	parse := func(id string) organization.ID {
		t.Helper()
		o, err := organization.ParseID(id)
		must("ParseID", err)
		return o
	}
	var orgA, orgB queries.PandokosOrganization
	var a, b organization.ID

	// The organization row, in the platform scope.
	must("organization statements", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		mark("CreateOrganization")
		if orgA, err = q.CreateOrganization(c, queries.CreateOrganizationParams{Name: "org-a", DisplayName: "Organisation ünï A", MaxTenants: 3, BillingCurrency: "EUR"}); err != nil {
			return err
		}
		if orgA.State != "active" || orgA.Name != "org-a" || orgA.DisplayName != "Organisation ünï A" || orgA.MaxTenants != 3 || orgA.BillingCurrency != "EUR" ||
			len(orgA.ID) != 36 || orgA.CreatedAt.IsZero() || !orgA.StateChangedAt.Equal(orgA.CreatedAt) {
			t.Errorf("CreateOrganization: %+v", orgA)
		}
		time.Sleep(3 * time.Millisecond) // the order of identifiers is the order of milliseconds
		if orgB, err = q.CreateOrganization(c, queries.CreateOrganizationParams{Name: "aaa-org-b", MaxTenants: 1}); err != nil {
			return err
		}
		a, b = parse(orgA.ID), parse(orgB.ID)
		mark("GetOrganization")
		got, err := q.GetOrganization(c, orgA.ID)
		if err != nil || got != orgA {
			t.Errorf("GetOrganization: %+v %v", got, err)
		}
		mark("LockOrganizationShared")
		if got, err = q.LockOrganizationShared(c, orgA.ID); err != nil || got != orgA {
			t.Errorf("LockOrganizationShared: %+v %v", got, err)
		}
		mark("LockOrganization")
		if got, err = q.LockOrganization(c, orgA.ID); err != nil || got != orgA {
			t.Errorf("LockOrganization: %+v %v", got, err)
		}
		mark("GetOrganizationByName")
		if got, err = q.GetOrganizationByName(c, "org-a"); err != nil || got != orgA {
			t.Errorf("GetOrganizationByName: %+v %v", got, err)
		}
		if _, err = q.GetOrganizationByName(c, "nobody"); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("GetOrganizationByName of an unknown name: %v", err)
		}
		mark("ListOrganizations")
		// The tenants that the earlier statements seeded have organizations of their own, listed with these two.
		for _, sortBy := range []string{"created_at", "-created_at", "name", "-name"} {
			all, err := q.ListOrganizations(c, queries.ListOrganizationsParams{AfterID: zeroID, Sort: sortBy, PageSize: 100})
			var mine []string
			for _, o := range all {
				if o.ID == orgA.ID || o.ID == orgB.ID {
					mine = append(mine, o.ID)
				}
			}
			if err != nil || len(mine) != 2 || len(all) >= 100 {
				t.Errorf("ListOrganizations %s: %d rows, %d of the two, %v", sortBy, len(all), len(mine), err)
				return nil
			}
			wantFirst := map[string]string{"created_at": orgA.ID, "-created_at": orgB.ID, "name": orgB.ID, "-name": orgA.ID}[sortBy]
			if mine[0] != wantFirst {
				t.Errorf("ListOrganizations %s: first of the two is %s, want %s", sortBy, mine[0], wantFirst)
			}
			next, err := q.ListOrganizations(c, queries.ListOrganizationsParams{Sort: sortBy, PageSize: 100, After: true, AfterID: all[0].ID, AfterName: all[0].Name})
			if err != nil || !slices.Equal(next, all[1:]) {
				t.Errorf("ListOrganizations %s after the first: %+v %v", sortBy, next, err)
			}
		}
		if one, err := q.ListOrganizations(c, queries.ListOrganizationsParams{AfterID: zeroID, Sort: "name", PageSize: 10, Name: "org-a", State: "active"}); err != nil || len(one) != 1 || one[0].ID != orgA.ID {
			t.Errorf("ListOrganizations by name and state: %+v %v", one, err)
		}
		if none, err := q.ListOrganizations(c, queries.ListOrganizationsParams{AfterID: zeroID, Sort: "name", PageSize: 10, State: "suspended"}); err != nil || len(none) != 0 {
			t.Errorf("ListOrganizations by another state: %+v %v", none, err)
		}
		mark("UpdateOrganization")
		upd, err := q.UpdateOrganization(c, queries.UpdateOrganizationParams{ID: orgA.ID, SetMaxTenants: true, MaxTenants: 5})
		if err != nil || upd.MaxTenants != 5 || upd.Name != "org-a" || upd.DisplayName != orgA.DisplayName || upd.BillingCurrency != "EUR" {
			t.Errorf("UpdateOrganization (maximum only): %+v %v", upd, err)
		}
		upd, err = q.UpdateOrganization(c, queries.UpdateOrganizationParams{ID: orgA.ID, SetName: true, Name: "org-a", SetDisplayName: true, DisplayName: "", SetBillingCurrency: true, BillingCurrency: "", SetMaxTenants: true, MaxTenants: 3})
		if err != nil || upd.DisplayName != "" || upd.BillingCurrency != "" || upd.MaxTenants != 3 || upd.UpdatedAt.Before(orgA.UpdatedAt) {
			t.Errorf("UpdateOrganization (everything): %+v %v", upd, err)
		}
		orgA = upd
		return nil
	}))

	// The first administrator's key and a row in the log, in the platform scope.
	hash := make([]byte, 32)
	hash[0], hash[1] = 0x00, '\\'
	expires := usec(time.Now().Add(48 * time.Hour))
	must("platform writes", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("InsertOrganizationKey")
		acct, err := q.CreateOrganizationServiceAccount(c, queries.CreateOrganizationServiceAccountParams{OrganizationID: orgA.ID, Name: "first", Roles: []string{"organization-admin", "organization-auditor"}})
		if err != nil {
			return err
		}
		k, err := q.InsertOrganizationKey(c, queries.InsertOrganizationKeyParams{OrganizationID: orgA.ID, KeyID: "oaaaaaaaaaaaaaaab", Description: "the first", ServiceAccountID: acct.ID, SecretHash: hash, ExpiresAt: &expires})
		if err != nil {
			return err
		}
		if k.State != "active" || k.OrganizationID != orgA.ID || len(k.Roles) != 2 || k.Roles[1] != "organization-auditor" || k.Description != "the first" || len(k.ID) != 36 {
			t.Errorf("InsertOrganizationKey: %+v", k)
		}
		equalTime(t, "InsertOrganizationKey expires_at", k.ExpiresAt, &expires)
		mark("InsertOrganizationAuditEvent")
		return q.InsertOrganizationAuditEvent(c, queries.InsertOrganizationAuditEventParams{
			OrganizationID: orgA.ID, ActorType: "platform", ActorName: "operator", Action: "organization.create", ResourceType: "organization",
			ResourceID: orgA.ID, Outcome: "success", RequestID: "req-1301", Reason: "ünï", Detail: `{"max_tenants": 3}`})
	}))

	// In the organization's own scope.
	var tid string
	must("organization A", admin.WithOrganization(c, a, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		stranger := "0192f0f0-5555-7000-8000-0000000000bb"
		mark("OrganizationOwnsTenant")
		if owns, err := q.OrganizationOwnsTenant(c, stranger); err != nil || owns {
			t.Errorf("OrganizationOwnsTenant of a stranger: %v %v", owns, err)
		}
		mark("CreateOrganizationTenant")
		var err error
		if tid, err = q.CreateOrganizationTenant(c, queries.CreateOrganizationTenantParams{Name: "org-tenant-1", DisplayName: "Ténant", TimeZone: "Europe/Rome", ExternalReference: "crm-1"}); err != nil {
			return err
		}
		if owns, err := q.OrganizationOwnsTenant(c, tid); err != nil || !owns {
			t.Errorf("OrganizationOwnsTenant of its tenant: %v %v", owns, err)
		}
		mark("SetOrganizationTenantState")
		if prev, err := q.SetOrganizationTenantState(c, queries.SetOrganizationTenantStateParams{Tenant: tid, ToState: "active"}); err != nil || prev != "provisioning" {
			t.Errorf("SetOrganizationTenantState: %q %v", prev, err)
		}
		mark("UpdateOrganizationTenant")
		if err := q.UpdateOrganizationTenant(c, queries.UpdateOrganizationTenantParams{Tenant: tid, Name: ptr("org-tenant-1b"), DisplayName: ptr("Ténant b"), ExternalReference: ptr("crm-1b")}); err != nil {
			return err
		}
		mark("ListOrganizationTenants")
		one, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{Tenant: &tid, PageSize: 10})
		if err != nil || len(one) != 1 {
			t.Errorf("ListOrganizationTenants of one: %d rows, %v", len(one), err)
			return nil
		}
		if r := one[0]; r.ID != tid || r.Name != "org-tenant-1b" || r.DisplayName != "Ténant b" || r.ExternalReference != "crm-1b" || r.TimeZone != "Europe/Rome" ||
			r.State != "active" || r.SuspendedBy != "" || r.DeletionState != "" || r.CreatedAt.IsZero() || r.StateChangedAt.IsZero() {
			t.Errorf("ListOrganizationTenants: %+v", r)
		}
		second, err := q.CreateOrganizationTenant(c, queries.CreateOrganizationTenantParams{Name: "org-tenant-2", TimeZone: "UTC"})
		if err != nil {
			return err
		}
		all, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{PageSize: 10})
		if err != nil || len(all) != 2 {
			t.Errorf("ListOrganizationTenants: %d rows, %v", len(all), err)
			return nil
		}
		if rest, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{AfterID: &all[0].ID, PageSize: 10}); err != nil || len(rest) != 1 || rest[0].ID != all[1].ID {
			t.Errorf("ListOrganizationTenants after the first: %+v %v", rest, err)
		}
		if _, err := q.SetOrganizationTenantState(c, queries.SetOrganizationTenantStateParams{Tenant: second, ToState: "active"}); err != nil {
			return err
		}
		mark("RequestOrganizationTenantDeletion")
		notBefore, err := q.RequestOrganizationTenantDeletion(c, queries.RequestOrganizationTenantDeletionParams{
			Tenant: tid, Reason: "ünï", ByType: "service_account", ByID: "oaaaaaaaaaaaaaaab", ByName: "the first", RequestID: "req-1302", Grace: store.Interval(time.Hour)})
		if err != nil || time.Until(notBefore) < 50*time.Minute || time.Until(notBefore) > 70*time.Minute {
			t.Errorf("RequestOrganizationTenantDeletion: %v %v", notBefore, err)
		}
		if r, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{Tenant: &tid, PageSize: 1}); err != nil || len(r) != 1 || r[0].State != "suspended" || r[0].SuspendedBy != "organization" || r[0].DeletionState != "scheduled" || !r[0].DeletionNotBefore.Equal(notBefore) {
			t.Errorf("a tenant with a deletion request: %+v %v", r, err)
		}
		mark("CancelOrganizationTenantDeletion")
		if cancelled, err := q.CancelOrganizationTenantDeletion(c, tid); err != nil || !cancelled {
			t.Errorf("CancelOrganizationTenantDeletion: %v %v", cancelled, err)
		}
		if cancelled, err := q.CancelOrganizationTenantDeletion(c, tid); err != nil || cancelled {
			t.Errorf("CancelOrganizationTenantDeletion again: %v %v", cancelled, err)
		}

		// Keys, in the organization's scope.
		mark("GetOrganizationKeyByKeyID")
		got, err := q.GetOrganizationKeyByKeyID(c, "oaaaaaaaaaaaaaaab")
		if err != nil || got.KeyID != "oaaaaaaaaaaaaaaab" || string(got.SecretHash) != string(hash) || got.State != "active" || got.RevokedAt != nil {
			t.Errorf("GetOrganizationKeyByKeyID: %+v %v", got, err)
		}
		if _, err = q.GetOrganizationKeyByKeyID(c, "oaaaaaaaaaaaaaaaz"); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("GetOrganizationKeyByKeyID of an unknown key: %v", err)
		}
		time.Sleep(3 * time.Millisecond)
		acct2, err := q.CreateOrganizationServiceAccount(c, queries.CreateOrganizationServiceAccountParams{OrganizationID: orgA.ID, Name: "second", Roles: []string{"organization-auditor"}})
		if err != nil {
			t.Fatal(err)
		}
		k2, err := q.InsertOrganizationKey(c, queries.InsertOrganizationKeyParams{OrganizationID: orgA.ID, KeyID: "oaaaaaaaaaaaaaaac", ServiceAccountID: acct2.ID, SecretHash: hash})
		if err != nil || k2.ExpiresAt != nil || k2.Description != "" {
			t.Errorf("InsertOrganizationKey in the organization's scope: %+v %v", k2, err)
		}
		mark("ListOrganizationKeys")
		for _, sortBy := range []string{"created_at", "-created_at"} {
			ks, err := q.ListOrganizationKeys(c, queries.ListOrganizationKeysParams{AfterID: zeroID, Sort: sortBy, PageSize: 10})
			if err != nil || len(ks) != 2 {
				t.Errorf("ListOrganizationKeys %s: %d rows, %v", sortBy, len(ks), err)
				continue
			}
			wantFirst := map[string]string{"created_at": got.ID, "-created_at": k2.ID}[sortBy]
			if ks[0].ID != wantFirst {
				t.Errorf("ListOrganizationKeys %s: first is %s, want %s", sortBy, ks[0].ID, wantFirst)
			}
			next, err := q.ListOrganizationKeys(c, queries.ListOrganizationKeysParams{Sort: sortBy, PageSize: 10, After: true, AfterID: ks[0].ID})
			if err != nil || len(next) != 1 || next[0].ID != ks[1].ID {
				t.Errorf("ListOrganizationKeys %s after the first: %+v %v", sortBy, next, err)
			}
		}
		mark("GetOrganizationKey")
		if one, err := q.GetOrganizationKey(c, "oaaaaaaaaaaaaaaac"); err != nil || one.ID != k2.ID || one.State != "active" || len(one.Roles) != 1 {
			t.Errorf("GetOrganizationKey: %+v %v", one, err)
		}
		if _, err = q.GetOrganizationKey(c, "oaaaaaaaaaaaaaaaz"); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("GetOrganizationKey of an unknown key: %v", err)
		}
		mark("RevokeOrganizationKey")
		if n, err := q.RevokeOrganizationKey(c, "oaaaaaaaaaaaaaaac"); err != nil || n != 1 {
			t.Errorf("RevokeOrganizationKey: %d %v", n, err)
		}
		if n, err := q.RevokeOrganizationKey(c, "oaaaaaaaaaaaaaaac"); err != nil || n != 0 {
			t.Errorf("RevokeOrganizationKey again: %d %v", n, err)
		}
		if ks, err := q.ListOrganizationKeys(c, queries.ListOrganizationKeysParams{AfterID: zeroID, Sort: "created_at", PageSize: 10, State: "revoked"}); err != nil || len(ks) != 1 || ks[0].State != "revoked" || ks[0].RevokedAt == nil {
			t.Errorf("ListOrganizationKeys revoked: %+v %v", ks, err)
		}
		if ks, err := q.ListOrganizationKeys(c, queries.ListOrganizationKeysParams{AfterID: zeroID, Sort: "created_at", PageSize: 10, State: "active"}); err != nil || len(ks) != 1 || ks[0].KeyID != "oaaaaaaaaaaaaaaab" {
			t.Errorf("ListOrganizationKeys active: %+v %v", ks, err)
		}

		// The log: a row of the organization, then the list and the head.
		if err := q.InsertOrganizationAuditEvent(c, queries.InsertOrganizationAuditEventParams{
			OrganizationID: orgA.ID, ActorType: "service_account", ActorID: "sa-1", ActorName: "admin", KeyID: "oaaaaaaaaaaaaaaab", Action: "tenant.create",
			ResourceType: "tenant", ResourceID: tid, Outcome: "success", RequestID: "req-1303", Detail: `{"name": "org-tenant-1"}`}); err != nil {
			return err
		}
		mark("ListOrganizationAuditEvents")
		evs, err := q.ListOrganizationAuditEvents(c, queries.ListOrganizationAuditEventsParams{BeforeSeq: 1 << 40, PageSize: 10})
		if err != nil || len(evs) != 2 || evs[0].Seq != 2 || evs[1].Seq != 1 {
			t.Fatalf("ListOrganizationAuditEvents: %+v %v", evs, err)
		}
		if e := evs[0]; e.Action != "tenant.create" || e.ActorType != "service_account" || e.KeyID != "oaaaaaaaaaaaaaaab" || e.ResourceID != tid || len(e.Hash) != 32 || len(e.PrevHash) != 32 || e.Detail == "" {
			t.Errorf("the row of the tenant: %+v", e)
		}
		mark("ExportOrganizationAuditEvents")
		if rows, err := q.ExportOrganizationAuditEvents(c, queries.ExportOrganizationAuditEventsParams{AfterSeq: 0, ToSeq: 1 << 40, PageSize: 10}); err != nil || len(rows) != 2 || rows[0].Seq != 1 || rows[1].Seq != 2 {
			t.Errorf("ExportOrganizationAuditEvents: %+v %v", rows, err)
		}
		if rows, err := q.ExportOrganizationAuditEvents(c, queries.ExportOrganizationAuditEventsParams{AfterSeq: 1, ToSeq: 1 << 40, PageSize: 10}); err != nil || len(rows) != 1 || rows[0].Seq != 2 {
			t.Errorf("ExportOrganizationAuditEvents after seq 1: %+v %v", rows, err)
		}
		before := evs[0].OccurredAt
		for what, params := range map[string]queries.ListOrganizationAuditEventsParams{
			"action":        {Action: "tenant.create"},
			"action prefix": {Action: "tenant."},
			"resource type": {ResourceType: "tenant"},
			"resource id":   {ResourceID: tid},
			"actor type":    {ActorType: "service_account"},
			"actor id":      {ActorID: "sa-1"},
			"outcome":       {Outcome: "success", RequestID: "req-1303"},
			"time":          {FromAt: &before, ToAt: ptr(before.Add(time.Hour))},
		} {
			params.BeforeSeq, params.PageSize = 1<<40, 10
			if rows, err := q.ListOrganizationAuditEvents(c, params); err != nil || len(rows) != 1 || rows[0].Seq != 2 {
				t.Errorf("ListOrganizationAuditEvents by %s: %d rows, %v", what, len(rows), err)
			}
		}
		if rows, err := q.ListOrganizationAuditEvents(c, queries.ListOrganizationAuditEventsParams{BeforeSeq: 2, PageSize: 10}); err != nil || len(rows) != 1 || rows[0].Seq != 1 {
			t.Errorf("ListOrganizationAuditEvents before seq 2: %d rows, %v", len(rows), err)
		}
		mark("GetOrganizationAuditHead")
		head, err := q.GetOrganizationAuditHead(c)
		if err != nil || head.Seq != 2 || string(head.Hash) != string(evs[0].Hash) || head.AnchorSeq != 1 || len(head.AnchorHash) != 32 {
			t.Errorf("GetOrganizationAuditHead: %+v %v", head, err)
		}
		return nil
	}))
	must("organization B reads nothing of A", admin.WithOrganization(c, b, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		if _, err := q.GetOrganizationAuditHead(c); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("the head of B: %v", err)
		}
		if rows, err := q.ListOrganizationTenants(c, queries.ListOrganizationTenantsParams{PageSize: 10}); err != nil || len(rows) != 0 {
			t.Errorf("the tenants of B: %d, %v", len(rows), err)
		}
		return nil
	}))
	tenantID, err := tenant.ParseID(tid)
	must("ParseID", err)

	// What the platform does with a tenant of an organization, and without a scope.
	must("platform reads", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("OrganizationOfTenant")
		if got, err := q.OrganizationOfTenant(c, tid); err != nil || got != orgA.ID {
			t.Errorf("OrganizationOfTenant: %q %v", got, err)
		}
		if _, err := q.OrganizationOfTenant(c, "0192f0f0-5555-7000-8000-0000000000bb"); !errors.Is(err, store.ErrNoRows) {
			t.Errorf("OrganizationOfTenant of a stranger: %v", err)
		}
		mark("OrganizationTenantCounts")
		if rows, err := q.OrganizationTenantCounts(c, []string{orgA.ID}); err != nil || len(rows) != 1 || rows[0].OrganizationID != orgA.ID || rows[0].Tenants != 2 {
			t.Errorf("OrganizationTenantCounts: %+v %v", rows, err)
		}
		mark("OrganizationsOfTenants")
		if rows, err := q.OrganizationsOfTenants(c, []string{tid}); err != nil || len(rows) != 1 || rows[0].TenantID != tid || rows[0].OrganizationID != orgA.ID {
			t.Errorf("OrganizationsOfTenants: %+v %v", rows, err)
		}
		mark("ClearOrganizationSuspension")
		if n, err := q.ClearOrganizationSuspension(c, tid); err != nil || n != 1 { // the deletion request suspended it, and the cancel kept it so
			t.Errorf("ClearOrganizationSuspension: %d %v", n, err)
		}
		if n, err := q.ClearOrganizationSuspension(c, tid); err != nil || n != 0 {
			t.Errorf("ClearOrganizationSuspension again: %d %v", n, err)
		}
		return nil
	}))
	must("no scope", admin.Unscoped(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("LookupOrganizationKey")
		if got, err := q.LookupOrganizationKey(c, "oaaaaaaaaaaaaaaab"); err != nil || got != orgA.ID {
			t.Errorf("LookupOrganizationKey: %q %v", got, err)
		}
		if got, err := q.LookupOrganizationKey(c, "oaaaaaaaaaaaaaaaz"); err != nil || got != "" {
			t.Errorf("LookupOrganizationKey of an unknown key: %q %v", got, err)
		}
		mark("RecordOrganizationAuthFailure")
		if ok, err := q.RecordOrganizationAuthFailure(c, queries.RecordOrganizationAuthFailureParams{KeyID: "oaaaaaaaaaaaaaaab", Reason: "bad_secret", RequestID: "0123456789abcdef0123456789abcdef"}); err != nil || !ok {
			t.Errorf("RecordOrganizationAuthFailure: %v %v", ok, err)
		}
		if ok, err := q.RecordOrganizationAuthFailure(c, queries.RecordOrganizationAuthFailureParams{KeyID: "oaaaaaaaaaaaaaaaz", Reason: "bad_secret", RequestID: "0123456789abcdef0123456789abcdef"}); err != nil || ok {
			t.Errorf("RecordOrganizationAuthFailure of an unknown key: %v %v", ok, err)
		}
		mark("UpgradeCompleted")
		if v, err := q.UpgradeCompleted(c); err != nil || v != 0 {
			t.Errorf("UpgradeCompleted before completion: %d %v", v, err)
		}
		return nil
	}))

	// The key-encryption key of the organization, in the platform scope, and the tenant's own view of it.
	var active string
	must("the active key version", super.QueryRow(c, `SELECT id FROM pandokos.kek_version WHERE state = 'active'`).Scan(&active))
	wrapped := make([]byte, 61)
	wrapped[0] = 0x00
	must("keys of the organization", worker.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("InsertOrganizationKEK")
		if n, err := q.InsertOrganizationKEK(c, queries.InsertOrganizationKEKParams{OrganizationID: orgA.ID, Version: 1, KekVersion: active, WrappedKey: wrapped}); err != nil || n != 1 {
			t.Errorf("InsertOrganizationKEK: %d %v", n, err)
		}
		mark("ListOrganizationKEKs")
		rows, err := q.ListOrganizationKEKs(c, &orgA.ID)
		if err != nil || len(rows) != 1 || rows[0].Version != 1 || rows[0].State != "active" || rows[0].KekVersion == nil || *rows[0].KekVersion != active || string(rows[0].WrappedKey) != string(wrapped) || rows[0].RetiredAt != nil {
			t.Errorf("ListOrganizationKEKs: %+v %v", rows, err)
		}
		if rows, err = q.ListOrganizationKEKs(c, nil); err != nil || len(rows) != 1 {
			t.Errorf("ListOrganizationKEKs of every organization: %+v %v", rows, err)
		}
		if rows, err = q.ListOrganizationKEKs(c, &orgB.ID); err != nil || len(rows) != 0 {
			t.Errorf("ListOrganizationKEKs of B: %+v %v", rows, err)
		}
		mark("RewrapOrganizationKEK")
		again := make([]byte, 61)
		again[0], again[60] = 0x01, 0x7f
		if n, err := q.RewrapOrganizationKEK(c, queries.RewrapOrganizationKEKParams{OrganizationID: orgA.ID, Version: 1, KekVersion: active, WrappedKey: again}); err != nil || n != 1 {
			t.Errorf("RewrapOrganizationKEK: %d %v", n, err)
		}
		mark("OrganizationKEKUsage")
		if u, err := q.OrganizationKEKUsage(c, orgA.ID); err != nil || len(u) != 0 {
			t.Errorf("OrganizationKEKUsage with no data key: %+v %v", u, err)
		}
		return nil
	}))
	must("a data key under the key", admin.WithTenant(c, tenantID, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		dk := make([]byte, 65)
		dk[0], dk[4] = 3, 1
		if n, err := q.CreateDataKey(c, queries.CreateDataKeyParams{TenantID: tid, Version: 1, KekVersion: active, WrappedKey: dk}); err != nil || n != 1 {
			t.Errorf("CreateDataKey in the organization form: %d %v", n, err)
		}
		mark("TenantOrganizationKEK")
		rows, err := q.TenantOrganizationKEK(c, nil)
		if err != nil || len(rows) != 1 || rows[0].OrganizationID != orgA.ID || rows[0].Version != 1 || rows[0].State != "active" || rows[0].KekVersion != active || len(rows[0].WrappedKey) != 61 {
			t.Errorf("TenantOrganizationKEK: %+v %v", rows, err)
		}
		one := int32(1)
		if rows, err = q.TenantOrganizationKEK(c, &one); err != nil || len(rows) != 1 {
			t.Errorf("TenantOrganizationKEK of version 1: %+v %v", rows, err)
		}
		return nil
	}))
	must("usage and retirement", worker.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		if u, err := q.OrganizationKEKUsage(c, orgA.ID); err != nil || len(u) != 1 || u[0].Version != 1 || u[0].DataKeys != 1 {
			t.Errorf("OrganizationKEKUsage: %+v %v", u, err)
		}
		mark("SetOrganizationKEKState")
		if n, err := q.SetOrganizationKEKState(c, queries.SetOrganizationKEKStateParams{OrganizationID: orgA.ID, Version: 1, State: "retiring"}); err != nil || n != 1 {
			t.Errorf("SetOrganizationKEKState: %d %v", n, err)
		}
		mark("RetireOrganizationKEKs")
		if n, err := q.RetireOrganizationKEKs(c, orgA.ID); err != nil || n != 0 {
			t.Errorf("RetireOrganizationKEKs of a version in use: %d %v", n, err)
		}
		return nil
	}))

	// Retention, in the organization's scope, by the worker.
	must("retention", worker.WithOrganization(c, a, func(c context.Context, tx store.Tx) error {
		mark("OrganizationRetention")
		if n, err := queries.New(tx).OrganizationRetention(c, 12); err != nil || n != 0 {
			t.Errorf("OrganizationRetention: %d %v", n, err)
		}
		return nil
	}))

	// Adoption, and the end of an organization that has no tenant.
	var stranger string
	must("a tenant without organization", super.QueryRow(c, `INSERT INTO pandokos.tenant (name) VALUES ('adoptee-1301') RETURNING id::text`).Scan(&stranger))
	must("adoption and erasure", worker.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("AdoptTenants")
		if n, err := q.AdoptTenants(c); err != nil || n < 1 { // the tenants that the earlier statements made have none either
			t.Errorf("AdoptTenants: %d %v", n, err)
		}
		if n, err := q.AdoptTenants(c); err != nil || n != 0 {
			t.Errorf("AdoptTenants again: %d %v", n, err)
		}
		if got, err := q.OrganizationOfTenant(c, stranger); err != nil || got == "" || got == orgA.ID {
			t.Errorf("the adoptee's organization: %q %v", got, err)
		}
		mark("EraseOrganization")
		if got, err := q.EraseOrganization(c, orgB.ID); err != nil || got != "active" {
			t.Errorf("EraseOrganization of an active organization: %q %v", got, err)
		}
		return nil
	}))
	must("an organization's end", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("SetOrganizationState")
		if n, err := q.SetOrganizationState(c, queries.SetOrganizationStateParams{Organization: orgA.ID, ToState: "suspended"}); err != nil || n != 1 { // the tenant that a cancelled deletion left suspended is not active: only the second one
			t.Errorf("SetOrganizationState suspended: %d %v", n, err)
		}
		if n, err := q.SetOrganizationState(c, queries.SetOrganizationStateParams{Organization: orgA.ID, ToState: "active"}); err != nil || n != 1 {
			t.Errorf("SetOrganizationState active: %d %v", n, err)
		}
		if n, err := q.SetOrganizationState(c, queries.SetOrganizationStateParams{Organization: orgB.ID, ToState: "deleting"}); err != nil || n != 0 {
			t.Errorf("SetOrganizationState deleting: %d %v", n, err)
		}
		return nil
	}))
	must("erasure", worker.Platform(c, func(c context.Context, tx store.Tx) error {
		if got, err := queries.New(tx).EraseOrganization(c, orgB.ID); err != nil || got != "erased" {
			t.Errorf("EraseOrganization: %q %v", got, err)
		}
		return nil
	}))
	must("organization B is deleted", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		if got, err := queries.New(tx).GetOrganization(c, orgB.ID); err != nil || got.State != "deleted" {
			t.Errorf("GetOrganization after the erasure: %+v %v", got, err)
		}
		return nil
	}))

	// The record of the upgrade.
	var version int32
	must("the schema version", super.QueryRow(c, `SELECT max(version) FROM pandokos.schema_migration`).Scan(&version))
	must("completion", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("CompleteUpgrade")
		if got, err := q.CompleteUpgrade(c, queries.CompleteUpgradeParams{SchemaVersion: version, Actor: "test"}); err != nil || got != "completed" {
			t.Errorf("CompleteUpgrade: %q %v", got, err)
		}
		if got, err := q.CompleteUpgrade(c, queries.CompleteUpgradeParams{SchemaVersion: version, Actor: "test"}); err != nil || got != "unchanged" {
			t.Errorf("CompleteUpgrade again: %q %v", got, err)
		}
		if v, err := q.UpgradeCompleted(c); err != nil || v != version {
			t.Errorf("UpgradeCompleted after completion: %d %v", v, err)
		}
		return nil
	}))
}

func ptr[T any](v T) *T { return &v }

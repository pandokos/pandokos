package queries_test

import (
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// governanceStatements is the part of T-230 that sprint 13.3 adds: each of the thirty-one statements of governance.sql
// is called in the scope and the pool its comment names.
func governanceStatements(c context.Context, t *testing.T, d *dbtest.Database, admin, gateway *store.DB, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	worker := d.Open(t, store.RoleWorker)
	org := dbtest.NewOrganization(t, d)
	d.SeedOrganizationKEK(t, org)
	tid := d.SeedOrganizationTenant(t, org, "governance-tenant")
	other := d.SeedOrganizationTenant(t, org, "governance-other")
	var providerID, modelID, platformRule string

	must("platform: converted state, catalogue, grants, time zone", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("GovernanceConverted")
		if _, err := q.GovernanceConverted(c); err != nil {
			return err
		}
		mark("ConvertGovernance")
		if _, err := q.ConvertGovernance(c); err != nil {
			return err
		}
		p, err := q.CreateProvider(c, queries.CreateProviderParams{Name: "synthetic-governance", ApiFamily: "openai", Enabled: true, StreamUsageOption: "add"})
		if err != nil {
			return err
		}
		providerID = p.ID
		modelID, err = q.CreateModel(c, queries.CreateModelParams{ProviderID: providerID, Name: "governance-model", UpstreamID: "governance-model",
			Status: "active", Availability: "selected", Capabilities: []string{"text"}})
		if err != nil {
			return err
		}

		mark("GrantModelToOrganization")
		if n, err := q.GrantModelToOrganization(c, queries.GrantModelToOrganizationParams{ModelID: modelID, OrganizationID: org.String()}); err != nil || n != 1 {
			t.Errorf("GrantModelToOrganization: %d %v, want 1", n, err)
		}
		mark("GetModelOrganizationGrant")
		if g, err := q.GetModelOrganizationGrant(c, queries.GetModelOrganizationGrantParams{ModelID: modelID, OrganizationID: org.String()}); err != nil || g.OrganizationID != org.String() {
			t.Errorf("GetModelOrganizationGrant: %+v %v", g, err)
		}
		mark("ListModelOrganizationGrants")
		if g, err := q.ListModelOrganizationGrants(c, queries.ListModelOrganizationGrantsParams{ModelID: modelID, AfterID: zeroID, PageSize: 10}); err != nil || len(g) != 1 || g[0].OrganizationID != org.String() {
			t.Errorf("ListModelOrganizationGrants: %+v %v", g, err)
		}

		mark("SetOrganizationLimitTimeZone")
		if err := q.SetOrganizationLimitTimeZone(c, queries.SetOrganizationLimitTimeZoneParams{OrganizationID: org.String(), TimeZone: "Europe/Rome"}); err != nil {
			return err
		}
		mark("GetOrganizationLimitTimeZone")
		if z, err := q.GetOrganizationLimitTimeZone(c, org.String()); err != nil || z != "Europe/Rome" {
			t.Errorf("GetOrganizationLimitTimeZone: %q %v", z, err)
		}

		mark("CreatePlatformOrganizationLimit")
		orgID := org.String()
		def, err := q.CreatePlatformOrganizationLimit(c, queries.CreatePlatformOrganizationLimitParams{Metric: "requests_per_minute", LimitValue: 100, Enforce: true, Thresholds: []int16{}})
		if err != nil {
			return err
		}
		own, err := q.CreatePlatformOrganizationLimit(c, queries.CreatePlatformOrganizationLimitParams{OrganizationID: &orgID, ProviderID: &providerID, ModelID: &modelID,
			Metric: "tokens_per_day", LimitValue: 1000, Enforce: true, Thresholds: []int16{50}})
		if err != nil {
			return err
		}
		platformRule = own.ID
		if own.OrganizationID == nil || own.Provider != "synthetic-governance" || own.Model != "governance-model" || def.OrganizationID != nil {
			t.Errorf("CreatePlatformOrganizationLimit: %+v %+v", def, own)
		}
		mark("GetPlatformOrganizationLimit")
		if g, err := q.GetPlatformOrganizationLimit(c, own.ID); err != nil || g.LimitValue != 1000 {
			t.Errorf("GetPlatformOrganizationLimit: %+v %v", g, err)
		}
		mark("LockPlatformOrganizationLimit")
		if g, err := q.LockPlatformOrganizationLimit(c, own.ID); err != nil || g.ID != own.ID {
			t.Errorf("LockPlatformOrganizationLimit: %+v %v", g, err)
		}
		mark("ListPlatformOrganizationLimitsPage")
		if l, err := q.ListPlatformOrganizationLimitsPage(c, queries.ListPlatformOrganizationLimitsPageParams{AppliesTo: orgID, Sort: "created_at", AfterID: zeroID, PageSize: 10}); err != nil || len(l) != 1 || l[0].ID != own.ID {
			t.Errorf("ListPlatformOrganizationLimitsPage: %+v %v", l, err)
		}
		mark("UpdatePlatformOrganizationLimit")
		if u, err := q.UpdatePlatformOrganizationLimit(c, queries.UpdatePlatformOrganizationLimitParams{ID: own.ID, LimitValue: 2000, Enforce: true, Thresholds: []int16{50, 90}}); err != nil || u.LimitValue != 2000 || len(u.Thresholds) != 2 {
			t.Errorf("UpdatePlatformOrganizationLimit: %+v %v", u, err)
		}

		mark("PlatformUsageReport")
		if _, err := q.PlatformUsageReport(c, queries.PlatformUsageReportParams{FromTime: time.Now().Add(-time.Hour), ToTime: time.Now().Add(time.Hour), Period: "day"}); err != nil {
			t.Errorf("PlatformUsageReport: %v", err)
		}
		return nil
	}))

	must("the ceiling event is written", gateway.Unscoped(c, func(c context.Context, tx store.Tx) error {
		mark("RecordOrganizationCeilingEvent")
		now := time.Now().UTC().Truncate(time.Hour)
		p := queries.RecordOrganizationCeilingEventParams{OrganizationID: org.String(), Kind: "threshold_reached", RuleID: platformRule, PeriodStart: now, PeriodEnd: now.Add(24 * time.Hour), Percent: 50, Observed: "600"}
		w, err := queries.New(tx).RecordOrganizationCeilingEvent(c, p)
		if err != nil || !w {
			t.Errorf("RecordOrganizationCeilingEvent: %v %v, want written", w, err)
		}
		return nil
	}))

	var rule queries.CreateOrganizationLimitRuleRow
	must("organization session (administration)", admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ListOrganizationPlatformCeilings")
		if l, err := q.ListOrganizationPlatformCeilings(c, queries.ListOrganizationPlatformCeilingsParams{AfterID: zeroID, PageSize: 10, BillingCurrency: "EUR"}); err != nil || len(l) == 0 {
			t.Errorf("ListOrganizationPlatformCeilings: %+v %v", l, err)
		}
		mark("ListOrganizationModelGrants")
		if g, err := q.ListOrganizationModelGrants(c, queries.ListOrganizationModelGrantsParams{AfterID: zeroID, PageSize: 10}); err != nil || len(g) != 1 || g[0].ModelID != modelID {
			t.Errorf("ListOrganizationModelGrants: %+v %v", g, err)
		}
		mark("SetOrganizationGrant")
		if ch, err := q.SetOrganizationGrant(c, queries.SetOrganizationGrantParams{ModelID: modelID, TenantID: tid.String(), Granted: true}); err != nil || !ch {
			t.Errorf("SetOrganizationGrant: %v %v, want changed", ch, err)
		}
		mark("OrganizationCanSeeModel")
		if v, err := q.OrganizationCanSeeModel(c, modelID); err != nil || !v {
			t.Errorf("OrganizationCanSeeModel: %v %v, want visible: the organization holds the model", v, err)
		}
		mark("ListOrganizationTenantGrantsOf")
		if g, err := q.ListOrganizationTenantGrantsOf(c, queries.ListOrganizationTenantGrantsOfParams{ModelIds: []string{modelID}}); err != nil || len(g) != 1 || g[0].TenantID != tid.String() {
			t.Errorf("ListOrganizationTenantGrantsOf: %+v %v", g, err)
		}
		other := "0192f0f0-0000-7000-8000-0000000000aa"
		if g, err := q.ListOrganizationTenantGrantsOf(c, queries.ListOrganizationTenantGrantsOfParams{ModelIds: []string{modelID}, TenantID: &other}); err != nil || len(g) != 0 {
			t.Errorf("ListOrganizationTenantGrantsOf of another tenant: %+v %v", g, err)
		}
		if g, err := q.ListOrganizationTenantGrantsOf(c, queries.ListOrganizationTenantGrantsOfParams{ModelIds: []string{other}}); err != nil || len(g) != 0 {
			t.Errorf("ListOrganizationTenantGrantsOf of another model: %+v %v", g, err)
		}

		mark("CreateOrganizationLimitRule")
		tenantID := tid.String()
		var err error
		if rule, err = q.CreateOrganizationLimitRule(c, queries.CreateOrganizationLimitRuleParams{TenantID: &tenantID, Metric: "requests_per_day", LimitValue: 10, Enforce: true, Thresholds: []int16{}}); err != nil {
			return err
		}
		if _, err = q.CreateOrganizationLimitRule(c, queries.CreateOrganizationLimitRuleParams{Metric: "requests_per_minute", LimitValue: 5, Enforce: true, Thresholds: []int16{}}); err != nil {
			return err
		}
		mark("GetOrganizationLimitRule")
		if g, err := q.GetOrganizationLimitRule(c, rule.ID); err != nil || g.LimitValue != 10 {
			t.Errorf("GetOrganizationLimitRule: %+v %v", g, err)
		}
		mark("LockOrganizationLimitRule")
		if g, err := q.LockOrganizationLimitRule(c, rule.ID); err != nil || g.ID != rule.ID {
			t.Errorf("LockOrganizationLimitRule: %+v %v", g, err)
		}
		mark("ListOrganizationLimitRulesPage")
		if l, err := q.ListOrganizationLimitRulesPage(c, queries.ListOrganizationLimitRulesPageParams{AppliesTo: "", Sort: "created_at", AfterID: zeroID, PageSize: 10}); err != nil || len(l) != 2 {
			t.Errorf("ListOrganizationLimitRulesPage: %+v %v", l, err)
		}
		mark("UpdateOrganizationLimitRule")
		if u, err := q.UpdateOrganizationLimitRule(c, queries.UpdateOrganizationLimitRuleParams{ID: rule.ID, LimitValue: 20, Enforce: true, Thresholds: []int16{}}); err != nil || u.LimitValue != 20 {
			t.Errorf("UpdateOrganizationLimitRule: %+v %v", u, err)
		}
		mark("OrganizationUsageReport")
		if _, err := q.OrganizationUsageReport(c, queries.OrganizationUsageReportParams{FromTime: time.Now().Add(-time.Hour), ToTime: time.Now().Add(time.Hour), Period: "day"}); err != nil {
			t.Errorf("OrganizationUsageReport: %v", err)
		}
		return nil
	}))

	must("organization session (worker)", worker.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		mark("AggregateOrganizationUsageForLimits")
		now := time.Now()
		_, err := queries.New(tx).AggregateOrganizationUsageForLimits(c, queries.AggregateOrganizationUsageForLimitsParams{FromTime: now.Add(-time.Hour), LiveFrom: now.Add(-time.Minute), ToTime: now})
		return err
	}))

	must("the loader of the gateway", gateway.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ListOrganizationLimitRules")
		if l, err := q.ListOrganizationLimitRules(c); err != nil || len(l) != 2 {
			t.Errorf("ListOrganizationLimitRules: %+v %v, want the default and the tenant's rule", l, err)
		}
		mark("LoadOrganizationCeilings")
		if l, err := q.LoadOrganizationCeilings(c); err != nil || len(l) != 2 || l[0].TimeZone != "Europe/Rome" {
			t.Errorf("LoadOrganizationCeilings: %+v %v, want the default and the organization's rule", l, err)
		}
		return nil
	}))
	must("the page of the tenant", admin.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		mark("ListTenantOrganizationLimits")
		if l, err := queries.New(tx).ListTenantOrganizationLimits(c, queries.ListTenantOrganizationLimitsParams{AfterID: zeroID, PageSize: 10}); err != nil || len(l) != 2 {
			t.Errorf("ListTenantOrganizationLimits: %+v %v", l, err)
		}
		return nil
	}))
	_ = other

	must("the erasure of the tenant", worker.WithTenant(c, tid, func(c context.Context, tx store.Tx) error {
		mark("DeleteOrganizationLimitsOfTenant")
		if n, err := queries.New(tx).DeleteOrganizationLimitsOfTenant(c); err != nil || n != 1 {
			t.Errorf("DeleteOrganizationLimitsOfTenant: %d %v, want 1", n, err)
		}
		return nil
	}))

	must("the cleanup of the organization", admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("DeleteOrganizationLimitRule")
		var rest string
		if err := tx.QueryRow(c, `SELECT id::text FROM pandokos.organization_limit_rule LIMIT 1`).Scan(&rest); err != nil {
			return err
		}
		if r, err := q.DeleteOrganizationLimitRule(c, rest); err != nil || r.ID != rest {
			t.Errorf("DeleteOrganizationLimitRule: %+v %v", r, err)
		}
		if ch, err := q.SetOrganizationGrant(c, queries.SetOrganizationGrantParams{ModelID: modelID, TenantID: tid.String(), Granted: false}); err != nil || !ch {
			t.Errorf("SetOrganizationGrant off: %v %v", ch, err)
		}
		return nil
	}))

	must("platform: deletes, revoke, purge", admin.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("DeletePlatformOrganizationLimit")
		if r, err := q.DeletePlatformOrganizationLimit(c, platformRule); err != nil || r.ID != platformRule {
			t.Errorf("DeletePlatformOrganizationLimit: %+v %v", r, err)
		}
		mark("RevokeModelFromOrganization")
		if n, err := q.RevokeModelFromOrganization(c, queries.RevokeModelFromOrganizationParams{ModelID: modelID, OrganizationID: org.String()}); err != nil || n != 0 {
			t.Errorf("RevokeModelFromOrganization: %d %v, want 0 tenant grants removed", n, err)
		}
		if n, err := q.RevokeModelFromOrganization(c, queries.RevokeModelFromOrganizationParams{ModelID: modelID, OrganizationID: org.String()}); err != nil || n != -1 {
			t.Errorf("a second RevokeModelFromOrganization: %d %v, want -1", n, err)
		}
		return nil
	}))
	must("purge", worker.Platform(c, func(c context.Context, tx store.Tx) error {
		mark("PurgeGovernance")
		_, err := queries.New(tx).PurgeGovernance(c)
		return err
	}))
}

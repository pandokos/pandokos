package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// The ceilings of an organization on its tenants run in the session of the organization of the caller, and their audit rows go to
// the organization's log and, for a rule of one tenant, to that tenant's (sprint 13.3, section 5.11). The tenant a body names is
// resolved among the tenants of the organization: another organization's is not found.

func organizationFieldsOf(r queries.GetOrganizationLimitRuleRow) ruleFields {
	return ruleFields{Metric: adminapi.LimitMetric(r.Metric), Value: r.LimitValue, Currency: r.Currency, Enforce: r.Enforce, Thresholds: r.Thresholds}
}

func organizationLimitOut(r queries.GetOrganizationLimitRuleRow, tenantName string) adminapi.OrganizationLimit {
	limit, amount := valueOut(r.Metric, r.LimitValue)
	return adminapi.OrganizationLimit{ID: r.ID, TenantID: organizationOfRule(r.TenantID), TenantName: tenantName, Provider: r.Provider, Model: r.Model,
		Metric: adminapi.LimitMetric(r.Metric), Limit: limit, Amount: amount, Currency: r.Currency, Enforce: r.Enforce, Thresholds: thresholdsOut(r.Thresholds),
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
}

// tenantNames reads, once each, the names of the tenants of the organization of the session that rows name.
type tenantNames map[string]string

func (n tenantNames) of(ctx context.Context, kq *kqueries.Queries, id string) (string, error) {
	if name, ok := n[id]; ok {
		return name, nil
	}
	rows, err := kq.ListOrganizationTenants(ctx, kqueries.ListOrganizationTenantsParams{Tenant: &id, PageSize: 1})
	if err != nil {
		return "", err
	}
	if len(rows) != 1 {
		return "", nil
	}
	n[id] = rows[0].Name
	return rows[0].Name, nil
}

func organizationLimitOutOf(ctx context.Context, kq *kqueries.Queries, names tenantNames, r queries.GetOrganizationLimitRuleRow) (adminapi.OrganizationLimit, error) {
	name := ""
	if r.TenantID != nil {
		var err error
		if name, err = names.of(ctx, kq, *r.TenantID); err != nil {
			return adminapi.OrganizationLimit{}, err
		}
	}
	return organizationLimitOut(r, name), nil
}

// recordOrganizationLimit writes the row of a change of a ceiling: the organization's log, and the tenant's when the rule is a
// tenant's own. tx is the organization's.
func recordOrganizationLimit(ctx context.Context, tx store.Tx, tenantID *string, action, ruleID string, detail map[string]any, reason string) error {
	ev := admin.TenantEvent(ctx, action, "organization_limit", ruleID, detail)
	ev.Reason = reason
	if tenantID == nil {
		return recordOrganizationOnOrganization(ctx, tx, ev)
	}
	tid, err := tenant.ParseID(*tenantID)
	if err != nil {
		return err
	}
	if err := store.BindOrganizationTenant(ctx, tx, tid); err != nil {
		return err
	}
	return recordOrganizationOnTenant(ctx, tx, tid, ev)
}

func organizationLimitDetail(d map[string]any, tenantID *string, tenantName, provider, model string) map[string]any {
	d["tenant_id"], d["tenant_name"], d["provider"], d["model"] = organizationOfRule(tenantID), tenantName, provider, model
	return d
}

// ListOrganizationLimits: List the ceilings the organization sets for its tenants
func (s *server) ListOrganizationLimits(ctx context.Context, in adminapi.ListOrganizationLimitsInput) (*adminapi.OrganizationLimitList, error) {
	sortBy := string(in.Sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := admin.DecodeCursor(in.Cursor, sortBy)
	if err != nil {
		return nil, err
	}
	if err := checkAppliesTo(in.AppliesTo); err != nil {
		return nil, err
	}
	limit, ask := admin.LimitOf(in.Limit)
	out := &adminapi.OrganizationLimitList{Items: []adminapi.OrganizationLimit{}}
	err = s.inOwnOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx) error {
		rows, err := queries.New(tx).ListOrganizationLimitRulesPage(ctx, queries.ListOrganizationLimitRulesPageParams{
			AppliesTo: in.AppliesTo, Metric: string(in.Metric), After: after, Sort: sortBy, AfterID: admin.AfterID(after, id), PageSize: ask,
		})
		if err != nil {
			return err
		}
		names, kq := tenantNames{}, kqueries.New(tx)
		for i, r := range rows {
			if i == limit {
				out.NextCursor = admin.EncodeCursor(sortBy, "", rows[limit-1].ID)
				break
			}
			item, err := organizationLimitOutOf(ctx, kq, names, queries.GetOrganizationLimitRuleRow(r))
			if err != nil {
				return err
			}
			out.Items = append(out.Items, item)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CreateOrganizationLimit: Create a ceiling for every tenant of the organization or for one
func (s *server) CreateOrganizationLimit(ctx context.Context, in adminapi.CreateOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	if err := s.requireConverted(ctx); err != nil {
		return nil, err
	}
	b := in.Body
	var errs []adminapi.FieldError
	if b.Model != "" && b.Provider == "" {
		errs = append(errs, adminapi.FieldError{Field: "model", Message: "needs a provider"})
	}
	f, ferrs := createFields(b.Metric, b.Limit, b.Amount, b.Currency, b.Enforce, b.Thresholds)
	if err := invalidFields(append(errs, ferrs...)); err != nil {
		return nil, err
	}
	var out adminapi.OrganizationLimit
	err := s.inOwnOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx) error {
		q, kq := queries.New(tx), kqueries.New(tx)
		var forTenant *string
		tenantName := ""
		if b.Tenant != "" {
			t, err := organizationTenantOf(ctx, kq, b.Tenant)
			if err != nil {
				return err
			}
			forTenant, tenantName = &t.ID, t.Name
		}
		var scope queries.ResolveLimitScopeRow
		if b.Provider != "" {
			var err error
			scope, err = q.ResolveLimitScope(ctx, queries.ResolveLimitScopeParams{Provider: b.Provider, Model: b.Model})
			if admin.IsNoRowsErr(err) {
				return admin.Invalid("provider", "must name a provider")
			}
			if err != nil {
				return err
			}
			if b.Model != "" {
				visible := false
				if scope.ModelID != "" {
					if visible, err = q.OrganizationCanSeeModel(ctx, scope.ModelID); err != nil {
						return err
					}
				}
				if !visible {
					return admin.Invalid("model", "must name a model available to this organization")
				}
			}
		}
		if costMetric(f.Metric) {
			org, err := kq.GetOrganization(ctx, admin.PrincipalOf(ctx).OrganizationID.String())
			if err != nil {
				return err
			}
			if err := platformCurrency(&org, string(f.Metric), f.Currency); err != nil {
				return err
			}
		}
		row, err := q.CreateOrganizationLimitRule(ctx, queries.CreateOrganizationLimitRuleParams{TenantID: forTenant, ProviderID: admin.NilIfEmpty(scope.ProviderID),
			ModelID: admin.NilIfEmpty(scope.ModelID), Metric: string(f.Metric), LimitValue: f.Value, Currency: f.Currency, Enforce: f.Enforce, Thresholds: f.Thresholds})
		if err != nil {
			return err
		}
		out = organizationLimitOut(queries.GetOrganizationLimitRuleRow(row), tenantName)
		detail := ruleDetail(organizationLimitDetail(map[string]any{}, row.TenantID, tenantName, row.Provider, row.Model), row.ProviderID, row.ModelID,
			row.Metric, row.LimitValue, row.Currency, row.Enforce, row.Thresholds)
		return recordOrganizationLimit(ctx, tx, row.TenantID, "organization_limit.create", row.ID, detail, b.Reason)
	})
	if err != nil {
		return nil, mapLimitError(err)
	}
	return &out, nil
}

// GetOrganizationLimit: Read a ceiling of the organization
func (s *server) GetOrganizationLimit(ctx context.Context, in adminapi.GetOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	if err := ruleID(in.Rule); err != nil {
		return nil, err
	}
	var out adminapi.OrganizationLimit
	err := s.inOwnOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx) error {
		row, err := queries.New(tx).GetOrganizationLimitRule(ctx, in.Rule)
		if err != nil {
			return err
		}
		out, err = organizationLimitOutOf(ctx, kqueries.New(tx), tenantNames{}, row)
		return err
	})
	if admin.IsNoRowsErr(err) {
		return nil, admin.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateOrganizationLimit: Change the value, the enforcement or the thresholds of a ceiling of the organization
func (s *server) UpdateOrganizationLimit(ctx context.Context, in adminapi.UpdateOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	if err := s.requireConverted(ctx); err != nil {
		return nil, err
	}
	ch := changeOf(in.Body)
	if ch.empty() {
		return nil, admin.Invalid("body", "must set at least one of limit, amount, enforce, thresholds")
	}
	if err := ruleID(in.Rule); err != nil {
		return nil, err
	}
	var out adminapi.OrganizationLimit
	err := s.inOwnOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx) error {
		q, kq := queries.New(tx), kqueries.New(tx)
		cur, err := q.LockOrganizationLimitRule(ctx, in.Rule)
		if err != nil {
			return err
		}
		names := tenantNames{}
		next, detail, err := ch.apply(organizationFieldsOf(queries.GetOrganizationLimitRuleRow(cur)))
		if err != nil {
			return err
		}
		if detail == nil {
			out, err = organizationLimitOutOf(ctx, kq, names, queries.GetOrganizationLimitRuleRow(cur))
			return err
		}
		row, err := q.UpdateOrganizationLimitRule(ctx, queries.UpdateOrganizationLimitRuleParams{ID: cur.ID, LimitValue: next.Value, Enforce: next.Enforce, Thresholds: next.Thresholds})
		if err != nil {
			return err
		}
		out, err = organizationLimitOutOf(ctx, kq, names, queries.GetOrganizationLimitRuleRow(row))
		if err != nil {
			return err
		}
		detail["metric"] = cur.Metric
		return recordOrganizationLimit(ctx, tx, cur.TenantID, "organization_limit.update", cur.ID,
			organizationLimitDetail(detail, cur.TenantID, out.TenantName, cur.Provider, cur.Model), in.Body.Reason.Value)
	})
	if admin.IsNoRowsErr(err) {
		return nil, admin.ErrNotFound
	}
	if err != nil {
		return nil, mapLimitError(err)
	}
	return &out, nil
}

// DeleteOrganizationLimit: Delete a ceiling of the organization
func (s *server) DeleteOrganizationLimit(ctx context.Context, in adminapi.DeleteOrganizationLimitInput) (*adminapi.OrganizationLimit, error) {
	if err := s.requireConverted(ctx); err != nil {
		return nil, err
	}
	if err := ruleID(in.Rule); err != nil {
		return nil, err
	}
	var out adminapi.OrganizationLimit
	err := s.inOwnOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx) error {
		row, err := queries.New(tx).DeleteOrganizationLimitRule(ctx, in.Rule)
		if err != nil {
			return err
		}
		out, err = organizationLimitOutOf(ctx, kqueries.New(tx), tenantNames{}, queries.GetOrganizationLimitRuleRow(row))
		if err != nil {
			return err
		}
		detail := ruleDetail(organizationLimitDetail(map[string]any{}, row.TenantID, out.TenantName, row.Provider, row.Model), row.ProviderID, row.ModelID,
			row.Metric, row.LimitValue, row.Currency, row.Enforce, row.Thresholds)
		return recordOrganizationLimit(ctx, tx, row.TenantID, "organization_limit.delete", row.ID, detail, "")
	})
	if admin.IsNoRowsErr(err) {
		return nil, admin.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListTenantOrganizationLimits: List the ceilings of the organization that apply to a tenant. The session is the tenant's: the policy
// of the table leaves the organization's defaults and the tenant's own rows, so nothing of another tenant can be read.
func (s *server) ListTenantOrganizationLimits(ctx context.Context, in adminapi.ListTenantOrganizationLimitsInput) (*adminapi.AppliedCeilingList, error) {
	after, _, id, err := admin.DecodeCursor(in.Cursor, "id")
	if err != nil {
		return nil, err
	}
	limit, ask := admin.LimitOf(in.Limit)
	var rows []queries.ListTenantOrganizationLimitsRow
	err = s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, _ *kqueries.Queries, _ tenant.ID) error {
		var err error
		rows, err = queries.New(tx).ListTenantOrganizationLimits(ctx, queries.ListTenantOrganizationLimitsParams{After: after, AfterID: admin.AfterID(after, id), PageSize: ask})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.AppliedCeilingList{Items: []adminapi.AppliedCeiling{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = admin.EncodeCursor("id", "", rows[limit-1].ID)
			break
		}
		l, amount := valueOut(r.Metric, r.LimitValue)
		out.Items = append(out.Items, adminapi.AppliedCeiling{ID: r.ID, Level: adminapi.AppliedCeilingLevelOrganization, Default: r.IsDefault, Provider: r.Provider, Model: r.Model,
			Metric: adminapi.LimitMetric(r.Metric), Limit: l, Amount: amount, Currency: r.Currency, Enforce: r.Enforce, Thresholds: thresholdsOut(r.Thresholds)})
	}
	return out, nil
}

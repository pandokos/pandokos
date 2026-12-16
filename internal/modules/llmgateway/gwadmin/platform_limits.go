package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// The ceilings of the platform on organizations run in platform scope, and their audit rows go to the platform's log and to the
// log of the organization they concern (sprint 13.3, section 5.11). Which principals may call them is decided before a handler
// runs, by the permissions platform_limit:* of the document, which only platform roles hold.

// observedText is the decimal of the column without trailing zeros.
func observedText(s string) string {
	d, err := pricing.ParseDecimal(s)
	if err != nil {
		return s
	}
	return d.String()
}

func platformFieldsOf(r queries.GetPlatformOrganizationLimitRow) ruleFields {
	return ruleFields{Metric: adminapi.LimitMetric(r.Metric), Value: r.LimitValue, Currency: r.Currency, Enforce: r.Enforce, Thresholds: r.Thresholds}
}

func organizationOfRule(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func platformLimitOut(r queries.GetPlatformOrganizationLimitRow, organizationName string) adminapi.PlatformLimit {
	limit, amount := valueOut(r.Metric, r.LimitValue)
	return adminapi.PlatformLimit{ID: r.ID, OrganizationID: organizationOfRule(r.OrganizationID), OrganizationName: organizationName,
		Provider: r.Provider, Model: r.Model, Metric: adminapi.LimitMetric(r.Metric), Limit: limit, Amount: amount, Currency: r.Currency,
		Enforce: r.Enforce, Thresholds: thresholdsOut(r.Thresholds), CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
}

// platformLimitOutOf names the organization of a row, read in platform scope.
func platformLimitOutOf(ctx context.Context, kq *kqueries.Queries, names organizationNames, r queries.GetPlatformOrganizationLimitRow) (adminapi.PlatformLimit, error) {
	name := ""
	if r.OrganizationID != nil {
		var err error
		if name, err = names.of(ctx, kq, *r.OrganizationID); err != nil {
			return adminapi.PlatformLimit{}, err
		}
	}
	return platformLimitOut(r, name), nil
}

// checkAppliesTo is the filter of the lists: every row, the defaults ("default") or the rows of the one ID.
func checkAppliesTo(v string) error {
	if v != "" && v != "default" {
		if _, err := organization.ParseID(v); err != nil {
			return admin.Invalid("applies_to", `must be "default" or an identifier`)
		}
	}
	return nil
}

// platformCurrency refuses a ceiling of cost that is not in the billing currency of its organization; a default of the platform is in
// the currency it names and applies to the organizations that bill in it.
func platformCurrency(org *kqueries.PandokosOrganization, metric, currency string) error {
	if org == nil || !costMetric(adminapi.LimitMetric(metric)) {
		return nil
	}
	if org.BillingCurrency == "" {
		return admin.Invalid("currency", "the organization has no billing currency")
	}
	if currency != org.BillingCurrency {
		return admin.Invalid("currency", "must be the billing currency of the organization: "+org.BillingCurrency)
	}
	return nil
}

func platformLimitDetail(d map[string]any, row queries.GetPlatformOrganizationLimitRow, organizationName string) map[string]any {
	d["organization_id"], d["organization_name"], d["provider"], d["model"] = organizationOfRule(row.OrganizationID), organizationName, row.Provider, row.Model
	return d
}

// ListPlatformLimits: List the ceilings the platform sets for organizations
func (s *server) ListPlatformLimits(ctx context.Context, in adminapi.ListPlatformLimitsInput) (*adminapi.PlatformLimitList, error) {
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
	out := &adminapi.PlatformLimitList{Items: []adminapi.PlatformLimit{}}
	err = s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		rows, err := queries.New(tx).ListPlatformOrganizationLimitsPage(ctx, queries.ListPlatformOrganizationLimitsPageParams{
			AppliesTo: in.AppliesTo, Metric: string(in.Metric), After: after, Sort: sortBy, AfterID: admin.AfterID(after, id), PageSize: ask,
		})
		if err != nil {
			return err
		}
		names := organizationNames{}
		for i, r := range rows {
			if i == limit {
				out.NextCursor = admin.EncodeCursor(sortBy, "", rows[limit-1].ID)
				break
			}
			item, err := platformLimitOutOf(ctx, kq, names, queries.GetPlatformOrganizationLimitRow(r))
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

// CreatePlatformLimit: Create a ceiling for every organization or for one
func (s *server) CreatePlatformLimit(ctx context.Context, in adminapi.CreatePlatformLimitInput) (*adminapi.PlatformLimit, error) {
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
	var out adminapi.PlatformLimit
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		q := queries.New(tx)
		var org *kqueries.PandokosOrganization
		if b.Organization != "" {
			row, err := organizationByRef(ctx, kq, b.Organization)
			if err != nil {
				return err
			}
			org = &row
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
			if b.Model != "" && scope.ModelID == "" {
				return admin.Invalid("model", "must name a model of the provider")
			}
		}
		if err := platformCurrency(org, string(f.Metric), f.Currency); err != nil {
			return err
		}
		par := queries.CreatePlatformOrganizationLimitParams{ProviderID: admin.NilIfEmpty(scope.ProviderID), ModelID: admin.NilIfEmpty(scope.ModelID),
			Metric: string(f.Metric), LimitValue: f.Value, Currency: f.Currency, Enforce: f.Enforce, Thresholds: f.Thresholds}
		orgName := ""
		if org != nil {
			par.OrganizationID, orgName = &org.ID, org.Name
		}
		row, err := q.CreatePlatformOrganizationLimit(ctx, par)
		if err != nil {
			return err
		}
		out = platformLimitOut(queries.GetPlatformOrganizationLimitRow(row), orgName)
		ev := admin.PlatformEvent(ctx, "platform_limit.create", "platform_limit", row.ID,
			ruleDetail(platformLimitDetail(map[string]any{}, queries.GetPlatformOrganizationLimitRow(row), orgName), row.ProviderID, row.ModelID, row.Metric, row.LimitValue, row.Currency, row.Enforce, row.Thresholds))
		ev.Reason = b.Reason
		return recordPlatformOnOrganization(ctx, tx, organizationOfRule(row.OrganizationID), ev)
	})
	if err != nil {
		return nil, mapLimitError(err)
	}
	return &out, nil
}

// GetPlatformLimit: Read a platform ceiling
func (s *server) GetPlatformLimit(ctx context.Context, in adminapi.GetPlatformLimitInput) (*adminapi.PlatformLimit, error) {
	if err := ruleID(in.Rule); err != nil {
		return nil, err
	}
	var out adminapi.PlatformLimit
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		row, err := queries.New(tx).GetPlatformOrganizationLimit(ctx, in.Rule)
		if err != nil {
			return err
		}
		out, err = platformLimitOutOf(ctx, kq, organizationNames{}, row)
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

// UpdatePlatformLimit: Change the value, the enforcement or the thresholds of a platform ceiling
func (s *server) UpdatePlatformLimit(ctx context.Context, in adminapi.UpdatePlatformLimitInput) (*adminapi.PlatformLimit, error) {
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
	var out adminapi.PlatformLimit
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		q := queries.New(tx)
		cur, err := q.LockPlatformOrganizationLimit(ctx, in.Rule)
		if err != nil {
			return err
		}
		names := organizationNames{}
		next, detail, err := ch.apply(platformFieldsOf(queries.GetPlatformOrganizationLimitRow(cur)))
		if err != nil {
			return err
		}
		if detail == nil {
			out, err = platformLimitOutOf(ctx, kq, names, queries.GetPlatformOrganizationLimitRow(cur))
			return err
		}
		row, err := q.UpdatePlatformOrganizationLimit(ctx, queries.UpdatePlatformOrganizationLimitParams{ID: cur.ID, LimitValue: next.Value, Enforce: next.Enforce, Thresholds: next.Thresholds})
		if err != nil {
			return err
		}
		out, err = platformLimitOutOf(ctx, kq, names, queries.GetPlatformOrganizationLimitRow(row))
		if err != nil {
			return err
		}
		detail["organization_id"], detail["organization_name"], detail["provider"], detail["model"], detail["metric"] =
			organizationOfRule(cur.OrganizationID), out.OrganizationName, cur.Provider, cur.Model, cur.Metric
		ev := admin.PlatformEvent(ctx, "platform_limit.update", "platform_limit", cur.ID, detail)
		ev.Reason = in.Body.Reason.Value
		return recordPlatformOnOrganization(ctx, tx, organizationOfRule(cur.OrganizationID), ev)
	})
	if admin.IsNoRowsErr(err) {
		return nil, admin.ErrNotFound
	}
	if err != nil {
		return nil, mapLimitError(err)
	}
	return &out, nil
}

// DeletePlatformLimit: Delete a platform ceiling
func (s *server) DeletePlatformLimit(ctx context.Context, in adminapi.DeletePlatformLimitInput) (*adminapi.PlatformLimit, error) {
	if err := s.requireConverted(ctx); err != nil {
		return nil, err
	}
	if err := ruleID(in.Rule); err != nil {
		return nil, err
	}
	var out adminapi.PlatformLimit
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		row, err := queries.New(tx).DeletePlatformOrganizationLimit(ctx, in.Rule)
		if err != nil {
			return err
		}
		r := queries.GetPlatformOrganizationLimitRow(row)
		if out, err = platformLimitOutOf(ctx, kq, organizationNames{}, r); err != nil {
			return err
		}
		return recordPlatformOnOrganization(ctx, tx, organizationOfRule(row.OrganizationID), admin.PlatformEvent(ctx, "platform_limit.delete", "platform_limit", row.ID,
			ruleDetail(platformLimitDetail(map[string]any{}, r, out.OrganizationName), row.ProviderID, row.ModelID, row.Metric, row.LimitValue, row.Currency, row.Enforce, row.Thresholds)))
	})
	if admin.IsNoRowsErr(err) {
		return nil, admin.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListOrganizationPlatformLimits: List the ceilings the platform sets for the organization. The session is the organization's: the
// policies of the table leave the defaults and the organization's own rows.
func (s *server) ListOrganizationPlatformLimits(ctx context.Context, in adminapi.ListOrganizationPlatformLimitsInput) (*adminapi.PlatformLimitList, error) {
	after, _, id, err := admin.DecodeCursor(in.Cursor, "created_at")
	if err != nil {
		return nil, err
	}
	limit, ask := admin.LimitOf(in.Limit)
	out := &adminapi.PlatformLimitList{Items: []adminapi.PlatformLimit{}}
	err = s.inOwnOrganization(ctx, in.Organization, func(ctx context.Context, tx store.Tx) error {
		own := admin.PrincipalOf(ctx)
		org, err := kqueries.New(tx).GetOrganization(ctx, own.OrganizationID.String())
		if err != nil {
			return err
		}
		rows, err := queries.New(tx).ListOrganizationPlatformCeilings(ctx, queries.ListOrganizationPlatformCeilingsParams{
			After: after, AfterID: admin.AfterID(after, id), PageSize: ask, BillingCurrency: org.BillingCurrency,
		})
		if err != nil {
			return err
		}
		for i, r := range rows {
			if i == limit {
				out.NextCursor = admin.EncodeCursor("created_at", "", rows[limit-1].ID)
				break
			}
			name := ""
			if r.OrganizationID != nil {
				name = own.OrganizationName
			}
			out.Items = append(out.Items, platformLimitOut(queries.GetPlatformOrganizationLimitRow(r), name))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// GetOrganizationLimitTimeZone reads the time zone of the days and months of an organization's counters; UTC when none is set.
func (s *server) GetOrganizationLimitTimeZone(ctx context.Context, in adminapi.GetOrganizationLimitTimeZoneInput) (*adminapi.OrganizationLimitTimeZone, error) {
	var out adminapi.OrganizationLimitTimeZone
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		org, err := organizationByRef(ctx, kq, in.Organization)
		if err != nil {
			return err
		}
		zone, err := queries.New(tx).GetOrganizationLimitTimeZone(ctx, org.ID)
		if err != nil {
			return err
		}
		out.TimeZone = zoneOrUTC(zone)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func zoneOrUTC(z string) string {
	if z == "" {
		return "UTC"
	}
	return z
}

// SetOrganizationLimitTimeZone sets the time zone of the days and months of an organization's counters.
func (s *server) SetOrganizationLimitTimeZone(ctx context.Context, in adminapi.SetOrganizationLimitTimeZoneInput) (*adminapi.OrganizationLimitTimeZone, error) {
	if err := s.requireConverted(ctx); err != nil {
		return nil, err
	}
	if err := s.CheckZone(in.Body.TimeZone); err != nil {
		return nil, err
	}
	var out adminapi.OrganizationLimitTimeZone
	err := s.InPlatform(ctx, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries) error {
		q := queries.New(tx)
		org, err := organizationByRef(ctx, kq, in.Organization)
		if err != nil {
			return err
		}
		cur, err := q.GetOrganizationLimitTimeZone(ctx, org.ID)
		if err != nil {
			return err
		}
		out.TimeZone = in.Body.TimeZone
		if zoneOrUTC(cur) == in.Body.TimeZone {
			return nil
		}
		if err := q.SetOrganizationLimitTimeZone(ctx, queries.SetOrganizationLimitTimeZoneParams{OrganizationID: org.ID, TimeZone: in.Body.TimeZone}); err != nil {
			return err
		}
		return recordPlatformOnOrganization(ctx, tx, org.ID, admin.PlatformEvent(ctx, "organization_limit_time_zone.set", "organization", org.ID,
			map[string]any{"organization_id": org.ID, "organization_name": org.Name, "from": zoneOrUTC(cur), "to": in.Body.TimeZone}))
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

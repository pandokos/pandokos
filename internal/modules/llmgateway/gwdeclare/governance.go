package gwdeclare

import (
	"cmp"
	"context"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// The time zone of the ceilings of an organization that none was set for.
const defaultZone = "UTC"

// readTimeZones reads the time zone of the organizations the document names, or of every organization in an export.
func readTimeZones(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g := gwState(st)
	var names []string
	if st.Doc != nil {
		zones, err := declare.Get[[]OrganizationTimeZone](st.Doc, "organization_limit_time_zones")
		if err != nil {
			return err
		}
		for _, z := range zones {
			names = append(names, z.Organization)
		}
	} else {
		orgs, err := declare.Drain(func(cur string) ([]adminapi.Organization, string, error) {
			l, err := c.ListOrganizations(ctx, adminapi.ListOrganizationsInput{Cursor: cur})
			if err != nil {
				return nil, "", err
			}
			return l.Items, l.NextCursor, nil
		})
		if err != nil {
			return err
		}
		for _, o := range orgs {
			if o.State != adminapi.OrganizationStateDeleted {
				names = append(names, o.Name)
			}
		}
	}
	for _, name := range names {
		z, err := declare.Soft(c.GetOrganizationLimitTimeZone(ctx, adminapi.GetOrganizationLimitTimeZoneInput{Organization: name}))
		if err != nil {
			return err
		}
		if z != nil {
			g.zones[name] = z.TimeZone
		}
	}
	return nil
}

func exportTimeZones(st *declare.State) (any, []string) {
	var out []OrganizationTimeZone
	for name, zone := range gwState(st).zones {
		if zone != defaultZone {
			out = append(out, OrganizationTimeZone{Organization: name, TimeZone: zone})
		}
	}
	slices.SortFunc(out, func(a, b OrganizationTimeZone) int { return cmp.Compare(a.Organization, b.Organization) })
	return out, nil
}

// planTimeZones plans the time zone of the ceilings of organizations. A zone that is not read is that of an
// organization that does not exist.
func planTimeZones(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	zones := slices.Clone(v.([]OrganizationTimeZone))
	slices.SortFunc(zones, func(a, b OrganizationTimeZone) int { return cmp.Compare(a.Organization, b.Organization) })
	for _, z := range zones {
		res := "organization_limit_time_zone " + z.Organization
		cur, ok := g.zones[z.Organization]
		switch {
		case !ok:
			p.Conflict(res, "the organization does not exist")
		case cur != z.TimeZone:
			p.Update(res, z.TimeZone, func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.SetOrganizationLimitTimeZone(ctx, adminapi.SetOrganizationLimitTimeZoneInput{Organization: z.Organization, Body: adminapi.OrganizationLimitTimeZone{TimeZone: z.TimeZone}})
				return err
			})
		}
	}
	return nil
}

func readOrganizationGrants(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g := gwState(st)
	var err error
	g.orgGrants, err = declare.Drain(func(cur string) ([]adminapi.OrganizationModelGrant, string, error) {
		l, err := c.ListOrganizationModelGrants(ctx, adminapi.ListOrganizationModelGrantsInput{Organization: st.Organization(), Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	return err
}

func exportOrganizationGrants(st *declare.State) (any, []string) {
	var out []ModelGrant
	for _, m := range gwState(st).orgGrants {
		var tenants []string
		for _, t := range m.Tenants {
			tenants = append(tenants, t.TenantName)
		}
		if len(tenants) > 0 {
			out = append(out, ModelGrant{Provider: m.Provider, Model: m.Model, Tenants: declare.Sorted(tenants)})
		}
	}
	slices.SortFunc(out, func(a, b ModelGrant) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model))
	})
	return out, nil
}

// planOrganizationGrants plans the grants of the models the organization holds to its tenants.
func planOrganizationGrants(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	type grantKey struct{ ref, tenant string }
	modelIDs := map[string]string{}
	have := map[grantKey]bool{}
	for _, m := range g.orgGrants {
		ref := m.Provider + "/" + m.Model
		modelIDs[ref] = m.ModelID
		for _, t := range m.Tenants {
			have[grantKey{ref, t.TenantName}] = true
		}
	}
	tenantIDs := map[string]string{}
	for _, t := range st.OrganizationTenants() {
		tenantIDs[t.Name] = t.ID
	}
	docGrants := slices.Clone(v.([]ModelGrant))
	slices.SortFunc(docGrants, func(a, b ModelGrant) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model))
	})
	inDoc := map[grantKey]bool{}
	for _, d := range docGrants {
		ref := d.Provider + "/" + d.Model
		for _, tenant := range declare.Sorted(d.Tenants) {
			k := grantKey{ref, tenant}
			inDoc[k] = true
			if have[k] {
				continue
			}
			res := "model_grant " + ref + " " + tenant
			mid, tid := modelIDs[ref], tenantIDs[tenant]
			switch {
			case mid == "":
				p.Conflict(res, "the organization does not hold the model")
			case tid == "":
				p.Conflict(res, "the tenant does not exist")
			default:
				p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
					_, err := c.GrantOrganizationModel(ctx, adminapi.GrantOrganizationModelInput{Organization: p.Target.Organization, Model: mid, Tenant: tid})
					return err
				})
			}
		}
	}
	var keys []grantKey
	for k := range have {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b grantKey) int { return cmp.Or(cmp.Compare(a.ref, b.ref), cmp.Compare(a.tenant, b.tenant)) })
	for _, k := range keys {
		if !inDoc[k] {
			p.NotInDocument("model_grant " + k.ref + " " + k.tenant)
		}
	}
	return nil
}

func readOrganizationLimits(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g := gwState(st)
	var err error
	g.orgLimits, err = declare.Drain(func(cur string) ([]adminapi.OrganizationLimit, string, error) {
		l, err := c.ListOrganizationLimits(ctx, adminapi.ListOrganizationLimitsInput{Organization: st.Organization(), Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	return err
}

func exportOrganizationLimits(st *declare.State) (any, []string) {
	var out []Limit
	for _, r := range gwState(st).orgLimits {
		out = append(out, Limit{Tenant: r.TenantName, Provider: r.Provider, Model: r.Model, Metric: string(r.Metric), Limit: r.Limit, Amount: r.Amount,
			Currency: r.Currency, Enforce: r.Enforce, Thresholds: declare.NonEmptyInts(r.Thresholds)})
	}
	sortLimits(out, func(l Limit) string { return limitKey(l.tenantRef(), l) })
	return out, nil
}

// planOrganizationLimits plans the ceilings of the organization on its tenants.
func planOrganizationLimits(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	have := map[string]adminapi.OrganizationLimit{}
	for _, r := range g.orgLimits {
		name := cmp.Or(r.TenantName, "default")
		have[limitKey(name, Limit{Provider: r.Provider, Model: r.Model, Metric: string(r.Metric), Currency: r.Currency})] = r
	}
	docLimits := slices.Clone(v.([]Limit))
	slices.SortFunc(docLimits, func(a, b Limit) int { return cmp.Compare(limitKey(a.tenantRef(), a), limitKey(b.tenantRef(), b)) })
	seen := map[string]bool{}
	for _, l := range docLimits {
		key := limitKey(l.tenantRef(), l)
		seen[key] = true
		res := "organization_limit " + limitResource(l.tenantRef(), l)
		cur, ok := have[key]
		if !ok {
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.CreateOrganizationLimit(ctx, adminapi.CreateOrganizationLimitInput{Organization: p.Target.Organization, Body: adminapi.OrganizationLimitCreate{
					Tenant: l.Tenant, Provider: l.Provider, Model: l.Model, Metric: adminapi.LimitMetric(l.Metric), Limit: l.Limit, Amount: l.Amount, Currency: l.Currency,
					Enforce: l.Enforce, Thresholds: l.Thresholds}})
				return err
			})
			continue
		}
		body, changed := limitUpdate(l, cur.Limit, cur.Amount, cur.Enforce, cur.Thresholds)
		if len(changed) > 0 {
			id := cur.ID
			p.Update(res, declare.Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdateOrganizationLimit(ctx, adminapi.UpdateOrganizationLimitInput{Organization: p.Target.Organization, Rule: id, Body: body})
				return err
			})
		}
	}
	for _, k := range declare.SortedKeys(have) {
		if !seen[k] {
			r := have[k]
			p.NotInDocument("organization_limit " + limitResource(cmp.Or(r.TenantName, "default"), Limit{Provider: r.Provider, Model: r.Model, Metric: string(r.Metric), Currency: r.Currency}))
		}
	}
	return nil
}

package gwdeclare

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// planProviders plans the providers of the platform; the endpoints are the next step.
func planProviders(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.([]Provider)
	// Providers.
	provByName := map[string]adminapi.Provider{}
	for _, pr := range g.providers {
		provByName[pr.Name] = pr
	}
	docProviders := slices.Clone(members)
	slices.SortFunc(docProviders, func(a, b Provider) int { return cmp.Compare(a.Name, b.Name) })
	inDoc := map[string]bool{}
	for _, d := range docProviders {
		inDoc[d.Name] = true
		cur, ok := provByName[d.Name]
		res := "provider " + d.Name
		switch {
		case !ok:
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.CreateProvider(ctx, adminapi.CreateProviderInput{Body: adminapi.ProviderCreate{Name: d.Name, ApiFamily: adminapi.ApiFamily(d.APIFamily),
					DisplayName: d.DisplayName, Description: d.Description, DatasetProvider: d.DatasetProvider, StreamUsageOption: adminapi.StreamUsageOption(d.StreamUsageOption)}})
				return err
			})
		case d.APIFamily != string(cur.ApiFamily):
			p.Conflict(res, "api_family differs and cannot be changed")
		default:
			var body adminapi.ProviderUpdate
			var changed []string
			if d.DisplayName != "" && d.DisplayName != cur.DisplayName {
				body.DisplayName = adminapi.Some(d.DisplayName)
				changed = append(changed, "display_name")
			}
			if d.Description != "" && d.Description != cur.Description {
				body.Description = adminapi.Some(d.Description)
				changed = append(changed, "description")
			}
			if d.DatasetProvider != "" && d.DatasetProvider != cur.DatasetProvider {
				body.DatasetProvider = adminapi.Some(d.DatasetProvider)
				changed = append(changed, "dataset_provider")
			}
			if d.StreamUsageOption != "" && d.StreamUsageOption != string(cur.StreamUsageOption) {
				body.StreamUsageOption = adminapi.Some(adminapi.StreamUsageOption(d.StreamUsageOption))
				changed = append(changed, "stream_usage_option")
			}
			if len(changed) > 0 {
				name := d.Name
				p.Update(res, declare.Join(changed), func(ctx context.Context, c *adminapi.Client) error {
					_, err := c.UpdateProvider(ctx, adminapi.UpdateProviderInput{Provider: name, Body: body})
					return err
				})
			}
		}
	}
	for _, pr := range declare.SortedKeys(provByName) {
		if !inDoc[pr] {
			p.NotInDocument("provider " + pr)
		}
	}
	return nil
}

// planEndpoints plans the endpoints of the providers of the document.
func planEndpoints(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.([]Provider)
	docProviders := slices.Clone(members)
	slices.SortFunc(docProviders, func(a, b Provider) int { return cmp.Compare(a.Name, b.Name) })
	// Endpoints of the providers of the document.
	for _, d := range docProviders {
		have := map[string]adminapi.Endpoint{}
		for _, e := range g.endpoints[d.Name] {
			have[e.Name] = e
		}
		eps := slices.Clone(d.Endpoints)
		slices.SortFunc(eps, func(a, b Endpoint) int { return cmp.Compare(a.Name, b.Name) })
		seen := map[string]bool{}
		for _, e := range eps {
			seen[e.Name] = true
			res := "endpoint " + d.Name + "/" + e.Name
			cur, ok := have[e.Name]
			provider := d.Name
			if !ok {
				p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
					_, err := c.CreateEndpoint(ctx, adminapi.CreateEndpointInput{Provider: provider, Body: adminapi.EndpointCreate{Name: e.Name, BaseURL: e.BaseURL,
						Region: e.Region, Private: e.Private, IsDefault: e.IsDefault, Description: e.Description}})
					return err
				})
				continue
			}
			var body adminapi.EndpointUpdate
			var changed []string
			if e.BaseURL != "" && e.BaseURL != cur.BaseURL {
				body.BaseURL = adminapi.Some(e.BaseURL)
				changed = append(changed, "base_url")
			}
			if e.Region != "" && e.Region != cur.Region {
				body.Region = adminapi.Some(e.Region)
				changed = append(changed, "region")
			}
			if e.Private != cur.Private {
				body.Private = adminapi.Some(e.Private)
				changed = append(changed, "private")
			}
			if e.IsDefault && !cur.IsDefault {
				body.IsDefault = adminapi.Some(true)
				changed = append(changed, "is_default")
			}
			if e.Description != "" && e.Description != cur.Description {
				body.Description = adminapi.Some(e.Description)
				changed = append(changed, "description")
			}
			if len(changed) > 0 {
				name := e.Name
				p.Update(res, declare.Join(changed), func(ctx context.Context, c *adminapi.Client) error {
					_, err := c.UpdateEndpoint(ctx, adminapi.UpdateEndpointInput{Provider: provider, Endpoint: name, Body: body})
					return err
				})
			}
		}
		for _, n := range declare.SortedKeys(have) {
			if !seen[n] {
				p.NotInDocument("endpoint " + d.Name + "/" + n)
			}
		}
	}
	return nil
}

// planModels plans the models of the catalogue.
func planModels(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.([]Model)
	modelByRef := map[string]adminapi.Model{}
	for _, m := range g.models {
		modelByRef[m.Provider+"/"+m.Name] = m
		p.Ref("model")[m.Provider+"/"+m.Name] = m.ID
	}
	// Models.
	docModels := slices.Clone(members)
	slices.SortFunc(docModels, func(a, b Model) int { return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Name, b.Name)) })
	modelInDoc := map[string]bool{}
	for _, d := range docModels {
		ref := d.Provider + "/" + d.Name
		modelInDoc[ref] = true
		cur, ok := modelByRef[ref]
		res := "model " + ref
		if !ok {
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				m, err := c.CreateModel(ctx, adminapi.CreateModelInput{Body: adminapi.ModelCreate{Provider: d.Provider, Name: d.Name, UpstreamID: d.UpstreamID, DisplayName: d.DisplayName,
					Description: d.Description, Status: adminapi.ModelStatus(d.Status), Availability: adminapi.ModelAvailability(d.Availability), Capabilities: d.Capabilities,
					ContextWindow: d.ContextWindow, MaxOutputTokens: d.MaxOutputTokens, DefaultOutputTokens: d.DefaultOutputTokens}})
				if err != nil {
					return err
				}
				p.Ref("model")[ref] = m.ID
				return nil
			})
			continue
		}
		var body adminapi.ModelUpdate
		var changed []string
		if d.UpstreamID != "" && d.UpstreamID != cur.UpstreamID {
			body.UpstreamID = adminapi.Some(d.UpstreamID)
			changed = append(changed, "upstream_id")
		}
		if d.DisplayName != "" && d.DisplayName != cur.DisplayName {
			body.DisplayName = adminapi.Some(d.DisplayName)
			changed = append(changed, "display_name")
		}
		if d.Description != "" && d.Description != cur.Description {
			body.Description = adminapi.Some(d.Description)
			changed = append(changed, "description")
		}
		if d.Status != "" && d.Status != string(cur.Status) {
			body.Status = adminapi.Some(adminapi.ModelStatus(d.Status))
			changed = append(changed, "status")
		}
		if d.Availability != "" && d.Availability != string(cur.Availability) {
			body.Availability = adminapi.Some(adminapi.ModelAvailability(d.Availability))
			changed = append(changed, "availability")
		}
		if len(d.Capabilities) > 0 && !declare.SameSet(d.Capabilities, cur.Capabilities) {
			body.Capabilities = adminapi.Some(d.Capabilities)
			changed = append(changed, "capabilities")
		}
		if d.ContextWindow != 0 && d.ContextWindow != cur.ContextWindow {
			body.ContextWindow = adminapi.Some(d.ContextWindow)
			changed = append(changed, "context_window")
		}
		if d.MaxOutputTokens != 0 && d.MaxOutputTokens != cur.MaxOutputTokens {
			body.MaxOutputTokens = adminapi.Some(d.MaxOutputTokens)
			changed = append(changed, "max_output_tokens")
		}
		if d.DefaultOutputTokens != 0 && d.DefaultOutputTokens != cur.DefaultOutputTokens {
			body.DefaultOutputTokens = adminapi.Some(d.DefaultOutputTokens)
			changed = append(changed, "default_output_tokens")
		}
		if len(changed) > 0 {
			id := cur.ID
			p.Update(res, declare.Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdateModel(ctx, adminapi.UpdateModelInput{Model: id, Body: body})
				return err
			})
		}
	}
	for _, ref := range declare.SortedKeys(modelByRef) {
		if !modelInDoc[ref] {
			p.NotInDocument("model " + ref)
		}
	}
	return nil
}

// planGrants plans the grants of models to tenants.
func planGrants(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.([]ModelGrant)
	// Grants.
	type grantKey struct{ ref, tenant string }
	haveGrant := map[grantKey]bool{}
	for _, m := range g.models {
		for _, g := range g.grants[m.ID] {
			haveGrant[grantKey{m.Provider + "/" + m.Name, g.TenantName}] = true
		}
	}
	docGrants := slices.Clone(members)
	slices.SortFunc(docGrants, func(a, b ModelGrant) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model), cmp.Compare(a.Tenant, b.Tenant))
	})
	inDocGrant := map[grantKey]bool{}
	for _, g := range docGrants {
		ref := g.Provider + "/" + g.Model
		k := grantKey{ref, g.Tenant}
		inDocGrant[k] = true
		if haveGrant[k] {
			continue
		}
		res := "model_grant " + ref + " " + g.Tenant
		tid, ok := p.Ref("tenant")[g.Tenant]
		if !ok {
			p.Conflict(res, "the tenant does not exist")
			continue
		}
		p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
			id := p.Ref("model")[ref]
			if id == "" {
				return errors.New("the model has no ID")
			}
			_, err := c.GrantModel(ctx, adminapi.GrantModelInput{Model: id, Tenant: tid})
			return err
		})
	}
	var grantKeys []grantKey
	for k := range haveGrant {
		grantKeys = append(grantKeys, k)
	}
	slices.SortFunc(grantKeys, func(a, b grantKey) int { return cmp.Or(cmp.Compare(a.ref, b.ref), cmp.Compare(a.tenant, b.tenant)) })
	for _, k := range grantKeys {
		if !inDocGrant[k] {
			p.NotInDocument("model_grant " + k.ref + " " + k.tenant)
		}
	}
	return nil
}

// planOverrides plans the price overrides: only added.
func planOverrides(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.([]PriceVersion)
	// Price overrides: only added.
	type ovKey struct {
		ref string
		at  time.Time
	}
	haveOv := map[ovKey]adminapi.PriceVersion{}
	for _, m := range g.models {
		for _, v := range g.overrides[m.ID] {
			haveOv[ovKey{m.Provider + "/" + m.Name, v.ValidFrom.UTC()}] = v
		}
	}
	docOv := slices.Clone(members)
	slices.SortFunc(docOv, func(a, b PriceVersion) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model), declare.ParseInstant(a.ValidFrom).Compare(declare.ParseInstant(b.ValidFrom)))
	})
	inDocOv := map[ovKey]bool{}
	for _, o := range docOv {
		ref := o.Provider + "/" + o.Model
		at := declare.ParseInstant(o.ValidFrom)
		k := ovKey{ref, at}
		inDocOv[k] = true
		res := "price_override " + ref + " " + declare.Instant(at)
		if cur, ok := haveOv[k]; ok {
			if (o.Currency != "" && o.Currency != cur.Currency) || !sameRates(o.Rates, ratesOut(cur.Rates)) {
				p.Conflict(res, "a version with this valid_from exists with other rates; versions are only added")
			}
			continue
		}
		if at.Before(p.Now()) {
			p.Add("skipped", res, "in the past", nil)
			continue
		}
		p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
			id := p.Ref("model")[ref]
			if id == "" {
				return errors.New("the model has no ID")
			}
			_, err := c.CreatePriceOverride(ctx, adminapi.CreatePriceOverrideInput{Model: id, Body: adminapi.PriceOverride{Currency: o.Currency, ValidFrom: &at, Note: o.Note, Rates: ratesIn(o.Rates)}})
			return err
		})
	}
	var ovKeys []ovKey
	for k := range haveOv {
		ovKeys = append(ovKeys, k)
	}
	slices.SortFunc(ovKeys, func(a, b ovKey) int { return cmp.Or(cmp.Compare(a.ref, b.ref), a.at.Compare(b.at)) })
	for _, k := range ovKeys {
		if !inDocOv[k] {
			p.NotInDocument("price_override " + k.ref + " " + declare.Instant(k.at))
		}
	}
	return nil
}

// planCeilings plans the platform ceilings.
func planCeilings(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.([]Limit)
	// Ceilings.
	have := map[string]adminapi.PlatformLimitRule{}
	for _, r := range g.platformLimits {
		name, ok := tenantName(st, r.Tenant)
		if !ok {
			continue
		}
		have[limitKey(name, Limit{Provider: r.Provider, Model: r.Model, Metric: string(r.Metric), Currency: r.Currency})] = r
	}
	docLimits := slices.Clone(members)
	slices.SortFunc(docLimits, func(a, b Limit) int { return cmp.Compare(limitKey(a.tenantRef(), a), limitKey(b.tenantRef(), b)) })
	seen := map[string]bool{}
	for _, l := range docLimits {
		key := limitKey(l.tenantRef(), l)
		seen[key] = true
		res := "platform_limit " + limitResource(l.tenantRef(), l)
		cur, ok := have[key]
		if !ok {
			tenantID := ""
			if l.tenantRef() != "default" {
				id, found := p.Ref("tenant")[l.Tenant]
				if !found {
					p.Conflict(res, "the tenant does not exist")
					continue
				}
				tenantID = id
			}
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.CreatePlatformLimit(ctx, adminapi.CreatePlatformLimitInput{Body: adminapi.PlatformLimitRuleCreate{Tenant: tenantID, Provider: l.Provider, Model: l.Model,
					Metric: adminapi.LimitMetric(l.Metric), Limit: l.Limit, Amount: l.Amount, Currency: l.Currency, Enforce: l.Enforce, Thresholds: l.Thresholds}})
				return err
			})
			continue
		}
		body, changed := limitUpdate(l, cur.Limit, cur.Amount, cur.Enforce, cur.Thresholds)
		if len(changed) > 0 {
			id := cur.ID
			p.Update(res, declare.Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdatePlatformLimit(ctx, adminapi.UpdatePlatformLimitInput{Rule: id, Body: body})
				return err
			})
		}
	}
	for _, k := range declare.SortedKeys(have) {
		if !seen[k] {
			r := have[k]
			name, _ := tenantName(st, r.Tenant)
			p.NotInDocument("platform_limit " + limitResource(name, Limit{Provider: r.Provider, Model: r.Model, Metric: string(r.Metric), Currency: r.Currency}))
		}
	}
	return nil
}

// planSettings plans the time zone and the metadata keys of a tenant: the first half of its settings.
func planSettings(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.(*Settings)
	id := p.Target.Tenant
	set := members
	if set == nil {
		set = &Settings{}
	}
	// Settings: the time zone and the metadata keys first.
	if set.TimeZone != "" && set.TimeZone != g.zone {
		zone := set.TimeZone
		p.Update("setting time_zone", zone, func(ctx context.Context, c *adminapi.Client) error {
			_, err := c.SetTenantTimeZone(ctx, adminapi.SetTenantTimeZoneInput{Tenant: id, Body: adminapi.TenantTimeZoneSet{TimeZone: zone}})
			return err
		})
	}
	if set.MetadataKeys != nil && (!g.metadataLimited || !declare.SameSet(*set.MetadataKeys, g.metadataKeys)) {
		keys := declare.NonNilStrings(slices.Clone(*set.MetadataKeys))
		p.Update("setting metadata_keys", declare.Join(declare.Sorted(keys)), func(ctx context.Context, c *adminapi.Client) error {
			_, err := c.SetMetadataKeys(ctx, adminapi.SetMetadataKeysInput{Tenant: id, Body: adminapi.MetadataKeysSet{Keys: keys}})
			return err
		})
	}
	return nil
}

// planModelRestriction plans the model restriction of a tenant.
func planModelRestriction(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.(*Restriction)
	id := p.Target.Tenant
	// The model restriction.
	if members != nil {
		models := declare.NonNilStrings(slices.Clone(members.Models))
		if !g.restricted || !declare.SameSet(models, g.restriction) {
			p.Update("model_restriction", declare.Join(declare.Sorted(models)), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.SetModelRestriction(ctx, adminapi.SetModelRestrictionInput{Tenant: id, Body: adminapi.ModelRestrictionSet{Models: models}})
				return err
			})
		}
	}
	return nil
}

// planLimits plans the limit rules of a tenant.
func planLimits(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.([]Limit)
	id := p.Target.Tenant
	sas, err := declare.Get[[]declare.ServiceAccount](p.Doc, "service_accounts")
	if err != nil {
		return err
	}
	// Limits.
	haveLimit := map[string]adminapi.LimitRule{}
	subjectOfKey := map[string]string{}
	for _, r := range g.limits {
		subject, mapping, ok := limitSubject(st, r)
		if !ok {
			continue
		}
		l := limitOf(r, subject, mapping)
		haveLimit[subjectKey(l)] = r
		subjectOfKey[subjectKey(l)] = l.subjectText()
	}
	limits := slices.Clone(members)
	slices.SortFunc(limits, func(a, b Limit) int { return cmp.Compare(subjectKey(a), subjectKey(b)) })
	seen := map[string]bool{}
	for _, l := range limits {
		key := subjectKey(l)
		seen[key] = true
		res := "limit " + limitResource(l.subjectText(), l)
		cur, ok := haveLimit[key]
		if !ok {
			kind, ref, _ := subjectOf(l.Subject)
			switch {
			case l.Mapping != nil:
				kind = "key"
				if _, known := p.Ref("mapping")[l.subjectText()]; !known {
					p.Conflict(res, "the subject mapping does not exist")
					continue
				}
			case kind == "service_account":
				if _, known := p.Ref("serviceAccount")[ref]; !known && !inSAs(sas, ref) {
					p.Conflict(res, "the service account does not exist")
					continue
				}
			}
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				body := adminapi.LimitRuleCreate{SubjectKind: adminapi.LimitSubjectKind(kind), Provider: l.Provider, Model: l.Model, Metric: adminapi.LimitMetric(l.Metric),
					Limit: l.Limit, Amount: l.Amount, Currency: l.Currency, Enforce: l.Enforce, Thresholds: l.Thresholds}
				switch {
				case l.Mapping != nil:
					body.SubjectID = p.Ref("mapping")[l.subjectText()]
					if body.SubjectID == "" {
						return errors.New("the subject mapping has no ID")
					}
				case kind == "service_account":
					body.SubjectID = p.Ref("serviceAccount")[ref]
					if body.SubjectID == "" {
						return errors.New("the service account has no ID")
					}
				case kind == "key":
					body.SubjectID = ref
				}
				_, err := c.CreateLimit(ctx, adminapi.CreateLimitInput{Tenant: id, Body: body})
				return err
			})
			continue
		}
		body, changed := limitUpdate(l, cur.Limit, cur.Amount, cur.Enforce, cur.Thresholds)
		if len(changed) > 0 {
			rid := cur.ID
			p.Update(res, declare.Join(changed), func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.UpdateLimit(ctx, adminapi.UpdateLimitInput{Tenant: id, Rule: rid, Body: body})
				return err
			})
		}
	}
	for _, k := range declare.SortedKeys(haveLimit) {
		if !seen[k] {
			r := haveLimit[k]
			p.NotInDocument("limit " + limitResource(subjectOfKey[k], Limit{Provider: r.Provider, Model: r.Model, Metric: string(r.Metric), Currency: r.Currency}))
		}
	}
	return nil
}

// planPrices plans the price lists of a tenant: versions are only added.
func planPrices(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.([]PriceList)
	id := p.Target.Tenant
	// Price lists: versions are only added.
	type verKey struct {
		currency, ref string
		at            time.Time
	}
	haveVer := map[verKey]adminapi.TenantPriceVersion{}
	for _, v := range g.prices {
		if v.Kind == adminapi.TenantPriceKindPrice {
			haveVer[verKey{v.Currency, v.Provider + "/" + v.Model, v.ValidFrom.UTC()}] = v
		}
	}
	lists := slices.Clone(members)
	slices.SortFunc(lists, func(a, b PriceList) int { return cmp.Compare(a.Currency, b.Currency) })
	inDocVer := map[verKey]bool{}
	for _, pl := range lists {
		vs := slices.Clone(pl.Versions)
		slices.SortFunc(vs, func(a, b PriceVersion) int {
			return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model), declare.ParseInstant(a.ValidFrom).Compare(declare.ParseInstant(b.ValidFrom)))
		})
		for _, v := range vs {
			ref := v.Provider + "/" + v.Model
			at := declare.ParseInstant(v.ValidFrom)
			k := verKey{pl.Currency, ref, at}
			inDocVer[k] = true
			res := "price " + pl.Currency + " " + ref + " " + declare.Instant(at)
			if cur, ok := haveVer[k]; ok {
				if !sameRates(v.Rates, ratesOut(cur.Rates)) {
					p.Conflict(res, "a version with this valid_from exists with other rates; versions are only added")
				}
				continue
			}
			if at.Before(p.Now()) {
				p.Add("skipped", res, "in the past", nil)
				continue
			}
			currency := pl.Currency
			p.Create(res, func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.CreatePriceListVersion(ctx, adminapi.CreatePriceListVersionInput{Tenant: id, Body: adminapi.TenantPriceCreate{Provider: v.Provider, Model: v.Model,
					Currency: currency, ValidFrom: &at, Note: v.Note, Rates: ratesIn(v.Rates)}})
				return err
			})
		}
	}
	var verKeys []verKey
	for k := range haveVer {
		verKeys = append(verKeys, k)
	}
	slices.SortFunc(verKeys, func(a, b verKey) int {
		return cmp.Or(cmp.Compare(a.currency, b.currency), cmp.Compare(a.ref, b.ref), a.at.Compare(b.at))
	})
	for _, k := range verKeys {
		if !inDocVer[k] {
			p.NotInDocument("price " + k.currency + " " + k.ref + " " + declare.Instant(k.at))
		}
	}
	return nil
}

// planCurrency plans the active currency of a tenant, last: a budget may need its list first.
func planCurrency(p *declare.Planner, st *declare.State, v any) error {
	g := gwState(st)
	_ = g
	members := v.(*Settings)
	id := p.Target.Tenant
	set := members
	if set == nil {
		set = &Settings{}
	}
	// The active currency last: a budget may need its list first.
	if set.ActiveCurrency != "" && set.ActiveCurrency != g.currency {
		cur := set.ActiveCurrency
		p.Update("setting active_currency", cur, func(ctx context.Context, c *adminapi.Client) error {
			_, err := c.SetActiveCurrency(ctx, adminapi.SetActiveCurrencyInput{Tenant: id, Body: adminapi.ActiveCurrencySet{Currency: cur}})
			return err
		})
	}
	return nil
}

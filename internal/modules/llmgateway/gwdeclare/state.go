package gwdeclare

import (
	"cmp"
	"context"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
)

// state is what the gateway's sections read, kept in the declare.State under one key.
type state struct {
	// Platform.
	providers []adminapi.Provider
	endpoints map[string][]adminapi.Endpoint // by provider name
	models    []adminapi.Model
	overrides map[string][]adminapi.PriceVersion
	grants    map[string][]adminapi.ModelOrganizationGrant // by model ID
	ceilings  []adminapi.PlatformLimit
	zones     map[string]string // the time zone of the ceilings of an organization, by name
	// Organization.
	orgGrants []adminapi.OrganizationModelGrant
	orgLimits []adminapi.OrganizationLimit
	// Tenant.
	zone, currency  string
	metadataKeys    []string
	metadataLimited bool // restricted to metadataKeys, which may be none
	restricted      bool
	restriction     []string
	limits          []adminapi.LimitRule
	prices          []adminapi.TenantPriceVersion
}

const stateKey = "llm-gateway"

// gwState is the gateway's part of the state, made on first use.
func gwState(st *declare.State) *state {
	g := declare.StateGet[*state](st, stateKey)
	if g == nil {
		g = &state{endpoints: map[string][]adminapi.Endpoint{}, overrides: map[string][]adminapi.PriceVersion{}, grants: map[string][]adminapi.ModelOrganizationGrant{}, zones: map[string]string{}}
		st.Put(stateKey, g)
	}
	return g
}

// wantedModels is the models, by reference, that the document names in a member that needs their grants or overrides.
func wantedModels(st *declare.State) map[string]bool {
	out := map[string]bool{}
	if st.Doc == nil {
		return out
	}
	models, _ := declare.Get[[]Model](st.Doc, "models")
	grants, _ := declare.Get[[]ModelGrant](st.Doc, "model_grants")
	overrides, _ := declare.Get[[]PriceVersion](st.Doc, "price_overrides")
	for _, m := range models {
		out[m.Provider+"/"+m.Name] = true
	}
	for _, g := range grants {
		out[g.Provider+"/"+g.Model] = true
	}
	for _, o := range overrides {
		out[o.Provider+"/"+o.Model] = true
	}
	return out
}

// ---- reading

func readProviders(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g := gwState(st)
	var err error
	if g.providers, err = declare.Drain(func(cur string) ([]adminapi.Provider, string, error) {
		l, err := c.ListProviders(ctx, adminapi.ListProvidersInput{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	}); err != nil {
		return err
	}
	for _, p := range g.providers {
		name := p.Name
		eps, err := declare.Drain(func(cur string) ([]adminapi.Endpoint, string, error) {
			l, err := c.ListEndpoints(ctx, adminapi.ListEndpointsInput{Provider: name, Cursor: cur})
			if err != nil {
				return nil, "", err
			}
			return l.Items, l.NextCursor, nil
		})
		if err != nil {
			return err
		}
		g.endpoints[name] = eps
	}
	return nil
}

func readModels(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g := gwState(st)
	var err error
	g.models, err = declare.Drain(func(cur string) ([]adminapi.Model, string, error) {
		l, err := c.ListModels(ctx, adminapi.ListModelsInput{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	return err
}

// readGrants reads the grants of the models that can have them (selected availability) and of those the
// document names.
func readGrants(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g := gwState(st)
	wanted := wantedModels(st)
	for _, m := range g.models {
		id, ref := m.ID, m.Provider+"/"+m.Name
		if m.Availability == adminapi.ModelAvailabilitySelected || wanted[ref] {
			gs, err := declare.Drain(func(cur string) ([]adminapi.ModelOrganizationGrant, string, error) {
				l, err := c.ListModelGrants(ctx, adminapi.ListModelGrantsInput{Model: id, Cursor: cur})
				if err != nil {
					return nil, "", err
				}
				return l.Items, l.NextCursor, nil
			})
			if err != nil {
				return err
			}
			g.grants[id] = gs
		}
	}
	return nil
}

// readOverrides reads the price overrides of the models that have one in force and of those the document names.
func readOverrides(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g := gwState(st)
	wanted := wantedModels(st)
	for _, m := range g.models {
		id, ref := m.ID, m.Provider+"/"+m.Name
		if m.PriceOverride || wanted[ref] {
			vs, err := declare.Drain(func(cur string) ([]adminapi.PriceVersion, string, error) {
				l, err := c.ListPriceVersions(ctx, adminapi.ListPriceVersionsInput{Model: id, Cursor: cur})
				if err != nil {
					return nil, "", err
				}
				return l.Items, l.NextCursor, nil
			})
			if err != nil {
				return err
			}
			for _, v := range vs {
				if v.Source == adminapi.PriceSourceOverride {
					g.overrides[id] = append(g.overrides[id], v)
				}
			}
		}
	}
	return nil
}

func readCeilings(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g := gwState(st)
	var err error
	g.ceilings, err = declare.Drain(func(cur string) ([]adminapi.PlatformLimit, string, error) {
		l, err := c.ListPlatformLimits(ctx, adminapi.ListPlatformLimitsInput{Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	return err
}

func readSettings(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g, id := gwState(st), st.Tenant()
	tz, err := declare.Soft(c.GetTenantTimeZone(ctx, adminapi.GetTenantTimeZoneInput{Tenant: id}))
	if err != nil {
		return err
	}
	if tz != nil {
		g.zone = tz.TimeZone
	}
	ac, err := declare.Soft(c.GetActiveCurrency(ctx, adminapi.GetActiveCurrencyInput{Tenant: id}))
	if err != nil {
		return err
	}
	if ac != nil {
		g.currency = ac.Currency
	}
	mk, err := declare.Soft(c.GetMetadataKeys(ctx, adminapi.GetMetadataKeysInput{Tenant: id}))
	if err != nil {
		return err
	}
	if mk != nil && mk.Restricted {
		g.metadataKeys, g.metadataLimited = declare.Sorted(mk.Keys), true
	}
	return nil
}

func readRestriction(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g := gwState(st)
	mr, err := declare.Soft(c.GetModelRestriction(ctx, adminapi.GetModelRestrictionInput{Tenant: st.Tenant()}))
	if err != nil {
		return err
	}
	if mr != nil && mr.Restricted {
		g.restricted, g.restriction = true, declare.Sorted(mr.Models)
	}
	return nil
}

func readLimits(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g, id := gwState(st), st.Tenant()
	var err error
	g.limits, err = declare.Drain(func(cur string) ([]adminapi.LimitRule, string, error) {
		l, err := c.ListLimits(ctx, adminapi.ListLimitsInput{Tenant: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	return err
}

func readPrices(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	g, id := gwState(st), st.Tenant()
	var err error
	g.prices, err = declare.Drain(func(cur string) ([]adminapi.TenantPriceVersion, string, error) {
		l, err := c.ListPriceListVersions(ctx, adminapi.ListPriceListVersionsInput{Tenant: id, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	return err
}

// ---- exporting

func exportProviders(st *declare.State) (any, []string) {
	g := gwState(st)
	var out []Provider
	for _, p := range g.providers {
		pr := Provider{Name: p.Name, APIFamily: string(p.ApiFamily), DisplayName: p.DisplayName, Description: p.Description, DatasetProvider: p.DatasetProvider,
			StreamUsageOption: string(p.StreamUsageOption)}
		for _, e := range g.endpoints[p.Name] {
			pr.Endpoints = append(pr.Endpoints, Endpoint{Name: e.Name, BaseURL: e.BaseURL, Region: e.Region, Private: e.Private, IsDefault: e.IsDefault, Description: e.Description})
		}
		slices.SortFunc(pr.Endpoints, func(a, b Endpoint) int { return cmp.Compare(a.Name, b.Name) })
		out = append(out, pr)
	}
	slices.SortFunc(out, func(a, b Provider) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func exportModels(st *declare.State) (any, []string) {
	g := gwState(st)
	var out []Model
	for _, m := range g.models {
		out = append(out, Model{Provider: m.Provider, Name: m.Name, UpstreamID: m.UpstreamID, DisplayName: m.DisplayName, Description: m.Description,
			Status: string(m.Status), Availability: string(m.Availability), Capabilities: declare.NonEmptyStrings(declare.Sorted(m.Capabilities)), ContextWindow: m.ContextWindow,
			MaxOutputTokens: m.MaxOutputTokens, DefaultOutputTokens: m.DefaultOutputTokens})
	}
	slices.SortFunc(out, func(a, b Model) int { return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Name, b.Name)) })
	return out, nil
}

func exportGrants(st *declare.State) (any, []string) {
	g := gwState(st)
	var out []ModelGrant
	for _, m := range g.models {
		var orgs []string
		for _, gr := range g.grants[m.ID] {
			orgs = append(orgs, gr.OrganizationName)
		}
		if len(orgs) > 0 {
			out = append(out, ModelGrant{Provider: m.Provider, Model: m.Name, Organizations: declare.Sorted(orgs)})
		}
	}
	slices.SortFunc(out, func(a, b ModelGrant) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model))
	})
	return out, nil
}

func exportOverrides(st *declare.State) (any, []string) {
	g := gwState(st)
	var out []PriceVersion
	for _, m := range g.models {
		for _, v := range g.overrides[m.ID] {
			out = append(out, PriceVersion{Provider: m.Provider, Model: m.Name, ValidFrom: declare.Instant(v.ValidFrom), Note: v.Note, Currency: v.Currency, Rates: ratesOut(v.Rates)})
		}
	}
	slices.SortFunc(out, func(a, b PriceVersion) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model), declare.ParseInstant(a.ValidFrom).Compare(declare.ParseInstant(b.ValidFrom)))
	})
	return out, nil
}

func exportCeilings(st *declare.State) (any, []string) {
	g := gwState(st)
	var out []Limit
	for _, r := range g.ceilings {
		out = append(out, Limit{Organization: r.OrganizationName, Provider: r.Provider, Model: r.Model, Metric: string(r.Metric), Limit: r.Limit, Amount: r.Amount,
			Currency: r.Currency, Enforce: r.Enforce, Thresholds: declare.NonEmptyInts(r.Thresholds)})
	}
	sortLimits(out, func(l Limit) string { return limitKey(l.orgRef(), l) })
	return out, nil
}

func exportSettings(st *declare.State) (any, []string) {
	g := gwState(st)
	if g.zone == "" && g.currency == "" && !g.metadataLimited {
		return nil, nil
	}
	s := &Settings{TimeZone: g.zone, ActiveCurrency: g.currency}
	if g.metadataLimited {
		keys := declare.NonNilStrings(g.metadataKeys)
		s.MetadataKeys = &keys
	}
	return s, nil
}

func exportRestriction(st *declare.State) (any, []string) {
	g := gwState(st)
	if !g.restricted {
		return nil, nil
	}
	return &Restriction{Models: declare.NonNilStrings(g.restriction)}, nil
}

func exportLimits(st *declare.State) (any, []string) {
	g := gwState(st)
	var out []Limit
	var left []string
	for _, r := range g.limits {
		subject, mapping, ok := limitSubject(st, r)
		if !ok {
			left = append(left, fmt.Sprintf("a limit rule (%s) on a subject that has no portable name is not in the document", r.Metric))
			continue
		}
		out = append(out, limitOf(r, subject, mapping))
	}
	sortLimits(out, subjectKey)
	return out, left
}

func exportPrices(st *declare.State) (any, []string) {
	g := gwState(st)
	var left []string
	byCurrency := map[string][]PriceVersion{}
	for _, v := range g.prices {
		if v.Kind != adminapi.TenantPriceKindPrice {
			left = append(left, fmt.Sprintf("a price withdrawal of %s/%s (%s) from %s is not in the document", v.Provider, v.Model, v.Currency, declare.Instant(v.ValidFrom)))
			continue
		}
		byCurrency[v.Currency] = append(byCurrency[v.Currency], PriceVersion{Provider: v.Provider, Model: v.Model, ValidFrom: declare.Instant(v.ValidFrom), Note: v.Note, Rates: ratesOut(v.Rates)})
	}
	var out []PriceList
	for cur, vs := range byCurrency {
		slices.SortFunc(vs, func(a, b PriceVersion) int {
			return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model), declare.ParseInstant(a.ValidFrom).Compare(declare.ParseInstant(b.ValidFrom)))
		})
		out = append(out, PriceList{Currency: cur, Versions: vs})
	}
	slices.SortFunc(out, func(a, b PriceList) int { return cmp.Compare(a.Currency, b.Currency) })
	return out, left
}

// ---- helpers

// sameDecimal compares two rates as numbers, so that 2.5 and 2.50 are the same rate.
func sameDecimal(a, b string) bool {
	x, ok1 := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	if !ok1 || !ok2 {
		return a == b
	}
	return x.Cmp(y) == 0
}

func sameRates(a []Rate, b []Rate) bool {
	if len(a) != len(b) {
		return false
	}
	less := func(x, y Rate) int {
		return cmp.Or(cmp.Compare(x.Category, y.Category), cmp.Compare(x.Threshold, y.Threshold))
	}
	a, b = slices.Clone(a), slices.Clone(b)
	slices.SortFunc(a, less)
	slices.SortFunc(b, less)
	for i := range a {
		if a[i].Category != b[i].Category || a[i].Threshold != b[i].Threshold || !sameDecimal(a[i].Rate, b[i].Rate) {
			return false
		}
	}
	return true
}

func ratesOut(in []adminapi.PriceRate) []Rate {
	out := make([]Rate, len(in))
	for i, r := range in {
		out[i] = Rate{Category: string(r.Category), Threshold: r.Threshold, Rate: r.Rate}
	}
	slices.SortFunc(out, func(x, y Rate) int {
		return cmp.Or(cmp.Compare(x.Category, y.Category), cmp.Compare(x.Threshold, y.Threshold))
	})
	return out
}

func ratesIn(in []Rate) []adminapi.PriceRate {
	out := make([]adminapi.PriceRate, len(in))
	for i, r := range in {
		out[i] = adminapi.PriceRate{Category: adminapi.PriceCategory(r.Category), Threshold: r.Threshold, Rate: r.Rate}
	}
	return out
}

// reKeyID is the public ID of a virtual key; a rule whose key subject is not one is a rule on a subject mapping.
var reKeyID = regexp.MustCompile(`^t[a-z2-7]{16}$`)

var (
	reSubjectSA  = regexp.MustCompile(`^service_account: ?(.+)$`)
	reSubjectKey = regexp.MustCompile(`^key: ?(t[a-z2-7]{16})$`)
)

// subjectOf splits a subject of a limit into its kind and reference.
func subjectOf(s string) (kind, ref string, ok bool) {
	switch {
	case s == "tenant":
		return "tenant", "", true
	case reSubjectSA.MatchString(s):
		return "service_account", reSubjectSA.FindStringSubmatch(s)[1], true
	case reSubjectKey.MatchString(s):
		return "key", reSubjectKey.FindStringSubmatch(s)[1], true
	}
	return "", "", false
}

// subjectText is the subject of a rule as a text: the string form, or the mapping form written
// "mapping: SCOPE/ISSUER/SUBJECT" (the order of the rules of an export is the order of this text).
func (l Limit) subjectText() string {
	if l.Mapping != nil {
		return l.Mapping.Text()
	}
	return l.Subject
}

// tenantRef is the tenant a ceiling of an organization is on: "default" for every tenant.
func (l Limit) tenantRef() string {
	if l.Tenant == "" {
		return "default"
	}
	return l.Tenant
}

// orgRef is the organization a ceiling of the platform is on: "default" for every organization.
func (l Limit) orgRef() string {
	if l.Organization == "" {
		return "default"
	}
	return l.Organization
}

// limitKey is the natural key of a limit rule: its subject (or tenant), provider, model, metric and currency.
func limitKey(subject string, l Limit) string {
	return strings.Join([]string{subject, l.Provider, l.Model, l.Metric, l.Currency}, "|")
}

func subjectKey(l Limit) string { return limitKey(l.subjectText(), l) }

func sortLimits(in []Limit, key func(Limit) string) {
	slices.SortFunc(in, func(a, b Limit) int { return cmp.Compare(key(a), key(b)) })
}

// limitSubject is the subject of a rule as a document writes it: a string, or a mapping; ok is
// false for a rule that a document cannot express (a rule on a subject that cannot be named).
func limitSubject(st *declare.State, r adminapi.LimitRule) (subject string, mapping *declare.MappingSubject, ok bool) {
	switch r.SubjectKind {
	case adminapi.LimitSubjectKindTenant:
		return "tenant", nil, true
	case adminapi.LimitSubjectKindServiceAccount:
		for _, a := range st.ServiceAccounts() {
			if a.ID == r.SubjectID {
				return "service_account: " + a.Name, nil, true
			}
		}
	case adminapi.LimitSubjectKindKey:
		if reKeyID.MatchString(r.SubjectID) {
			return "key: " + r.SubjectID, nil, true
		}
		for _, m := range st.SubjectMappings() {
			if m.ID == r.SubjectID {
				if k, found := st.MappingKey(m); found {
					return "", &k, true
				}
			}
		}
	}
	return "", nil, false
}

func limitOf(r adminapi.LimitRule, subject string, mapping *declare.MappingSubject) Limit {
	return Limit{Subject: subject, Mapping: mapping, Provider: r.Provider, Model: r.Model, Metric: string(r.Metric), Limit: r.Limit, Amount: r.Amount, Currency: r.Currency,
		Enforce: r.Enforce, Thresholds: declare.NonEmptyInts(r.Thresholds)}
}

func limitResource(subject string, l Limit) string {
	s := subject + " " + l.Metric
	if l.Provider != "" || l.Model != "" {
		s += " " + l.Provider + "/" + l.Model
	}
	if l.Currency != "" {
		s += " " + l.Currency
	}
	return s
}

// limitUpdate lists what of a rule in the document differs from the rule held.
func limitUpdate(d Limit, limit int, amount string, enforce bool, thresholds []int) (adminapi.LimitRuleUpdate, []string) {
	var body adminapi.LimitRuleUpdate
	var changed []string
	if d.Limit != limit {
		body.Limit = adminapi.Some(d.Limit)
		changed = append(changed, "limit")
	}
	if d.Amount != amount && (d.Amount == "" || amount == "" || !sameDecimal(d.Amount, amount)) {
		body.Amount = adminapi.Some(d.Amount)
		changed = append(changed, "amount")
	}
	if d.Enforce != enforce {
		body.Enforce = adminapi.Some(d.Enforce)
		changed = append(changed, "enforce")
	}
	if !declare.SameInts(d.Thresholds, thresholds) {
		body.Thresholds = adminapi.Some(nonEmptyIntsOrEmpty(d.Thresholds))
		changed = append(changed, "thresholds")
	}
	return body, changed
}

func nonEmptyIntsOrEmpty(in []int) []int {
	if in == nil {
		return []int{}
	}
	return in
}

// inSAs reports whether the document declares a service account of the name.
func inSAs(sas []declare.ServiceAccount, name string) bool {
	for _, a := range sas {
		if a.Name == name {
			return true
		}
	}
	return false
}

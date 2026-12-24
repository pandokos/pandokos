package psdeclare

// What the member reads of a tenant, and the export made of it.

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// Why the member cannot be planned or exported.
const (
	causeSettings = "the caller may not read the settings"
	causeList     = "the caller may not read the policies"
	causeContent  = "the caller may not read the content of policies"
	causeUpgrade  = "the upgrade is not complete"
)

// held is what was read of a tenant. The read runs for every tenant document, so a refusal that says nothing about
// the rest of the document is kept here with its cause, for the steps that need the member.
type held struct {
	cause   string
	refusal error
	// policies are those of the tenant by name, normalized; ContentUnknown marks a content that cannot be read.
	policies map[string]*policy.Policy
	bindings map[string]adminapi.PseudonymizationBinding // by the name of the account
	// settings hold the export; nil, with the cause, when they cannot be read, which only a member with an export
	// needs: the caller may not, or the upgrade is not complete.
	settings      *adminapi.PseudonymizationSettings
	settingsCause string
}

// causeOf is the cause under which a refusal is kept, empty for an error that is not one.
func causeOf(err error, forbidden string) string {
	var pe *adminapi.ProblemError
	switch {
	case !errors.As(err, &pe):
		return ""
	case pe.Problem.Status == http.StatusForbidden:
		return forbidden
	case pe.Problem.Status == http.StatusConflict && pe.Problem.Code == adminapi.ProblemCodeUpgradePending:
		return causeUpgrade
	}
	return ""
}

func read(ctx context.Context, c *adminapi.Client, st *declare.State) error {
	h := &held{policies: map[string]*policy.Policy{}, bindings: map[string]adminapi.PseudonymizationBinding{}}
	if err := h.read(ctx, c, st.Tenant()); err != nil {
		if h.cause == "" {
			return err
		}
		h.refusal = err
	}
	st.Put(memberKey, h)
	return nil
}

// read fills h. An error that h.cause explains is one to keep.
func (h *held) read(ctx context.Context, c *adminapi.Client, tenant string) error {
	list, err := declare.Drain(func(cur string) ([]adminapi.PseudonymizationPolicy, string, error) {
		l, err := c.ListPolicies(ctx, adminapi.ListPoliciesInput{Tenant: tenant, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		h.cause = causeOf(err, causeList)
		return err
	}
	bindings, err := declare.Drain(func(cur string) ([]adminapi.PseudonymizationBinding, string, error) {
		l, err := c.ListPolicyBindings(ctx, adminapi.ListPolicyBindingsInput{Tenant: tenant, Cursor: cur})
		if err != nil {
			return nil, "", err
		}
		return l.Items, l.NextCursor, nil
	})
	if err != nil {
		h.cause = causeOf(err, causeList)
		return err
	}
	settings, err := c.GetPseudonymizationSettings(ctx, adminapi.GetPseudonymizationSettingsInput{Tenant: tenant})
	switch {
	case causeOf(err, causeSettings) != "":
		h.settingsCause = causeOf(err, causeSettings)
	case err != nil:
		return err
	default:
		h.settings = settings
	}
	for _, b := range bindings {
		h.bindings[b.Name] = b
	}
	for _, a := range list {
		p := stored(a)
		content, err := c.GetPolicyContent(ctx, adminapi.GetPolicyContentInput{Tenant: tenant, Policy: a.Name})
		var pe *adminapi.ProblemError
		switch {
		case errors.As(err, &pe) && pe.Problem.Code == adminapi.ProblemCodePolicyUnusable:
			p.ContentUnknown = true
		case err != nil:
			h.cause = causeOf(err, causeContent)
			return err
		default:
			p.Content.Allow = content.Allow
			for _, x := range content.Patterns {
				p.Content.Patterns = append(p.Content.Patterns, policy.Pattern{Label: x.Label, Expression: x.Expression})
			}
			for _, x := range content.Terms {
				p.Content.Terms = append(p.Content.Terms, policy.Terms{Label: x.Label, Values: x.Values})
			}
		}
		normalized := policy.Normalize(*p)
		h.policies[a.Name] = &normalized
	}
	return nil
}

// stored is a policy as the administration returns it, without its content.
func stored(a adminapi.PseudonymizationPolicy) *policy.Policy {
	p := &policy.Policy{Name: a.Name, Description: a.Description, Default: a.Default,
		OrdinaryWords: string(a.OrdinaryWords), Unreadable: string(a.Unreadable), ExemptModels: a.ExemptModels,
		Analyse: string(a.Analyse), ScopeRequired: a.ScopeRequired}
	kinds := make([]string, len(a.Kinds)) // never nil: a policy with no kind is not one with all of them
	for i, k := range a.Kinds {
		kinds[i] = string(k)
	}
	p.SetWritten(kinds, string(a.Labels))
	return p
}

// written is a policy as a document writes it.
func written(p *policy.Policy) Policy {
	out := Policy{Name: p.Name, Description: p.Description, Default: p.Default, Kinds: kindNames(p),
		OrdinaryWords: p.OrdinaryWords, Labels: string(p.Labels), Unreadable: p.Unreadable,
		ExemptModels: declare.NonEmptyStrings(p.ExemptModels), Analyse: p.Analyse, ScopeRequired: &p.ScopeRequired,
		Allow: declare.NonEmptyStrings(p.Content.Allow)}
	for _, x := range p.Content.Patterns {
		out.Patterns = append(out.Patterns, Pattern{Label: x.Label, Expression: x.Expression})
	}
	for _, x := range p.Content.Terms {
		out.Terms = append(out.Terms, Terms{Label: x.Label, Values: x.Values})
	}
	return out
}

func kindNames(p *policy.Policy) []string {
	out := make([]string, len(p.Kinds))
	for i, k := range p.Kinds {
		out[i] = string(k)
	}
	return out
}

// export writes the member whole or not at all: a member without a content would empty it when applied, and one
// without a policy would clear its bindings.
func export(st *declare.State) (any, []string) {
	none := (*Document)(nil)
	h := declare.StateGet[*held](st, memberKey)
	if h == nil {
		return none, nil
	}
	if h.cause != "" {
		return none, []string{memberKey + ": " + h.cause}
	}
	d := &Document{}
	var leftOut []string
	at := map[string]int{}
	for _, name := range slices.Sorted(maps.Keys(h.policies)) {
		if h.policies[name].ContentUnknown {
			leftOut = append(leftOut, memberKey+": the content of the policy "+name+" cannot be read")
			continue
		}
		at[name] = len(d.Policies)
		d.Policies = append(d.Policies, written(h.policies[name]))
	}
	if len(leftOut) > 0 {
		return none, leftOut
	}
	for _, account := range slices.Sorted(maps.Keys(h.bindings)) {
		b := h.bindings[account]
		if b.Exempt {
			d.ExemptServiceAccounts = append(d.ExemptServiceAccounts, account)
		} else if i, ok := at[b.Policy]; ok {
			d.Policies[i].ServiceAccounts = append(d.Policies[i].ServiceAccounts, account)
		}
	}
	switch s := h.settings; {
	case h.settingsCause == causeUpgrade: // nothing can have been written
	case s == nil:
		leftOut = append(leftOut, memberKey+".export: "+h.settingsCause)
	case s.ExportEnabled || s.ExportEndpoint != "":
		d.Export = &Export{Enabled: s.ExportEnabled, Endpoint: s.ExportEndpoint}
	}
	if len(d.Policies) == 0 && len(d.ExemptServiceAccounts) == 0 && d.Export == nil {
		return none, leftOut
	}
	return d, leftOut
}

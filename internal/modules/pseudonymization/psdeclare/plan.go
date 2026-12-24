package psdeclare

// The step of the member in a plan: the policies, the default last among them, then the bindings, then what is
// cleared. A line names members, counts, labels and the words of a weakening: nothing here formats a term, an allow
// value or an expression into a string.

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

const (
	resourcePolicy  = "pseudonymization_policy "
	resourceBinding = "pseudonymization_binding "
	resourceExport  = "pseudonymization_export"
)

// plan creates and replaces the policies of the member and sets its bindings. A policy that the member leaves out is
// left alone; a binding or an exemption that it leaves out is cleared, since the member says them all. The server
// decides what weakens; the lines say what the client can see of it.
func plan(p *declare.Planner, st *declare.State, v any) error {
	d := v.(*Document)
	if d == nil {
		return nil
	}
	h := declare.StateGet[*held](st, memberKey)
	if h.cause != "" {
		return fmt.Errorf("%s: %s: %w", memberKey, h.cause, h.refusal)
	}
	if err := knownAccounts(p, st, d); err != nil {
		return err
	}
	after := planPolicies(p, h, d)
	planBindings(p, h, d, after)
	return planExport(p, h, d.Export)
}

// knownAccounts refuses a name that neither the tenant nor the document has as a service account.
func knownAccounts(p *declare.Planner, st *declare.State, d *Document) error {
	declared, err := declare.Get[[]declare.ServiceAccount](p.Doc, "service_accounts")
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, a := range declared {
		known[a.Name] = true
	}
	for _, a := range st.ServiceAccounts() {
		known[a.Name] = true
	}
	check := func(at string, names []string) error {
		for _, n := range names {
			if !known[n] {
				return declare.Invalidf("%s: unknown service account %q", at, n)
			}
		}
		return nil
	}
	for i, w := range d.Policies {
		if err := check(fmt.Sprintf("%s.policies[%d].service_accounts", memberKey, i), w.ServiceAccounts); err != nil {
			return err
		}
	}
	return check(memberKey+".exempt_service_accounts", d.ExemptServiceAccounts)
}

// planPolicies adds the lines of the policies and gives the policies as they will be.
func planPolicies(p *declare.Planner, h *held, d *Document) map[string]*policy.Policy {
	id := p.Target.Tenant
	wanted := make([]policy.Policy, len(d.Policies))
	newDefault := false
	for i, w := range d.Policies {
		wanted[i] = w.policy()
		newDefault = newDefault || w.Default
	}
	// The default last: it takes the default from the policy that has it, in one call.
	slices.SortFunc(wanted, func(a, b policy.Policy) int {
		if a.Default != b.Default {
			if a.Default {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	after := maps.Clone(h.policies)
	for _, w := range wanted {
		cur := h.policies[w.Name]
		send := w
		// A policy that loses the default to another of the document keeps it until that one takes it: taken away
		// on its own, the tenant would be left without a default, which weakens.
		if cur != nil && cur.Default && !send.Default && newDefault {
			send.Default = true
		}
		var had *policy.Policy // the default until this call
		for _, o := range after {
			if o.Default {
				had = o
			}
		}
		if send.Default {
			for name, o := range after {
				if o.Default {
					lost := *o
					lost.Default = false
					after[name] = &lost
				}
			}
		}
		after[w.Name] = &send
		res := resourcePolicy + w.Name
		if cur == nil {
			weakened := policy.Created(&send)
			if send.Default {
				for _, w := range policy.Weaker(had, &send) {
					if !slices.Contains(weakened, w) {
						weakened = append(weakened, w)
					}
				}
			}
			p.Add("create", res, detail(nil, &send, weakened), put(id, send))
			continue
		}
		if len(members(cur, &send)) == 0 {
			continue
		}
		weakened := policy.Weaker(cur, &send)
		if cur.Default && !send.Default {
			weakened = append(weakened, policy.Weaker(cur, nil)...)
		}
		if send.Default && !cur.Default {
			weakened = append(weakened, policy.Weaker(had, &send)...)
		}
		p.Update(res, detail(cur, &send, weakened), put(id, send))
	}
	for _, name := range slices.Sorted(maps.Keys(h.policies)) {
		if !slices.ContainsFunc(wanted, func(w policy.Policy) bool { return w.Name == name }) {
			p.NotInDocument(resourcePolicy + name)
		}
	}
	return after
}

// The members of the content.
const (
	memberPatterns = "patterns"
	memberTerms    = "terms"
	memberAllow    = "allow"
)

// members are the names of the members in which two normalized policies differ.
func members(a, b *policy.Policy) []string {
	var out []string
	differ := func(name string, same bool) {
		if !same {
			out = append(out, name)
		}
	}
	differ("description", a.Description == b.Description)
	differ("default", a.Default == b.Default)
	differ("kinds", slices.Equal(a.Kinds, b.Kinds))
	differ("ordinary_words", a.OrdinaryWords == b.OrdinaryWords)
	differ("labels", a.Labels == b.Labels)
	differ("unreadable", a.Unreadable == b.Unreadable)
	differ("exempt_models", slices.Equal(a.ExemptModels, b.ExemptModels))
	differ("analyse", a.Analyse == b.Analyse)
	differ("scope_required", a.ScopeRequired == b.ScopeRequired)
	if a.ContentUnknown {
		return append(out, "content")
	}
	differ(memberPatterns, slices.Equal(a.Content.Patterns, b.Content.Patterns))
	differ(memberTerms, slices.EqualFunc(a.Content.Terms, b.Content.Terms, func(x, y policy.Terms) bool {
		return x.Label == y.Label && slices.Equal(x.Values, y.Values)
	}))
	differ(memberAllow, slices.Equal(a.Content.Allow, b.Content.Allow))
	return out
}

func count(p *policy.Policy, member string) int {
	switch member {
	case memberPatterns:
		return len(p.Content.Patterns)
	case memberAllow:
		return len(p.Content.Allow)
	}
	n := 0
	for _, l := range p.Content.Terms {
		n += len(l.Values)
	}
	return n
}

// labelsOf are the labels of the content of a policy, sorted.
func labelsOf(p *policy.Policy) []string {
	var out []string
	for _, x := range p.Content.Patterns {
		out = append(out, x.Label)
	}
	for _, x := range p.Content.Terms {
		out = append(out, x.Label)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// detail says what a line of a policy changes: cur is nil for a policy that is created.
func detail(cur, next *policy.Policy, weakened []string) string {
	var said []string
	content := false
	if cur == nil {
		for _, m := range []string{memberPatterns, memberTerms, memberAllow} {
			if n := count(next, m); n > 0 {
				said, content = append(said, fmt.Sprintf("%s %d", m, n)), true
			}
		}
	} else {
		for _, m := range members(cur, next) {
			switch m {
			case memberPatterns, memberTerms, memberAllow:
				content = true
				m = fmt.Sprintf("%s %d \u2192 %d", m, count(cur, m), count(next, m))
			case "content":
				content = true
				m = "content (it cannot be read)"
			}
			said = append(said, m)
		}
	}
	parts := []string{}
	if len(said) > 0 {
		parts = append(parts, strings.Join(said, ", "))
	}
	if labels := labelsOf(next); content && len(labels) > 0 {
		parts = append(parts, "labels "+strings.Join(labels, ", "))
	}
	return strings.Join(append(parts, weakens(weakened)...), "; ")
}

// weakens is the part of a detail that says in what a change protects less.
func weakens(words []string) []string {
	if len(words) == 0 {
		return nil
	}
	var once []string
	for _, w := range words {
		if !slices.Contains(once, w) {
			once = append(once, w)
		}
	}
	return []string{"weakens: " + strings.Join(once, ", ")}
}

// put writes a policy whole.
func put(tenant string, w policy.Policy) declare.Call {
	return func(ctx context.Context, c *adminapi.Client) error {
		body := adminapi.PseudonymizationPolicyRequest{Description: w.Description, Default: w.Default,
			Kinds:         make([]adminapi.PseudonymizationPolicyKind, len(w.Kinds)),
			OrdinaryWords: adminapi.PseudonymizationOrdinaryWords(w.OrdinaryWords),
			Labels:        adminapi.PseudonymizationLabels(w.Labels),
			Unreadable:    adminapi.PseudonymizationUnreadable(w.Unreadable),
			ExemptModels:  w.ExemptModels,
			Analyse:       adminapi.PseudonymizationAnalyse(w.Analyse),
			ScopeRequired: w.ScopeRequired, Allow: w.Content.Allow}
		for i, k := range w.Kinds {
			body.Kinds[i] = adminapi.PseudonymizationPolicyKind(k)
		}
		for _, x := range w.Content.Patterns {
			body.Patterns = append(body.Patterns, adminapi.PseudonymizationPattern{Label: x.Label, Expression: x.Expression})
		}
		for _, x := range w.Content.Terms {
			body.Terms = append(body.Terms, adminapi.PseudonymizationTerms{Label: x.Label, Values: x.Values})
		}
		_, err := c.PutPolicy(ctx, adminapi.PutPolicyInput{Tenant: tenant, Policy: w.Name, Body: body})
		return err
	}
}

// target is the binding of an account: a policy by name, or exempt.
type target struct {
	policy string
	exempt bool
}

// protection is the policy that applies to an account with that binding, nil for none; the zero target of an
// account that is not bound follows the default.
func protection(policies map[string]*policy.Policy, t target, bound bool) *policy.Policy {
	switch {
	case t.exempt:
		return nil
	case bound:
		return policies[t.policy]
	}
	for _, p := range policies {
		if p.Default {
			return p
		}
	}
	return nil
}

// planBindings adds the bindings of the member that are not as they are, and then clears those it leaves out. after
// are the policies as the calls before these leave them.
func planBindings(p *declare.Planner, h *held, d *Document, after map[string]*policy.Policy) {
	id := p.Target.Tenant
	wanted := map[string]target{}
	for _, w := range d.Policies {
		for _, a := range w.ServiceAccounts {
			wanted[a] = target{policy: w.Name}
		}
	}
	for _, a := range d.ExemptServiceAccounts {
		wanted[a] = target{exempt: true}
	}
	for _, name := range slices.Sorted(maps.Keys(wanted)) {
		to := wanted[name]
		cur, bound := h.bindings[name]
		from := target{policy: cur.Policy, exempt: cur.Exempt}
		if bound && from == to {
			continue
		}
		action, said := "create", "exempt"
		if bound {
			action = "update"
		}
		if !to.exempt {
			said = "policy " + to.policy
		}
		weakened := policy.Weaker(protection(after, from, bound), protection(after, to, true))
		refs := p.Ref("serviceAccount")
		p.Add(action, resourceBinding+name, strings.Join(append([]string{said}, weakens(weakened)...), "; "),
			func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.SetAccountPolicy(ctx, adminapi.SetAccountPolicyInput{Tenant: id, ServiceAccount: refs[name],
					Body: adminapi.AccountPolicyRequest{Policy: to.policy, Exempt: to.exempt}})
				return err
			})
	}
	for _, name := range slices.Sorted(maps.Keys(h.bindings)) {
		if _, ok := wanted[name]; ok {
			continue
		}
		cur := h.bindings[name]
		weakened := policy.Weaker(protection(after, target{policy: cur.Policy, exempt: cur.Exempt}, true),
			protection(after, target{}, false))
		account := cur.ServiceAccount
		p.Update(resourceBinding+name, strings.Join(append([]string{"clear, to follow the default"}, weakens(weakened)...), "; "),
			func(ctx context.Context, c *adminapi.Client) error {
				_, err := c.ClearAccountPolicy(ctx, adminapi.ClearAccountPolicyInput{Tenant: id, ServiceAccount: account})
				return err
			})
	}
}

// planExport changes the export of the tenant to what the member says. The headers stay where they are: an address
// that has stored headers is changed only where they can be given again.
func planExport(p *declare.Planner, h *held, want *Export) error {
	if want == nil {
		return nil
	}
	if h.settings == nil {
		return fmt.Errorf("%s.export: %s", memberKey, h.settingsCause)
	}
	cur := h.settings
	var body adminapi.PseudonymizationSettingsUpdate
	var said []string
	if want.Endpoint != cur.ExportEndpoint {
		if cur.ExportHeadersSet && want.Endpoint != "" {
			return declare.Invalidf("%s.export.endpoint: headers are stored for the address the tenant has and do not follow to "+
				"another: change it on the settings, with the headers", memberKey)
		}
		body.ExportEndpoint = adminapi.Optional[string]{Set: true, Value: want.Endpoint}
		said = append(said, "endpoint")
		if cur.ExportHeadersSet {
			said = append(said, "the stored headers are removed")
		}
	}
	if want.Enabled != cur.ExportEnabled {
		body.ExportEnabled = adminapi.Optional[bool]{Set: true, Value: want.Enabled}
		word := "off"
		if want.Enabled {
			word = "on"
		}
		said = append(said, "turned "+word)
	}
	if len(said) == 0 {
		return nil
	}
	id := p.Target.Tenant
	p.Update(resourceExport, strings.Join(said, ", "), func(ctx context.Context, c *adminapi.Client) error {
		_, err := c.UpdatePseudonymizationSettings(ctx, adminapi.UpdatePseudonymizationSettingsInput{Tenant: id, Body: body})
		return err
	})
	return nil
}

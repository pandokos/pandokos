package psadmin

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/perm"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psstore"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// The operations on the policies of a tenant. No error, line or audit row holds an expression, a term or an allow
// value, and no answer does but that of getPolicyContent.

// The resource and the actions of the audit rows of the policies.
const (
	resourcePolicy     = "pseudonymization_policy"
	actionPolicyCreate = "pseudonymization_policy.create"
	actionPolicyUpdate = "pseudonymization_policy.update"
	actionPolicyDelete = "pseudonymization_policy.delete"
)

// mayWeaken says whether the caller may lower a protection of the tenant.
func mayWeaken(ctx context.Context, t tenant.ID) bool {
	return authz.Decide(admin.PrincipalOf(ctx), perm.PolicyWeaken, authz.Target{TenantID: t}) == authz.Allow
}

// weakened writes the line of a change that protects less than what it replaced.
func (s *Server) weakened(ctx context.Context, operation string, c psstore.Change) {
	if len(c.Weakened) > 0 {
		s.o.Logger.InfoContext(ctx, "pseudonymization policy weakened", "request_id", admin.RequestID(ctx),
			"operation", operation, "weakened", c.Weakened)
	}
}

// ListPolicies serves listPolicies.
func (s *Server) ListPolicies(ctx context.Context, in adminapi.ListPoliciesInput) (*adminapi.PseudonymizationPolicyList, error) {
	return runPolicy(ctx, s, "list_policies", in.Tenant, reads, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationPolicyList, error) {
		if in.Cursor != "" && !policy.ValidName(in.Cursor) {
			return nil, invalid("cursor", "is not a cursor of this collection")
		}
		limit, ask := admin.LimitOf(in.Limit)
		rows, err := s.o.Store.Policies(ctx, t, in.Cursor, int(ask))
		if err != nil {
			return nil, err
		}
		use, err := s.use(ctx, t)
		if err != nil {
			return nil, err
		}
		out := &adminapi.PseudonymizationPolicyList{Items: []adminapi.PseudonymizationPolicy{}}
		if len(rows) > limit {
			rows = rows[:limit]
			out.NextCursor = rows[limit-1].Policy.Name
		}
		for _, r := range rows {
			answer, err := s.answer(ctx, t, r, use)
			if err != nil {
				return nil, err
			}
			out.Items = append(out.Items, *answer)
		}
		return out, nil
	})
}

// GetPolicy serves getPolicy.
func (s *Server) GetPolicy(ctx context.Context, in adminapi.GetPolicyInput) (*adminapi.PseudonymizationPolicy, error) {
	return runPolicy(ctx, s, "get_policy", in.Tenant, reads, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationPolicy, error) {
		r, err := s.o.Store.Policy(ctx, t, in.Policy, false)
		if err != nil {
			return nil, err
		}
		use, err := s.use(ctx, t)
		if err != nil {
			return nil, err
		}
		return s.answer(ctx, t, r, use)
	})
}

// GetPolicyContent serves getPolicyContent.
func (s *Server) GetPolicyContent(ctx context.Context, in adminapi.GetPolicyContentInput) (*adminapi.PseudonymizationPolicyContent, error) {
	return runPolicy(ctx, s, "get_policy_content", in.Tenant, reads, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationPolicyContent, error) {
		r, err := s.o.Store.Policy(ctx, t, in.Policy, true)
		if err != nil {
			return nil, err
		}
		c := r.Policy.Content
		out := &adminapi.PseudonymizationPolicyContent{Patterns: []adminapi.PseudonymizationPattern{},
			Terms: []adminapi.PseudonymizationTerms{}, Allow: nonNil(c.Allow)}
		for _, x := range c.Patterns {
			out.Patterns = append(out.Patterns, adminapi.PseudonymizationPattern{Label: x.Label, Expression: x.Expression})
		}
		for _, x := range c.Terms {
			out.Terms = append(out.Terms, adminapi.PseudonymizationTerms{Label: x.Label, Values: nonNil(x.Values)})
		}
		return out, nil
	})
}

// PutPolicy serves putPolicy.
func (s *Server) PutPolicy(ctx context.Context, in adminapi.PutPolicyInput) (*adminapi.PseudonymizationPolicy, error) {
	return runPolicy(ctx, s, "put_policy", in.Tenant, writes, func(ctx context.Context, t tenant.ID) (*adminapi.PseudonymizationPolicy, error) {
		p := policy.Normalize(requested(in.Policy, in.Body))
		if faults := policy.Validate(p); len(faults) > 0 {
			fields := make([]adminapi.FieldError, len(faults))
			for i, f := range faults {
				fields[i] = adminapi.FieldError{Field: f.Field, Message: f.Message}
			}
			return nil, admin.InvalidFields(fields)
		}
		use, err := s.use(ctx, t)
		if err != nil {
			return nil, err
		}
		if err := writable(in.Body.Kinds, use); err != nil {
			return nil, err
		}
		c, err := s.o.Store.PutPolicy(ctx, t, p, mayWeaken(ctx, t), func(ctx context.Context, tx store.Tx, c psstore.Change) error {
			return s.recordPut(ctx, tx, t, c)
		})
		if err != nil {
			return nil, err
		}
		s.weakened(ctx, "put_policy", c)
		r, err := s.o.Store.Policy(ctx, t, p.Name, false)
		if err != nil {
			return nil, err
		}
		return s.answer(ctx, t, r, use)
	})
}

// DeletePolicy serves deletePolicy.
func (s *Server) DeletePolicy(ctx context.Context, in adminapi.DeletePolicyInput) (*adminapi.NoContent, error) {
	return runPolicy(ctx, s, "delete_policy", in.Tenant, writes, func(ctx context.Context, t tenant.ID) (*adminapi.NoContent, error) {
		c, err := s.o.Store.DeletePolicy(ctx, t, in.Policy, mayWeaken(ctx, t), func(ctx context.Context, tx store.Tx, c psstore.Change) error {
			detail := map[string]any{"policy": c.Before.Name, "default": c.Before.Default}
			if len(c.Weakened) > 0 {
				detail["weakened"] = c.Weakened
			}
			return s.record(ctx, tx, t, actionPolicyDelete, resourcePolicy, c.ID, detail)
		})
		if err != nil {
			return nil, err
		}
		s.weakened(ctx, "delete_policy", c)
		return &adminapi.NoContent{}, nil
	})
}

// recordPut writes the row of a policy created or replaced, and that of the policy that lost the default to it.
func (s *Server) recordPut(ctx context.Context, tx store.Tx, t tenant.ID, c psstore.Change) error {
	action := actionPolicyUpdate
	if c.Created {
		action = actionPolicyCreate
	}
	if err := s.record(ctx, tx, t, action, resourcePolicy, c.ID, changeDetail(c)); err != nil {
		return err
	}
	if c.DefaultMovedFrom == "" {
		return nil
	}
	return s.record(ctx, tx, t, actionPolicyUpdate, resourcePolicy, c.DefaultMovedFromID,
		map[string]any{"policy": c.DefaultMovedFrom, "default": admin.Change(true, false)})
}

// changeDetail says what a put changed: the members that are in clear with their two values; of the description only
// that it changed; of the content the counts, the labels and that it changed, never a value or an expression.
func changeDetail(c psstore.Change) map[string]any {
	after := c.After
	before := c.Before
	if before == nil {
		before = &policy.Policy{}
	}
	detail := map[string]any{"policy": after.Name}
	member := func(name string, same bool, from, to any) {
		switch {
		case c.Created:
			detail[name] = admin.Change(nil, to)
		case !same:
			detail[name] = admin.Change(from, to)
		}
	}
	member("default", before.Default == after.Default, before.Default, after.Default)
	member("kinds", slices.Equal(before.Kinds, after.Kinds), before.Kinds, after.Kinds)
	member("unreadable", before.Unreadable == after.Unreadable, before.Unreadable, after.Unreadable)
	member("exempt_models", slices.Equal(before.ExemptModels, after.ExemptModels), before.ExemptModels, nonNil(after.ExemptModels))
	member("analyse", before.Analyse == after.Analyse, before.Analyse, after.Analyse)
	member("scope_required", before.ScopeRequired == after.ScopeRequired, before.ScopeRequired, after.ScopeRequired)
	if before.Description != after.Description {
		detail["description_changed"] = true
	}
	count := func(name string, from, to int) {
		if from != to {
			detail[name] = admin.Change(from, to)
		}
	}
	now := c.After.Content
	terms := 0
	for _, l := range now.Terms {
		terms += len(l.Values)
	}
	count("patterns", c.BeforeCounts.Patterns, len(now.Patterns))
	count("terms", c.BeforeCounts.Terms, terms)
	count("allow", c.BeforeCounts.Allow, len(now.Allow))
	if before.ContentUnknown || !slices.Equal(before.Content.Encode(), now.Encode()) {
		detail["content_changed"] = true
	}
	// What the labels were is not known where the content could not be read.
	if !before.ContentUnknown {
		had, has := labelsOf(before.Content), labelsOf(now)
		if added := without(has, had); len(added) > 0 {
			detail["labels_added"] = added
		}
		if removed := without(had, has); len(removed) > 0 {
			detail["labels_removed"] = removed
		}
	}
	if len(c.Weakened) > 0 {
		detail["weakened"] = c.Weakened
	}
	return detail
}

// labelsOf are the labels of a content.
func labelsOf(c policy.Content) map[string]bool {
	out := map[string]bool{}
	for _, x := range c.Patterns {
		out[x.Label] = true
	}
	for _, x := range c.Terms {
		out[x.Label] = true
	}
	return out
}

// without are the labels of a that are not in b, in order.
func without(a, b map[string]bool) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(a)), func(l string) bool { return b[l] })
}

// requested is the policy a request writes. Kinds left out stay nil, which is refused; an empty list stays empty.
func requested(name string, b adminapi.PseudonymizationPolicyRequest) policy.Policy {
	p := policy.Policy{Name: name, Description: b.Description, Default: b.Default, Unreadable: string(b.Unreadable), ExemptModels: b.ExemptModels,
		Analyse: string(b.Analyse), ScopeRequired: b.ScopeRequired, Content: policy.Content{Allow: b.Allow}}
	if b.Kinds != nil {
		p.Kinds = make([]scope.Kind, len(b.Kinds))
		for i, k := range b.Kinds {
			p.Kinds[i] = scope.Kind(k)
		}
	}
	for _, x := range b.Patterns {
		p.Content.Patterns = append(p.Content.Patterns, policy.Pattern{Label: x.Label, Expression: x.Expression})
	}
	for _, x := range b.Terms {
		p.Content.Terms = append(p.Content.Terms, policy.Terms{Label: x.Label, Values: x.Values})
	}
	return p
}

// usage is what a stored policy of a tenant is judged against.
type usage struct {
	installation policy.Installation
	country      string
}

func (s *Server) use(ctx context.Context, t tenant.ID) (usage, error) {
	settings, err := s.o.Store.Settings(ctx, t)
	if err != nil {
		return usage{}, err
	}
	in, _ := s.installation()
	return usage{in, settings.Country}, nil
}

// writable refuses kinds that the installation does not find for the tenant, each at its place in the request.
func writable(written []adminapi.PseudonymizationPolicyKind, use usage) error {
	switch {
	case len(written) == 0:
		return nil
	case !use.installation.Configured:
		return refusal(http.StatusConflict, adminapi.ProblemCodeRecognizerNotConfigured)
	case !use.installation.Held:
		return refusal(http.StatusServiceUnavailable, adminapi.ProblemCodeRecognizerUnavailable)
	}
	var fields []adminapi.FieldError
	for i, k := range written {
		message := ""
		switch findable(string(k), use.installation, use.country) {
		case "kind_unknown":
			message = "is not found by the recognizer of this installation"
		case "country_required":
			message = "is a national kind and the tenant has no country"
		}
		if message != "" {
			fields = append(fields, adminapi.FieldError{Field: "kinds[" + strconv.Itoa(i) + "]", Message: message})
		}
	}
	if fields != nil {
		return admin.InvalidFields(fields)
	}
	return nil
}

// usable says whether a stored policy can be applied, and why not. The labels of its content are checked too, so the
// content is opened when it has any; one that cannot be opened makes the policy unusable with no reason of its own.
func (s *Server) usable(ctx context.Context, t tenant.ID, r psstore.PolicyRow, use usage) (bool, string, error) {
	compiled := &policy.Compiled{Kinds: r.Policy.Kinds}
	if r.ContentLost {
		return false, "", nil
	}
	if r.Counts.Patterns+r.Counts.Terms > 0 {
		whole, err := s.o.Store.Policy(ctx, t, r.Policy.Name, true)
		switch {
		case errors.Is(err, psstore.ErrNotFound): // deleted since it was listed
		case err != nil:
			// Whatever keeps this one content shut, the others are still listed; only the end of the request is an error.
			// An unusable content was said by the store; of another failure the line holds no error.
			if ctx.Err() == nil && !errors.Is(err, psstore.ErrPolicyUnusable) {
				s.o.Logger.ErrorContext(ctx, "pseudonymization policy unusable", "request_id", admin.RequestID(ctx), "cause", "read")
			}
			return false, "", ctx.Err()
		}
		for _, x := range whole.Policy.Content.Patterns {
			compiled.Patterns = append(compiled.Patterns, policy.Expression{Label: x.Label})
		}
		for _, x := range whole.Policy.Content.Terms {
			compiled.Terms = append(compiled.Terms, policy.Term{Label: x.Label})
		}
	}
	reason := policy.Usable(compiled, use.installation, use.country)
	return reason == "", reason, nil
}

// answer is a policy without its content.
func (s *Server) answer(ctx context.Context, t tenant.ID, r psstore.PolicyRow, use usage) (*adminapi.PseudonymizationPolicy, error) {
	usable, reason, err := s.usable(ctx, t, r, use)
	if err != nil {
		return nil, err
	}
	p := r.Policy
	kinds := make([]adminapi.PseudonymizationPolicyKind, len(p.Kinds))
	for i, k := range p.Kinds {
		kinds[i] = adminapi.PseudonymizationPolicyKind(k)
	}
	return &adminapi.PseudonymizationPolicy{Name: p.Name, Description: p.Description, Default: p.Default, Kinds: kinds,
		Usable: usable, UnusableReason: reason, Unreadable: adminapi.PseudonymizationUnreadable(p.Unreadable),
		ExemptModels: nonNil(p.ExemptModels), Analyse: adminapi.PseudonymizationAnalyse(p.Analyse),
		ScopeRequired: p.ScopeRequired, PatternCount: r.Counts.Patterns, TermCount: r.Counts.Terms,
		AllowCount: r.Counts.Allow, ContentLost: r.ContentLost, Version: int(r.Version), BoundAccounts: r.BoundAccounts,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}, nil
}

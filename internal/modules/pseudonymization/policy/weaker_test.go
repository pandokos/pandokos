package policy_test

// What a change protects less (sprint.md §6.5): T-1982.

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// strict is a policy that protects all that the settings can, with one of each content.
func strict() policy.Policy {
	return policy.Normalize(policy.Policy{Name: "main", OrdinaryWords: "always", ExemptModels: []string{"local/a"}, ScopeRequired: true,
		Content: policy.Content{
			Patterns: []policy.Pattern{{Label: "CASE", Expression: "[0-9]{3}"}},
			Terms:    []policy.Terms{{Label: "PROJECT", Values: []string{"Aurora"}}},
			Allow:    []string{"Studio Verdi"},
		}})
}

func plain(kinds ...canon.Kind) *policy.Policy {
	p := policy.Normalize(policy.Policy{Name: "main", Kinds: append([]canon.Kind{}, kinds...)})
	return &p
}

// T-1982: the table of §6.5 row by row.
func TestWeaker(t *testing.T) {
	for _, c := range []struct {
		name string
		next func(*policy.Policy)
		want []string
	}{
		{"the same", func(*policy.Policy) {}, nil},
		{"labels and description", func(p *policy.Policy) { p.Labels, p.Description, p.Name = "it", "other", "other" }, nil},
		{"a kind less", func(p *policy.Policy) { p.Kinds = p.Kinds[1:] }, []string{"kinds"}},
		{"a pattern changed", func(p *policy.Policy) { p.Content.Patterns = []policy.Pattern{{Label: "CASE", Expression: "[0-9]{4}"}} }, []string{"patterns"}},
		{"a pattern relabelled", func(p *policy.Policy) { p.Content.Patterns = []policy.Pattern{{Label: "FILE", Expression: "[0-9]{3}"}} }, []string{"patterns"}},
		{"a term under another label", func(p *policy.Policy) {
			p.Content.Terms = []policy.Terms{{Label: "PRODUCT", Values: []string{"Aurora"}}}
		}, []string{"terms"}},
		{"an allow value more", func(p *policy.Policy) { p.Content.Allow = []string{"Studio Verdi", "Aldo"} }, []string{"allow"}},
		{"second sign", func(p *policy.Policy) { p.OrdinaryWords = "second_sign" }, []string{"ordinary_words"}},
		{"unreadable allowed", func(p *policy.Policy) { p.Unreadable = "allow" }, []string{"unreadable"}},
		{"a model more", func(p *policy.Policy) { p.ExemptModels = []string{"local/a", "local/b"} }, []string{"exempt_models"}},
		{"all at once", func(p *policy.Policy) {
			p.Kinds, p.Content = []canon.Kind{}, policy.Content{Allow: []string{"Aldo"}}
			p.OrdinaryWords, p.Unreadable, p.ExemptModels = "second_sign", "allow", []string{"local/b"}
			p.Analyse, p.ScopeRequired = "marked", false
		}, []string{"kinds", "patterns", "terms", "allow", "ordinary_words", "unreadable", "exempt_models", "analyse",
			"scope_required"}},
		{"marked parts alone", func(p *policy.Policy) { p.Analyse = "marked" }, []string{"analyse"}},
		{"no scope required", func(p *policy.Policy) { p.ScopeRequired = false }, []string{"scope_required"}},
		{"content unknown", func(p *policy.Policy) { p.ContentUnknown, p.Content = true, policy.Content{} }, []string{"content_unknown"}},
		{"content unknown and a kind less", func(p *policy.Policy) {
			p.ContentUnknown, p.Content, p.Kinds = true, policy.Content{}, p.Kinds[1:]
		}, []string{"kinds", "content_unknown"}},
	} {
		prev, next := strict(), strict()
		c.next(&next)
		if got := policy.Weaker(&prev, &next); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// The other direction of each row weakens nothing but what the reverse of the change does.
	prev, next := strict(), strict()
	prev.Kinds, prev.OrdinaryWords, prev.Unreadable, prev.ExemptModels, prev.Content = []canon.Kind{}, "second_sign", "allow",
		[]string{"local/a", "local/b"}, policy.Content{Allow: []string{"Studio Verdi", "Aldo"}}
	next.ExemptModels = []string{"local/a"}
	prev.Analyse, prev.ScopeRequired = "marked", false
	if got := policy.Weaker(&prev, &next); got != nil {
		t.Errorf("a change that protects more: %q", got)
	}
	// A content that cannot be read before the change.
	lost, after := strict(), strict()
	lost.ContentUnknown, lost.Content = true, policy.Content{}
	if got := policy.Weaker(&lost, &after); !slices.Equal(got, []string{"content_unknown"}) {
		t.Errorf("replacing a lost content: %q", got)
	}
}

// T-1982: none is not nothing: it is compared as names and addresses.
func TestWeakerAgainstNone(t *testing.T) {
	allowed := plain(canon.Name, canon.Address)
	allowed.Content.Allow = []string{"Studio Verdi"}
	full := strict()
	lost := plain(canon.Name, canon.Address)
	lost.ContentUnknown = true
	for _, c := range []struct {
		name       string
		prev, next *policy.Policy
		want       []string
	}{
		{"none against none", nil, nil, nil},
		{"emails alone", nil, plain(canon.Email), []string{"kinds"}},
		{"names without addresses", nil, plain(canon.Name), []string{"kinds"}},
		{"an allow list", nil, allowed, []string{"allow"}},
		{"names and addresses", nil, plain(canon.Name, canon.Address), nil},
		{"all kinds", nil, plain(policy.AllKinds...), nil},
		{"unreadable and models are not said", nil, &policy.Policy{Kinds: []canon.Kind{canon.Name, canon.Address},
			Unreadable: "allow", ExemptModels: []string{"local/a"}, OrdinaryWords: "second_sign"}, nil},
		{"removed, names and addresses", plain(canon.Name, canon.Address), nil, []string{"removed"}},
		{"removed, nothing looked for", plain(), nil, []string{"removed"}},
		{"removed, all kinds", &full, nil, []string{"removed", "kinds"}},
		{"from a lost content", lost, nil, []string{"removed", "content_unknown"}},
		{"to a lost content", nil, lost, []string{"content_unknown"}},
	} {
		if got := policy.Weaker(c.prev, c.next); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// T-1982: on random pairs, a policy is never weaker than itself, adding never weakens, and "no less" is transitive.
func TestWeakerProperties(t *testing.T) {
	const seed = 1982
	r := rand.New(rand.NewPCG(seed, seed))
	some := func(from []string) []string {
		var out []string
		for _, v := range from {
			if r.IntN(2) == 0 {
				out = append(out, v)
			}
		}
		return out
	}
	one := func(a, b string) string {
		if r.IntN(2) == 0 {
			return a
		}
		return b
	}
	values, labels := []string{"alpha", "beta", "gamma", "delta"}, []string{"CASE", "FILE", "PROJECT"}
	random := func() policy.Policy {
		p := policy.Policy{Name: "main", Kinds: []canon.Kind{}, OrdinaryWords: one("second_sign", "always"),
			Unreadable: one("refuse", "allow"), ExemptModels: some([]string{"local/a", "local/b"}),
			Analyse: one("all", "marked"), ScopeRequired: r.IntN(2) == 0}
		for _, k := range []canon.Kind{canon.Email, canon.Name, canon.Address} {
			if r.IntN(2) == 0 {
				p.Kinds = append(p.Kinds, k)
			}
		}
		for _, l := range some(labels) {
			p.Content.Patterns = append(p.Content.Patterns, policy.Pattern{Label: l, Expression: values[r.IntN(len(values))]})
		}
		for _, l := range some(labels) {
			p.Content.Terms = append(p.Content.Terms, policy.Terms{Label: l, Values: some(values)})
		}
		p.Content.Allow = some(values)
		return policy.Normalize(p)
	}
	const n = 2000
	all := make([]policy.Policy, n+1)
	for i := range all {
		all[i] = random()
	}
	noLess := 0
	for i := range n {
		a, b := all[i], all[i+1]
		if got := policy.Weaker(&a, &a); got != nil {
			t.Fatalf("seed %d, index %d: weaker than itself: %q", seed, i, got)
		}
		more := b
		more.Kinds = append(slices.Clone(b.Kinds), canon.VAT)
		more.Content.Terms = append(slices.Clone(b.Content.Terms), policy.Terms{Label: "PRODUCT", Values: []string{"added"}})
		more.Content.Patterns = append(slices.Clone(b.Content.Patterns), policy.Pattern{Label: "PRODUCT", Expression: "added"})
		more.OrdinaryWords, more.Unreadable = "always", "refuse"
		more.Analyse, more.ScopeRequired = "all", true
		if got := policy.Weaker(&b, &more); got != nil {
			t.Fatalf("seed %d, index %d: adding weakens: %q", seed, i, got)
		}
		// a, then a policy that protects no less than a by construction or by chance, then another.
		c := random()
		if policy.Weaker(&a, &b) == nil && policy.Weaker(&b, &c) == nil {
			noLess++
			if got := policy.Weaker(&a, &c); got != nil {
				t.Fatalf("seed %d, index %d: not transitive: %q", seed, i, got)
			}
		}
		if policy.Weaker(&a, &b) == nil && policy.Weaker(&b, &more) == nil {
			noLess++
			if got := policy.Weaker(&a, &more); got != nil {
				t.Fatalf("seed %d, index %d: not transitive through adding: %q", seed, i, got)
			}
		}
	}
	if noLess == 0 {
		t.Errorf("seed %d: no chain of two changes that weaken nothing was drawn", seed)
	}
}

// A policy that is made without requiring a scope protects less than one that says nothing of it.
func TestCreated(t *testing.T) {
	t.Parallel()
	if got := policy.Created(&policy.Policy{}); !slices.Equal(got, []string{"scope_required"}) {
		t.Errorf("a new policy with no scope: %v", got)
	}
	if got := policy.Created(&policy.Policy{ScopeRequired: true}); got != nil {
		t.Errorf("a new policy with a scope: %v", got)
	}
}

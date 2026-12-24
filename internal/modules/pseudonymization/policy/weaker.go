package policy

import (
	"slices"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// Weaker says in which members next protects less than prev; nil when in none. A nil policy is no policy, and is
// compared as the kinds name and address with nothing else. Both policies are normalized ones.
func Weaker(prev, next *Policy) []string {
	var out []string
	word := func(weaker bool, w string) {
		if weaker {
			out = append(out, w)
		}
	}
	// Without a policy names and addresses are still found: their kinds and an allow list are compared with that.
	none := &Policy{Kinds: []canon.Kind{canon.Name, canon.Address}}
	was, is := prev, next
	if was == nil {
		was = none
	}
	if is == nil {
		is = none
	}
	// A content that cannot be read is compared with nothing.
	unknown := was.ContentUnknown || is.ContentUnknown
	both := prev != nil && next != nil

	word(prev != nil && next == nil, "removed")
	word(missing(was.Kinds, is.Kinds), "kinds")
	word(both && !unknown && missing(was.Content.Patterns, is.Content.Patterns), "patterns")
	word(both && !unknown && missing(pairs(was.Content.Terms), pairs(is.Content.Terms)), "terms")
	word(!unknown && missing(is.Content.Allow, was.Content.Allow), "allow")
	word(both && was.OrdinaryWords == always && is.OrdinaryWords != always, "ordinary_words")
	word(both && was.Unreadable != allow && is.Unreadable == allow, "unreadable")
	word(both && missing(is.ExemptModels, was.ExemptModels), "exempt_models")
	word(both && was.Analyse != marked && is.Analyse == marked, "analyse")
	word(both && was.ScopeRequired && !is.ScopeRequired, "scope_required")
	word(unknown, "content_unknown")
	return out
}

// missing reports whether a value of list is not in other.
func missing[T comparable](list, other []T) bool {
	return slices.ContainsFunc(list, func(v T) bool { return !slices.Contains(other, v) })
}

type pair struct{ label, value string }

func pairs(lists []Terms) []pair {
	var out []pair
	for _, l := range lists {
		for _, v := range l.Values {
			out = append(out, pair{l.Label, v})
		}
	}
	return out
}

// Created says in which members a new policy protects less than what a policy is when nothing is said of them:
// the requirement of a scope, which is turned off only by who may weaken. Weaker compares what calls are under.
func Created(p *Policy) []string {
	if p.ScopeRequired {
		return nil
	}
	return []string{"scope_required"}
}

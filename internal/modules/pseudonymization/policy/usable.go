package policy

import (
	"slices"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Installation is what is known of the recognizer when a policy is checked.
type Installation struct {
	Configured, Held bool
	Kinds            map[string]bool // the kinds of the catalogue held; true for a national one
}

// Usable says why the policy cannot be applied now: "" when it can. country is that of the text, "" for none. It is
// asked of a policy when it is used: one that was valid when written may list what this installation does not find,
// or hold a label that a later release reserved.
func Usable(p *Compiled, in Installation, country string) (reason string) {
	reserved := func(label string) bool {
		_, ok := token.Reserved(label)
		return ok
	}
	switch {
	case slices.ContainsFunc(p.Patterns, func(x Expression) bool { return reserved(x.Label) }),
		slices.ContainsFunc(p.Terms, func(x Term) bool { return reserved(x.Label) }):
		return "label_reserved"
	case len(p.Kinds) == 0:
		return ""
	case !in.Configured:
		return "recognizer_not_configured"
	case !in.Held:
		return "recognizer_unavailable"
	}
	national := false
	for _, k := range p.Kinds {
		is, listed := in.Kinds[string(k)]
		if !listed || !Known(k) {
			return "kind_unknown"
		}
		national = national || is
	}
	if national && country == "" {
		return "country_required"
	}
	return ""
}

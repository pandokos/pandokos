package policy

import (
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Policy is what a tenant protects. Kinds are sorted.
type Policy struct {
	Name, Description string
	Default           bool
	Kinds             []canon.Kind
	OrdinaryWords     string // "second_sign", "always"
	Labels            token.Language
	Unreadable        string   // "refuse", "allow"
	ExemptModels      []string // each "provider/name", as the catalogue names a model
	Analyse           string   // "all", "marked": the whole of each text, or its marked parts
	ScopeRequired     bool     // a call must name a scope
	Content           Content
	// ContentUnknown marks a policy read from the store whose content was lost or did not open. It is never in a
	// request and never stored; Weaker says "content_unknown" for it.
	ContentUnknown bool
}

// Content is the part of a policy that is sealed.
type Content struct {
	Patterns []Pattern `json:"patterns"`
	Terms    []Terms   `json:"terms"`
	Allow    []string  `json:"allow"`
}

// Pattern is an expression of the tenant and the label of what it finds.
type Pattern struct {
	Label      string `json:"label"`
	Expression string `json:"expression"`
}

// Terms is a list of values of the tenant and their label.
type Terms struct {
	Label  string   `json:"label"`
	Values []string `json:"values"`
}

// kinds are those a policy can list, sorted: the names of the recognizer's contract. They are the kinds of a stored
// value, without the name words, which a policy lists as the person they make, and without those no finding creates.
var kinds = func() []canon.Kind {
	out := []canon.Kind{"person"}
	for _, k := range token.Kinds() {
		switch canon.Kind(k) {
		case canon.Name, canon.IBAN, canon.Text, canon.Other:
		default:
			out = append(out, canon.Kind(k))
		}
	}
	slices.Sort(out)
	return out
}()

// Known reports whether a policy can list the kind: it has a label to be written with.
func Known(k canon.Kind) bool { return slices.Contains(kinds, k) }

// The values of the settings; the first of each is the default.
const (
	secondSign    = "second_sign"
	refuse, allow = "refuse", "allow"
	all, marked   = "all", "marked"
)

// Normalize gives the policy as it is stored: defaults filled, kinds sorted, values trimmed, lists of one label
// joined, repeats dropped. Kinds left out stay a nil slice and an empty list stays empty. A kind that is there twice,
// and a pattern, are kept as they are, which Validate refuses; so is an expression. The policy given is not changed.
// Validate checks a normalized policy.
func Normalize(p Policy) Policy {
	p.Kinds = slices.Clone(p.Kinds)
	slices.Sort(p.Kinds)
	if p.OrdinaryWords == "" {
		p.OrdinaryWords = secondSign
	}
	if p.Labels == "" {
		p.Labels = token.English
	}
	if p.Unreadable == "" {
		p.Unreadable = refuse
	}
	p.ExemptModels = distinct(p.ExemptModels)
	if p.Analyse == "" {
		p.Analyse = all
	}
	p.Content.Patterns = slices.Clone(p.Content.Patterns)
	p.Content.Terms = joined(p.Content.Terms)
	p.Content.Allow = distinct(trimmed(p.Content.Allow))
	return p
}

// distinct is the values of list in their order, each once, in a new slice.
func distinct[T comparable](list []T) []T {
	seen := make(map[T]bool, len(list))
	out := make([]T, 0, len(list))
	for _, v := range list {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func trimmed(list []string) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = strings.TrimSpace(v)
	}
	return out
}

// joined makes one list of the lists of a label, at the place of the first.
func joined(lists []Terms) []Terms {
	var out []Terms
	at := map[string]int{}
	for _, l := range lists {
		i, ok := at[l.Label]
		if !ok {
			i = len(out)
			at[l.Label] = i
			out = append(out, Terms{Label: l.Label})
		}
		out[i].Values = append(out[i].Values, trimmed(l.Values)...)
	}
	for i := range out {
		out[i].Values = distinct(out[i].Values)
	}
	return out
}

// NeedsRecognizer reports whether the policy lists people.
func (p *Policy) NeedsRecognizer() bool { return slices.Contains(p.Kinds, "person") }

// Exempts reports whether calls to the model of that provider are not protected. Both are those to which a call
// was resolved, never the words of a caller.
func (p *Policy) Exempts(provider, model string) bool {
	// The name of a model may hold a slash, that of a provider none.
	return !strings.Contains(provider, "/") && slices.Contains(p.ExemptModels, provider+"/"+model)
}

// SetWritten gives a policy its kinds as a request or a document writes them. Kinds left out, a nil slice, stay nil,
// which Validate refuses; an empty one stays empty: none.
func (p *Policy) SetWritten(written []string) {
	p.Kinds = nil
	if written == nil {
		return
	}
	p.Kinds = make([]canon.Kind, len(written))
	for i, k := range written {
		p.Kinds[i] = canon.Kind(k)
	}
}

package policy

import (
	"errors"
	"regexp"
	"slices"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Compiled is a policy ready for a call.
type Compiled struct {
	// Kinds are the kinds listed that have a checked pattern, in the order of AllKinds: all but name and address.
	Kinds          []canon.Kind
	Names, Address bool
	Patterns       []Expression
	Instructions   int    // of all the expressions together: at most 400
	Terms          []Term // as the policy writes them
	Allow          []string
	OrdinaryAlways bool
	Labels         token.Language
}

// Expression is a compiled custom pattern. Value is the index of the group named "value", 0 for the whole match.
type Expression struct {
	Label string
	Re    *regexp.Regexp
	Value int
}

// Term is one value of a list and the label of the list.
type Term struct{ Label, Written string }

// Compile compiles a valid policy. An expression that does not compile, or that passes a bound, is an error with its
// index and no text: the bounds are held on every call, whatever was stored.
func Compile(p *Policy) (*Compiled, error) {
	c := &Compiled{
		Names:          slices.Contains(p.Kinds, canon.Name),
		Address:        slices.Contains(p.Kinds, canon.Address),
		Allow:          slices.Clone(p.Content.Allow),
		OrdinaryAlways: p.OrdinaryWords == always,
		Labels:         p.Labels,
	}
	if c.Labels == "" {
		c.Labels = token.English
	}
	for _, k := range AllKinds {
		if k != canon.Name && k != canon.Address && slices.Contains(p.Kinds, k) {
			c.Kinds = append(c.Kinds, k)
		}
	}
	for i, x := range p.Content.Patterns {
		n, fault := measure(x.Expression)
		if fault != "" {
			return nil, patternError(i, fault)
		}
		// The bound of the policy is met before the next expression is compiled.
		if c.Instructions += n; c.Instructions > MaxPolicyInstructions {
			return nil, errors.New("policy: the expressions " + tooLargeTogether)
		}
		re, err := regexp.Compile(x.Expression)
		if err != nil {
			return nil, patternError(i, notValid) // the message of regexp quotes the expression
		}
		c.Patterns = append(c.Patterns, Expression{Label: x.Label, Re: re, Value: max(re.SubexpIndex(valueGroup), 0)})
	}
	for _, l := range p.Content.Terms {
		for _, v := range l.Values {
			c.Terms = append(c.Terms, Term{Label: l.Label, Written: v})
		}
	}
	return c, nil
}

// Baseline is what a call without a policy looks for: names and addresses.
func Baseline() *Compiled { return &Compiled{Names: true, Address: true, Labels: token.English} }

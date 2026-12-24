package policy

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// The limits of a policy; the bounds of its expressions are apart.
const (
	maxDescription  = 500 // characters
	maxModels       = 50
	maxPatterns     = 20
	maxLists        = 20
	maxTerms        = 2000 // values in all the lists
	maxAllow        = 200
	minValue        = 2 // bytes, of a term and of an allow value
	maxTermBytes    = 128
	maxAllowedBytes = 256
)

var (
	nameShape  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	modelShape = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}/[A-Za-z0-9][A-Za-z0-9._:@/+-]{0,127}$`) // ModelRef of the API
	labelShape = regexp.MustCompile(`^[A-Z]{2,16}$`)
)

// Fault is one rule that a policy breaks: the path of the member and a fixed sentence. It never holds a value.
type Fault struct{ Field, Message string }

type faultList []Fault

func (f *faultList) add(field, message string) { *f = append(*f, Fault{field, message}) }

// count reports whether a list of n has at most limit items, and says it when it has more.
func (f *faultList) count(field string, n, limit int) {
	if n > limit {
		f.add(field, fmt.Sprintf("has more than %d items", limit))
	}
}

func (f *faultList) oneOf(field, value string, values ...string) {
	if !slices.Contains(values, value) {
		f.add(field, "is not one of "+strings.Join(values, ", "))
	}
}

func (f *faultList) label(field, label string) {
	if !labelShape.MatchString(label) {
		f.add(field, "must be 2 to 16 capital letters")
	} else if _, reserved := token.Reserved(label); reserved {
		f.add(field, "is a reserved label")
	}
}

// size reports whether a value has 2 to limit bytes and no control character.
func (f *faultList) size(field, value string, limit int) bool {
	switch {
	case strings.ContainsFunc(value, unicode.IsControl):
		f.add(field, "holds a control character")
	case len(value) < minValue:
		f.add(field, fmt.Sprintf("is shorter than %d bytes", minValue))
	case len(value) > limit:
		f.add(field, fmt.Sprintf("is longer than %d bytes", limit))
	default:
		return true
	}
	return false
}

// ValidName reports whether a policy may have this name.
func ValidName(name string) bool { return nameShape.MatchString(name) }

// Validate gives the rules that a normalized policy breaks; none for a valid one.
func Validate(p Policy) []Fault {
	var f faultList
	switch {
	case strings.ContainsFunc(p.Name, unicode.IsControl):
		f.add("name", "holds a control character")
	case !ValidName(p.Name):
		f.add("name", "must be 1 to 63 lower-case letters, digits and hyphens, with no hyphen at either end")
	}
	switch {
	case strings.ContainsFunc(p.Description, unicode.IsControl):
		f.add("description", "holds a control character")
	case utf8.RuneCountInString(p.Description) > maxDescription:
		f.add("description", fmt.Sprintf("is longer than %d characters", maxDescription))
	}
	f.kinds(p.Kinds)
	f.oneOf("ordinary_words", p.OrdinaryWords, secondSign, always)
	f.oneOf("labels", string(p.Labels), string(token.English), string(token.Italian))
	f.oneOf("unreadable", p.Unreadable, refuse, allow)
	f.oneOf("analyse", p.Analyse, all, marked)
	f.count("exempt_models", len(p.ExemptModels), maxModels)
	for i, m := range p.ExemptModels {
		if !modelShape.MatchString(m) {
			f.add(fmt.Sprintf("exempt_models[%d]", i), "must be provider/name")
		}
	}
	f.patterns(p.Content.Patterns)
	f.terms(p.Content.Terms)
	f.count("allow", len(p.Content.Allow), maxAllow)
	for i, v := range p.Content.Allow {
		f.size(fmt.Sprintf("allow[%d]", i), v, maxAllowedBytes)
	}
	// Within the limits above a content of valid text always fits; this answers before the column would.
	if len(p.Content.Encode()) > MaxContentBytes {
		f.add("terms", "make the content larger than a policy can hold")
	}
	return f
}

func (f *faultList) kinds(kinds []canon.Kind) {
	all := make([]string, len(AllKinds))
	for i, k := range AllKinds {
		all[i] = string(k)
	}
	for _, k := range kinds {
		if !slices.Contains(AllKinds, k) {
			f.oneOf("kinds", string(k), all...)
			return
		}
	}
	if slices.Contains(kinds, canon.Address) && !slices.Contains(kinds, canon.Name) {
		f.add("kinds", "address needs name")
	}
}

func (f *faultList) patterns(patterns []Pattern) {
	f.count("patterns", len(patterns), maxPatterns)
	seen := map[Pattern]bool{}
	total := 0
	for i, x := range patterns {
		at := fmt.Sprintf("patterns[%d]", i)
		if seen[x] {
			f.add(at, "is repeated")
			continue
		}
		seen[x] = true
		f.label(at+".label", x.Label)
		n, fault := measure(x.Expression)
		if fault != "" {
			f.add(at+".expression", fault)
			continue
		}
		total += n
	}
	if total > MaxPolicyInstructions {
		f.add("patterns", tooLargeTogether)
	}
}

func (f *faultList) terms(lists []Terms) {
	f.count("terms", len(lists), maxLists)
	total := 0
	for i, l := range lists {
		f.label(fmt.Sprintf("terms[%d].label", i), l.Label)
		total += len(l.Values)
		for j, v := range l.Values {
			at := fmt.Sprintf("terms[%d].values[%d]", i, j)
			if f.size(at, v, maxTermBytes) && !strings.ContainsFunc(v, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
				f.add(at, "must hold a letter or a digit")
			}
		}
	}
	f.count("terms", total, maxTerms)
}

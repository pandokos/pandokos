package rules

import (
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// Kind says what a finding is.
type Kind string

// The kinds of a finding.
const (
	Name    Kind = "name"
	Address Kind = "address"
)

// Finding is a part of a text to be replaced, as byte offsets.
type Finding struct {
	Start, End int
	Kind       Kind
}

// Find corrects the answer of a recognizer for one text. Not implemented.
func Find(_ string, _ []recognizer.Span, _ *names.Lists) []Finding { return nil }

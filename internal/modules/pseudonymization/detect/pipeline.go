//nolint:revive // Not written yet: these are the signatures the tests are written for.
package detect

import (
	"context"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// Mode says what is looked for: "all" or "known".
type Mode string

// Spans are the answer of the recognizer for the texts of a call.
type Spans struct{}

// Error is a refusal of a call: a code, never a text.
type Error struct{ Code string }

func (e *Error) Error() string { return "detect: " + e.Code }

// Pipeline finds the values of texts.
type Pipeline struct {
	Recognizer *recognizer.Client
	Lists      *names.Lists
}

// Recognize asks the recognizer once for all the texts.
func (p *Pipeline) Recognize(ctx context.Context, mode Mode, views []jsontext.View) (Spans, error) {
	return Spans{}, nil
}

// Find gives what is to be replaced in each view.
func (p *Pipeline) Find(views []jsontext.View, spans Spans, known scope.Known, near func(string) bool) [][]scope.Found {
	return make([][]scope.Found, len(views))
}

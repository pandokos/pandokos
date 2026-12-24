package detect

import (
	"slices"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Protected is what the protection of the texts of a call gives, before anything is rewritten or written.
type Protected struct {
	// Views are the views of the texts as they were read, and Replacements what is put into each.
	Views        []jsontext.View
	Replacements [][]jsontext.Replacement
	Plan         scope.Plan // what the scope has to take
	Scope        scope.ProtectReport
	Report       Report
}

// Finder gives the values of views; a Pipeline is one.
type Finder interface {
	Find(views []jsontext.View, spans Spans, scanned Scanned, known scope.Known,
		near func(string) bool) ([][]scope.Found, []jsontext.View, Report)
}

// Protect finds the values of the texts, for what is known and what was scanned and recognized, and gives each the
// token that the state of the scope has or would give it. The state is not changed.
func Protect(p Finder, state *scope.State, texts []scope.Text, spans Spans, scanned Scanned,
	known scope.Known) (Protected, error) {
	views := make([]jsontext.View, len(texts))
	for i, t := range texts {
		views[i] = t.View
	}
	found, read, report := p.Find(views, spans, scanned, known, token.NearOf(known.Labels()))
	texts = slices.Clone(texts)
	for i := range texts {
		texts[i].View = read[i]
	}
	repl, plan, rep, err := state.Protect(texts, found)
	if err != nil {
		return Protected{}, err
	}
	return Protected{Views: read, Replacements: repl, Plan: plan, Scope: rep, Report: report}, nil
}

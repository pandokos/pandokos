package detect

import (
	"maps"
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
	Known        scope.Known // what was looked for: that given, and the values found in the texts
}

// Finder gives the values of views; a Pipeline is one.
type Finder interface {
	Find(views []jsontext.View, spans Spans, scanned Scanned, known scope.Known,
		near func(string) bool) ([][]scope.Found, []jsontext.View, Report)
}

// Protect finds the values of the texts, for what is known and what was scanned and recognized, and gives each the
// token that the state of the scope has or would give it. The state is not changed. A value that was found at one place
// is looked for in every text, as it will be in the next call: what is found late must not leave in clear where it
// stands earlier.
func Protect(p Finder, state *scope.State, texts []scope.Text, spans Spans, scanned Scanned,
	known scope.Known) (Protected, error) {
	out, err := protect(p, state, texts, spans, scanned, known)
	if err != nil || len(out.Plan.Entries) == 0 {
		return out, err
	}
	fresh := &scope.State{Options: state.Options}
	fresh.Apply(scope.Plan{Entries: out.Plan.Entries})
	again, err := protect(p, state, texts, spans, scanned, known.With(fresh.Known()))
	if err != nil {
		return Protected{}, err
	}
	// To the second search every value of the call is a known one. The report is of what found each first, and what
	// only the second search found, such as a word learnt in the call, counts as known.
	stages := maps.Clone(out.Report.Stages)
	if more := sum(again.Report.Stages) - sum(stages); more > 0 {
		stages[stageKnown] += more
	}
	again.Report.Stages, again.Report.Allowed = stages, out.Report.Allowed
	return again, nil
}

// sum adds up the findings of the stages.
func sum(stages map[string]int) (n int) {
	for _, count := range stages {
		n += count
	}
	return n
}

// protect is Protect for the values that are known, in one pass.
func protect(p Finder, state *scope.State, texts []scope.Text, spans Spans, scanned Scanned,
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
	return Protected{Views: read, Replacements: repl, Plan: plan, Scope: rep, Report: report, Known: known}, nil
}

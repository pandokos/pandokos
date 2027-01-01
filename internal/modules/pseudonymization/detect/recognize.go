package detect

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// Analyzer answers a question, as recognizer.Client does: one Result for each text, in order, with byte offsets of
// the text, and one verdict for each candidate of that text.
type Analyzer interface {
	Ask(ctx context.Context, q recognizer.Question, options ...recognizer.AskOption) (recognizer.Answer, error)
}

// Request is what is asked about the texts of a call, besides the texts.
type Request struct {
	Kinds []canon.Kind // those of the policy; with none only verdicts are asked
	Of    []Pair       // the language and the country of each view; nil says none
	Known scope.Known  // what the scope holds: where its name words stand, a verdict is asked
	// Searched is how many of the last views are only searched, being never rewritten: they have no candidate, and no
	// word is learnt from them.
	Searched int
}

// Pair is the language and the country of a text, each "" for none.
type Pair struct{ Language, Country string }

// Spans are the answers of the recognizer for the views of a call. The zero value says that nothing was asked.
type Spans struct{ of []viewSpans }

// viewSpans are the answers for one view, in each of its readings: as it is read, as it is written where it is no
// document, and once more decoded.
type viewSpans struct{ read, written, again reply }

// reply is the answer for one reading of a text: its findings, and the places judged, all in offsets of it.
type reply struct {
	findings        []recognizer.Finding
	names, notNames []piece
}

// Part is what was answered for the views from one place to another, to give to Find with those views.
func (s Spans) Part(from, to int) Spans {
	if s.of != nil {
		s.of = s.of[from:to]
	}
	return s
}

// Certain is what is certain of the answers: in each reading the findings that a rule of the recognizer verified,
// and all those of the kinds given, with no verdict. Find with it gives what of them the allow list does not leave.
func (s Spans) Certain(kinds ...string) Spans {
	certain := func(r reply) reply {
		return reply{findings: slices.DeleteFunc(slices.Clone(r.findings), func(f recognizer.Finding) bool {
			return f.Canonical == "" && !f.Verified && !slices.Contains(kinds, f.Kind)
		})}
	}
	out := Spans{of: make([]viewSpans, len(s.of))}
	for i, v := range s.of {
		out.of[i] = viewSpans{read: certain(v.read), written: certain(v.written), again: certain(v.again)}
	}
	return out
}

// reading is one text to ask about, and where its answer goes.
type reading struct {
	view       int
	text       string
	candidates []recognizer.Candidate
	into       *reply
	searched   bool // of a view that is only searched
}

// asking is the questions of one call.
type asking struct {
	p       *Pipeline
	of      []Pair
	mode    canon.Mode
	known   map[string]bool // the keys of the name words of the scope
	learnt  map[string]bool // those of the words that the findings hold and the scope does not
	options []recognizer.AskOption
}

// Recognize asks the recognizer about the texts: what they hold of the kinds, and whether the name words that the
// scope knows are names where they stand. The texts of one language and country are one question. A backslash
// before a letter may be an escape or what it looks like, so a name that starts with that letter is looked for in
// both readings (corp\nicola): the texts that are no document and have an escape \b, \f, \n, \r or \t directly
// before a letter are asked for a second time, as they are written; and the decoded texts that still have such an
// escape, a string of a document among them, once more decoded. The words of names that the answers bring and that
// stand elsewhere, outside every finding, are then asked about, once.
//
// A recognizer that does not answer is an *Error: nothing may be protected without it. With none configured a
// Request with kinds is an *Error too, and no verdict is asked: every known word is then replaced. ModeKnown asks
// nothing. The options are those of the client's call, such as the identifier of the request for its log line.
func (p *Pipeline) Recognize(ctx context.Context, mode Mode, views []jsontext.View, r Request,
	options ...recognizer.AskOption) (Spans, error) {
	if mode == ModeKnown || len(r.Kinds) == 0 && len(r.Known.Names) == 0 {
		return Spans{}, nil
	}
	if c, ok := p.Recognizer.(*recognizer.Client); p.Recognizer == nil || ok && c == nil {
		if len(r.Kinds) > 0 {
			return Spans{}, &Error{Code: "recognizer_not_configured"}
		}
		return Spans{}, nil
	}
	a := &asking{p: p, of: r.Of, mode: r.Known.Mode, known: map[string]bool{}, learnt: map[string]bool{}, options: options}
	for _, key := range r.Known.Names {
		a.known[key] = true
	}
	out := Spans{of: make([]viewSpans, len(views))}
	// Each of the three has its own requests: together they could pass what one request may hold.
	var read, written, again []reading
	wanted := newSearch(r.Known)
	for i, v := range views {
		searched := i >= len(views)-r.Searched
		read = append(read, reading{view: i, text: v.Text(), into: &out.of[i].read, searched: searched})
		if !searched {
			read[i].candidates = candidates(wanted.in(newFinding(v)))
		}
		if v.Plain() && len(jsontext.LetterEscapes(v.Source())) > 0 {
			w := reading{view: i, text: v.Source(), into: &out.of[i].written, searched: searched}
			if !searched {
				w.candidates = candidates(wanted.matches(v.Source()))
			}
			written = append(written, w)
		}
		if len(jsontext.LetterEscapes(v.Text())) > 0 {
			again = append(again, reading{view: i, text: jsontext.Reading(v.Text()).Text(), into: &out.of[i].again,
				searched: searched})
		}
	}
	kinds := make([]string, len(r.Kinds))
	for i, k := range r.Kinds {
		kinds[i] = string(k)
	}
	for _, list := range [][]reading{read, written, again} {
		if err := a.ask(ctx, list, kinds); err != nil {
			return Spans{}, err
		}
	}
	if len(a.learnt) == 0 {
		return out, nil
	}
	known := scope.Known{Mode: r.Known.Mode}
	for key := range a.learnt {
		known.Names = append(known.Names, key)
	}
	slices.Sort(known.Names)
	learnt := newSearch(known)
	// A view that is searched is not asked again.
	read = slices.DeleteFunc(read, func(x reading) bool { return x.searched })
	written = slices.DeleteFunc(written, func(x reading) bool { return x.searched })
	for n := range read {
		read[n].candidates = outside(candidates(learnt.in(newFinding(views[read[n].view]))), read[n])
	}
	for n := range written {
		written[n].candidates = outside(candidates(learnt.matches(written[n].text)), written[n])
	}
	// The second question asks for verdicts alone, and there is no third: a verdict makes no word.
	for _, list := range [][]reading{read, written} {
		if err := a.ask(ctx, list, []string{}); err != nil {
			return Spans{}, err
		}
	}
	return out, nil
}

// candidates are the places of the name words among the matches, sorted; of two that overlap, the first, and of two
// that start together the longer.
func candidates(matches []piece) (out []recognizer.Candidate) {
	slices.SortFunc(matches, func(a, b piece) int { return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end)) })
	end := 0
	for _, m := range matches {
		if m.kind == canon.Name && m.start >= end && m.end > m.start {
			out, end = append(out, recognizer.Candidate{Start: m.start, End: m.end}), m.end
		}
	}
	return out
}

// outside drops the candidates that a finding of the reading touches, and those that were asked already.
func outside(list []recognizer.Candidate, r reading) []recognizer.Candidate {
	touches := func(c recognizer.Candidate, start, end int) bool { return c.Start < end && start < c.End }
	return slices.DeleteFunc(list, func(c recognizer.Candidate) bool {
		return slices.ContainsFunc(r.into.findings, func(f recognizer.Finding) bool { return touches(c, f.Start, f.End) }) ||
			slices.ContainsFunc(r.candidates, func(x recognizer.Candidate) bool { return touches(c, x.Start, x.End) })
	})
}

// ask sends the readings, those of one language and country together. With no kinds the readings that have no
// candidate are not sent.
func (a *asking) ask(ctx context.Context, list []reading, kinds []string) error {
	var pairs []Pair
	groups := map[Pair][]reading{}
	for _, r := range list {
		if len(kinds) == 0 && len(r.candidates) == 0 {
			continue
		}
		var pair Pair
		if r.view < len(a.of) {
			pair = a.of[r.view]
		}
		if groups[pair] == nil {
			pairs = append(pairs, pair)
		}
		groups[pair] = append(groups[pair], r)
	}
	for _, pair := range pairs {
		group := groups[pair]
		q := recognizer.Question{Kinds: kinds, Language: pair.Language, Country: pair.Country}
		judged := false
		for _, r := range group {
			q.Texts, q.Candidates = append(q.Texts, r.text), append(q.Candidates, r.candidates)
			judged = judged || len(r.candidates) > 0
		}
		if !judged {
			q.Candidates = nil
		}
		results, err := a.p.analyze(ctx, q, a.options)
		if err != nil {
			return err
		}
		for i, r := range group {
			a.take(r, results[i])
		}
	}
	return nil
}

// take keeps the answer for one reading, and notes the words of names that the scope does not know.
func (a *asking) take(r reading, result recognizer.Result) {
	r.into.findings = append(r.into.findings, result.Findings...)
	for n, c := range r.candidates {
		// A candidate with no verdict, like one that was not asked, is replaced.
		if n >= len(result.Verdicts) {
			break
		}
		if p := (piece{start: c.Start, end: c.End}); result.Verdicts[n] == recognizer.VerdictNotAName {
			r.into.notNames = append(r.into.notNames, p)
		} else {
			r.into.names = append(r.into.names, p)
		}
	}
	if r.searched {
		return
	}
	for _, f := range result.Findings {
		for _, part := range f.Parts {
			if part.Role == recognizer.Title {
				continue
			}
			said := r.text[part.Start:part.End]
			if a.mode == canon.Normalized && part.Canonical != "" {
				said = part.Canonical
			}
			key := canon.Key(canon.Name, a.mode, said)
			if !a.known[key] && len(key) <= maxValue && strings.ContainsFunc(key, letterRune) {
				a.learnt[key] = true
			}
		}
	}
}

// analyze sends one question and gives one result for each text.
func (p *Pipeline) analyze(ctx context.Context, q recognizer.Question,
	options []recognizer.AskOption) ([]recognizer.Result, error) {
	answer, err := p.Recognizer.Ask(ctx, q, options...)
	refused := func(code string) ([]recognizer.Result, error) {
		return nil, &Error{Code: code, Outcome: recognizer.Outcome(err)}
	}
	switch {
	case errors.Is(err, recognizer.ErrTooLarge):
		return refused("recognizer_too_large")
	case errors.Is(err, recognizer.ErrTimeout):
		return refused("recognizer_timeout")
	case err != nil || len(answer.Results) != len(q.Texts):
		return refused("recognizer_unavailable")
	}
	return answer.Results, nil
}

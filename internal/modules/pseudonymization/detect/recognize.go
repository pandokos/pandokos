package detect

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Analyzer answers a question, as recognizer.Client does: one Result for each text, in order, with byte offsets of
// the text, and one verdict for each candidate of that text.
type Analyzer interface {
	Ask(ctx context.Context, q recognizer.Question, options ...recognizer.AskOption) (recognizer.Answer, error)
}

// Request is what is asked about the texts of a call, besides the texts.
type Request struct {
	Kinds []scope.Kind // those of the policy; with none only verdicts are asked
	Of    []Pair       // the language and the country of each view; nil says none
	Known scope.Known  // what the scope holds: where its name words stand, a verdict is asked
	// A word one slip from a name word of State is asked about too, in the views of a language that Languages says
	// can judge such words, where nothing else was found: not what Known holds, and not what Scanned, the Scan of the
	// same views, has. With no State no such word is asked about.
	State     *scope.State
	Languages map[string]recognizer.Language // those of the catalogue held
	Scanned   Scanned
	// Searched is how many of the last views are only searched, being never rewritten: no word is learnt from them.
	Searched int
	// Unjudged is how many of the last of those have no candidate: a known word there is what it is known as.
	Unjudged int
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
	names, notNames []piece // where a known word was judged
	// similar are the places where a similar word was judged a name, and misspelled those of them where it was
	// judged a known word written wrong, when it was judged a name of its own at no place of the call.
	similar, misspelled []piece
}

// Part is what was answered for the views from one place to another, to give to Find with those views.
func (s Spans) Part(from, to int) Spans {
	if s.of != nil {
		s.of = s.of[from:to]
	}
	return s
}

// Certain is what is certain of the answers: in each reading the findings that a rule of the recognizer verified,
// and all those of the kinds given, and the verdicts. Find with it gives what of the findings the allow list does not
// leave, and no known word that was judged not a name.
func (s Spans) Certain(kinds ...string) Spans {
	certain := func(r reply) reply {
		return reply{findings: slices.DeleteFunc(slices.Clone(r.findings), func(f recognizer.Finding) bool {
			return f.Canonical == "" && !f.Verified && !slices.Contains(kinds, f.Kind)
		}), names: r.names, notNames: r.notNames}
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

// before drops the readings of the views from the one given on.
func before(list []reading, view int) []reading {
	return slices.DeleteFunc(list, func(r reading) bool { return r.view >= view })
}

// asking is the questions of one call.
type asking struct {
	p       *Pipeline
	request Request
	near    func(string) bool // which labels make a near miss of a token
	of      []Pair
	mode    canon.Mode
	known   map[string]bool // the keys of the name words of the scope
	learnt  map[string]bool // those of the words that the findings hold and the scope does not
	named   map[string]bool // those of the words that were judged a name at some place
	options []recognizer.AskOption
}

// Recognize asks the recognizer about the texts: what they hold of the kinds, and then whether the name words that the
// scope knows, and those that the first answers bring, are names where they stand outside every finding, and what the
// similar words are, under a finding or not. The first
// question carries no candidate, so its answer depends on the text alone and stays good whatever the scope learns.
// The texts of one language and country are one question. A backslash before a letter may be an escape or what it
// looks like, so a name that starts with that letter is looked for in both readings (corp\nicola): the texts that are
// no document and have an escape \b, \f, \n, \r or \t directly before a letter are asked for a second time, as they
// are written; and the decoded texts that still have such an escape, a string of a document among them, once more
// decoded.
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
	a := &asking{p: p, request: r, near: token.NearOf(r.Known.Labels()), of: r.Of, mode: r.Known.Mode, known: map[string]bool{}, learnt: map[string]bool{}, named: map[string]bool{}, options: options}
	for _, key := range r.Known.Names {
		a.known[key] = true
	}
	out := Spans{of: make([]viewSpans, len(views))}
	// Each of the three has its own requests: together they could pass what one request may hold.
	var read, written, again []reading
	for i, v := range views {
		searched := i >= len(views)-r.Searched
		read = append(read, reading{view: i, text: v.Text(), into: &out.of[i].read, searched: searched})
		if v.Plain() && len(jsontext.LetterEscapes(v.Source())) > 0 {
			written = append(written, reading{view: i, text: v.Source(), into: &out.of[i].written, searched: searched})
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
	// What the call learns is no known word yet: a finding may hold one that is a known word written wrong.
	stored := newSearch(r.Known)
	wanted := stored
	if len(a.learnt) > 0 {
		words := r.Known
		words.Names = slices.AppendSeq(slices.Clone(r.Known.Names), maps.Keys(a.learnt))
		slices.Sort(words.Names)
		wanted = newSearch(words)
	}
	read, written = before(read, len(views)-r.Unjudged), before(written, len(views)-r.Unjudged)
	for n := range read {
		v := views[read[n].view]
		f := newFinding(v)
		matches := wanted.in(f)
		read[n].candidates = merged(outside(candidates(matches), read[n].into.findings),
			a.similarIn(read[n], v, f, stored.in(f), func(s scannedView) hits { return s.read }))
	}
	for n := range written {
		v := views[written[n].view]
		f := newFinding(jsontext.Literal(v.Source()))
		matches := wanted.matches(f.text)
		written[n].candidates = merged(outside(candidates(matches), written[n].into.findings),
			a.similarIn(written[n], v, f, stored.matches(f.text), func(s scannedView) hits { return s.written }))
	}
	// The second question asks for verdicts alone, and there is no third: a verdict makes no word.
	for _, list := range [][]reading{read, written} {
		if err := a.ask(ctx, list, []string{}); err != nil {
			return Spans{}, err
		}
	}
	for _, r := range slices.Concat(read, written) {
		r.into.misspelled = slices.DeleteFunc(r.into.misspelled, func(p piece) bool { return a.named[canon.Form(r.text[p.start:p.end])] })
	}
	return out, nil
}

// candidates are the places of the name words among the matches, sorted; of two that overlap, the first, and of two
// that start together the longer.
func candidates(matches []piece) (out []recognizer.Candidate) {
	slices.SortFunc(matches, func(a, b piece) int { return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end)) })
	end := 0
	for _, m := range matches {
		if m.kind == scope.KindName && m.start >= end && m.end > m.start {
			out, end = append(out, recognizer.Candidate{Start: m.start, End: m.end}), m.end
		}
	}
	return out
}

// outside drops the candidates that a finding touches.
func outside(list []recognizer.Candidate, findings []recognizer.Finding) []recognizer.Candidate {
	return slices.DeleteFunc(list, func(c recognizer.Candidate) bool {
		return slices.ContainsFunc(findings, func(f recognizer.Finding) bool { return c.Start < f.End && f.Start < c.End })
	})
}

// similarIn gives the places of a reading of the view v where a similar word is asked about. f is the reading,
// matches what is known in it, and found gives what Scan found in it.
func (a *asking) similarIn(r reading, v jsontext.View, f *finding, matches []piece,
	found func(scannedView) hits) (out []recognizer.Candidate) {
	var pair Pair
	if r.view < len(a.of) {
		pair = a.of[r.view]
	}
	if r.searched || a.request.State == nil || !a.request.Languages[pair.Language].Similar {
		return nil
	}
	// The letter of an escape may be the first of a word, or the word before it: a text that has one is not asked about.
	if len(jsontext.LetterEscapes(f.text)) > 0 || v.Plain() && len(jsontext.LetterEscapes(v.Source())) > 0 {
		return nil
	}
	var scanned hits
	if r.view < len(a.request.Scanned.views) {
		scanned = found(a.request.Scanned.views[r.view]).clone()
	}
	var taken [][2]int
	for _, list := range append(scanned.lists(), &matches) {
		for _, p := range *list {
			taken = append(taken, [2]int{p.start, p.end})
		}
	}
	for _, region := range f.parts {
		for _, s := range token.Scan(f.text[region.start:region.end], a.near) {
			taken = append(taken, [2]int{region.start + s.Start, region.start + s.End})
		}
	}
	slices.SortFunc(taken, func(x, y [2]int) int { return cmp.Compare(x[0], y[0]) })
	first := 0
	for _, region := range f.parts {
		for first < len(taken) && taken[first][1] <= region.start {
			first++
		}
		var here [][2]int
		for _, t := range taken[first:] {
			if t[0] >= region.end {
				break
			}
			here = append(here, [2]int{t[0] - region.start, t[1] - region.start})
		}
		for _, w := range similar(f.text[region.start:region.end], here, a.request.State) {
			out = append(out, recognizer.Candidate{Start: region.start + w[0], End: region.start + w[1], Mark: recognizer.Similar})
		}
	}
	return out
}

// merged are the candidates of both lists, sorted; a similar word where a known one is asked about, which is a word
// that the call learnt, is not asked about too.
func merged(known, similar []recognizer.Candidate) (out []recognizer.Candidate) {
	all := append(known, similar...)
	slices.SortStableFunc(all, func(a, b recognizer.Candidate) int { return cmp.Compare(a.Start, b.Start) })
	end := 0
	for _, c := range all {
		if c.Start >= end {
			out, end = append(out, c), c.End
		}
	}
	return out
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
		// A known word with no verdict, like one that was not asked, is replaced; a similar one is no word.
		if n >= len(result.Verdicts) {
			break
		}
		p := piece{start: c.Start, end: c.End, kind: scope.KindName}
		verdict := result.Verdicts[n]
		if c.Mark == recognizer.Similar && verdict == recognizer.VerdictName {
			a.named[canon.Form(r.text[p.start:p.end])] = true
		}
		switch {
		case c.Mark == recognizer.Similar:
			if verdict == recognizer.VerdictNotAName {
				// Found elsewhere in the call as a name, the word is a known one: here it stays.
				r.into.notNames = append(r.into.notNames, p)
			} else {
				r.into.similar = append(r.into.similar, p)
			}
			if verdict == recognizer.VerdictMisspelled {
				r.into.misspelled = append(r.into.misspelled, p)
			}
		case verdict == recognizer.VerdictNotAName:
			r.into.notNames = append(r.into.notNames, p)
		default:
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
			key := scope.KeyAs(a.mode, false, canon.NFC(said))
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

package detect

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/names"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/rules"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Mode says what is looked for: "all" or "known".
type Mode string

// ModeKnown looks for what the scope holds alone. Any other mode asks the recognizer too.
const ModeKnown Mode = "known"

// secondSign is the lowest score of a span of the recognizer that makes a known word which is also an ordinary word
// a name. The rules of package rules, measured on the recognizer in experiments/pseudonymization, take a listed word
// from the same score.
const secondSign = .15

// The most bytes of one value, and of one that has a label: package scope refuses a longer one. An address is not
// put together past the first of the two.
const maxValue, maxOtherValue = 512, 256

// Spans are the answer of the recognizer for the texts of a call.
type Spans struct {
	asked   bool
	results []recognizer.SpanResult
	// written are the answers for the texts as they are written, and again those for the texts once more decoded;
	// nil where a text was not asked for so.
	written, again []*recognizer.SpanResult
}

// Error is a refusal of a call: a code, never a text. Outcome is that of the call to the recognizer in the words of
// package recognizer, empty when none was made.
type Error struct{ Code, Outcome string }

func (e *Error) Error() string { return "detect: " + e.Code }

// Report is what finding reports.
type Report struct {
	OrdinaryLeft int // known words that are ordinary words too and, with no second sign, were left
	Allowed      int // values that the allow list left in clear, a run of name words as one
	// Stages counts the findings of "known", "pattern", "custom", "term" and "recognizer".
	Stages map[string]int
}

// Analyzer answers a question, as recognizer.Client does: one Result for each text, in order, with byte offsets of
// the text, and one verdict for each candidate of that text.
type Analyzer interface {
	Ask(ctx context.Context, q recognizer.Question, options ...recognizer.AskOption) (recognizer.Answer, error)
}

// Pipeline finds the values of texts.
type Pipeline struct {
	Recognizer Analyzer // nil, or a nil *recognizer.Client: none is configured
	Lists      *names.Lists
}

// Recognize asks the recognizer once for all the texts. A backslash before a letter may be an escape or what it
// looks like, so a name that starts with that letter is looked for in both readings (corp\nicola): the texts that
// are no document and have an escape \b, \f, \n, \r or \t directly before a letter are asked for a second time,
// together, as they are written; and the decoded texts that still have such an escape, a string of a document
// among them, once more decoded. Without ModeKnown a recognizer that is not there or does not answer is an *Error:
// nothing may be protected without it. The options are those of the client's call, such as the identifier of the
// request for its log line.
func (p *Pipeline) Recognize(ctx context.Context, mode Mode, views []jsontext.View,
	options ...recognizer.AskOption) (Spans, error) {
	if mode == ModeKnown {
		return Spans{}, nil
	}
	if c, ok := p.Recognizer.(*recognizer.Client); p.Recognizer == nil || ok && c == nil {
		return Spans{}, &Error{Code: "recognizer_not_configured"}
	}
	texts := make([]string, len(views))
	var written, again batch
	for i, v := range views {
		texts[i] = v.Text()
		if v.Plain() && len(jsontext.LetterEscapes(v.Source())) > 0 {
			written.add(i, v.Source())
		}
		if len(jsontext.LetterEscapes(v.Text())) > 0 {
			again.add(i, jsontext.Reading(v.Text()).Text())
		}
	}
	results, err := p.analyze(ctx, texts, options)
	if err != nil {
		return Spans{}, err
	}
	out := Spans{asked: true, results: results}
	// Each of the two has its own request: together with the first they could pass what one request may hold.
	for _, x := range []struct {
		asked batch
		into  *[]*recognizer.SpanResult
	}{{written, &out.written}, {again, &out.again}} {
		*x.into = make([]*recognizer.SpanResult, len(views))
		if len(x.asked.texts) == 0 {
			continue
		}
		results, err := p.analyze(ctx, x.asked.texts, options)
		if err != nil {
			return Spans{}, err
		}
		for n, i := range x.asked.of {
			(*x.into)[i] = &results[n]
		}
	}
	return out, nil
}

// batch are texts of one request, and the view that each is of.
type batch struct {
	texts []string
	of    []int
}

func (b *batch) add(view int, text string) { b.texts, b.of = append(b.texts, text), append(b.of, view) }

// analyze sends one batch to the recognizer and gives one result for each text.
func (p *Pipeline) analyze(ctx context.Context, texts []string,
	options []recognizer.AskOption) ([]recognizer.SpanResult, error) {
	answer, err := p.Recognizer.Ask(ctx, recognizer.Question{Texts: texts, Kinds: []string{"address", "person"}}, options...)
	refused := func(code string) ([]recognizer.SpanResult, error) {
		return nil, &Error{Code: code, Outcome: recognizer.Outcome(err)}
	}
	switch {
	case errors.Is(err, recognizer.ErrTooLarge):
		return refused("recognizer_too_large")
	case errors.Is(err, recognizer.ErrTimeout):
		return refused("recognizer_timeout")
	case err != nil || len(answer.Results) != len(texts):
		return refused("recognizer_unavailable")
	}
	out := make([]recognizer.SpanResult, len(texts))
	for i, result := range answer.Results {
		for _, f := range result.Findings {
			out[i].Spans = append(out[i].Spans, recognizer.Span{Start: f.Start, End: f.End, Kind: recognizer.Kind(f.Kind), Score: 1})
		}
	}
	return out, nil
}

// Find gives what is to be replaced in each view, sorted and not overlapping. spans are those Recognize gave for
// the same views, and scanned is what Scan gave for them. It may be called again on another state of the scope: it
// runs no expression and no checked pattern. near says which labels make a near miss of a token.
//
// The findings are offsets of the views that are returned, which the texts are protected and rewritten with: a view
// of a text that is no document keeps as written the escapes that a value of the text as written touches.
func (p *Pipeline) Find(views []jsontext.View, spans Spans, scanned Scanned, known scope.Known,
	near func(string) bool) ([][]scope.Found, []jsontext.View, Report) {
	wanted := newSearch(known)
	out := make([][]scope.Found, len(views))
	read := slices.Clone(views)
	var report Report
	for i, v := range views {
		f := newFinding(v)
		matches := wanted.in(f)
		var recognized []piece
		var scored []recognizer.Span
		if spans.asked {
			scored = spans.results[i].Spans
			recognized = p.recognized(f, scored, scanned.address)
		}
		found := scanned.views[i].read.clone()
		// A decoded text that still has escapes before letters is read once more decoded too.
		if escapes := jsontext.LetterEscapes(v.Text()); len(escapes) > 0 {
			if spans.asked && spans.again[i] != nil {
				reading := jsontext.Reading(v.Text())
				spansOfIt := spans.again[i].Spans
				once := newFinding(reading)
				others := reread(v, p.recognized(once, spansOfIt, scanned.address))
				recognized = p.afterEscapes(recognized, v.Text(), escapes, startsOfNames(others, nil))
				recognized = append(recognized, others...)
				scored = append(slices.Clone(scored), movedSpans(spansOfIt, reading.Place)...)
			}
			known := spansOf(matches, nil)
			found.patterns, found.custom = restOfEscape(found.patterns, escapes, known), restOfEscape(found.custom, escapes, known)
			recognized = p.unlessNamed(recognized, v.Text(), escapes, known)
		}
		if v.Plain() && v.Text() != v.Source() {
			source := newFinding(jsontext.Literal(v.Source()))
			written := scanned.views[i].written.clone()
			var writtenMatches, writtenRecognized []piece
			var writtenScored []recognizer.Span
			wanted.read(source.text, func(what piece, start, end int) {
				what.start, what.end, what.value = start, end, source.text[start:end]
				writtenMatches = append(writtenMatches, what)
			})
			if spans.asked && spans.written[i] != nil {
				writtenScored = spans.written[i].Spans
				writtenRecognized = p.afterEscapes(p.recognized(source, writtenScored, scanned.address),
					source.text, jsontext.LetterEscapes(source.text), startsOfNames(recognized, v.Place))
			}
			escapes, known := jsontext.LetterEscapes(source.text), spansOf(matches, v.Place)
			written.patterns, written.custom = restOfEscape(written.patterns, escapes, known), restOfEscape(written.custom, escapes, known)
			writtenRecognized = p.unlessNamed(writtenRecognized, source.text, escapes, known)
			var places [][2]int
			for _, list := range append(written.lists(), &writtenMatches, &writtenRecognized) {
				for _, w := range *list {
					places = append(places, [2]int{w.start, w.end})
				}
			}
			// One view for all that was found: the escapes that a value of the text as written touches stay as written,
			// and every span of either reading is brought to it.
			kept := v.Keeping(places)
			move := func(start, end int) (int, int) { return kept.Cover(v.Place(start, end)) }
			for _, list := range append(found.lists(), &matches, &recognized) {
				moved(*list, move)
			}
			for _, list := range append(written.lists(), &writtenMatches, &writtenRecognized) {
				moved(*list, kept.Cover)
			}
			for n, a := range found.allowed {
				found.allowed[n][0], found.allowed[n][1] = move(a[0], a[1])
			}
			for _, a := range written.allowed {
				start, end := kept.Cover(a[0], a[1])
				found.allowed = append(found.allowed, [2]int{start, end})
			}
			scored = movedSpans(scored, move)
			scored = append(scored, movedSpans(writtenScored, kept.Cover)...)
			to := found.lists()
			for n, list := range written.lists() {
				*to[n] = append(*to[n], *list...)
			}
			matches = append(matches, writtenMatches...)
			recognized = append(recognized, writtenRecognized...)
			f, read[i] = newFinding(kept), kept
		}
		f.exact = known.Mode == canon.Exact
		for _, list := range found.lists() {
			sortPieces(*list)
		}
		found.allowed.index()
		// Two readings find most values twice.
		slices.SortFunc(matches, func(a, b piece) int {
			return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.end, b.end), cmp.Compare(a.rank, b.rank),
				cmp.Compare(a.value, b.value))
		})
		matches = slices.Compact(matches)
		matches = f.inside(matches, &found, wanted.addresses, scanned.allowKeys)
		f.tokens(near)
		var left []piece
		if !scanned.always {
			matches, left = p.signed(f, matches, recognized, scored)
		}
		report.Allowed += f.claimAll(matches, found, recognized, scanned.allowKeys)
		for _, m := range left {
			if !slices.Contains(f.taken[m.start:m.end], true) {
				report.OrdinaryLeft++
			}
		}
		out[i] = f.done()
		for stage, n := range f.stages {
			if report.Stages == nil {
				report.Stages = map[string]int{}
			}
			report.Stages[stage] += n
		}
	}
	return out, read, report
}

// recognized is what the recognizer and the rules give for the text of f.
func (p *Pipeline) recognized(f *finding, scored []recognizer.Span, address bool) []piece {
	find := rules.Find
	if !address {
		find = rules.Names // a name stays one in an address that is left in clear
	}
	found := find(f.text, scored, p.Lists)
	out := f.pieces(found)
	// What is read here may be left as written by the view that is returned.
	for n := range out {
		out[n].value = f.text[out[n].start:out[n].end]
	}
	return out
}

// reread brings what was recognized in a text once more decoded to the view it was read from, cut at the edges of
// the leaves.
func reread(v jsontext.View, list []piece) (out []piece) {
	reading := jsontext.Reading(v.Text())
	for _, p := range list {
		start, end := reading.Place(p.start, p.end)
		cut := v.Clip(start, end)
		for _, c := range cut {
			if !strings.ContainsFunc(v.Text()[c[0]:c[1]], wordRune) {
				continue
			}
			one := p
			one.start, one.end = c[0], c[1]
			if len(cut) > 1 || c != [2]int{start, end} {
				one.value, one.part = "", p.kind != canon.Name
			}
			out = append(out, one)
		}
	}
	return out
}

// startsOfNames are the places where a name of the pieces starts; place, when given, brings a piece to the text
// that the places are of.
func startsOfNames(list []piece, place func(start, end int) (int, int)) map[int]bool {
	named := map[int]bool{}
	for span := range spansOf(slices.DeleteFunc(slices.Clone(list), func(p piece) bool { return p.kind != canon.Name }), place) {
		named[span[0]] = true
	}
	return named
}

// spansOf are the places of the pieces, brought to another text by place when given.
func spansOf(list []piece, place func(start, end int) (int, int)) map[[2]int]bool {
	spans := map[[2]int]bool{}
	for _, p := range list {
		start, end := p.start, p.end
		if place != nil {
			start, end = place(start, end)
		}
		spans[[2]int{start, end}] = true
	}
	return spans
}

// An escape before a letter is two bytes: the backslash and the letter that names it.
const escapeLength = 2

// escapeAt gives the escape that a piece starts in: at its backslash, or at its letter.
func escapeAt(start int, escapes []int) (int, bool) {
	at, found := slices.BinarySearch(escapes, start)
	if !found && at > 0 && escapes[at-1] == start-1 {
		at, found = at-1, true
	}
	if !found {
		return 0, false
	}
	return escapes[at], true
}

// afterEscapes makes what was recognized in a text as written start after an escape where the decoded reading has a
// name that starts there: in riga\nMario the name is Mario, not nMario. A word that the lists know as a name stays
// whole all the same: in c:\users\roberto the decoded reading has the name oberto. source is the text as written,
// escapes are those before a letter, and named where the names of the decoded reading start in source.
func (p *Pipeline) afterEscapes(written []piece, source string, escapes []int, named map[int]bool) []piece {
	for n := range written {
		w := &written[n]
		escape, found := escapeAt(w.start, escapes)
		if !found || !named[escape+escapeLength] || p.listed(source, escape, w.end) {
			continue
		}
		if cut := escape + escapeLength - w.start; w.value != "" {
			w.value = w.value[min(cut, len(w.value)):]
		}
		w.start = escape + escapeLength
	}
	return slices.DeleteFunc(written, func(w piece) bool { return w.start >= w.end })
}

// listed reports whether the word that starts at the letter of the escape is a name that the lists know.
func (p *Pipeline) listed(source string, escape, end int) bool {
	return p.Lists.Known(canon.Lower(firstWord(source[escape+1 : end])))
}

// restOfEscape drops what is the letter of an escape and, after it, exactly a value that the decoded reading has and
// the scope holds: the value keeps its token, and the letter is the rest of the escape.
func restOfEscape(list []piece, escapes []int, known map[[2]int]bool) []piece {
	return slices.DeleteFunc(list, func(w piece) bool {
		escape, found := escapeAt(w.start, escapes)
		return found && known[[2]int{escape + escapeLength, w.end}]
	})
}

// unlessNamed is restOfEscape for what was recognized, which a word that the lists know as a name is left out of.
func (p *Pipeline) unlessNamed(list []piece, source string, escapes []int, known map[[2]int]bool) []piece {
	return slices.DeleteFunc(list, func(w piece) bool {
		escape, found := escapeAt(w.start, escapes)
		return found && known[[2]int{escape + escapeLength, w.end}] && !p.listed(source, escape, w.end)
	})
}

// firstWord is the letters that s starts with.
func firstWord(s string) string {
	if i := strings.IndexFunc(s, func(r rune) bool { return !letterRune(r) }); i >= 0 {
		return s[:i]
	}
	return s
}

// moved brings the pieces to another view of their text.
func moved(list []piece, move func(start, end int) (int, int)) {
	for n := range list {
		list[n].start, list[n].end = move(list[n].start, list[n].end)
	}
}

// movedSpans is a copy of the spans brought to another view of their text.
func movedSpans(spans []recognizer.Span, move func(start, end int) (int, int)) []recognizer.Span {
	out := slices.Clone(spans)
	for n := range out {
		out[n].Start, out[n].End = move(out[n].Start, out[n].End)
	}
	return out
}

func newFinding(v jsontext.View) *finding {
	f := &finding{view: v, text: v.Text(), taken: make([]bool, len(v.Text()))}
	f.regions()
	return f
}

// region is a part of a view that is looked into on its own: a leaf of a document, or the whole of another text.
type region struct {
	start, end int
	number     bool
	letter     int // where the first letter is; end when there is none
}

// piece is a part of a view that is, or may be, a value.
type piece struct {
	start, end int
	kind       canon.Kind
	label      string
	rank       int  // between two values of one span the lower one wins
	part       bool // a part of a value: never looked for again
	stage      string
	written    string // how a term is stored, when not as the text writes it
	// value is the piece as the reading that found it has it: with fewer escapes than the view when that reading
	// decodes more. Empty for a piece that is what the view holds.
	value string
}

// finding is the search of one view.
type finding struct {
	view  jsontext.View
	text  string
	parts []region
	taken []bool // the bytes already given to a finding
	found []scope.Found
	// exact says that the scope restores a value as the text wrote it.
	exact  bool
	stages map[string]int // the findings of each stage
}

func (f *finding) regions() {
	add := func(start, end int, number bool) {
		r := region{start: start, end: end, number: number, letter: end}
		if i := strings.IndexFunc(f.text[start:end], unicode.IsLetter); i >= 0 {
			r.letter = start + i
		}
		f.parts = append(f.parts, r)
	}
	if leaves := f.view.Leaves(); len(leaves) > 0 {
		for _, l := range leaves {
			add(l.Start, l.End, l.Number)
		}
		return
	}
	add(0, len(f.text), false)
}

// regionOf is the region that holds the byte i, which is in one.
func (f *finding) regionOf(i int) region {
	return f.parts[sort.Search(len(f.parts), func(n int) bool { return f.parts[n].end > i })]
}

// tokens takes the token-shaped parts, before everything else.
func (f *finding) tokens(near func(string) bool) {
	for _, r := range f.parts {
		for _, s := range token.Scan(f.text[r.start:r.end], near) {
			f.claim(piece{start: r.start + s.Start, end: r.start + s.End, kind: canon.Text})
		}
	}
}

// pieces puts together what the rules give word by word, and cuts it at the edges of the leaves. Words of an
// address that follow each other are one value. Particles, apostrophes and hyphens do not divide a name word.
func (f *finding) pieces(found []rules.Finding) []piece {
	var joined []piece
	for _, x := range found {
		start, end, kind := x.Start, x.End, canon.Address
		var last *piece
		low := 0
		if len(joined) > 0 {
			last = &joined[len(joined)-1]
			low = last.end
		}
		if end <= low {
			continue
		}
		if x.Kind == rules.Name {
			kind = canon.Name
			start, end = hyphenated(f.text, max(start, low), end, low)
		}
		if last != nil && last.kind == kind && f.joins(*last, start) {
			if kind == canon.Name || end-last.start <= maxValue {
				last.end = end
				continue
			}
			last.part = true
			joined = append(joined, piece{start: start, end: end, kind: kind, part: true})
			continue
		}
		joined = append(joined, piece{start: start, end: end, kind: kind})
	}
	var out []piece
	for _, p := range joined {
		cut := f.view.Clip(p.start, p.end)
		for _, c := range cut {
			if !strings.ContainsFunc(f.text[c[0]:c[1]], wordRune) {
				continue // punctuation alone, in a leaf between two words
			}
			one := p
			one.start, one.end = c[0], c[1]
			// A value that lost something at the edges of the leaves is in parts; the words of a name are words.
			one.part = p.kind != canon.Name && (p.part || len(cut) > 1 || c[0] > p.start || c[1] < p.end)
			out = append(out, one)
		}
	}
	return out
}

// joins reports whether a word that starts at start goes on the piece before it.
func (f *finding) joins(before piece, start int) bool {
	gap := f.text[before.end:start]
	if before.kind == canon.Address {
		return !strings.ContainsFunc(gap, wordRune)
	}
	switch gap {
	case "", "-", "'", "\u2019", "' ", "\u2019 ":
		return true
	case " ":
		word := f.text[before.start:before.end]
		if i := strings.LastIndexFunc(word, func(r rune) bool { return !wordRune(r) }); i >= 0 {
			_, size := utf8.DecodeRuneInString(word[i:])
			word = word[i+size:]
		}
		return names.Particle(canon.Lower(word))
	}
	return false
}

// hyphenated extends a name word over what hyphens join to it, not before low.
func hyphenated(text string, start, end, low int) (int, int) {
	for start-1 > low && text[start-1] == '-' {
		i := start - 1
		for i > low {
			r, size := utf8.DecodeLastRuneInString(text[:i])
			if !letterRune(r) {
				break
			}
			i -= size
		}
		if i == start-1 {
			break
		}
		start = i
	}
	for end+1 < len(text) && text[end] == '-' {
		i := end + 1
		for i < len(text) {
			r, size := utf8.DecodeRuneInString(text[i:])
			if !letterRune(r) {
				break
			}
			i += size
		}
		if i == end+1 {
			break
		}
		end = i
	}
	return start, end
}

// signed leaves out the known words that are ordinary words too and have no second sign, and gives them apart. A
// sign is a capital inside a sentence, a name word one space away, a title before, or a span of the recognizer.
func (p *Pipeline) signed(f *finding, matches, recognized []piece, scored []recognizer.Span) (kept, left []piece) {
	starts, ends := map[int]bool{}, map[int]bool{}
	for _, list := range [][]piece{matches, recognized} {
		for _, m := range list {
			if m.kind == canon.Name {
				starts[m.start], ends[m.end] = true, true
			}
		}
	}
	covered := union(scored)
	apostrophes := strings.NewReplacer("'", " ", "\u2019", " ")
	for _, m := range matches {
		word := f.text[m.start:m.end]
		if m.kind != canon.Name || !p.Lists.Common(strings.Join(strings.Fields(apostrophes.Replace(canon.Lower(word))), " ")) {
			kept = append(kept, m)
			continue
		}
		first, _ := utf8.DecodeRuneInString(word)
		at := sort.Search(len(covered), func(n int) bool { return covered[n][1] > m.start })
		switch {
		case unicode.IsUpper(first) && m.start > f.regionOf(m.start).letter,
			m.start > 0 && f.text[m.start-1] == ' ' && ends[m.start-1],
			m.end < len(f.text) && f.text[m.end] == ' ' && starts[m.end+1],
			scope.AfterTitle(f.text, m.start),
			at < len(covered) && covered[at][0] < m.end:
			kept = append(kept, m)
		default:
			left = append(left, m)
		}
	}
	return kept, left
}

// union is what the spans of a sufficient score cover, sorted.
func union(spans []recognizer.Span) [][2]int {
	var all [][2]int
	for _, s := range spans {
		if s.Score >= secondSign {
			all = append(all, [2]int{s.Start, s.End})
		}
	}
	slices.SortFunc(all, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	out := all[:0]
	for _, s := range all {
		if n := len(out); n > 0 && s[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], s[1])
			continue
		}
		out = append(out, s)
	}
	return out
}

// claimAll gives the bytes to what the stages found, and says how many values the allow list left. A finding that
// contains another takes it whole. Of two that overlap, the earlier stage keeps its span and what is left of the
// other is a part: the known values that are no name words come first, the longest first, then the known name words,
// the checked patterns, the custom ones, the terms and the recognized.
func (f *finding) claimAll(matches []piece, scanned hits, recognized []piece,
	keys map[canon.Kind]map[string]bool) int {
	// Of two known values of one span, one stays.
	slices.SortStableFunc(matches, func(a, b piece) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end), cmp.Compare(a.rank, b.rank))
	})
	whole := matches[:0]
	reach := 0 // the end of the furthest match so far
	for _, m := range matches {
		if m.end <= reach {
			continue
		}
		reach = m.end
		m.stage = stageKnown
		whole = append(whole, m)
	}
	name := func(p piece) int {
		if p.kind == canon.Name {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(whole, func(a, b piece) int {
		return cmp.Or(cmp.Compare(name(a), name(b)), cmp.Compare(b.end-b.start, a.end-a.start))
	})
	for i := range recognized {
		recognized[i].stage = stageRecognizer
	}
	lists := [][]piece{whole, scanned.patterns, scanned.custom, scanned.terms, recognized}
	var words []piece
	if keys != nil { // there is an allow list
		words = nameWords(lists)
	}
	outermost(lists)
	var values []value
	if keys != nil {
		values = f.permit(lists, words, scanned.allowed, keys)
	}
	for _, list := range lists {
		for _, p := range list {
			f.claim(p)
		}
	}
	return f.count(values)
}

// outermost drops from the lists each piece that lies wholly inside a longer one of any of them.
func outermost(lists [][]piece) {
	var all [][2]int
	for _, list := range lists {
		for _, p := range list {
			all = append(all, [2]int{p.start, p.end})
		}
	}
	// A span comes after every span that holds it.
	slices.SortFunc(all, func(a, b [2]int) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(b[1], a[1])) })
	inner := map[[2]int]bool{}
	reach := 0 // the end of the furthest span before this one
	for _, s := range slices.Compact(all) {
		if s[1] <= reach {
			inner[s] = true
		}
		reach = max(reach, s[1])
	}
	for i, list := range lists {
		lists[i] = slices.DeleteFunc(list, func(p piece) bool { return inner[[2]int{p.start, p.end}] })
	}
}

// claim makes findings of what of a piece is still free.
func (f *finding) claim(p piece) {
	if !slices.Contains(f.taken[p.start:p.end], true) {
		f.add(p)
		return
	}
	for i := p.start; i < p.end; {
		if f.taken[i] {
			i++
			continue
		}
		j := i + 1
		for j < p.end && !f.taken[j] {
			j++
		}
		rest := f.text[i:j]
		if word := strings.TrimFunc(rest, func(r rune) bool { return !wordRune(r) }); word != "" {
			start := i + strings.Index(rest, word)
			left := p
			left.start, left.end, left.value = start, start+len(word), "" // what is left is read in the view
			left.part = p.kind != canon.Name && p.kind != canon.Text
			left.written = "" // what is left of a value is stored as the text writes it
			f.add(left)
		}
		i = j
	}
}

// valueOf is the value of a piece: what the reading that found it has, or what the view holds.
func (f *finding) valueOf(p piece) string {
	if p.value != "" {
		return p.value
	}
	return f.text[p.start:p.end]
}

func (f *finding) add(p piece) {
	for i := p.start; i < p.end; i++ {
		f.taken[i] = true
	}
	number := len(f.view.Leaves()) > 0 && f.regionOf(p.start).number
	written := f.valueOf(p)
	if p.written != "" && !f.exact {
		written = p.written
	}
	if p.stage != "" {
		if f.stages == nil {
			f.stages = map[string]int{}
		}
		f.stages[p.stage]++
	}
	f.found = append(f.found, scope.Found{
		Start: p.start, End: p.end, Kind: p.kind, Label: p.label, Written: written, AsNumber: number, Part: p.part,
	})
}

// done sorts the findings and numbers the runs of name words one space apart.
func (f *finding) done() []scope.Found {
	slices.SortFunc(f.found, func(a, b scope.Found) int { return cmp.Compare(a.Start, b.Start) })
	run := 0
	for i := range f.found {
		x := &f.found[i]
		if x.Kind != canon.Name {
			continue
		}
		if i > 0 && f.found[i-1].Kind == canon.Name && f.text[f.found[i-1].End:x.Start] == " " {
			x.NameRun = run
			continue
		}
		run++
		x.NameRun = run
	}
	return f.found
}

func letterRune(r rune) bool { return unicode.IsLetter(r) || unicode.Is(unicode.Mn, r) }

// wordRune reports whether r is part of a word or a number.
func wordRune(r rune) bool { return letterRune(r) || unicode.IsDigit(r) }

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

// maxAddress is the most bytes of one value: an address is not put together from words beyond it.
const maxAddress = 512

// Spans are the answer of the recognizer for the texts of a call.
type Spans struct {
	asked   bool
	results []recognizer.Result
}

// Error is a refusal of a call: a code, never a text. Outcome is that of the call to the recognizer in the words of
// package recognizer, empty when none was made.
type Error struct{ Code, Outcome string }

func (e *Error) Error() string { return "detect: " + e.Code }

// Report is what finding reports.
type Report struct {
	OrdinaryLeft int // known words that are ordinary words too and, with no second sign, were left
}

// Pipeline finds the values of texts.
type Pipeline struct {
	Recognizer *recognizer.Client // nil: none is configured
	Lists      *names.Lists
}

// Recognize asks the recognizer once for all the texts. Without ModeKnown a recognizer that is not there or does
// not answer is an *Error: nothing may be protected without it. The options are those of the client's call, such
// as the identifier of the request for its log line.
func (p *Pipeline) Recognize(ctx context.Context, mode Mode, views []jsontext.View,
	options ...recognizer.AnalyzeOption) (Spans, error) {
	if mode == ModeKnown {
		return Spans{}, nil
	}
	if p.Recognizer == nil {
		return Spans{}, &Error{Code: "recognizer_not_configured"}
	}
	texts := make([]string, len(views))
	for i, v := range views {
		texts[i] = v.Text()
	}
	answer, err := p.Recognizer.Analyze(ctx, texts, options...)
	refused := func(code string) (Spans, error) {
		return Spans{}, &Error{Code: code, Outcome: recognizer.Outcome(err)}
	}
	switch {
	case errors.Is(err, recognizer.ErrTooLarge):
		return refused("recognizer_too_large")
	case errors.Is(err, recognizer.ErrTimeout):
		return refused("recognizer_timeout")
	case err != nil || len(answer.Results) != len(texts):
		return refused("recognizer_unavailable")
	}
	return Spans{asked: true, results: answer.Results}, nil
}

// Find gives what is to be replaced in each view, sorted and not overlapping. spans are those Recognize gave for
// the same views. near says which labels make a near miss of a token.
//
// The findings are offsets of the views that are returned, which the texts are protected and rewritten with: a view
// of a text that is no document keeps as written the escapes that a known value of the text as written touches.
func (p *Pipeline) Find(views []jsontext.View, spans Spans, known scope.Known, near func(string) bool) (
	[][]scope.Found, []jsontext.View, Report) {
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
			recognized = f.pieces(rules.Find(f.text, scored, p.Lists))
			// What is read here may be left as written by the view that is returned.
			for n := range recognized {
				recognized[n].value = f.text[recognized[n].start:recognized[n].end]
			}
		}
		if v.Plain() && v.Text() != v.Source() {
			var written []piece
			var places [][2]int
			wanted.read(v.Source(), func(what piece, start, end int) {
				what.start, what.end, what.value = start, end, v.Source()[start:end]
				written, places = append(written, what), append(places, [2]int{start, end})
			})
			kept := v.Keeping(places)
			move := func(start, end int) (int, int) { return kept.Cover(v.Place(start, end)) }
			for _, list := range [][]piece{matches, recognized} {
				for n := range list {
					list[n].start, list[n].end = move(list[n].start, list[n].end)
				}
			}
			scored = slices.Clone(scored)
			for n := range scored {
				scored[n].Start, scored[n].End = move(scored[n].Start, scored[n].End)
			}
			for _, w := range written {
				w.start, w.end = kept.Cover(w.start, w.end)
				matches = append(matches, w)
			}
			f, read[i] = newFinding(kept), kept
		}
		// Two readings find most values twice.
		slices.SortFunc(matches, func(a, b piece) int {
			return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.end, b.end), cmp.Compare(a.rank, b.rank),
				cmp.Compare(a.value, b.value))
		})
		matches = slices.Compact(matches)
		f.tokens(near)
		matches, left := p.signed(f, matches, recognized, scored)
		f.claimAll(matches, recognized)
		for _, m := range left {
			if !slices.Contains(f.taken[m.start:m.end], true) {
				report.OrdinaryLeft++
			}
		}
		out[i] = f.done()
	}
	return out, read, report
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
			if kind == canon.Name || end-last.start <= maxAddress {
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

// claimAll gives the bytes to the known values and to what was recognized. A finding that contains another takes
// it whole. Of two that overlap, the earlier step keeps its span and what is left of the other is a part: the
// values that are no name words come first, the longest first, then the name words, then the recognized.
func (f *finding) claimAll(matches, recognized []piece) {
	// Of two known values of one span, one stays.
	slices.SortFunc(matches, func(a, b piece) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end), cmp.Compare(a.rank, b.rank))
	})
	whole := matches[:0]
	reach, r := 0, 0 // the end of the furthest match so far; the first recognized piece that ends after the start
	for _, m := range matches {
		if m.end <= reach {
			continue
		}
		reach = m.end
		// The recognized pieces do not overlap: one alone can hold this match.
		for r < len(recognized) && recognized[r].end <= m.start {
			r++
		}
		if r < len(recognized) {
			x := recognized[r]
			if x.start <= m.start && m.end <= x.end && x.end-x.start > m.end-m.start {
				continue
			}
		}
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
	for _, list := range [][]piece{whole, recognized} {
		for _, p := range list {
			f.claim(p)
		}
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
			f.add(left)
		}
		i = j
	}
}

func (f *finding) add(p piece) {
	for i := p.start; i < p.end; i++ {
		f.taken[i] = true
	}
	number := len(f.view.Leaves()) > 0 && f.regionOf(p.start).number
	written := p.value
	if written == "" {
		written = f.text[p.start:p.end]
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

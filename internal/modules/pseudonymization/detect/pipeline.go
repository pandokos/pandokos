package detect

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/token"
)

// Mode says what is looked for: "all" or "known".
type Mode string

// ModeKnown looks for what the scope holds alone. Any other mode asks the recognizer too.
const ModeKnown Mode = "known"

// The most bytes of one value, and of one that has a label: package scope refuses a longer one. An address is not
// put together past the first of the two.
const maxValue, maxOtherValue = 512, 256

// Error is a refusal of a call: a code, never a text. Outcome is that of the call to the recognizer in the words of
// package recognizer, empty when none was made.
type Error struct{ Code, Outcome string }

func (e *Error) Error() string { return "detect: " + e.Code }

// Report is what finding reports.
type Report struct {
	OrdinaryLeft int // known name words that were judged not a name where they stand, and left
	Allowed      int // values that the allow list left in clear, a run of name words as one
	// Stages counts the findings of "known", "custom", "term" and "recognizer".
	Stages map[string]int
}

// Pipeline finds the values of texts.
type Pipeline struct {
	Recognizer Analyzer // nil, or a nil *recognizer.Client: none is configured
}

// Find gives what is to be replaced in each view, sorted and not overlapping. spans are those Recognize gave for
// the same views, and scanned is what Scan gave for them. It may be called again on another state of the scope: it
// runs no expression and asks nothing. near says which labels make a near miss of a token.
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
		var answers viewSpans
		if i < len(spans.of) {
			answers = spans.of[i]
		}
		f := newFinding(v)
		matches := wanted.in(f)
		recognized := f.recognized(answers.read.findings)
		names, notNames := slices.Clone(answers.read.names), slices.Clone(answers.read.notNames)
		found := scanned.views[i].read.clone()
		similar, misspelled := slices.Clone(answers.read.similar), slices.Clone(answers.read.misspelled)
		// A decoded text that still has escapes before letters is read once more decoded too.
		if escapes := jsontext.LetterEscapes(v.Text()); len(escapes) > 0 {
			if len(answers.again.findings) > 0 {
				once := newFinding(jsontext.Reading(v.Text()))
				others := reread(v, once.recognized(answers.again.findings))
				recognized = wanted.afterEscapes(recognized, v.Text(), escapes, startsOfNames(others, nil))
				recognized = append(recognized, others...)
			}
			held := spansOf(matches, nil)
			found.custom = restOfEscape(found.custom, escapes, held)
			recognized = wanted.unlessNamed(recognized, v.Text(), escapes, held)
		}
		if v.Plain() && v.Text() != v.Source() {
			source := newFinding(jsontext.Literal(v.Source()))
			written := scanned.views[i].written.clone()
			writtenMatches := wanted.matches(source.text)
			writtenNames, writtenNotNames := slices.Clone(answers.written.names), slices.Clone(answers.written.notNames)
			writtenRecognized := wanted.afterEscapes(source.recognized(answers.written.findings), source.text,
				jsontext.LetterEscapes(source.text), startsOfNames(recognized, v.Place))
			escapes, held := jsontext.LetterEscapes(source.text), spansOf(matches, v.Place)
			written.custom = restOfEscape(written.custom, escapes, held)
			writtenRecognized = wanted.unlessNamed(writtenRecognized, source.text, escapes, held)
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
			writtenSimilar, writtenMisspelled := slices.Clone(answers.written.similar), slices.Clone(answers.written.misspelled)
			for _, list := range append(found.lists(), &matches, &recognized, &names, &notNames, &similar, &misspelled) {
				moved(*list, move)
			}
			for _, list := range append(written.lists(), &writtenMatches, &writtenRecognized, &writtenNames, &writtenNotNames,
				&writtenSimilar, &writtenMisspelled) {
				moved(*list, kept.Cover)
			}
			for n, a := range found.allowed {
				found.allowed[n][0], found.allowed[n][1] = move(a[0], a[1])
			}
			for _, a := range written.allowed {
				start, end := kept.Cover(a[0], a[1])
				found.allowed = append(found.allowed, [2]int{start, end})
			}
			to := found.lists()
			for n, list := range written.lists() {
				*to[n] = append(*to[n], *list...)
			}
			matches = append(matches, writtenMatches...)
			recognized = append(recognized, writtenRecognized...)
			names, notNames = append(names, writtenNames...), append(notNames, writtenNotNames...)
			similar, misspelled = append(similar, writtenSimilar...), append(misspelled, writtenMisspelled...)
			f, read[i] = newFinding(kept), kept
		}
		f.exact = known.Mode == canon.Exact
		for _, list := range found.lists() {
			sortPieces(*list)
		}
		found.allowed.index()
		// A similar word that was judged a name is a name word like a known one.
		matches = append(matches, similar...)
		// Two readings find most values twice.
		slices.SortFunc(matches, func(a, b piece) int {
			return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.end, b.end), cmp.Compare(a.rank, b.rank),
				cmp.Compare(a.value, b.value))
		})
		matches = slices.Compact(matches)
		f.tokens(near)
		// A place is left when a reading judged it no name and none judged it a name.
		isName, isNot := spansOf(slices.Concat(names, similar), nil), spansOf(notNames, nil)
		allowed, left := f.claimAll(matches, found, recognized, func(m piece) bool {
			span := [2]int{m.start, m.end}
			return isNot[span] && !isName[span]
		})
		report.Allowed += allowed
		report.OrdinaryLeft += left
		out[i] = f.done()
		wrong := spansOf(misspelled, nil)
		for n, x := range out[i] {
			out[i][n].Misspelled = x.Kind == scope.KindName && wrong[[2]int{x.Start, x.End}]
		}
		for stage, n := range f.stages {
			if report.Stages == nil {
				report.Stages = map[string]int{}
			}
			report.Stages[stage] += n
		}
	}
	return out, read, report
}

// recognized are the pieces of findings in the text of f: a person is its words, its titles apart.
func (f *finding) recognized(found []recognizer.Finding) (out []piece) {
	for _, x := range found {
		if x.Kind != recognizer.KindPerson {
			out = f.cut(out, piece{start: x.Start, end: x.End, kind: scope.Kind(x.Kind), canonical: x.Canonical})
			continue
		}
		for _, w := range x.Parts {
			if w.Role != recognizer.Title {
				out = f.cut(out, piece{start: w.Start, end: w.End, kind: scope.KindName, family: w.Role == recognizer.Family,
					canonical: w.Canonical})
			}
		}
	}
	return out
}

// matters gives what of a value of a kind must not be left in the text when the rest of it is replaced: its letters
// and digits, and of a secret every sign.
func matters(kind scope.Kind) func(rune) bool {
	if kind == scope.KindSecret {
		return func(r rune) bool { return !unicode.IsSpace(r) }
	}
	return wordRune
}

// cut adds a piece cut at the edges of the leaves. What is cut has no canonical form.
func (f *finding) cut(out []piece, p piece) []piece {
	cuts := f.view.Clip(p.start, p.end)
	for _, c := range cuts {
		if len(cuts) > 1 && !strings.ContainsFunc(f.text[c[0]:c[1]], matters(p.kind)) {
			continue // punctuation alone, in a leaf between two words
		}
		one := p
		one.start, one.end = c[0], c[1]
		// What is read here may be left as written by the view that is returned.
		one.value, one.stage = f.text[c[0]:c[1]], stageRecognizer
		if c != [2]int{p.start, p.end} {
			one.canonical = ""
		}
		// A value that lost something at the edges of the leaves is in parts; the words of a name are words.
		one.part = p.kind != scope.KindName && (len(cuts) > 1 || c[0] > p.start || c[1] < p.end)
		out = append(out, one)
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
			if !strings.ContainsFunc(v.Text()[c[0]:c[1]], matters(p.kind)) {
				continue
			}
			one := p
			one.start, one.end = c[0], c[1]
			if len(cut) > 1 || c != [2]int{start, end} {
				one.value, one.canonical, one.part = "", "", p.kind != scope.KindName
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
	for span := range spansOf(slices.DeleteFunc(slices.Clone(list), func(p piece) bool { return p.kind != scope.KindName }), place) {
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
// name that starts there: in riga\nMario the name is Mario, not nMario. A small letter after the escape may be the
// second of a word (c:\users\roberto), which stays whole, as does a word that the scope holds with the letter.
// source is the text as written, escapes are those before a letter, and named where the names of the decoded reading
// start in source.
func (s *search) afterEscapes(written []piece, source string, escapes []int, named map[int]bool) []piece {
	for n := range written {
		w := &written[n]
		escape, found := escapeAt(w.start, escapes)
		if !found || !named[escape+escapeLength] || s.named(source, escape, w.end) {
			continue
		}
		if r, _ := utf8.DecodeRuneInString(source[escape+escapeLength:]); unicode.IsLower(r) {
			continue
		}
		if cut := escape + escapeLength - w.start; cut > 0 {
			w.value = w.value[min(cut, len(w.value)):]
			w.start, w.canonical = escape+escapeLength, ""
		}
	}
	return slices.DeleteFunc(written, func(w piece) bool { return w.start >= w.end })
}

// named reports whether the word that starts at the letter of the escape is a name word of the scope.
func (s *search) named(source string, escape, end int) bool {
	return s.names[fold(s.nameFolding(), firstWord(source[escape+1:end])).s]
}

// restOfEscape drops what is the letter of an escape and, after it, exactly a value that the decoded reading has and
// the scope holds: the value keeps its token, and the letter is the rest of the escape.
func restOfEscape(list []piece, escapes []int, known map[[2]int]bool) []piece {
	return slices.DeleteFunc(list, func(w piece) bool {
		escape, found := escapeAt(w.start, escapes)
		return found && known[[2]int{escape + escapeLength, w.end}]
	})
}

// unlessNamed is restOfEscape for what was recognized, which a name word of the scope is left out of.
func (s *search) unlessNamed(list []piece, source string, escapes []int, known map[[2]int]bool) []piece {
	return slices.DeleteFunc(list, func(w piece) bool {
		escape, found := escapeAt(w.start, escapes)
		return found && known[[2]int{escape + escapeLength, w.end}] && !s.named(source, escape, w.end)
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
	kind       scope.Kind
	label      string
	rank       int  // between two values of one span the lower one wins
	part       bool // a part of a value: never looked for again
	family     bool // a name word that is a surname
	canonical  string
	stage      string
	given      bool   // the value it was found by is one that somebody gave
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
			f.claim(piece{start: r.start + s.Start, end: r.start + s.End, kind: scope.KindText})
		}
	}
}

// claimAll gives the bytes to what the stages found, and says how many values the allow list left and how many
// known words were left as no names. A finding that contains another takes it whole, but for a known value that is
// no name word, which the recognizer takes nothing from. Of two that overlap, the earlier keeps its span and what is
// left of the other is a part: the known values that are no name words come first, the longest first, then the
// expressions, the terms, the recognized and the known name words. judged says that a known name word is no name
// where it stands.
func (f *finding) claimAll(matches []piece, scanned hits, recognized []piece,
	judged func(piece) bool) (allowed, ordinaryLeft int) {
	// Of two known values of one span, one stays.
	slices.SortStableFunc(matches, func(a, b piece) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end), cmp.Compare(a.rank, b.rank))
	})
	var values, names, left []piece
	reach := 0 // the end of the furthest match so far
	for _, m := range matches {
		if m.end <= reach {
			continue
		}
		m.stage = stageKnown
		// What lies inside a name that is judged none has no verdict of its own: it is looked at too.
		if m.kind != scope.KindName || !judged(m) {
			reach = m.end
		}
		switch {
		case m.kind != scope.KindName:
			values = append(values, m)
		case judged(m):
			left = append(left, m)
		default:
			names = append(names, m)
		}
	}
	for _, list := range [][]piece{values, names} {
		slices.SortStableFunc(list, func(a, b piece) int { return cmp.Compare(b.end-b.start, a.end-a.start) })
	}
	lists := [][]piece{slices.Clone(values), scanned.custom, scanned.terms, recognized, names}
	var words []piece
	if len(scanned.allowed) > 0 {
		words = nameWords(lists)
	}
	outermost(lists)
	// A known value is taken by a longer value, an expression, a term or a known word, never by what was recognized.
	inner := innerSpans([][]piece{values, lists[1], lists[2], lists[4]})
	// A known value that is also what was found, whatever signs it was found with around it, takes the canonical form
	// given for it, so that its writings are one, and when it is a given value, which its signs do not change, the
	// writing found: a value learnt in this call is stored as the text has it, signs and all.
	found := map[piece]piece{}
	for _, p := range lists[3] {
		text, sign := f.text[p.start:p.end], func(r rune) bool { return !matters(p.kind)(r) }
		bare := piece{start: p.end - len(strings.TrimLeftFunc(text, sign)),
			end: p.start + len(strings.TrimRightFunc(text, sign)), kind: p.kind}
		found[bare], found[piece{start: p.start, end: p.end, kind: p.kind}] = p, p
	}
	for i, v := range values {
		if p, ok := found[piece{start: v.start, end: v.end, kind: v.kind}]; ok {
			values[i].canonical = p.canonical
			if v.given {
				values[i].written = f.text[p.start:p.end]
			}
		}
	}
	lists[0] = slices.DeleteFunc(values, func(p piece) bool { return inner[[2]int{p.start, p.end}] })
	var permitted []value
	if len(scanned.allowed) > 0 {
		permitted = f.permit(lists, words, scanned.allowed)
	}
	for _, list := range lists {
		for _, p := range list {
			f.claim(p)
		}
	}
	for _, m := range left {
		if slices.Contains(f.taken[m.start:m.end], false) {
			ordinaryLeft++
		}
	}
	return f.count(permitted), ordinaryLeft
}

// innerSpans are the spans of the pieces of the lists that lie wholly inside a longer one of any of them.
func innerSpans(lists [][]piece) map[[2]int]bool {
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
	return inner
}

// outermost drops from the lists each piece that lies wholly inside a longer one of any of them.
func outermost(lists [][]piece) {
	inner := innerSpans(lists)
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
		if word := strings.TrimFunc(rest, func(r rune) bool { return !matters(p.kind)(r) }); word != "" {
			start := i + strings.Index(rest, word)
			left := p
			left.start, left.end, left.value = start, start+len(word), "" // what is left is read in the view
			left.part = p.kind != scope.KindName && p.kind != scope.KindText
			left.given = false
			left.written, left.canonical = "", "" // what is left of a value is stored as the text writes it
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

// add makes a finding of a piece. One that was recognized, is no name and is longer than a value may be, such as
// a long address of a page or a secret, is divided into pieces that follow each other.
func (f *finding) add(p piece) {
	if p.stage == stageRecognizer && p.kind != scope.KindName && len(f.valueOf(p)) > maxValue &&
		p.end-p.start > maxValue && !f.regionOf(p.start).number {
		for from := p.start; from < p.end; {
			to := min(from+maxValue, p.end)
			for to < p.end && to > from+1 && !utf8.RuneStart(f.text[to]) {
				to--
			}
			one := p
			one.start, one.end, one.value, one.canonical, one.part = from, to, "", "", true
			f.add(one)
			from = to
		}
		return
	}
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
		Canonical: p.canonical, Family: p.family, Given: p.given,
	})
}

// done sorts the findings and numbers the runs of name words one space apart.
func (f *finding) done() []scope.Found {
	slices.SortFunc(f.found, func(a, b scope.Found) int { return cmp.Compare(a.Start, b.Start) })
	run := 0
	for i := range f.found {
		x := &f.found[i]
		if x.Kind != scope.KindName {
			continue
		}
		if i > 0 && f.found[i-1].Kind == scope.KindName && f.text[f.found[i-1].End:x.Start] == " " {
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

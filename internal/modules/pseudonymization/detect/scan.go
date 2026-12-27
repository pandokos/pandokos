package detect

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/pattern"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// The stages that find a value, as Report.Stages counts them.
const (
	stageKnown      = "known"
	stagePattern    = "pattern"
	stageCustom     = "custom"
	stageTerm       = "term"
	stageRecognizer = "recognizer"
)

// announceWindow is how many bytes before a leaf are read for a word that announces a number, in the key or the
// leaf before it: more than the word, the punctuation after it and the letter before it can take.
const announceWindow = 128

// MaxWork bounds what the expressions of a policy cost in one call: their instructions times the characters that
// they are run over, those of every reading counted. A text is read once, a second time where backslashes are left,
// and a text that is no document a third time, as written. The largest policy, of 400 instructions, may so be run
// over 90,000 characters, half as much again as the most of a call: about half a second (§11).
const MaxWork = policy.MaxPolicyInstructions * 90000

// ErrTooMuch is the refusal of a call whose texts and expressions are over MaxWork.
var ErrTooMuch = errors.New("detect: too much to scan")

// Scanned is what Scan found in the views of a call, and the settings of the rules that Find needs. It holds no
// expression.
type Scanned struct {
	views []scannedView
	// allowKeys are the keys of the allow values, read as each of the six kinds that have a checked pattern.
	allowKeys       map[canon.Kind]map[string]bool
	address, always bool
}

// Part is what Scan found in the views from one place to another, to give to Find with those views.
func (s Scanned) Part(from, to int) Scanned {
	s.views = s.views[from:to]
	return s
}

// scannedView is what one view holds, whatever the scope holds. Find changes none of it.
type scannedView struct {
	// read is what the text holds with its escapes decoded, once or once more, as offsets of the view.
	read hits
	// written is what a text that is no document holds as it is written, as offsets of its source.
	written hits
}

// hits are the findings of the stages of one view, and the places where an allow value stands.
type hits struct {
	patterns, custom, terms []piece
	allowed                 occurrences
}

// lists gives the three lists of pieces.
func (h *hits) lists() []*[]piece { return []*[]piece{&h.patterns, &h.custom, &h.terms} }

// Scan finds once what depends on the texts and the rules alone: the checked patterns, the custom patterns, the
// terms and the occurrences of the allow values. A text with backslashes is searched in each of its readings, as
// known values are. rules is the policy of the call, compiled; policy.Baseline() when no policy applies. It reads
// no scope and is called before one is read. A call over MaxWork is refused with ErrTooMuch before anything is
// searched.
func (p *Pipeline) Scan(views []jsontext.View, rules *policy.Compiled) (Scanned, error) {
	s, sc := newScanner(len(views), rules)
	// The readings are made first: what they cost together is known before any of them is searched.
	all := make([]readings, len(views))
	characters := 0
	for i, v := range views {
		all[i] = readingsOf(v)
		characters += all[i].characters
	}
	if rules.Instructions*characters > MaxWork {
		return Scanned{}, ErrTooMuch
	}
	for i, v := range views {
		s.views[i] = sc.scan(v, all[i])
	}
	return s, nil
}

// ScanEach is Scan with MaxWork as a bound of each view on its own, never of their sum, for a call whose texts are
// a history that grows: a text that passed once passes each time. It ends with the error of ctx, which it reads
// before each view.
func (p *Pipeline) ScanEach(ctx context.Context, views []jsontext.View, rules *policy.Compiled) (Scanned, error) {
	s, sc := newScanner(len(views), rules)
	for i, v := range views {
		if err := ctx.Err(); err != nil {
			return Scanned{}, err
		}
		r := readingsOf(v)
		if rules.Instructions*r.characters > MaxWork {
			return Scanned{}, ErrTooMuch
		}
		s.views[i] = sc.scan(v, r)
	}
	return s, nil
}

// scanner searches views under the rules of one call: its lists are made once.
type scanner struct {
	rules        *policy.Compiled
	kinds        pattern.Kinds
	terms, allow valueList
}

func newScanner(views int, rules *policy.Compiled) (Scanned, *scanner) {
	s := Scanned{
		views: make([]scannedView, views), allowKeys: allowKeys(rules.Allow),
		address: rules.Address, always: rules.OrdinaryAlways,
	}
	values := make([]string, len(rules.Terms))
	for i, t := range rules.Terms {
		values[i] = t.Written
	}
	return s, &scanner{
		rules: rules, kinds: pattern.Of(rules.Kinds...),
		terms: listed(values, func(i int, value string) piece {
			return piece{kind: canon.Other, label: rules.Terms[i].Label, written: value, rank: i, stage: stageTerm}
		}),
		allow: listed(rules.Allow, func(int, string) piece { return piece{} }),
	}
}

// readings are the ways in which one view is read, and what they cost.
type readings struct {
	f          *finding
	again      []*jsontext.View // of each region, nil where it reads no other way
	characters int
}

func readingsOf(v jsontext.View) readings {
	f := newFinding(v)
	r := readings{f: f, again: make([]*jsontext.View, len(f.parts)), characters: utf8.RuneCountInString(f.text)}
	for n, part := range f.parts {
		text := f.text[part.start:part.end]
		if strings.IndexByte(text, '\\') < 0 {
			continue
		}
		if x := jsontext.Reading(text); x.Text() != text {
			r.again[n] = &x
			r.characters += utf8.RuneCountInString(x.Text())
		}
	}
	if v.Plain() && v.Text() != v.Source() {
		r.characters += utf8.RuneCountInString(v.Source())
	}
	return r
}

func (sc *scanner) look(out *hits, f *finding, r region) {
	out.patterns = f.checked(out.patterns, r, sc.kinds)
	out.custom = f.custom(out.custom, r, sc.rules.Patterns)
	text := f.text[r.start:r.end]
	sc.terms.in(text, func(what piece, start, end int) {
		out.terms = f.term(out.terms, r, what, r.start+start, r.start+end)
	})
	sc.allow.in(text, func(_ piece, start, end int) {
		out.allowed = append(out.allowed, [2]int{r.start + start, r.start + end})
	})
	// A value is what the reading that found it has, which the view that is returned may write with escapes.
	for _, list := range out.lists() {
		for n := range *list {
			if x := &(*list)[n]; x.value == "" {
				x.value = f.text[x.start:x.end]
			}
		}
	}
}

func (sc *scanner) scan(v jsontext.View, all readings) (out scannedView) {
	f := all.f
	for n, r := range f.parts {
		sc.look(&out.read, f, r)
		// The region once more decoded, with the text before it that may announce a number.
		if again := all.again[n]; again != nil {
			before := f.text[f.window(r.start):r.start]
			g := &finding{text: before + again.Text()}
			var h hits
			sc.look(&h, g, region{start: len(before), end: len(g.text)})
			out.read.take(h, func(start, end int) (int, int) {
				from, to := again.Place(start-len(before), end-len(before))
				return r.start + from, r.start + to
			})
		}
	}
	if v.Plain() && v.Text() != v.Source() {
		g := newFinding(jsontext.Literal(v.Source()))
		sc.look(&out.written, g, g.parts[0])
	}
	return out
}

// take adds what was found in another reading of a text: place gives where a span of it stands.
func (h *hits) take(found hits, place func(start, end int) (int, int)) {
	to := h.lists()
	for n, list := range found.lists() {
		for _, p := range *list {
			start, end := place(p.start, p.end)
			p.start, p.end = start, end
			*to[n] = append(*to[n], p)
		}
	}
	for _, a := range found.allowed {
		start, end := place(a[0], a[1])
		h.allowed = append(h.allowed, [2]int{start, end})
	}
}

// clone is a copy that may be changed: what Scan gave is used again.
func (h hits) clone() hits {
	return hits{
		patterns: slices.Clone(h.patterns), custom: slices.Clone(h.custom), terms: slices.Clone(h.terms),
		allowed: slices.Clone(h.allowed),
	}
}

// sortPieces puts the pieces of a stage in the order in which they take their bytes.
func sortPieces(list []piece) {
	slices.SortStableFunc(list, func(a, b piece) int {
		return cmp.Or(cmp.Compare(b.end-b.start, a.end-a.start), cmp.Compare(a.rank, b.rank), cmp.Compare(a.start, b.start))
	})
}

// valueList are values of the policy to be looked for, in each of the two ways.
type valueList map[folding][]wanted

// listed are values to be looked for as an address that the scope knows is: capitals do not count, and a run of
// spaces and of , . ; is one space. Those at the ends of a value are not part of it, and what is stored for it is
// the value without them. A value that holds a +, which in an address is a space too, is looked for by its own
// characters, capitals apart: "C++" is not "c". Of two values that are then one, the first wins.
func listed(values []string, what func(i int, value string) piece) valueList {
	out := valueList{}
	for i, v := range values {
		v = strings.TrimFunc(v, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == '.' || r == ';' })
		how := addressText
		if strings.ContainsRune(v, '+') {
			how = lowered
		}
		if key := fold(how, v).s; key != "" {
			out[how] = append(out[how], wanted{key: key, what: what(i, v)})
		}
	}
	for how, list := range out {
		slices.SortStableFunc(list, func(a, b wanted) int { return strings.Compare(a.key, b.key) })
		out[how] = slices.CompactFunc(list, func(a, b wanted) bool { return a.key == b.key })
	}
	return out
}

// in finds the values in text.
func (l valueList) in(text string, found func(what piece, start, end int)) {
	for how, list := range l {
		spelled(list, text, fold(how, text), found)
	}
}

// window is where the text starts that is read before the region that starts at at.
func (f *finding) window(at int) int {
	from := max(0, at-announceWindow)
	for from > 0 && !utf8.RuneStart(f.text[from]) {
		from--
	}
	return from
}

// checked adds what the checked patterns of these kinds find in a region.
func (f *finding) checked(out []piece, r region, kinds pattern.Kinds) []piece {
	from := f.window(r.start)
	// The text before the window is not given: each leaf would otherwise cost all that stands before it.
	for _, m := range pattern.Find(f.text[from:r.end], r.start-from, r.end-from, kinds) {
		start, end := f.widen(r, from+m.Start, from+m.End, maxValue)
		out = append(out, piece{start: start, end: end, kind: m.Kind, stage: stagePattern})
	}
	return out
}

// custom adds what the expressions of the policy match in a region: the group "value" where an expression has one.
func (f *finding) custom(out []piece, r region, expressions []policy.Expression) []piece {
	for i, e := range expressions {
		for _, m := range e.Re.FindAllStringSubmatchIndex(f.text[r.start:r.end], -1) {
			from, to := m[2*e.Value], m[2*e.Value+1]
			if from < 0 {
				from, to = m[0], m[1]
			}
			start, end := f.widen(r, r.start+from, r.start+to, maxOtherValue)
			out = append(out, piece{start: start, end: end, kind: canon.Other, label: e.Label, rank: i, stage: stageCustom})
		}
	}
	return out
}

// term adds an occurrence of a term. One whose words stand so far apart that it is longer than a value of its kind
// can be is none.
func (f *finding) term(out []piece, r region, what piece, start, end int) []piece {
	text := f.text[start:end]
	start += len(text) - len(strings.TrimLeftFunc(text, unicode.IsSpace))
	end -= len(text) - len(strings.TrimRightFunc(text, unicode.IsSpace))
	if start >= end || end-start > maxOtherValue {
		return out
	}
	what.start, what.end = f.widen(r, start, end, maxOtherValue)
	// What is more than the occurrence is stored as the text writes it, and so is a number, which must stay one.
	if r.number || what.start != start || what.end != end {
		what.written = ""
	}
	return append(out, what)
}

// widen extends a part of a region to the ends of the words that it touches, and to the whole of a number. When it
// would then be longer than limit, the most bytes of a value of its kind, it stays as it was found. No more than
// limit is read on either side.
func (f *finding) widen(r region, start, end, limit int) (int, int) {
	if r.number {
		if r.end-r.start <= limit {
			return r.start, r.end
		}
		return start, end
	}
	text := f.text[r.start:r.end]
	from, to := start-r.start, end-r.start
	for to-from <= limit && canon.Joined(text, from, false) {
		_, size := utf8.DecodeLastRuneInString(text[:from])
		from -= size
	}
	for to-from <= limit && canon.Joined(text, to, false) {
		_, size := utf8.DecodeRuneInString(text[to:])
		to += size
	}
	if to-from > limit {
		return start, end
	}
	return r.start + from, r.start + to
}

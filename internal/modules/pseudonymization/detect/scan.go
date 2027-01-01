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
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/scope"
)

// The stages that find a value, as Report.Stages counts them.
const (
	stageKnown      = "known"
	stageCustom     = "custom"
	stageTerm       = "term"
	stageRecognizer = "recognizer"
)

// MaxWork bounds what the expressions of a policy cost in one call: their instructions times the characters that
// they are run over, those of every reading counted. A text is read once, a second time where backslashes are left,
// and a text that is no document a third time, as written. The largest policy, of 400 instructions, may so be run
// over 90,000 characters, half as much again as the most of a call: about half a second (§11).
const MaxWork = policy.MaxPolicyInstructions * 90000

// ErrTooMuch is the refusal of a call whose texts and expressions are over MaxWork.
var ErrTooMuch = errors.New("detect: too much to scan")

// Scanned is what Scan found in the views of a call. It holds no expression.
type Scanned struct{ views []scannedView }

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
	custom, terms []piece
	allowed       occurrences
}

// lists gives the two lists of pieces.
func (h *hits) lists() []*[]piece { return []*[]piece{&h.custom, &h.terms} }

// Scan finds once what depends on the texts and the rules alone: the custom patterns, the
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
	// The lists of a large policy are not made for nothing: most calls have no name of a participant, for one.
	if len(views) == 0 {
		return Scanned{}, nil
	}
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
	terms, allow valueList
}

func newScanner(views int, rules *policy.Compiled) (Scanned, *scanner) {
	s := Scanned{views: make([]scannedView, views)}
	values := make([]string, len(rules.Terms))
	for i, t := range rules.Terms {
		values[i] = t.Written
	}
	return s, &scanner{
		rules: rules,
		terms: listed(values, givenKey, func(i int, value string) piece {
			return piece{kind: scope.KindOther, label: rules.Terms[i].Label, written: value, rank: i, stage: stageTerm,
				given: true}
		}),
		allow: listed(rules.Allow, writtenKey, func(int, string) piece { return piece{} }),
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
		// The region once more decoded.
		if again := all.again[n]; again != nil {
			g := &finding{text: again.Text()}
			var h hits
			sc.look(&h, g, region{end: len(g.text)})
			out.read.take(h, func(start, end int) (int, int) {
				from, to := again.Place(start, end)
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
		custom: slices.Clone(h.custom), terms: slices.Clone(h.terms),
		allowed: slices.Clone(h.allowed),
	}
}

// sortPieces puts the pieces of a stage in the order in which they take their bytes.
func sortPieces(list []piece) {
	slices.SortStableFunc(list, func(a, b piece) int {
		return cmp.Or(cmp.Compare(b.end-b.start, a.end-a.start), cmp.Compare(a.rank, b.rank), cmp.Compare(a.start, b.start))
	})
}

// valueList are values of the policy to be looked for, by the folding of each.
type valueList map[folding][]wanted

// listed are values of the policy to be looked for, each by the key and in the folding that keyOf gives. Of two
// values that are then one, the first wins.
func listed(values []string, keyOf func(value string) (string, folding),
	what func(i int, value string) piece) valueList {
	out := valueList{}
	for i, v := range values {
		key, how := keyOf(v)
		if key = strings.TrimSpace(fold(how, key).s); key != "" {
			out[how] = append(out[how], wanted{key: key, what: what(i, v)})
		}
	}
	for how, list := range out {
		slices.SortStableFunc(list, func(a, b wanted) int { return strings.Compare(a.key, b.key) })
		out[how] = slices.CompactFunc(list, func(a, b wanted) bool { return a.key == b.key })
	}
	return out
}

// givenKey is that of a term, which the tenant gave: it is found as a declared value is.
func givenKey(value string) (string, folding) {
	key := canon.Form(value)
	return key, viewOf(key, false)
}

// writtenKey is that of a value of the allow list, which leaves in clear only what it writes, capitals and white
// space apart.
func writtenKey(value string) (string, folding) { return canon.Written(value), caseless }

// in finds the values in text.
func (l valueList) in(text string, found func(what piece, start, end int)) {
	for how, list := range l {
		spelled(list, text, fold(how, text), found)
	}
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
			out = append(out, piece{start: start, end: end, kind: scope.KindOther, label: e.Label, rank: i, stage: stageCustom})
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

package psgateway

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

const (
	// batchChars is the most characters, as code points, of one request to the recognizer, and so of one part of a
	// text: a batch must be answered well within the time of a request, or a retry would never go on. The recognizer
	// reads about 1,000 characters a second on two cores, and less on a busy machine.
	batchChars = 3_000
	// batchTexts is the most texts of one request.
	batchTexts = 256
	// cutOverlap is the longest name, in characters, that is never lost where a long text is cut: no name of a person
	// and hardly any address is longer, and what two parts share is read twice.
	cutOverlap = 200
	// recognizerTextChars is the longest text that the recognizer takes.
	recognizerTextChars = 20_000
)

// These do not compile when batchChars is changed to a size that the cuts do not work with: a part must be longer
// than what two parts share, and no longer than what the recognizer takes.
const (
	_ = uint(batchChars - 5*cutOverlap)
	_ = uint(recognizerTextChars - batchChars)
)

// textPart is a piece of a text that is asked for on its own, as byte offsets of the text.
type textPart struct{ start, end int }

// forward and back are the place n characters after and before at, or the end of the text.
func forward(text string, at, n int) int {
	for ; n > 0 && at < len(text); n-- {
		_, size := utf8.DecodeRuneInString(text[at:])
		at += size
	}
	return at
}

func back(text string, at, n int) int {
	for ; n > 0 && at > 0; n-- {
		_, size := utf8.DecodeLastRuneInString(text[:at])
		at -= size
	}
	return at
}

// afterSpace is the place after the last white space of text[from:to], or to when there is none.
func afterSpace(text string, from, to int) int {
	i := strings.LastIndexFunc(text[from:to], unicode.IsSpace)
	if i < 0 {
		return to
	}
	_, size := utf8.DecodeRuneInString(text[from+i:])
	return from + i + size
}

// cut divides a text over batchChars characters into parts that begin and end at white space where there is some.
// Two parts that follow each other share more than cutOverlap characters, so a name of up to that length is inside
// one of them with something before and after it. A part depends only on what is before its end: a text that grows
// is cut as before.
func cut(text string) []textPart {
	var parts []textPart
	for start := 0; ; {
		end := forward(text, start, batchChars)
		if end == len(text) {
			return append(parts, textPart{start, end})
		}
		end = afterSpace(text, forward(text, start, batchChars/2), end)
		parts = append(parts, textPart{start, end})
		// Two characters more than the longest name: one before it and one after it.
		start = afterSpace(text, back(text, end, 2*cutOverlap), back(text, end, cutOverlap+2))
	}
}

// holds reports whether the part i of a text has the span from to with something that is not a space before and
// after it, unless the text itself starts or ends there. A span that is not held so may be a piece of a longer one.
func holds(text string, parts []textPart, i, from, to int) bool {
	p := parts[i]
	if from < p.start || to > p.end {
		return false
	}
	return (i == 0 || strings.TrimLeftFunc(text[p.start:from], unicode.IsSpace) != "") &&
		(i == len(parts)-1 || strings.TrimRightFunc(text[to:p.end], unicode.IsSpace) != "")
}

// inside reports whether a part holds a candidate whole.
func inside(p textPart, c recognizer.Candidate) bool { return c.Start >= p.start && c.End <= p.end }

// within are the candidates of a text that a part holds whole, as offsets of the part.
func within(p textPart, candidates []recognizer.Candidate) (out []recognizer.Candidate) {
	for _, c := range candidates {
		if inside(p, c) {
			c.Start, c.End = c.Start-p.start, c.End-p.start
			out = append(out, c)
		}
	}
	return out
}

// join gives the result of a text from those of its parts, whose verdicts are on the candidates that within gives
// for each part. The findings are in the order of the text and do not overlap, and there is one verdict for each
// candidate of the text.
func join(text string, parts []textPart, candidates []recognizer.Candidate,
	results []recognizer.Result) recognizer.Result {
	return recognizer.Result{Findings: joinFindings(text, parts, results),
		Verdicts: joinVerdicts(parts, candidates, results)}
}

// joinFindings leaves out a finding at a cut when the part beside it holds its place whole, and so has seen what is
// there. Findings of two parts that still overlap become one with the ends of both and the kind of the longer. Of a
// person and another kind it is the other kind, so that all of both is replaced and not the words of a name alone; of
// two persons it has the words of both. It keeps a canonical form only when it covers just what that was read from,
// and in any case the mark that one of them was verified.
func joinFindings(text string, parts []textPart, results []recognizer.Result) []recognizer.Finding {
	var all []recognizer.Finding
	for i, p := range parts {
		for _, f := range results[i].Findings {
			from, to := p.start+f.Start, p.start+f.End
			if !holds(text, parts, i, from, to) &&
				(i > 0 && holds(text, parts, i-1, from, to) || i < len(parts)-1 && holds(text, parts, i+1, from, to)) {
				continue
			}
			f.Start, f.End, f.Parts = from, to, slices.Clone(f.Parts)
			for k := range f.Parts {
				f.Parts[k].Start += p.start
				f.Parts[k].End += p.start
			}
			all = append(all, f)
		}
	}
	slices.SortFunc(all, func(a, b recognizer.Finding) int {
		return cmp.Or(cmp.Compare(a.Start, b.Start), cmp.Compare(b.End, a.End))
	})
	var out []recognizer.Finding
	for _, f := range all {
		n := len(out)
		if n == 0 || f.Start >= out[n-1].End {
			out = append(out, f)
			continue
		}
		last := &out[n-1]
		kept, other := *last, f
		person, otherPerson := kept.Parts != nil, other.Parts != nil // no other kind has parts
		if person && !otherPerson || person == otherPerson && f.End-f.Start > last.End-last.Start {
			kept, other = other, kept
		}
		end := max(last.End, f.End)
		verified := last.Verified || f.Verified || last.Canonical != "" || f.Canonical != ""
		if kept.Start != last.Start || kept.End != end {
			kept.Start, kept.End, kept.Canonical = last.Start, end, ""
		}
		kept.Verified = verified && kept.Canonical == ""
		if kept.Parts != nil { // and so both are persons
			kept.Parts = joinWords(kept.Parts, other.Parts)
		}
		*last = kept
	}
	return out
}

// joinWords gives the words of two persons, in order and apart. Words that overlap become one, which is a title
// only when both say so, and keeps a canonical form only when that form is of all of it.
func joinWords(longer, shorter []recognizer.Part) []recognizer.Part {
	all := slices.Concat(longer, shorter)
	slices.SortStableFunc(all, func(a, b recognizer.Part) int { return cmp.Compare(a.Start, b.Start) })
	out := all[:0]
	for _, p := range all {
		n := len(out)
		if n == 0 || p.Start >= out[n-1].End {
			out = append(out, p)
			continue
		}
		last := &out[n-1]
		if p.End > last.End {
			last.End, last.Canonical = p.End, ""
		}
		if last.Role == recognizer.Title {
			last.Role = p.Role
		}
	}
	return out
}

// joinVerdicts takes for each candidate, of the verdicts of the parts that hold it, the one that protects most:
// verdicts are ordered from the one that protects. A candidate that no part holds is a name when it is a known word,
// and no word when it is a similar one.
func joinVerdicts(parts []textPart, candidates []recognizer.Candidate,
	results []recognizer.Result) []recognizer.Verdict {
	if len(candidates) == 0 {
		return nil
	}
	out := make([]recognizer.Verdict, len(candidates))
	judged := make([]bool, len(candidates))
	for i, p := range parts {
		k := 0 // of the verdicts of the part, which are on the candidates inside it, in order
		for n, c := range candidates {
			if !inside(p, c) {
				continue
			}
			if v := results[i].Verdicts[k]; !judged[n] || v < out[n] {
				out[n], judged[n] = v, true
			}
			k++
		}
	}
	for n, c := range candidates {
		if !judged[n] && c.Mark == recognizer.Similar {
			out[n] = recognizer.VerdictNotAName
		}
	}
	return out
}

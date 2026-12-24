package detect

// A known or an allowed e-mail address inside a longer one that the checked pattern takes: after a short piece with
// an apostrophe ("e'nicola@example.com" is "è" and an address), or before what runs on from the last label after a
// digit. It keeps its own token, or stays, and what is outside it stays in the text.

import (
	"strings"
	"unicode"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// elision is the most letters of a piece with an apostrophe that stands before an address and is no part of it.
const elision = 6

// inside brings each e-mail address of the patterns that holds a known or an allowed one to that one, and gives
// matches with the known ones among them. A longer address that is known or allowed itself stays as it is.
func (f *finding) inside(matches []piece, found *hits, known map[string]piece,
	allowed map[canon.Kind]map[string]bool) []piece {
	out := found.patterns[:0]
	for _, p := range found.patterns {
		written := f.text[p.start:p.end]
		if p.kind != canon.Email || f.valueOf(p) != written {
			out = append(out, p)
			continue
		}
		mode := canon.Normalized
		if f.exact {
			mode = canon.Exact
		}
		wholeKey := canon.Key(canon.Email, canon.Normalized, written)
		if _, ok := known[canon.Key(canon.Email, mode, written)]; ok || allowed[canon.Email][wholeKey] {
			out = append(out, p)
			continue
		}
		kept := false
		for _, c := range cores(written) {
			start, end := p.start+c[0], p.start+c[1]
			value := f.text[start:end]
			if what, ok := known[canon.Key(canon.Email, mode, value)]; ok {
				what.start, what.end, what.value = start, end, value
				matches, kept = append(matches, what), true
			} else if allowed[canon.Email][canon.Key(canon.Email, canon.Normalized, value)] {
				p.start, p.end, p.value = start, end, value
				out = append(out, p)
				kept = true
			}
			if kept {
				break
			}
		}
		if !kept {
			out = append(out, p)
		}
	}
	found.patterns = out
	return matches
}

// cores are the parts of a written address that may be the address meant: without the piece with an apostrophe at
// its start, without what runs on from its last label after a digit, or without both.
func cores(written string) (out [][2]int) {
	from, to := 0, len(written)
	if at := strings.IndexFunc(written, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.Is(unicode.Mn, r) }); at > 0 {
		if rest, ok := cutApostrophe(written[at:]); ok && len([]rune(written[:at])) <= elision {
			from = len(written) - len(rest)
		}
	}
	label := strings.LastIndexByte(written, '.') + 1
	if at := strings.IndexFunc(written[label:], unicode.IsDigit); label > 0 && at > 0 &&
		!strings.ContainsRune(written[label:], '-') {
		to = label + at
	}
	for _, c := range [][2]int{{from, len(written)}, {0, to}, {from, to}} {
		if c != [2]int{0, len(written)} && c[0] < c[1] {
			out = append(out, c)
		}
	}
	return out
}

func cutApostrophe(s string) (string, bool) {
	if rest, ok := strings.CutPrefix(s, "'"); ok {
		return rest, true
	}
	return strings.CutPrefix(s, "\u2019")
}

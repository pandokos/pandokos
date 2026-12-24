package pattern

import (
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// Phones written one after another with a space or another separator between them look like one long number. A run of
// digits that is no card number and no IBAN is therefore split between its groups into numbers that the rules accept
// each on their own, when the whole run splits so.

// digitGroup is a group of digits of a run.
type digitGroup struct {
	start, end int
	// plus says that a + stands just before: a number starts here.
	plus bool
}

// splitRuns finds the runs of text that are two phones or more.
func (o *others) splitRuns(text string, work *int) {
	var identifiers spans
	cut := false
	chains(text, inPhones, true, func(from, to int) {
		phones := split(text, from, to, work)
		if len(phones) < 2 {
			return
		}
		// The IBANs of the text are looked for only when a run splits, and once.
		if !cut {
			identifiers, cut = ibans(text, work), true
		}
		if at, _, ok := identifiers.around(to - 1); ok && at <= from {
			return
		}
		o.split = append(o.split, []int{from, to})
		o.phones = append(o.phones, phones...)
	})
}

// ibans are the longest parts of the text that are a right IBAN, in order.
func ibans(text string, work *int) spans {
	var out spans
	canon.Spans(canon.IBAN, text, func(from, to int) {
		*work++
		if written := text[from:to]; ibanShape(written) && IBANChecked(canon.Key(canon.IBAN, canon.Normalized, written)) {
			// The parts come by their start, the shorter before the longer ones of one start or after them.
			if n := len(out); n > 0 && from < out[n-1][1] {
				out[n-1][1] = max(out[n-1][1], to)
				return
			}
			out = append(out, []int{from, to})
		}
	})
	return out
}

// split gives the phones that the run from from to to is made of, or nothing when it is not made of phones alone, is
// too short to hold two or is a card number.
func split(text string, from, to int, work *int) spans {
	var groups []digitGroup
	total := 0
	for i := from; i < to; i++ {
		if !isDigit(text[i]) {
			continue
		}
		g := digitGroup{start: i, plus: i > 0 && text[i-1] == '+'}
		for i < to && isDigit(text[i]) {
			i++
		}
		g.end = i
		total += g.end - g.start
		groups = append(groups, g)
	}
	// A run that is glued to a word at one end is not a run of numbers.
	if total < longNumber || canon.Joined(text, from, false) || canon.Joined(text, to, false) {
		return nil
	}
	if total <= 19 && CardChecked(strings.Map(digitsAlone, text[from:to])) {
		return nil
	}
	// next[i] is one past the last group of the longest phone that starts at the group i and after which the rest of
	// the run splits too; zero when there is none.
	next := make([]int, len(groups))
	for i := len(groups) - 1; i >= 0; i-- {
		var buffer [longestWritten]byte
		written := buffer[:0]
		plus := groups[i].plus
		for j := i; j < len(groups) && (j == i || !groups[j].plus); j++ {
			*work++
			if len(written)+groups[j].end-groups[j].start > mostDigits {
				break
			}
			written = append(written, text[groups[j].start:groups[j].end]...)
			digits, international := written, plus
			if !plus && len(written) >= 2 && written[0] == '0' && written[1] == '0' {
				digits, international = written[2:], true
			}
			if len(written) >= canon.MinPhoneDigits && numbered(digits, international) &&
				(j+1 == len(groups) || next[j+1] > 0) {
				next[i] = j + 1
			}
		}
	}
	if len(groups) == 0 || next[0] == 0 {
		return nil
	}
	var out spans
	for i := 0; i < len(groups); i = next[i] {
		start := groups[i].start
		if groups[i].plus {
			start--
		}
		out = append(out, []int{start, groups[next[i]-1].end})
	}
	return out
}

func digitsAlone(r rune) rune {
	if r >= '0' && r <= '9' {
		return r
	}
	return -1
}

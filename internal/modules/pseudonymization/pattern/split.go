package pattern

import (
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// Phones written one after another with a space or another separator between them look like one long number. A run of
// digits that is no card number and no IBAN, and is not written as one, is therefore read between its groups for
// numbers that the rules accept each on their own. Figures before, after or between them are left as they are.

// digitGroup is a group of digits of a run.
type digitGroup struct {
	start, end int
	// plus says that a + stands just before: a number starts here.
	plus bool
}

// splitRuns finds the phones of the runs of text that are too long to be one. announced reports whether a word
// announces a number at a byte of text.
func (o *others) splitRuns(text string, announced func(int) bool, work *int) {
	var identifiers spans
	cut := false
	chains(text, inPhones, true, func(from, to int) {
		phones := o.phonesOf(text, from, to, announced, work)
		if len(phones) == 0 {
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

// leftOut reports whether the part from from to to is no candidate because of a run read number by number: it starts
// inside the run, or it ends inside one of its phones. A number that starts before the run, such as one with its
// prefix in brackets, is read as anywhere else.
func (o others) leftOut(from, to int) bool {
	if _, _, ok := o.split.around(from); ok {
		return true
	}
	_, end, ok := o.phones.around(to - 1)
	return ok && to < end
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

// phonesOf gives the phones of the run from from to to, those that hold the most of its digits. It gives nothing when
// the run is too short to hold a phone and something else, when it is or is written as a card number or an IBAN, and
// when the whole run is one phone, which the candidates give.
func (o *others) phonesOf(text string, from, to int, announced func(int) bool, work *int) spans {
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
	// Letters glued before the run are those of an IBAN or of a code.
	if total < longNumber || canon.Joined(text, from, false) || cardWritten(groups) ||
		total <= 19 && CardChecked(strings.Map(digitsAlone, text[from:to])) {
		return nil
	}
	// A last group that is glued to a word is no part of a number.
	usable := len(groups)
	if canon.Joined(text, to, false) {
		usable--
	}
	// most[i] is the most digits that phones hold from the group i on, and next[i] is one past the last group of the
	// phone that starts at i; zero when the group i is left as it is.
	most, next := make([]int, len(groups)+1), make([]int, len(groups))
	for i := usable - 1; i >= 0; i-- {
		most[i] = most[i+1]
		start := groups[i].from()
		var buffer [longestWritten]byte
		written := buffer[:0]
		for j := i; j < usable && (j == i || !groups[j].plus); j++ {
			*work++
			if len(written)+groups[j].end-groups[j].start > mostDigits {
				break
			}
			written = append(written, text[groups[j].start:groups[j].end]...)
			held := len(written) + most[j+1]
			// Of two readings that hold as much, the phone that is longer is taken.
			if len(written) >= canon.MinPhoneDigits && held >= most[i] &&
				o.phone(text, start, groups[j].end, written, groups[i].plus, announced) {
				most[i], next[i] = held, j+1
			}
		}
	}
	var out spans
	for i := 0; i < len(groups); {
		if next[i] == 0 {
			i++
			continue
		}
		if i == 0 && next[i] == len(groups) {
			return nil
		}
		out = append(out, []int{groups[i].from(), groups[next[i]-1].end})
		i = next[i]
	}
	return out
}

// from is where a number that starts with the group does.
func (g digitGroup) from() int {
	if g.plus {
		return g.start - 1
	}
	return g.start
}

// phone reports whether the part from from to to, with the digits written, is a phone by itself.
func (o *others) phone(text string, from, to int, written []byte, plus bool, announced func(int) bool) bool {
	if announced(from) {
		return true
	}
	digits, international := written, plus
	if !plus && written[0] == '0' && written[1] == '0' {
		digits, international = written[2:], true
	}
	if !numbered(digits, international) {
		return false
	}
	if international {
		return true
	}
	// Not a piece of a date, a time or an amount that stands beside the numbers.
	part := text[from:to]
	return !o.dates.touches(from, to) && !money(text, from, to) &&
		(!amount.MatchString(part) || len(digits) >= fewestSpaced && strings.IndexByte(part, '.') < 0)
}

// cardWritten reports whether groups of the run are written as those of a card number, whatever its check: three of
// four digits and one more, or four, six, and four or five.
func cardWritten(groups []digitGroup) bool {
	size := func(i int) int {
		if i >= len(groups) {
			return 0
		}
		return groups[i].end - groups[i].start
	}
	for i := range groups {
		if size(i) != 4 {
			continue
		}
		if size(i+1) == 4 && size(i+2) == 4 && size(i+3) >= 1 && size(i+3) <= 4 ||
			size(i+1) == 6 && (size(i+2) == 4 || size(i+2) == 5) {
			return true
		}
	}
	return false
}

func digitsAlone(r rune) rune {
	if r >= '0' && r <= '9' {
		return r
	}
	return -1
}

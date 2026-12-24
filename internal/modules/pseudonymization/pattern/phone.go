package pattern

import (
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// phoneNumbers gives the phones of the flat form of a text from start on: the candidates that a known value is found
// by, taken when the numbering rules accept them or a word announces them.
func phoneNumbers(f flat, start int, add func(from, to int)) {
	part, lines := f.groups[start:], f.lines[start:]
	others := shapes(lines)
	for _, c := range canon.Candidates(canon.Phone, canon.Normalized, part) {
		from, to := c.Start, c.End
		// A bracket that opens before the number and closes inside it is part of it.
		if from > 0 && part[from-1] == '(' && strings.IndexByte(part[from:to], ')') >= 0 &&
			strings.IndexByte(part[from:to], '(') < 0 {
			from--
		}
		written := part[c.Start:c.End]
		digits, international := phoneDigits(written)
		if phoneAnnounced(f.groups[:start+from]) || numbered(digits, international) && !others.hold(lines, c, digits, international) {
			add(from, to)
		}
	}
}

// phoneDigits are the digits of a phone as written, without the + or 00 of a prefix, and whether it had one.
func phoneDigits(written string) (string, bool) {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, written)
	if strings.HasPrefix(written, "+") {
		return digits, true
	}
	if strings.HasPrefix(written, "%2B") || strings.HasPrefix(written, "%2b") {
		return digits[1:], true
	}
	if rest, ok := strings.CutPrefix(digits, "00"); ok {
		return rest, true
	}
	return digits, false
}

// numbered reports whether the numbering rules accept the digits.
func numbered(digits string, international bool) bool {
	if international {
		national, italian := strings.CutPrefix(digits, "39")
		if !italian {
			return len(digits) >= 8 && len(digits) <= 15
		}
		digits = national
	}
	n := len(digits)
	switch {
	case n == 0:
		return false
	case digits[0] == '3':
		return n == 9 || n == 10
	case digits[0] == '0':
		return n >= 6 && n <= 11
	case digits[0] == '8':
		return n >= 6 && n <= 10
	}
	return false
}

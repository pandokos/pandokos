package pattern

import (
	"bytes"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/canon"
)

// phoneNumbers gives the phones of the flat form of a text from start on: the candidates that a known value is found
// by, taken when the numbering rules accept them or a word announces them.
func phoneNumbers(f flat, start int, work *int, add func(from, to int)) {
	part, lines := f.groups[start:], f.lines[start:]
	others := shapes(lines, func(at int) bool { return phoneAnnounced(f.groups[:start+at]) }, work)
	// The phones found in a long run are taken, and no other part of their run is.
	for _, s := range others.phones {
		add(s[0], s[1])
	}
	canon.Spans(canon.Phone, part, func(begin, to int) {
		*work++
		if others.split.touches(begin, to) {
			return
		}
		from := begin
		// A bracket that opens before the number and closes inside it is part of it.
		if from > 0 && part[from-1] == '(' && strings.IndexByte(part[from:to], ')') >= 0 &&
			strings.IndexByte(part[from:to], '(') < 0 {
			from--
		}
		var buffer [longestWritten]byte
		digits, international := phoneDigits(part[begin:to], buffer[:0])
		if phoneAnnounced(f.groups[:start+from]) ||
			numbered(digits, international) && !others.hold(lines, begin, to, digits, international) {
			add(from, to)
		}
	})
}

// longestWritten bounds the digits of a candidate, the one of a percent escape among them.
const longestWritten = 24

// phoneDigits are the digits of a phone as written, without the + or 00 of a prefix, and whether it had one. They
// are put in buffer.
func phoneDigits(written string, buffer []byte) ([]byte, bool) {
	for i := range len(written) {
		if isDigit(written[i]) {
			buffer = append(buffer, written[i])
		}
	}
	if strings.HasPrefix(written, "+") {
		return buffer, true
	}
	if strings.HasPrefix(written, "%2B") || strings.HasPrefix(written, "%2b") {
		return buffer[1:], true
	}
	if len(buffer) >= 2 && buffer[0] == '0' && buffer[1] == '0' {
		return buffer[2:], true
	}
	return buffer, false
}

// numbered reports whether the numbering rules accept the digits.
func numbered(digits []byte, international bool) bool {
	if international {
		national, italian := bytes.CutPrefix(digits, []byte("39"))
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

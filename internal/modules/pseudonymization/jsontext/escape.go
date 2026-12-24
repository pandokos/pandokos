package jsontext

import (
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// escapes calls found for each escape of s: where it is, how long it is and what it stands for. What is no
// escape, a lone surrogate included, is passed over; with exact a lone surrogate is decoded too, to bytes no text
// holds.
func escapes(s string, exact bool, found func(i, n int, decoded string)) {
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '\\')
		if j < 0 {
			return
		}
		i += j
		decoded, n := escape(s[i:], exact)
		if decoded == "" {
			i++
			continue
		}
		found(i, n, decoded)
		i += n
	}
}

// plain is s with its escapes decoded.
func plain(s string, exact bool) string {
	if strings.IndexByte(s, '\\') < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	written := 0
	escapes(s, exact, func(i, n int, decoded string) {
		b.WriteString(s[written:i])
		b.WriteString(decoded)
		written = i + n
	})
	b.WriteString(s[written:])
	return b.String()
}

// unescaped is the part of in from from to to with its escapes decoded, but for those that touch a span of kept:
// spans of the part, sorted and apart. It reads the part twice, to make room for the runs once.
func unescaped(in layer, from, to int, kept [][2]int) layer {
	part := in.sub(from, to)
	decode := func(b *builder) {
		written, next := 0, 0
		escapes(part.s, false, func(i, n int, decoded string) {
			for next < len(kept) && kept[next][1] <= i {
				next++
			}
			if next < len(kept) && kept[next][0] < i+n {
				return
			}
			b.copy(part, written, i)
			start, size := part.start(i), len(decoded)
			// What stands for one character is some thousands of bytes of the source at the very most, four levels
			// of escapes over a surrogate pair.
			b.add(run{at: b.len(), n: size, src: start, escape: uint32(part.end(i+n-1) - start), size: uint8(size)}) //nolint:gosec // Bounded, as said above.
			b.write(decoded)
			written = i + n
		})
		b.copy(part, written, len(part.s))
	}
	count := builder{counting: true}
	decode(&count)
	b := builder{runs: make([]run, 0, count.count)}
	b.s.Grow(len(part.s))
	decode(&b)
	return b.layer()
}

// escape reads the escape s starts with: what it stands for, "" when it is none, and its length.
func escape(s string, exact bool) (decoded string, n int) {
	if len(s) < 2 {
		return "", 0
	}
	switch s[1] {
	case '"', '\\', '/':
		return s[1:2], 2
	case 'b':
		return "\b", 2
	case 'f':
		return "\f", 2
	case 'n':
		return "\n", 2
	case 'r':
		return "\r", 2
	case 't':
		return "\t", 2
	case 'u':
		return unicodeEscape(s, exact)
	}
	return "", 0
}

// unicodeEscape reads \uXXXX, or the two of a surrogate pair.
func unicodeEscape(s string, exact bool) (decoded string, n int) {
	r, ok := codeUnit(s)
	if !ok {
		return "", 0
	}
	if !utf16.IsSurrogate(r) {
		return string(r), 6
	}
	if low, ok := codeUnit(s[6:]); ok {
		if pair := utf16.DecodeRune(r, low); pair != utf8.RuneError {
			return string(pair), 12
		}
	}
	if !exact {
		return "", 0
	}
	return string([]byte{0xe0 | byte(r>>12), 0x80 | byte(r>>6)&0x3f, 0x80 | byte(r)&0x3f}), 6
}

func codeUnit(s string) (rune, bool) {
	if len(s) < 6 || s[0] != '\\' || s[1] != 'u' {
		return 0, false
	}
	n, err := strconv.ParseUint(s[2:6], 16, 16)
	return rune(n), err == nil
}

// escaped writes s as the content of a string, levels times over. Brackets and other printable characters stay as
// they are.
func escaped(s string, levels int) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == '"' || r == '\\' }) {
		return s
	}
	for range levels {
		var b strings.Builder
		for i := range len(s) {
			switch c := s[i]; c {
			case '"', '\\':
				b.WriteByte('\\')
				b.WriteByte(c)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				if c < 0x20 {
					const digits = "0123456789abcdef"
					b.WriteString(`\u00`)
					b.WriteByte(digits[c>>4])
					b.WriteByte(digits[c&0xf])
					continue
				}
				b.WriteByte(c)
			}
		}
		s = b.String()
	}
	return s
}

// maxUnescapes bounds how often Unescape decodes: every level of a document in a string doubles the backslashes of
// the levels below, so no text within the limits of a call holds more.
const maxUnescapes = 16

// Unescape decodes the escapes of JSON in s until none is left: what a string holds at any depth.
func Unescape(s string) string {
	for range maxUnescapes {
		t := plain(s, false)
		if t == s {
			break
		}
		s = t
	}
	return s
}

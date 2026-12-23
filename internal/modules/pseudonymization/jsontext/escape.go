package jsontext

import (
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// unescaped is the part of in from from to to with the escapes of JSON decoded. What is no escape, a lone
// surrogate included, stays as written; with exact a lone surrogate is decoded too, to bytes no text holds.
func unescaped(in layer, from, to int, exact bool) layer {
	var b builder
	written := from
	for i := from; i < to; {
		j := strings.IndexByte(in.s[i:to], '\\')
		if j < 0 {
			break
		}
		i += j
		s, n := escape(in.s[i:to], exact)
		if s == "" {
			i++
			continue
		}
		b.copy(in, written, i)
		b.decoded(s, in.start(i), in.end(i+n-1))
		i += n
		written = i
	}
	b.copy(in, written, to)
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

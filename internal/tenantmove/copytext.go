package tenantmove

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
)

// The text format of COPY, which is what a bundle's files hold: one row per line, fields separated by a
// tab, NULL written \N, and in a field the backslash, tab, newline and carriage return (and backspace, form
// feed and vertical tab) written as escapes. A bytea is a text value, \x and hexadecimal digits, whose
// backslash is escaped again: \\x6162. Only the rows the move rewrites or reads are taken apart; every
// other row travels as the bytes COPY wrote.

var errCopyText = errors.New("tenantmove: a row of a bundle file is not text of the bulk copy format")

// splitRow splits a line (without its newline) into its raw fields, still escaped. A tab inside a value is
// always written \t, so every tab of the line is a separator.
func splitRow(line []byte) [][]byte { return bytes.Split(line, []byte{'\t'}) }

// joinRow is the inverse of splitRow.
func joinRow(fields [][]byte) []byte { return bytes.Join(fields, []byte{'\t'}) }

// decodeField returns the value a raw field stands for; null is true for \N.
func decodeField(raw []byte) (val []byte, null bool, err error) {
	if string(raw) == `\N` {
		return nil, true, nil
	}
	if !bytes.Contains(raw, []byte{'\\'}) {
		return raw, false, nil
	}
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c != '\\' {
			out = append(out, c)
			continue
		}
		i++
		if i >= len(raw) {
			return nil, false, errCopyText
		}
		switch e := raw[i]; e {
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'v':
			out = append(out, '\v')
		case '0', '1', '2', '3', '4', '5', '6', '7':
			v, n := int(e-'0'), 1
			for n < 3 && i+1 < len(raw) && raw[i+1] >= '0' && raw[i+1] <= '7' {
				i++
				v, n = v*8+int(raw[i]-'0'), n+1
			}
			out = append(out, byte(v&0xff))
		case 'x':
			v, n := 0, 0
			for n < 2 && i+1 < len(raw) && isHex(raw[i+1]) {
				i++
				v, n = v*16+hexVal(raw[i]), n+1
			}
			if n == 0 {
				out = append(out, 'x')
			} else {
				out = append(out, byte(v))
			}
		default:
			out = append(out, e)
		}
	}
	return out, false, nil
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	}
	return int(c-'A') + 10
}

// encodeField writes a value as COPY would: backslash and the control characters escaped, the NULL as \N.
func encodeField(val []byte, null bool) []byte {
	if null {
		return []byte(`\N`)
	}
	out := make([]byte, 0, len(val)+2)
	for _, c := range val {
		switch c {
		case '\\':
			out = append(out, '\\', '\\')
		case '\b':
			out = append(out, '\\', 'b')
		case '\f':
			out = append(out, '\\', 'f')
		case '\n':
			out = append(out, '\\', 'n')
		case '\r':
			out = append(out, '\\', 'r')
		case '\t':
			out = append(out, '\\', 't')
		case '\v':
			out = append(out, '\\', 'v')
		default:
			out = append(out, c)
		}
	}
	return out
}

// byteaOf reads the value of a bytea field: "\x" and hexadecimal digits.
func byteaOf(val []byte) ([]byte, error) {
	s := string(val)
	if !strings.HasPrefix(s, `\x`) {
		return nil, errCopyText
	}
	b, err := hex.DecodeString(s[2:])
	if err != nil {
		return nil, errCopyText
	}
	return b, nil
}

// byteaText is the text of a bytea value.
func byteaText(b []byte) []byte { return []byte(`\x` + hex.EncodeToString(b)) }

// rows splits the text of a file into its lines. Every line ends in a newline, as COPY writes them; text
// that does not is refused.
func rows(text []byte) ([][]byte, error) {
	if len(text) == 0 {
		return nil, nil
	}
	if text[len(text)-1] != '\n' {
		return nil, errCopyText
	}
	return bytes.Split(text[:len(text)-1], []byte{'\n'}), nil
}

// joinRows is the inverse of rows.
func joinRows(lines [][]byte) []byte {
	var b bytes.Buffer
	for _, l := range lines {
		b.Write(l)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

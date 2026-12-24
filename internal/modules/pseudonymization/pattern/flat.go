package pattern

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// flat is a text in which every one character that parts two groups of a value, however it is written, is one byte:
// the form in which values are cut and judged.
type flat struct {
	// groups has a space for each space, tab and line break.
	groups string
	// lines is groups with its line breaks kept, each as "\n": two numbers on two lines are not one number to
	// refuse.
	lines string
	// at is where in the text each byte of the two is, and its end; nil when they are the text itself.
	at []int
}

// source is where in the text the byte i of the flat form is.
func (f flat) source(i int) int {
	if f.at == nil {
		return i
	}
	return f.at[i]
}

// index is the first byte of the flat form that is at or after the byte i of the text.
func (f flat) index(i int) int {
	if f.at == nil {
		return i
	}
	n, _ := slices.BinarySearch(f.at, i)
	return n
}

// otherSpace reports whether r is a line break, a tab or a space that is not the plain one.
func otherSpace(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' || r != ' ' && unicode.Is(unicode.Zs, r)
}

// flatten reads a text as its flat form.
func flatten(text string) flat {
	if strings.IndexFunc(text, otherSpace) < 0 {
		return flat{groups: text, lines: text}
	}
	lines := make([]byte, 0, len(text))
	at := make([]int, 0, len(text)+1)
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == '\r' && i+1 < len(text) && text[i+1] == '\n':
			// The two bytes of one line break.
			lines, at, size = append(lines, '\n'), append(at, i), 2
		case r == '\r' || r == '\n':
			lines, at = append(lines, '\n'), append(at, i)
		case otherSpace(r):
			lines, at = append(lines, ' '), append(at, i)
		default:
			for j := range size {
				lines, at = append(lines, text[i+j]), append(at, i+j)
			}
		}
		i += size
	}
	out := string(lines)
	return flat{groups: strings.ReplaceAll(out, "\n", " "), lines: out, at: append(at, len(text))}
}

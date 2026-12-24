package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// unit is one piece of a text: what it stands for once its escape is decoded, and the bytes it was written with.
type unit struct{ dec, src string }

// escapeAt reads the JSON escape that s starts with, s[0] being a backslash: what it stands for and its length.
// n 0 is no escape. more says that s is too short to tell, and can only be true when the text may continue. It
// follows jsontext.escape: a lone surrogate is no escape.
func escapeAt(s string, final bool) (dec string, n int, more bool) {
	if len(s) < 2 {
		return "", 0, !final
	}
	switch s[1] {
	case '"', '\\', '/':
		return s[1:2], 2, false
	case 'b':
		return "\b", 2, false
	case 'f':
		return "\f", 2, false
	case 'n':
		return "\n", 2, false
	case 'r':
		return "\r", 2, false
	case 't':
		return "\t", 2, false
	case 'u':
	default:
		return "", 0, false
	}
	unitAt := func(s string) (r rune, ok, short bool) {
		for i := 0; i < 6; i++ {
			if i >= len(s) {
				return 0, false, true
			}
			c := s[i]
			switch {
			case i == 0 && c != '\\', i == 1 && c != 'u':
				return 0, false, false
			case i >= 2 && !(digit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'):
				return 0, false, false
			}
		}
		v, _ := strconv.ParseUint(s[2:6], 16, 16)
		return rune(v), true, false
	}
	r, ok, short := unitAt(s)
	if short {
		return "", 0, !final
	}
	if !ok {
		return "", 0, false
	}
	if !utf16.IsSurrogate(r) {
		return string(r), 6, false
	}
	low, ok, short := unitAt(s[6:])
	if short {
		if final {
			return "", 0, false
		}
		return "", 0, true
	}
	if ok {
		if pair := utf16.DecodeRune(r, low); pair != utf8.RuneError {
			return string(pair), 12, false
		}
	}
	return "", 0, false
}

// decode cuts s into units. Without final it stops before a backslash whose escape is not all there yet, and
// says how many bytes it took.
func decode(s string, final bool) (units []unit, taken int) {
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			units = append(units, unit{s[i : i+1], s[i : i+1]})
			i++
			continue
		}
		dec, n, more := escapeAt(s[i:], final)
		if more {
			return units, i
		}
		if n == 0 {
			units = append(units, unit{`\`, `\`})
			i++
			continue
		}
		units = append(units, unit{dec, s[i : i+n]})
		i += n
	}
	return units, len(s)
}

// view is the decoded text of units, and for each of its bytes the unit it belongs to.
func view(units []unit) (string, []int) {
	var b strings.Builder
	var at []int
	for i, u := range units {
		b.WriteString(u.dec)
		for range len(u.dec) {
			at = append(at, i)
		}
	}
	return b.String(), at
}

// prose restores a text that is no document, piece by piece. It holds only the end of the text that can still
// become a token, and a backslash whose escape is not all there: never more than one token and one escape.
type prose struct {
	v       values
	r       *report
	pend    string // source bytes not written yet
	maxHeld int
	// quote says how a value is written: as it is, or as the content of a JSON string.
	quote func(string) string
}

func (p *prose) feed(piece string) string { p.pend += piece; return p.step(false) }
func (p *prose) end() string              { return p.step(true) }

func (p *prose) step(final bool) string {
	units, taken := decode(p.pend, final)
	text, at := view(units)
	var out strings.Builder
	src := func(from, to int) { // the units from..to as they were written
		for _, u := range units[from:to] {
			out.WriteString(u.src)
		}
	}
	done := 0 // units written
	for i := 0; i < len(text); {
		j := strings.IndexByte(text[i:], '<')
		if j < 0 {
			break
		}
		i += j
		if t, end, ok := match(text[i:]); ok {
			if value, ok := p.v.shown(t, p.r); ok {
				src(done, at[i])
				if p.quote != nil {
					value = p.quote(value)
				}
				out.WriteString(value)
				done = at[i+end-1] + 1
			}
			i += end
			continue
		}
		if !final && viable(text[i:]) {
			src(done, at[i])
			held := ""
			for _, u := range units[at[i]:] {
				held += u.src
			}
			p.pend = held + p.pend[taken:]
			p.maxHeld = max(p.maxHeld, len(p.pend))
			return out.String()
		}
		i++
	}
	src(done, len(units))
	p.pend = p.pend[taken:]
	p.maxHeld = max(p.maxHeld, len(p.pend))
	return out.String()
}

// jsonQuote writes s as the content of a JSON string, with the brackets as they are.
func jsonQuote(s string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	out := strings.TrimSuffix(b.String(), "\n")
	return out[1 : len(out)-1]
}

// isDocument says whether a text, trimmed, is a JSON object or array.
func isDocument(text string) bool {
	t := strings.Trim(text, " \t\r\n")
	return t != "" && (t[0] == '{' || t[0] == '[') && json.Valid([]byte(t))
}

// document restores a text that is a JSON document: the tokens in its strings, keys included, with the value
// written as JSON. Everything else stays byte for byte. (The product's jsontext also follows documents inside
// strings and writes a number back as a number: sprint 16.2 built and tested that; it is not repeated here.)
func document(text string, v values, r *report, ref bool) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		if text[i] != '"' {
			out.WriteByte(text[i])
			i++
			continue
		}
		j := i + 1
		for text[j] != '"' {
			if text[j] == '\\' {
				j++
			}
			j++
		}
		out.WriteByte('"')
		out.WriteString(scan(text[i+1:j], v, r, jsonQuote, ref))
		out.WriteByte('"')
		i = j + 1
	}
	return out.String()
}

// scan restores a whole text at once. With ref the tokens are read by the expression.
func scan(text string, v values, r *report, quote func(string) string, ref bool) string {
	units, _ := decode(text, true)
	decoded, at := view(units)
	var out strings.Builder
	done := 0
	for i := 0; i < len(decoded); i++ {
		if decoded[i] != '<' {
			continue
		}
		t, end, ok := match(decoded[i:])
		if ref {
			t, end, ok = matchRef(decoded[i:])
		}
		if !ok {
			continue
		}
		if value, ok := v.shown(t, r); ok {
			for _, u := range units[done:at[i]] {
				out.WriteString(u.src)
			}
			if quote != nil {
				value = quote(value)
			}
			out.WriteString(value)
			done = at[i+end-1] + 1
		}
		i += end - 1
	}
	for _, u := range units[done:] {
		out.WriteString(u.src)
	}
	return out.String()
}

// whole is the reference: a whole text restored at once, as a document when it is one. It shares no code with
// the piece by piece restoration of prose but the decoding of an escape.
func whole(text string, v values, r *report) string {
	if isDocument(text) {
		return document(text, v, r, true)
	}
	return scan(text, v, r, nil, true)
}

// prefix follows a text byte by byte and says whether it can still be the start of a JSON document. It may say
// yes for a text that cannot, never no for one that can: numbers and the words true, false and null are not
// checked letter by letter.
type prefix struct {
	stack           []byte // '{' and '['
	state           int
	started, closed bool
	failed          bool
	keyString       bool // the string being read is a key
}

func (p *prefix) afterString() int {
	if p.keyString {
		return stColon
	}
	return stAfter
}

const (
	stValue    = iota // a value is expected
	stValueEnd        // a value or the end of an array
	stKey             // a key or the end of an object
	stKeyOnly         // a key
	stColon
	stAfter  // a comma or the end of the object or array
	stString // inside a string
	stEscape
	stScalar // inside a number or a word
)

func (p *prefix) byteIn(c byte) {
	if p.failed {
		return
	}
	space := c == ' ' || c == '\t' || c == '\r' || c == '\n'
	fail := func() { p.failed = true }
	closeOne := func(open byte) {
		if len(p.stack) == 0 || p.stack[len(p.stack)-1] != open {
			fail()
			return
		}
		p.stack = p.stack[:len(p.stack)-1]
		p.state = stAfter
		if len(p.stack) == 0 {
			p.closed = true
		}
	}
	if !p.started {
		switch {
		case space:
		case c == '{':
			p.started, p.stack, p.state = true, append(p.stack, c), stKey
		case c == '[':
			p.started, p.stack, p.state = true, append(p.stack, c), stValueEnd
		default:
			fail()
		}
		return
	}
	if p.closed {
		if !space {
			fail()
		}
		return
	}
	switch p.state {
	case stString:
		switch {
		case c == '\\':
			p.state = stEscape
		case c == '"':
			p.state = p.afterString()
		case c < 0x20:
			fail()
		}
		return
	case stEscape:
		p.state = stString
		return
	case stScalar:
		if strings.IndexByte("0123456789+-.eEtrufalsn", c) >= 0 {
			return
		}
		p.state = stAfter
	}
	if space {
		return
	}
	switch p.state {
	case stValue, stValueEnd:
		switch {
		case c == '{':
			p.stack, p.state = append(p.stack, c), stKey
		case c == '[':
			p.stack, p.state = append(p.stack, c), stValueEnd
		case c == '"':
			p.keyString, p.state = false, stString
		case c == ']' && p.state == stValueEnd:
			closeOne('[')
		case strings.IndexByte("-0123456789tfn", c) >= 0:
			p.state = stScalar
		default:
			fail()
		}
	case stKey, stKeyOnly:
		switch {
		case c == '"':
			p.keyString, p.state = true, stString
		case c == '}' && p.state == stKey:
			closeOne('{')
		default:
			fail()
		}
	case stColon:
		if c != ':' {
			fail()
			return
		}
		p.state = stValue
	case stAfter:
		switch c {
		case ',':
			if p.stack[len(p.stack)-1] == '{' {
				p.state = stKeyOnly
			} else {
				p.state = stValue
			}
		case '}':
			closeOne('{')
		case ']':
			closeOne('[')
		default:
			fail()
		}
	}
}

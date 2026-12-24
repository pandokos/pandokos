package psgateway

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// jsonPrefix follows a text that starts with '{' or '[' and says whether it can still be a JSON document as
// jsontext reads one. It reads each byte once.
type jsonPrefix struct {
	open    []byte // '{' and '['
	state   int
	key     bool   // the string being read is a key
	hex     int    // digits still to come of an escape \u
	literal string // what is still to come of true, false or null
}

const (
	atStart     = iota // the first '{' or '['
	wantValue          // a value
	valueOrEnd         // a value or ']'
	wantKey            // a key
	keyOrEnd           // a key or '}'
	wantColon          // ':'
	afterValue         // ',' or the end of the object or array
	inString           // inside a string
	inEscape           // after a backslash
	inHex              // the digits of \u
	inLiteral          // true, false, null
	numberSign         // after '-'
	numberZero         // after a leading 0
	numberWhole        // the digits before a point
	numberPoint        // after the point
	numberPart         // the digits after the point
	numberE            // after e
	numberESign        // after e+ or e-
	numberPower        // the digits of the exponent
	closed             // the document has ended: only space may follow
)

// take reads the next piece and reports whether the text can still be a document.
func (p *jsonPrefix) take(piece string) bool {
	for i := 0; i < len(piece); i++ {
		c := piece[i]
		if p.state == inString {
			// The run of a string up to what ends or escapes it.
			for c >= 0x20 && c != '"' && c != '\\' {
				if i++; i == len(piece) {
					return true
				}
				c = piece[i]
			}
		}
		if p.state == closed && c >= utf8.RuneSelf {
			r, n := utf8.DecodeRuneInString(piece[i:])
			if !unicode.IsSpace(r) {
				return false
			}
			i += n - 1
			continue
		}
		if !p.byteIn(c) {
			return false
		}
	}
	return true
}

func space(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

func digit(c byte) bool { return c >= '0' && c <= '9' }

func (p *jsonPrefix) byteIn(c byte) bool {
	switch p.state {
	case atStart:
		p.value(c)
		return c == '{' || c == '['
	case inString:
		switch c {
		case '\\':
			p.state = inEscape
		case '"':
			p.state = afterValue
			if p.key {
				p.state = wantColon
			}
		default:
			return c >= 0x20
		}
		return true
	case inEscape:
		p.state = inString
		if c == 'u' {
			p.state, p.hex = inHex, 4
			return true
		}
		return strings.IndexByte(`"\/bfnrt`, c) >= 0
	case inHex:
		if p.hex--; p.hex == 0 {
			p.state = inString
		}
		return hexValue(c) >= 0
	case inLiteral:
		if c != p.literal[0] {
			return false
		}
		if p.literal = p.literal[1:]; p.literal == "" {
			p.state = afterValue
		}
		return true
	case numberSign, numberZero, numberWhole, numberPoint, numberPart, numberE, numberESign, numberPower:
		return p.number(c)
	case closed:
		return space(c) || c == '\v' || c == '\f'
	}
	if space(c) {
		return true
	}
	switch p.state {
	case wantValue:
		return p.value(c)
	case valueOrEnd:
		if c == ']' {
			return p.end('[')
		}
		return p.value(c)
	case wantKey, keyOrEnd:
		if c == '}' && p.state == keyOrEnd {
			return p.end('{')
		}
		p.state, p.key = inString, true
		return c == '"'
	case wantColon:
		p.state = wantValue
		return c == ':'
	}
	switch c {
	case ',':
		p.state = wantValue
		if p.open[len(p.open)-1] == '{' {
			p.state = wantKey
		}
		return true
	case '}':
		return p.end('{')
	case ']':
		return p.end('[')
	}
	return false
}

func (p *jsonPrefix) value(c byte) bool {
	switch {
	case c == '{':
		p.open, p.state = append(p.open, c), keyOrEnd
	case c == '[':
		p.open, p.state = append(p.open, c), valueOrEnd
	case c == '"':
		p.state, p.key = inString, false
	case c == '-':
		p.state = numberSign
	case c == '0':
		p.state = numberZero
	case digit(c):
		p.state = numberWhole
	case c == 't':
		p.state, p.literal = inLiteral, "true"[1:]
	case c == 'f':
		p.state, p.literal = inLiteral, "false"[1:]
	case c == 'n':
		p.state, p.literal = inLiteral, "null"[1:]
	default:
		return false
	}
	return true
}

func (p *jsonPrefix) end(of byte) bool {
	if len(p.open) == 0 || p.open[len(p.open)-1] != of {
		return false
	}
	p.open = p.open[:len(p.open)-1]
	p.state = afterValue
	if len(p.open) == 0 {
		p.state = closed
	}
	return true
}

// number reads the next byte of a number, or what follows it.
func (p *jsonPrefix) number(c byte) bool {
	state := p.state
	switch {
	case digit(c):
		switch state {
		case numberSign:
			p.state = numberWhole
			if c == '0' {
				p.state = numberZero
			}
		case numberZero:
			return false
		case numberPoint:
			p.state = numberPart
		case numberE, numberESign:
			p.state = numberPower
		}
		return true
	case c == '.' && (state == numberZero || state == numberWhole):
		p.state = numberPoint
		return true
	case (c == 'e' || c == 'E') && (state == numberZero || state == numberWhole || state == numberPart):
		p.state = numberE
		return true
	case (c == '+' || c == '-') && state == numberE:
		p.state = numberESign
		return true
	}
	if state == numberSign || state == numberPoint || state == numberE || state == numberESign {
		return false
	}
	p.state = afterValue
	return p.byteIn(c)
}

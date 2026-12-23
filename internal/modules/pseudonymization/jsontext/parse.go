package jsontext

import (
	"strings"
	"unicode"
)

// The kinds of the tokens of a document. Literals and the edges of arrays are not needed.
const (
	key = iota
	value
	number
	objectStart
	objectEnd
)

// token is a part of a document; a string holds its quotes.
type token struct {
	kind       int
	start, end int
}

// What the parser expects next.
const (
	wantValue = iota
	wantKey
	wantNext // a comma, the end of an object or array, or the end of the text
)

// parser reads a document with a stack of its own, so that no depth of brackets is too deep for it.
type parser struct {
	s    string
	i    int
	want int
	open []byte
	emit func(token) // nil when the document is only counted

	// How many strings and numbers, and how many objects, were read.
	scalars, objects int
}

// parse reads s, when s without the space around it is an object or an array, and gives each of its tokens to
// emit, when there is one. It accepts what json.Valid accepts, at any depth. The counts are good only when it
// returns true.
func parse(s string, emit func(token)) (scalars, objects int, ok bool) {
	end := len(strings.TrimRightFunc(s, unicode.IsSpace))
	start := end - len(strings.TrimLeftFunc(s[:end], unicode.IsSpace))
	if end-start < 2 || (s[start] != '{' || s[end-1] != '}') && (s[start] != '[' || s[end-1] != ']') {
		return 0, 0, false
	}
	p := parser{s: s[:end], i: start, emit: emit}
	for {
		p.space()
		if p.i == len(p.s) {
			return p.scalars, p.objects, p.want == wantNext && len(p.open) == 0
		}
		var ok bool
		switch p.want {
		case wantValue:
			ok = p.value()
		case wantKey:
			ok = p.key()
		default:
			ok = p.next()
		}
		if !ok {
			return 0, 0, false
		}
	}
}

func (p *parser) space() {
	for p.i < len(p.s) && strings.IndexByte(" \t\r\n", p.s[p.i]) >= 0 {
		p.i++
	}
}

// eat takes c when it is next.
func (p *parser) eat(c byte) bool {
	if p.i < len(p.s) && p.s[p.i] == c {
		p.i++
		return true
	}
	return false
}

func (p *parser) add(kind, start int) {
	switch kind {
	case objectEnd:
		p.objects++
	case key, value, number:
		p.scalars++
	}
	if p.emit != nil {
		p.emit(token{kind: kind, start: start, end: p.i})
	}
}

func (p *parser) value() bool {
	start := p.i
	p.want = wantNext
	switch c := p.s[p.i]; c {
	case '{', '[':
		p.i++
		p.open = append(p.open, c)
		if c == '{' {
			p.add(objectStart, start)
		}
		p.space()
		switch {
		case c == '{' && p.eat('}'):
			p.close()
		case c == '[' && p.eat(']'):
			p.close()
		case c == '{':
			p.want = wantKey
		default:
			p.want = wantValue
		}
		return true
	case '"':
		if !p.str() {
			return false
		}
		p.add(value, start)
		return true
	case 't', 'f', 'n':
		for _, word := range []string{"true", "false", "null"} {
			if strings.HasPrefix(p.s[p.i:], word) {
				p.i += len(word)
				return true
			}
		}
		return false
	}
	n := numberLen(p.s[p.i:])
	p.i += n
	p.add(number, start)
	return n > 0
}

func (p *parser) key() bool {
	start := p.i
	if p.s[p.i] != '"' || !p.str() {
		return false
	}
	p.add(key, start)
	p.space()
	p.want = wantValue
	return p.eat(':')
}

func (p *parser) next() bool {
	if len(p.open) == 0 {
		return false
	}
	object := p.open[len(p.open)-1] == '{'
	switch {
	case p.eat(','):
		p.want = wantValue
		if object {
			p.want = wantKey
		}
	case object && p.eat('}'), !object && p.eat(']'):
		p.close()
	default:
		return false
	}
	return true
}

// close ends the object or array that is open, whose last character was just taken.
func (p *parser) close() {
	if p.open[len(p.open)-1] == '{' {
		p.add(objectEnd, p.i-1)
	}
	p.open = p.open[:len(p.open)-1]
}

// str takes a string, from its first quote to after its last.
func (p *parser) str() bool {
	for p.i++; p.i < len(p.s); p.i++ {
		switch c := p.s[p.i]; {
		case c == '"':
			p.i++
			return true
		case c < 0x20:
			return false
		case c == '\\':
			if p.i+1 >= len(p.s) {
				return false
			}
			if p.s[p.i+1] == 'u' {
				if _, ok := codeUnit(p.s[p.i:]); !ok {
					return false
				}
				p.i += 5
				continue
			}
			if strings.IndexByte(`"\/bfnrt`, p.s[p.i+1]) < 0 {
				return false
			}
			p.i++
		}
	}
	return false
}

// numberLen is the length of the number s starts with, 0 when it starts with none.
func numberLen(s string) int {
	digits := func(i int) int {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	switch {
	case i < len(s) && s[i] == '0':
		i++
	case digits(i) > i:
		i = digits(i)
	default:
		return 0
	}
	if i < len(s) && s[i] == '.' {
		if digits(i+1) == i+1 {
			return 0
		}
		i = digits(i + 1)
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if digits(j) == j {
			return 0
		}
		i = digits(j)
	}
	return i
}

func isNumber(s string) bool { return s != "" && numberLen(s) == len(s) }

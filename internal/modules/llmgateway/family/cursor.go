package family

import "encoding/json"

// Cursor goes over a value that is known to be valid JSON, reading each byte once.
type Cursor struct {
	b  []byte
	at int
}

// NewCursor returns a cursor before the value in b, which must be valid JSON.
func NewCursor(b []byte) *Cursor { return &Cursor{b: b} }

// Next passes over white space and the signs between values and returns the first byte of what comes: a value, the
// name of a member, or the sign that closes an array or an object.
func (c *Cursor) Next() byte {
	for {
		switch b := c.b[c.at]; b {
		case ' ', '\t', '\n', '\r', ',', ':':
			c.at++
		default:
			return b
		}
	}
}

// Step passes over the sign that Next returned: one that opens or closes an array or an object.
func (c *Cursor) Step() { c.at++ }

// Skip passes over one value.
func (c *Cursor) Skip() {
	for depth := 0; ; {
		switch c.Next() {
		case '"':
			c.pass()
		case '{', '[':
			depth++
			c.at++
		case '}', ']':
			depth--
			c.at++
		default:
			c.word()
		}
		if depth == 0 {
			return
		}
	}
}

// Text reads a string: the name of a member or a value.
func (c *Cursor) Text() string {
	c.Next()
	start := c.at
	if !c.pass() {
		return string(c.b[start+1 : c.at-1])
	}
	var s string
	_ = json.Unmarshal(c.b[start:c.at], &s) // cannot fail: the value is valid JSON
	return s
}

// word passes over a number, true, false or null.
func (c *Cursor) word() {
	for c.at < len(c.b) {
		switch c.b[c.at] {
		case ' ', '\t', '\n', '\r', ',', ':', ']', '}':
			return
		}
		c.at++
	}
}

// pass goes over a string and reports whether it has an escape.
func (c *Cursor) pass() (escaped bool) {
	for c.at++; c.b[c.at] != '"'; c.at++ {
		if c.b[c.at] == '\\' {
			escaped = true
			c.at++
		}
	}
	c.at++
	return escaped
}

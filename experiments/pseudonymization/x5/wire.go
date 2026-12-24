package main

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
)

// framing assembles the events of a stream from chunks cut anywhere, as the product's sse.Framing does.
type framing struct {
	buf  []byte
	scan int
}

func (f *framing) split(p []byte, each func(ev []byte)) {
	f.buf = append(f.buf, p...)
	start := 0
	for {
		end := -1
		i := f.scan
		for {
			j := bytes.IndexByte(f.buf[i:], '\n')
			if j < 0 {
				f.scan = i
				break
			}
			line := f.buf[i : i+j]
			i += j + 1
			if len(line) == 0 || (len(line) == 1 && line[0] == '\r') {
				end, f.scan = i, i
				break
			}
		}
		if end < 0 {
			break
		}
		each(f.buf[start:end])
		start = end
	}
	if start > 0 {
		n := copy(f.buf, f.buf[start:])
		f.buf = f.buf[:n]
		f.scan -= start
	}
}

// parsed is an event: its name, and where its one line of data is. data is nil when the event has no data, more
// than one line of it, or data that is no JSON object.
type parsed struct {
	name       string
	data       []byte
	start, end int // of the data in the event
	eol        string
}

func parseEvent(ev []byte) parsed {
	p := parsed{eol: "\n"}
	if bytes.Contains(ev, []byte("\r\n")) {
		p.eol = "\r\n"
	}
	lines, at := 0, 0
	for at < len(ev) {
		n := bytes.IndexByte(ev[at:], '\n')
		if n < 0 {
			n = len(ev) - at
		}
		line := bytes.TrimSuffix(ev[at:at+n], []byte("\r"))
		switch {
		case bytes.HasPrefix(line, []byte("event:")):
			p.name = string(bytes.TrimSpace(line[len("event:"):]))
		case bytes.HasPrefix(line, []byte("data:")):
			lines++
			v := bytes.TrimPrefix(line[len("data:"):], []byte(" "))
			p.start = at + len(line) - len(v)
			p.end = at + len(line)
			p.data = v
		}
		at += n + 1
	}
	if lines != 1 || len(p.data) == 0 || p.data[0] != '{' || !json.Valid(p.data) {
		p.data = nil
	}
	return p
}

// The functions below read a valid JSON text in place, so that a value can be replaced and every other byte of
// the event stays as it came.

func skipSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\r' || b[i] == '\n') {
		i++
	}
	return i
}

// valueEnd gives the end of the value that starts at i.
func valueEnd(b []byte, i int) int {
	switch b[i] {
	case '"':
		for i++; b[i] != '"'; i++ {
			if b[i] == '\\' {
				i++
			}
		}
		return i + 1
	case '{', '[':
		depth := 0
		for ; ; i++ {
			switch b[i] {
			case '"':
				i = valueEnd(b, i) - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
		}
	}
	for i < len(b) && strings.IndexByte(",}] \t\r\n", b[i]) < 0 {
		i++
	}
	return i
}

type member struct {
	key        string
	start, end int // of the value
}

// members lists the members of the object that starts at i.
func members(b []byte, i int) []member {
	var out []member
	i = skipSpace(b, i+1)
	for b[i] != '}' {
		ke := valueEnd(b, i)
		var key string
		_ = json.Unmarshal(b[i:ke], &key)
		i = skipSpace(b, ke)
		i = skipSpace(b, i+1) // the colon
		ve := valueEnd(b, i)
		out = append(out, member{key: key, start: i, end: ve})
		i = skipSpace(b, ve)
		if b[i] == ',' {
			i = skipSpace(b, i+1)
		}
	}
	return out
}

// elements lists the values of the array that starts at i.
func elements(b []byte, i int) [][2]int {
	var out [][2]int
	i = skipSpace(b, i+1)
	for b[i] != ']' {
		ve := valueEnd(b, i)
		out = append(out, [2]int{i, ve})
		i = skipSpace(b, ve)
		if b[i] == ',' {
			i = skipSpace(b, i+1)
		}
	}
	return out
}

// get gives the last member of that name, as encoding/json reads a repeated key.
func get(ms []member, key string) (member, bool) {
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].key == key {
			return ms[i], true
		}
	}
	return member{}, false
}

func str(b []byte, m member) (string, bool) {
	if b[m.start] != '"' {
		return "", false
	}
	var s string
	if json.Unmarshal(b[m.start:m.end], &s) != nil {
		return "", false
	}
	return s, true
}

func number(b []byte, m member) (int, bool) {
	var n int
	if json.Unmarshal(b[m.start:m.end], &n) != nil {
		return 0, false
	}
	return n, true
}

func quoted(s string) string { return `"` + jsonQuote(s) + `"` }

type edit struct {
	start, end int
	with       string
}

func apply(b []byte, edits []edit) []byte {
	if len(edits) == 0 {
		return b
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out []byte
	at := 0
	for _, e := range edits {
		out = append(out, b[at:e.start]...)
		out = append(out, e.with...)
		at = e.end
	}
	return append(out, b[at:]...)
}

// withData writes the event with other data.
func withData(ev []byte, p parsed, data []byte) []byte {
	out := append([]byte(nil), ev[:p.start]...)
	out = append(out, data...)
	return append(out, ev[p.end:]...)
}

// opaque are the members that are never read: a signature must stay as it is.
var opaque = map[string]bool{"signature": true, "encrypted_content": true}

// reasoning are the types of the parts that hold the reasoning of the model: never changed, in either direction.
var reasoning = map[string]bool{"thinking": true, "redacted_thinking": true, "reasoning": true}

// documents are the types whose member "input" is a document written as an object.
var documents = map[string]bool{"tool_use": true, "server_tool_use": true, "mcp_tool_use": true}

// snapshot restores every string of the value that starts at i, whole: the text that an event repeats after
// its pieces. Reasoning and opaque members are left out; the input of a tool is restored as a document.
func snapshot(b []byte, i int, v values, r *report, edits *[]edit) {
	switch b[i] {
	case '"':
		var s string
		end := valueEnd(b, i)
		if bytes.IndexByte(b[i:end], '<') < 0 && bytes.IndexByte(b[i:end], '\\') < 0 {
			return
		}
		if json.Unmarshal(b[i:end], &s) != nil {
			return
		}
		if out := restoreText(s, v, r); out != s {
			*edits = append(*edits, edit{i, end, quoted(out)})
		}
	case '[':
		for _, e := range elements(b, i) {
			snapshot(b, e[0], v, r, edits)
		}
	case '{':
		ms := members(b, i)
		kind := ""
		if m, ok := get(ms, "type"); ok {
			kind, _ = str(b, m)
		}
		if reasoning[kind] {
			return
		}
		for _, m := range ms {
			switch {
			case opaque[m.key]:
			case m.key == "input" && documents[kind] && b[m.start] == '{':
				raw := string(b[m.start:m.end])
				if out := restoreText(raw, v, r); out != raw {
					*edits = append(*edits, edit{m.start, m.end, out})
				}
			default:
				snapshot(b, m.start, v, r, edits)
			}
		}
	}
}

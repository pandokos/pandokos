package main

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// rewriter restores the events of one protocol. event writes to out what takes the place of one event; flush
// writes what is still held when the stream ends without its last events.
type rewriter interface {
	event(ev []byte, out *[]byte)
	flush(out *[]byte)
	// clone gives a copy that shares nothing that changes: the checks use it to start again from any event.
	clone() rewriter
}

// stream restores a stream that arrives in chunks cut anywhere.
type stream struct {
	fr framing
	rw rewriter
	// synthesized counts the events that were added to carry the end of a text.
	out []byte
}

func (s *stream) filter(p []byte) []byte {
	s.out = s.out[:0]
	s.fr.split(p, func(ev []byte) { s.rw.event(ev, &s.out) })
	return s.out
}

// end gives what is left when the stream ends: the texts still held, then the bytes of an event that never
// ended, as they came.
func (s *stream) end() []byte {
	s.out = s.out[:0]
	s.rw.flush(&s.out)
	return append(s.out, s.fr.buf...)
}

// state is what the three protocols share: the open texts, in the order in which they were opened.
type state struct {
	v      values
	r      *report
	blocks map[string]*block
	order  []string
	added  int // events added to carry the end of a text
	eol    string
}

func newState(v values, r *report) state {
	return state{v: v, r: r, blocks: map[string]*block{}, eol: "\n"}
}

func (s *state) copy() state {
	c := *s
	c.blocks = make(map[string]*block, len(s.blocks))
	for k, b := range s.blocks {
		c.blocks[k] = b.clone()
	}
	c.order = append([]string(nil), s.order...)
	return c
}

func (s *state) open(key string) *block {
	if b, ok := s.blocks[key]; ok {
		return b
	}
	b := newBlock(s.v, s.r)
	s.blocks[key] = b
	s.order = append(s.order, key)
	return b
}

// close ends a text and gives what was still held of it.
func (s *state) close(key string) string {
	b, ok := s.blocks[key]
	if !ok {
		return ""
	}
	delete(s.blocks, key)
	for i, k := range s.order {
		if k == key {
			s.order = append(s.order[:i:i], s.order[i+1:]...)
			break
		}
	}
	return b.end()
}

// ---------------------------------------------------------------------------------------------------------------
// Anthropic: messages

type messages struct {
	state
	kinds map[int]string // the delta member of each open block
}

func newMessages(v values, r *report) *messages {
	return &messages{state: newState(v, r), kinds: map[int]string{}}
}

func (m *messages) clone() rewriter {
	c := &messages{state: m.state.copy(), kinds: map[int]string{}}
	for k, v := range m.kinds {
		c.kinds[k] = v
	}
	return c
}

// The delta of each type of content that is restored, and the member that holds its text.
var messageDeltas = map[string]string{"text_delta": "text", "input_json_delta": "partial_json"}

func (m *messages) delta(index int, kind, text string) []byte {
	return []byte(fmt.Sprintf("event: content_block_delta%sdata: {\"type\":\"content_block_delta\",\"index\":%d,\"delta\":{\"type\":%q,%q:%s}}%s%s",
		m.eol, index, kind, messageDeltas[kind], quoted(text), m.eol, m.eol))
}

func (m *messages) stop(index int, out *[]byte) {
	if tail := m.close(strconv.Itoa(index)); tail != "" {
		*out = append(*out, m.delta(index, m.kinds[index], tail)...)
		m.added++
	}
	delete(m.kinds, index)
}

func (m *messages) flush(out *[]byte) {
	var open []int
	for i := range m.kinds {
		open = append(open, i)
	}
	sort.Ints(open)
	for _, i := range open {
		m.stop(i, out)
	}
}

func (m *messages) event(ev []byte, out *[]byte) {
	p := parseEvent(ev)
	if p.data == nil {
		*out = append(*out, ev...)
		return
	}
	m.eol = p.eol
	d := p.data
	top := members(d, 0)
	kind, _ := get(top, "type")
	name, _ := str(d, kind)
	index := -1
	if im, ok := get(top, "index"); ok {
		index, _ = number(d, im)
	}
	var edits []edit
	switch name {
	case "content_block_start":
		cb, ok := get(top, "content_block")
		if !ok || d[cb.start] != '{' {
			break
		}
		ms := members(d, cb.start)
		tm, _ := get(ms, "type")
		switch t, _ := str(d, tm); {
		case t == "text":
			m.kinds[index] = "text_delta"
			if text, ok := get(ms, "text"); ok {
				if s, ok := str(d, text); ok && s != "" {
					if out := m.open(strconv.Itoa(index)).feed(s); out != s {
						edits = append(edits, edit{text.start, text.end, quoted(out)})
					}
				}
			}
			m.open(strconv.Itoa(index))
		case documents[t]:
			m.kinds[index] = "input_json_delta"
			m.open(strconv.Itoa(index))
			snapshot(d, cb.start, m.v, m.r, &edits)
		case reasoning[t]:
		default:
			snapshot(d, cb.start, m.v, m.r, &edits)
		}
	case "content_block_delta":
		dm, ok := get(top, "delta")
		if !ok || d[dm.start] != '{' {
			break
		}
		ms := members(d, dm.start)
		tm, _ := get(ms, "type")
		t, _ := str(d, tm)
		field, restored := messageDeltas[t]
		switch {
		case restored && m.kinds[index] == t:
			if text, ok := get(ms, field); ok {
				if s, ok := str(d, text); ok {
					if out := m.open(strconv.Itoa(index)).feed(s); out != s {
						edits = append(edits, edit{text.start, text.end, quoted(out)})
					}
				}
			}
		case t == "citations_delta":
			snapshot(d, dm.start, m.v, m.r, &edits)
		}
	case "content_block_stop":
		m.stop(index, out)
	case "message_stop", "error":
		m.flush(out)
	case "message_start":
		snapshot(d, 0, m.v, m.r, &edits)
	}
	*out = append(*out, withData(ev, p, apply(d, edits))...)
}

// ---------------------------------------------------------------------------------------------------------------
// OpenAI: chat completions

type chat struct {
	state
	before, after []byte // the last chunk around its choices, to write a chunk of our own
}

func newChat(v values, r *report) *chat { return &chat{state: newState(v, r)} }

func (c *chat) clone() rewriter {
	return &chat{state: c.state.copy(), before: append([]byte(nil), c.before...), after: append([]byte(nil), c.after...)}
}

// chunk writes a chunk that carries the end of a text.
func (c *chat) chunk(key, tail string, out *[]byte) {
	parts := strings.Split(key, "/")
	var delta string
	switch parts[1] {
	case "tool":
		delta = fmt.Sprintf(`{"tool_calls":[{"index":%s,"function":{"arguments":%s}}]}`, parts[2], quoted(tail))
	case "function":
		delta = fmt.Sprintf(`{"function_call":{"arguments":%s}}`, quoted(tail))
	default:
		delta = fmt.Sprintf(`{%q:%s}`, parts[1], quoted(tail))
	}
	*out = append(*out, "data: "...)
	*out = append(*out, c.before...)
	*out = append(*out, fmt.Sprintf(`[{"index":%s,"delta":%s,"finish_reason":null}]`, parts[0], delta)...)
	*out = append(*out, c.after...)
	*out = append(*out, c.eol+c.eol...)
	c.added++
}

// finish ends the texts of a choice, or of all with choice "".
func (c *chat) finish(choice string, out *[]byte) {
	for _, key := range append([]string(nil), c.order...) {
		if choice != "" && !strings.HasPrefix(key, choice+"/") {
			continue
		}
		if tail := c.close(key); tail != "" {
			c.chunk(key, tail, out)
		}
	}
}

func (c *chat) flush(out *[]byte) { c.finish("", out) }

func (c *chat) event(ev []byte, out *[]byte) {
	p := parseEvent(ev)
	if p.data == nil {
		if bytes.Contains(ev, []byte("[DONE]")) {
			c.flush(out)
		}
		*out = append(*out, ev...)
		return
	}
	c.eol = p.eol
	d := p.data
	top := members(d, 0)
	choices, ok := get(top, "choices")
	if !ok || d[choices.start] != '[' {
		*out = append(*out, ev...)
		return
	}
	// The chunk around its choices, without its usage: what a chunk of our own is written with.
	var around []edit
	if u, ok := get(top, "usage"); ok {
		around = append(around, edit{u.start, u.end, "null"})
	}
	const mark = "\x00choices\x00"
	around = append(around, edit{choices.start, choices.end, mark})
	before, after, _ := bytes.Cut(apply(d, around), []byte(mark))
	c.before, c.after = before, after

	// The texts of this chunk. One that ends in this same chunk takes its end too.
	type piece struct {
		key        string
		m          member
		came, text string
	}
	var fed []*piece
	feed := func(key string, m member) {
		if s, ok := str(d, m); ok {
			fed = append(fed, &piece{key, m, s, c.open(key).feed(s)})
		}
	}
	for n, e := range elements(d, choices.start) {
		if d[e[0]] != '{' {
			continue
		}
		ms := members(d, e[0])
		choice := strconv.Itoa(n)
		if im, ok := get(ms, "index"); ok {
			if i, ok := number(d, im); ok {
				choice = strconv.Itoa(i)
			}
		}
		if dm, ok := get(ms, "delta"); ok && d[dm.start] == '{' {
			dms := members(d, dm.start)
			for _, field := range []string{"content", "refusal"} {
				if m, ok := get(dms, field); ok {
					feed(choice+"/"+field, m)
				}
			}
			if fc, ok := get(dms, "function_call"); ok && d[fc.start] == '{' {
				if m, ok := get(members(d, fc.start), "arguments"); ok {
					feed(choice+"/function", m)
				}
			}
			if tc, ok := get(dms, "tool_calls"); ok && d[tc.start] == '[' {
				for k, t := range elements(d, tc.start) {
					if d[t[0]] != '{' {
						continue
					}
					tms := members(d, t[0])
					call := strconv.Itoa(k)
					if im, ok := get(tms, "index"); ok {
						if i, ok := number(d, im); ok {
							call = strconv.Itoa(i)
						}
					}
					if fn, ok := get(tms, "function"); ok && d[fn.start] == '{' {
						if m, ok := get(members(d, fn.start), "arguments"); ok {
							feed(choice+"/tool/"+call, m)
						}
					}
				}
			}
		}
		if fr, ok := get(ms, "finish_reason"); ok && d[fr.start] == '"' {
			for i := len(fed) - 1; i >= 0; i-- {
				if strings.HasPrefix(fed[i].key, choice+"/") {
					fed[i].text += c.close(fed[i].key)
				}
			}
			c.finish(choice, out)
		}
	}
	var edits []edit
	for _, f := range fed {
		if f.text != f.came {
			edits = append(edits, edit{f.m.start, f.m.end, quoted(f.text)})
		}
	}
	*out = append(*out, withData(ev, p, apply(d, edits))...)
}

// ---------------------------------------------------------------------------------------------------------------
// OpenAI: responses

type responses struct {
	state
	last map[string][]byte // the last delta event of each open text, with a mark in place of its text
	seen int               // the last number written
}

func newResponses(v values, r *report) *responses {
	return &responses{state: newState(v, r), last: map[string][]byte{}}
}

func (x *responses) clone() rewriter {
	c := &responses{state: x.state.copy(), last: map[string][]byte{}, seen: x.seen}
	for k, v := range x.last {
		c.last[k] = append([]byte(nil), v...)
	}
	return c
}

const (
	deltaMark  = "\x00delta\x00"
	numberMark = "\x00number\x00"
)

// one writes the event that carries the end of a text, before number.
func (x *responses) one(key, tail string, number int, out *[]byte) {
	ev := bytes.Replace(x.last[key], []byte(deltaMark), []byte(quoted(tail)), 1)
	ev = bytes.Replace(ev, []byte(numberMark), []byte(strconv.Itoa(number)), 1)
	*out = append(*out, ev...)
	x.added++
}

func (x *responses) finish(key string, number int, out *[]byte) {
	if tail := x.close(key); tail != "" {
		x.one(key, tail, number+x.added, out)
		x.seen = number + x.added - 1
	}
	delete(x.last, key)
}

func (x *responses) flush(out *[]byte) {
	for _, key := range append([]string(nil), x.order...) {
		x.finish(key, x.seen+1-x.added, out)
	}
}

func (x *responses) event(ev []byte, out *[]byte) {
	p := parseEvent(ev)
	if p.data == nil {
		*out = append(*out, ev...)
		return
	}
	x.eol = p.eol
	d := p.data
	top := members(d, 0)
	tm, _ := get(top, "type")
	name, _ := str(d, tm)
	seq, hasSeq := get(top, "sequence_number")
	n := 0
	if hasSeq {
		n, hasSeq = number(d, seq)
	}
	id := func(key string) string {
		if m, ok := get(top, key); ok {
			return string(d[m.start:m.end])
		}
		return ""
	}
	key := strings.TrimSuffix(strings.TrimSuffix(name, ".delta"), ".done") + "|" + id("output_index") + "|" + id("content_index")
	var edits []edit
	switch {
	case strings.HasPrefix(name, "response.reasoning"):
	case strings.HasSuffix(name, ".delta"):
		dm, ok := get(top, "delta")
		if !ok {
			break
		}
		s, ok := str(d, dm)
		if !ok {
			break
		}
		if out := x.open(key).feed(s); out != s {
			edits = append(edits, edit{dm.start, dm.end, quoted(out)})
		}
		marks := []edit{{dm.start, dm.end, deltaMark}}
		if hasSeq {
			marks = append(marks, edit{seq.start, seq.end, numberMark})
		}
		x.last[key] = withData(ev, p, apply(d, marks))
	case strings.HasSuffix(name, ".done") && x.blocks[key] != nil:
		x.finish(key, n, out)
		snapshot(d, 0, x.v, x.r, &edits)
	default:
		switch name {
		case "response.completed", "response.incomplete", "response.failed", "error":
			for _, k := range append([]string(nil), x.order...) {
				x.finish(k, n, out)
			}
		}
		snapshot(d, 0, x.v, x.r, &edits)
	}
	if hasSeq {
		x.seen = n + x.added
		if x.added > 0 {
			edits = append(edits, edit{seq.start, seq.end, strconv.Itoa(n + x.added)})
		}
	}
	*out = append(*out, withData(ev, p, apply(d, edits))...)
}

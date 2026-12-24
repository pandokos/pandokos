package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// blk is one text of an answer as a client puts it together from the pieces of a stream.
type blk struct {
	key, kind, name string
	pieces          []string
}

func (b *blk) text() string { return strings.Join(b.pieces, "") }

// read is what a client reads of a stream: the texts by their pieces, the texts that the events repeat whole
// (the protocol responses says each of them in up to four places), and the numbers of the events.
type read struct {
	blocks  []*blk
	byKey   map[string]*blk
	places  map[string][]string
	numbers []int
	events  int
}

func (r *read) add(key, kind, piece, name string) {
	b := r.byKey[key]
	if b == nil {
		b = &blk{key: key, kind: kind, name: name}
		r.byKey[key] = b
		r.blocks = append(r.blocks, b)
	}
	if b.kind == "" {
		b.kind = kind
	}
	if b.name == "" {
		b.name = name
	}
	if piece != "" {
		b.pieces = append(b.pieces, piece)
	}
}

var eventEnd = regexp.MustCompile(`\r?\n\r?\n`)

type obj = map[string]any

func text(v any) string  { s, _ := v.(string); return s }
func index(v any) string { f, _ := v.(float64); return strconv.Itoa(int(f)) }

// readStream reads a stream as a client of its protocol does. It shares no code with the rewriters. An event
// that is not valid is an error: what the gateway writes must always be read.
func readStream(protocol string, body []byte) (*read, error) {
	r := &read{byKey: map[string]*blk{}, places: map[string][]string{}}
	for _, raw := range eventEnd.Split(string(body), -1) {
		var data []string
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSuffix(line, "\r")
			if strings.HasPrefix(line, "data:") {
				data = append(data, strings.TrimPrefix(line[len("data:"):], " "))
			}
		}
		d := strings.Join(data, "\n")
		if d == "" || d == "[DONE]" {
			continue
		}
		var e obj
		if err := json.Unmarshal([]byte(d), &e); err != nil {
			return nil, fmt.Errorf("an event is not JSON: %w", err)
		}
		r.events++
		switch protocol {
		case "messages":
			switch e["type"] {
			case "content_block_start":
				b, _ := e["content_block"].(obj)
				r.add(index(e["index"]), text(b["type"]), text(b["text"])+text(b["thinking"]), text(b["name"]))
			case "content_block_delta":
				d, _ := e["delta"].(obj)
				if d["type"] != "signature_delta" {
					for k, v := range d {
						if s, ok := v.(string); ok && k != "type" {
							r.add(index(e["index"]), "", s, "")
						}
					}
				}
			}
		case "chat":
			choices, _ := e["choices"].([]any)
			for _, c := range choices {
				c, _ := c.(obj)
				d, _ := c["delta"].(obj)
				at := index(c["index"])
				if s, ok := d["content"].(string); ok {
					r.add(at, "text", s, "")
				}
				if s, ok := d["refusal"].(string); ok && s != "" {
					r.add(at+".r", "text", s, "")
				}
				calls, _ := d["tool_calls"].([]any)
				for _, t := range calls {
					t, _ := t.(obj)
					f, _ := t["function"].(obj)
					r.add(at+"."+index(t["index"]), "tool_use", text(f["arguments"]), text(f["name"]))
				}
			}
		default:
			name := text(e["type"])
			if n, ok := e["sequence_number"].(float64); ok {
				r.numbers = append(r.numbers, int(n))
			}
			key := index(e["output_index"]) + "." + index(e["content_index"])
			if _, ok := e["summary_index"]; ok {
				key = index(e["output_index"]) + "." + index(e["summary_index"])
			}
			items := func(list []any, from int) {
				for i, item := range list {
					item, _ := item.(obj)
					at := strconv.Itoa(from + i)
					switch item["type"] {
					case "message":
						parts, _ := item["content"].([]any)
						for j, part := range parts {
							part, _ := part.(obj)
							r.places[at+"."+strconv.Itoa(j)] = append(r.places[at+"."+strconv.Itoa(j)], text(part["text"]))
						}
					case "function_call":
						r.places[at+".0"] = append(r.places[at+".0"], text(item["arguments"]))
					}
				}
			}
			switch name {
			case "response.output_text.delta":
				r.add(key, "text", text(e["delta"]), "")
			case "response.function_call_arguments.delta":
				r.add(key, "tool_use", text(e["delta"]), "")
			case "response.reasoning_summary_text.delta":
				r.add(key, "thinking", text(e["delta"]), "")
			case "response.output_item.added":
				if item, _ := e["item"].(obj); item["type"] == "function_call" {
					r.add(index(e["output_index"])+".0", "tool_use", "", text(item["name"]))
				}
			case "response.output_text.done":
				r.places[key] = append(r.places[key], text(e["text"]))
			case "response.function_call_arguments.done":
				r.places[key] = append(r.places[key], text(e["arguments"]))
			case "response.content_part.done":
				part, _ := e["part"].(obj)
				r.places[key] = append(r.places[key], text(part["text"]))
			case "response.output_item.done":
				at, _ := e["output_index"].(float64)
				items([]any{e["item"]}, int(at))
			case "response.completed", "response.incomplete":
				resp, _ := e["response"].(obj)
				out, _ := resp["output"].([]any)
				items(out, 0)
			}
		}
	}
	// A text with no piece and no name is none, as for the script that recorded the streams.
	kept := r.blocks[:0]
	for _, b := range r.blocks {
		if len(b.pieces) > 0 || b.name != "" {
			kept = append(kept, b)
		} else {
			delete(r.byKey, b.key)
		}
	}
	r.blocks = kept
	return r, nil
}

// The three ways in which a string is written in the JSON of an event.
const (
	styleRaw   = iota // the brackets and the letters as they are
	styleHTML         // < > & as \u003c \u003e \u0026, as Go and others write them
	styleASCII        // every character as \uXXXX
)

func encode(s string, style int) string {
	switch style {
	case styleHTML:
		b, _ := json.Marshal(s)
		return string(b)
	case styleASCII:
		var b strings.Builder
		b.WriteByte('"')
		for _, u := range utf16.Encode([]rune(s)) {
			fmt.Fprintf(&b, `\u%04x`, u)
		}
		b.WriteByte('"')
		return b.String()
	}
	return quoted(s)
}

// restyle writes every string of a JSON text in another way.
func restyle(raw []byte, style int) []byte {
	var out []byte
	for i := 0; i < len(raw); {
		if raw[i] != '"' {
			out = append(out, raw[i])
			i++
			continue
		}
		end := valueEnd(raw, i)
		var s string
		if json.Unmarshal(raw[i:end], &s) != nil {
			panic("a string of a recorded event cannot be read")
		}
		out = append(out, encode(s, style)...)
		i = end
	}
	return out
}

// restyleStream writes the data of every event of a stream in another way, and its ends of line.
func restyleStream(body []byte, style int, crlf bool) []byte {
	var out []byte
	var fr framing
	fr.split(body, func(ev []byte) {
		p := parseEvent(ev)
		if p.data != nil {
			ev = withData(ev, p, restyle(p.data, style))
		}
		if crlf {
			ev = bytes.ReplaceAll(bytes.ReplaceAll(ev, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
		}
		out = append(out, ev...)
	})
	return append(out, fr.buf...)
}

func newRewriter(protocol string, v values, r *report) rewriter {
	switch protocol {
	case "messages":
		return newMessages(v, r)
	case "chat":
		return newChat(v, r)
	}
	return newResponses(v, r)
}

func added(rw rewriter) int {
	switch x := rw.(type) {
	case *messages:
		return x.added
	case *chat:
		return x.added
	case *responses:
		return x.added
	}
	return 0
}

// restore runs a stream through the rewriter in the chunks given.
func restore(protocol string, v values, chunks ...[]byte) ([]byte, rewriter) {
	s := &stream{rw: newRewriter(protocol, v, &report{})}
	var out []byte
	for _, c := range chunks {
		out = append(out, s.filter(c)...)
	}
	return append(out, s.end()...), s.rw
}

// same compares what a client reads of the restored stream with the answer restored whole: every text and
// every argument, piece by piece joined; the reasoning as it came; every place that repeats a text.
func same(protocol string, in, out []byte, v values) error {
	before, err := readStream(protocol, in)
	if err != nil {
		return fmt.Errorf("the stream as recorded: %w", err)
	}
	after, err := readStream(protocol, out)
	if err != nil {
		return err
	}
	if len(after.blocks) != len(before.blocks) {
		return fmt.Errorf("%d texts, %d before", len(after.blocks), len(before.blocks))
	}
	for i, b := range before.blocks {
		a := after.blocks[i]
		want := b.text()
		if b.kind == "text" || b.kind == "tool_use" {
			want = whole(want, v, &report{})
		}
		if a.key != b.key || a.kind != b.kind || a.name != b.name {
			return fmt.Errorf("text %d is %s %s %q, was %s %s %q", i, a.key, a.kind, a.name, b.key, b.kind, b.name)
		}
		if got := a.text(); got != want {
			return fmt.Errorf("text %s (%s): the pieces give\n  %q\nthe whole answer gives\n  %q", b.key, b.kind, got, want)
		}
		if b.kind == "tool_use" && json.Valid([]byte(b.text())) && !json.Valid([]byte(a.text())) {
			return fmt.Errorf("arguments %s are no JSON any more", b.key)
		}
	}
	if len(after.places) != len(before.places) {
		return fmt.Errorf("%d repeated texts, %d before", len(after.places), len(before.places))
	}
	for key, list := range before.places {
		got := after.places[key]
		if len(got) != len(list) {
			return fmt.Errorf("text %s is repeated %d times, %d before", key, len(got), len(list))
		}
		for i, s := range list {
			if want := whole(s, v, &report{}); got[i] != want {
				return fmt.Errorf("text %s, place %d: %q, the whole answer gives %q", key, i, got[i], want)
			}
			if b := after.byKey[key]; b != nil && b.text() != got[i] {
				return fmt.Errorf("text %s, place %d differs from its pieces", key, i)
			}
		}
	}
	for i, n := range after.numbers {
		if i > 0 && n != after.numbers[i-1]+1 {
			return fmt.Errorf("event numbers %d then %d", after.numbers[i-1], n)
		}
	}
	return nil
}

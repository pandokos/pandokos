package wire

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Block is one text of an answer as a client puts it together from the pieces of a stream.
type Block struct {
	Key, Kind, Name string // Kind: "text", "tool_use", "thinking" or another type of a block
	pieces          []string
}

// Text is the pieces joined.
func (b *Block) Text() string { return strings.Join(b.pieces, "") }

// Read is what a client reads of a stream.
type Read struct {
	Blocks []*Block
	// Places are the texts that the events of the protocol responses repeat whole, by text.
	Places map[string][]string
	// Instructions are those the events of responses repeat.
	Instructions []string
	Numbers      []int
	// Members are the values of the member "pandokos", with the type or object of their event.
	Members []string
	Events  []map[string]any
	Done    bool // [DONE] was read
	byKey   map[string]*Block
}

func (r *Read) add(key, kind, piece, name string) {
	b := r.byKey[key]
	if b == nil {
		b = &Block{Key: key, Kind: kind, Name: name}
		r.byKey[key] = b
		r.Blocks = append(r.Blocks, b)
	}
	if b.Kind == "" {
		b.Kind = kind
	}
	if b.Name == "" {
		b.Name = name
	}
	if piece != "" {
		b.pieces = append(b.pieces, piece)
	}
}

// Block gives the text of a key, nil when there is none.
func (r *Read) Block(key string) *Block { return r.byKey[key] }

var eventEnd = regexp.MustCompile(`\r?\n\r?\n`)

// EventsOf cuts a stream into its events, each with the empty line that ends it.
func EventsOf(body []byte) (out [][]byte) {
	from := 0
	for _, at := range eventEnd.FindAllIndex(body, -1) {
		out, from = append(out, body[from:at[1]]), at[1]
	}
	if from < len(body) {
		out = append(out, body[from:])
	}
	return out
}

type obj = map[string]any

func str(v any) string { s, _ := v.(string); return s }
func num(v any) string { f, _ := v.(float64); return strconv.Itoa(int(f)) }

// ReadStream reads a stream as a client of its protocol does. An event that is not JSON is an error.
func ReadStream(protocol string, body []byte) (*Read, error) {
	r := &Read{byKey: map[string]*Block{}, Places: map[string][]string{}}
	for i, raw := range eventEnd.Split(string(body), -1) {
		var data []string
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSuffix(line, "\r")
			if strings.HasPrefix(line, "data:") {
				data = append(data, strings.TrimPrefix(line[len("data:"):], " "))
			}
		}
		d := strings.Join(data, "\n")
		if d == "" {
			continue
		}
		if d == "[DONE]" {
			r.Done = true
			continue
		}
		var e obj
		if err := json.Unmarshal([]byte(d), &e); err != nil {
			return nil, fmt.Errorf("event %d is not JSON", i)
		}
		r.Events = append(r.Events, e)
		if m, ok := e["pandokos"]; ok {
			b, _ := json.Marshal(m)
			r.Members = append(r.Members, str(e["type"])+str(e["object"])+" "+strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(b)))
		}
		switch protocol {
		case "messages":
			r.messages(e)
		case "chat":
			r.chat(e)
		default:
			r.responses(e)
		}
	}
	// A text with no piece and no name is none.
	kept := r.Blocks[:0]
	for _, b := range r.Blocks {
		if len(b.pieces) > 0 || b.Name != "" {
			kept = append(kept, b)
		} else {
			delete(r.byKey, b.Key)
		}
	}
	r.Blocks = kept
	return r, nil
}

func (r *Read) messages(e obj) {
	switch e["type"] {
	case "content_block_start":
		b, _ := e["content_block"].(obj)
		r.add(num(e["index"]), str(b["type"]), str(b["text"])+str(b["thinking"]), str(b["name"]))
	case "content_block_delta":
		d, _ := e["delta"].(obj)
		if d["type"] != "signature_delta" {
			for k, v := range d {
				if s, ok := v.(string); ok && k != "type" {
					r.add(num(e["index"]), "", s, "")
				}
			}
		}
	}
}

func (r *Read) chat(e obj) {
	choices, _ := e["choices"].([]any)
	for _, c := range choices {
		c, _ := c.(obj)
		d, _ := c["delta"].(obj)
		at := num(c["index"])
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
			r.add(at+"."+num(t["index"]), "tool_use", str(f["arguments"]), str(f["name"]))
		}
	}
}

func (r *Read) responses(e obj) {
	if n, ok := e["sequence_number"].(float64); ok {
		r.Numbers = append(r.Numbers, int(n))
	}
	key := num(e["output_index"]) + "." + num(e["content_index"])
	if _, ok := e["summary_index"]; ok {
		key = num(e["output_index"]) + "." + num(e["summary_index"])
	}
	place := func(key, s string) { r.Places[key] = append(r.Places[key], s) }
	items := func(list []any, from int) {
		for i, item := range list {
			item, _ := item.(obj)
			at := strconv.Itoa(from + i)
			switch item["type"] {
			case "message":
				parts, _ := item["content"].([]any)
				for j, part := range parts {
					part, _ := part.(obj)
					place(at+"."+strconv.Itoa(j), str(part["text"]))
				}
			case "function_call":
				place(at+".0", str(item["arguments"]))
			}
		}
	}
	if resp, ok := e["response"].(obj); ok {
		if s, ok := resp["instructions"].(string); ok {
			r.Instructions = append(r.Instructions, s)
		}
	}
	switch str(e["type"]) {
	case "response.output_text.delta":
		r.add(key, "text", str(e["delta"]), "")
	case "response.function_call_arguments.delta":
		r.add(key, "tool_use", str(e["delta"]), "")
	case "response.reasoning_summary_text.delta":
		r.add(key, "thinking", str(e["delta"]), "")
	case "response.output_item.added":
		if item, _ := e["item"].(obj); item["type"] == "function_call" {
			r.add(num(e["output_index"])+".0", "tool_use", "", str(item["name"]))
		}
	case "response.output_text.done":
		place(key, str(e["text"]))
	case "response.function_call_arguments.done":
		place(key, str(e["arguments"]))
	case "response.content_part.done":
		part, _ := e["part"].(obj)
		place(key, str(part["text"]))
	case "response.output_item.done":
		at, _ := e["output_index"].(float64)
		items([]any{e["item"]}, int(at))
	case "response.completed", "response.incomplete":
		resp, _ := e["response"].(obj)
		out, _ := resp["output"].([]any)
		items(out, 0)
	}
}

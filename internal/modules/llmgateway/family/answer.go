package family

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Putting the values back into an answer (design of sprint 16.4, "Whole answers" and "Streams"). An answer is
// read in place, so that only a string that holds a text is written again: every other byte stays as it came.
// The reasoning of a model is never changed.

var errAnswerNotJSON = errors.New("family: the answer is not JSON")

// JSONValue is one value of a JSON text, with where it is in it.
type JSONValue struct {
	Kind       byte // '{', '[', '"', or another for a number, true, false and null
	Start, End int
	Fields     []JSONField // of an object, in order
	Items      []JSONValue // of an array
}

// JSONField is a member of an object.
type JSONField struct {
	Name  string
	Value JSONValue
}

// ReadJSON reads a text that is one JSON value; false when it is not.
func ReadJSON(b []byte) (JSONValue, bool) {
	if !json.Valid(b) { // bounds the nesting too
		return JSONValue{}, false
	}
	r := jsonReader{b: b}
	return r.value(), true
}

// Get returns the member of that name of an object; of a member given twice the last one, as encoding/json does.
func (v JSONValue) Get(name string) (JSONValue, bool) {
	for i := len(v.Fields) - 1; i >= 0; i-- {
		if v.Fields[i].Name == name {
			return v.Fields[i].Value, true
		}
	}
	return JSONValue{}, false
}

// Str returns the string v is in b.
func (v JSONValue) Str(b []byte) (string, bool) {
	if v.Kind != '"' {
		return "", false
	}
	return decodeJSONString(b[v.Start:v.End]), true
}

// Field returns the string that the member of that name holds, "" when it holds none.
func (v JSONValue) Field(b []byte, name string) string {
	m, _ := v.Get(name)
	s, _ := m.Str(b)
	return s
}

// Index returns the number that the member of that name holds, otherwise when it holds none.
func (v JSONValue) Index(b []byte, name string, otherwise int) int {
	if m, ok := v.Get(name); ok {
		if n, err := strconv.Atoi(string(b[m.Start:m.End])); err == nil {
			return n
		}
	}
	return otherwise
}

func decodeJSONString(raw []byte) string {
	if bytes.IndexByte(raw, '\\') < 0 {
		return string(raw[1 : len(raw)-1])
	}
	var s string
	_ = json.Unmarshal(raw, &s) // cannot fail: the text is valid
	return s
}

// jsonReader reads a text that is known to be valid JSON, once.
type jsonReader struct {
	b  []byte
	at int
}

func (r *jsonReader) skip() {
	for r.at < len(r.b) {
		switch r.b[r.at] {
		case ' ', '\t', '\n', '\r', ',', ':':
			r.at++
		default:
			return
		}
	}
}

// pass moves over a string.
func (r *jsonReader) pass() {
	for r.at++; r.b[r.at] != '"'; r.at++ {
		if r.b[r.at] == '\\' {
			r.at++
		}
	}
	r.at++
}

func (r *jsonReader) value() JSONValue {
	r.skip()
	v := JSONValue{Kind: r.b[r.at], Start: r.at}
	switch v.Kind {
	case '{':
		r.at++
		for r.skip(); r.b[r.at] != '}'; r.skip() {
			start := r.at
			r.pass()
			name := decodeJSONString(r.b[start:r.at])
			v.Fields = append(v.Fields, JSONField{Name: name, Value: r.value()})
		}
		r.at++
	case '[':
		r.at++
		for r.skip(); r.b[r.at] != ']'; r.skip() {
			v.Items = append(v.Items, r.value())
		}
		r.at++
	case '"':
		r.pass()
	default:
		for r.at < len(r.b) && strings.IndexByte(",]} \t\r\n", r.b[r.at]) < 0 {
			r.at++
		}
	}
	v.End = r.at
	return v
}

// Edit replaces the bytes from Start to End of a text.
type Edit struct {
	Start, End int
	With       string
}

// ApplyEdits returns b with the edits made, which do not overlap; b itself when there is none.
func ApplyEdits(b []byte, edits []Edit) []byte {
	if len(edits) == 0 {
		return b
	}
	slices.SortFunc(edits, func(x, y Edit) int { return x.Start - y.Start })
	var out []byte
	at := 0
	for _, e := range edits {
		out = append(append(out, b[at:e.Start]...), e.With...)
		at = e.End
	}
	return append(out, b[at:]...)
}

// WholeText restores one text that is there whole. A restorer with a method Whole is given it at once: what is
// not held has not the bound of what is held.
func WholeText(r TextRestorer, text string) (string, error) {
	if w, ok := r.(interface{ Whole(string) string }); ok {
		return w.Whole(text), nil
	}
	out, err := r.Feed(text)
	if err != nil {
		return "", err
	}
	return out + r.End(), nil
}

// AnswerWalk finds the texts of a value of an answer and adds what restores them.
type AnswerWalk struct {
	NewText func(kind TextKind, echo bool) TextRestorer
	// Echoes says that the object of a response repeats members of the request: all but its output.
	Echoes bool
	body   []byte
	edits  []Edit
	err    error
}

// Restore returns the edits of body that restore every text of v. The arguments and the inputs of tools are
// documents. echo marks a value that repeats the request.
func (w *AnswerWalk) Restore(body []byte, v JSONValue, echo bool) ([]Edit, error) {
	w.body, w.edits, w.err = body, nil, nil
	w.walk(v, echo)
	return w.edits, w.err
}

func (w *AnswerWalk) walk(v JSONValue, echo bool) {
	switch v.Kind {
	case '"':
		w.text(v, Prose, echo)
	case '[':
		for _, item := range v.Items {
			w.walk(item, echo)
		}
	case '{':
		w.object(v, echo)
	}
}

func (w *AnswerWalk) object(v JSONValue, echo bool) {
	kind := v.Field(w.body, "type")
	if IsReasoningType(kind) {
		return
	}
	response := w.Echoes && v.Field(w.body, "object") == "response"
	for _, f := range v.Fields {
		of := echo || response && f.Name != "output"
		switch {
		case f.Name == "signature" || f.Name == "encrypted_content" || f.Name == "obfuscation" ||
			f.Name == "reasoning" || f.Name == "reasoning_content" || f.Name == "reasoning_details":
		case f.Name == "arguments" && f.Value.Kind == '"':
			w.text(f.Value, Document, of)
		case f.Name == "input" && f.Value.Kind == '{' && IsToolUseType(kind):
			w.document(f.Value, of)
		default:
			w.walk(f.Value, of)
		}
	}
}

// IsReasoningType reports whether a block, a part or an item of that type holds the reasoning of the model.
func IsReasoningType(kind string) bool {
	return kind == "thinking" || kind == "redacted_thinking" || kind == "reasoning"
}

// IsToolUseType reports whether a block of that type holds the input of a tool as an object.
func IsToolUseType(kind string) bool {
	return kind == "tool_use" || kind == "server_tool_use" || kind == "mcp_tool_use"
}

// inTokens are characters of which prose with a token holds one: its bracket, an escape, or the sign before the number
// of a token that lost its brackets.
const inTokens = `<\_`

func (w *AnswerWalk) text(v JSONValue, kind TextKind, echo bool) {
	raw := w.body[v.Start:v.End]
	in := inTokens
	if echo { // where a token without its brackets is the caller's own word
		in = `<\`
	}
	if w.err != nil || len(raw) == 2 || kind == Prose && !bytes.ContainsAny(raw, in) {
		return
	}
	s := decodeJSONString(raw)
	if kind == Prose && !strings.ContainsAny(s, in) {
		return
	}
	out, err := WholeText(w.NewText(kind, echo), s)
	if err != nil {
		w.err = err
	} else if out != s {
		w.edits = append(w.edits, Edit{v.Start, v.End, EncodeString(out)})
	}
}

// document restores an input written as an object, which stays one.
func (w *AnswerWalk) document(v JSONValue, echo bool) {
	if w.err != nil || len(v.Fields) == 0 {
		return
	}
	s := string(w.body[v.Start:v.End])
	out, err := WholeText(w.NewText(Document, echo), s)
	if err != nil {
		w.err = err
	} else if out != s {
		w.edits = append(w.edits, Edit{v.Start, v.End, out})
	}
}

// RestoreAnswer returns a whole answer with its texts restored, every other byte as it came. echoes says that
// the answer is a response object, which repeats members of the request.
func RestoreAnswer(body []byte, newText func(kind TextKind, echo bool) TextRestorer, echoes bool) ([]byte, error) {
	root, ok := ReadJSON(body)
	if !ok {
		return nil, errAnswerNotJSON
	}
	w := AnswerWalk{NewText: newText, Echoes: echoes}
	edits, err := w.Restore(body, root, false)
	if err != nil {
		return nil, err
	}
	return ApplyEdits(body, edits), nil
}

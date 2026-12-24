package family

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// AnswerTexts collects what the model wrote in an answer, as the provider sent it: the prose, the refusals and
// the arguments of the tools the caller runs. It names what it reads and reads nothing else: no reasoning, no
// image or audio, nothing of a tool server or of a tool the provider runs, no error.
type AnswerTexts struct {
	operation string
	framing   EventFraming
	lost      bool // an event passed the bound: nothing more is read
	room      int
	parts     []*answerPart
	byKey     map[string]*answerPart
	blocks    map[int]bool // of a Messages stream: the blocks whose pieces are read
	cut       bool
}

type answerPart struct{ strings.Builder }

const roleAssistant = "assistant"

// NewAnswerTexts collects at most limit bytes of the answer of one operation; framing cuts the events of a
// stream.
func NewAnswerTexts(operation string, limit int, framing EventFraming) *AnswerTexts {
	return &AnswerTexts{operation: operation, room: limit, byKey: map[string]*answerPart{}, blocks: map[int]bool{},
		framing: framing}
}

// Texts returns what was collected, and whether a part of it was left out for its size.
func (a *AnswerTexts) Texts() (texts []Text, cut bool) {
	for _, p := range a.parts {
		texts = append(texts, Text{Value: p.String(), Role: roleAssistant})
	}
	return texts, a.cut
}

// add appends a piece to the text key, "" for a text of its own.
func (a *AnswerTexts) add(key, piece string) {
	if piece == "" {
		return
	}
	if len(piece) > a.room {
		n := a.room
		for n > 0 && !utf8.RuneStart(piece[n]) {
			n--
		}
		piece, a.cut, a.room = piece[:n], true, n
		if n == 0 {
			a.room = 0
			return
		}
	}
	a.room -= len(piece)
	p := a.byKey[key]
	if p == nil {
		p = &answerPart{}
		a.parts = append(a.parts, p)
		if key != "" {
			a.byKey[key] = p
		}
	}
	_, _ = p.WriteString(piece)
}

// str adds the string that v is, when it is one.
func (a *AnswerTexts) str(b []byte, key string, v JSONValue) {
	if s, ok := v.Str(b); ok {
		a.add(key, s)
	}
}

// member adds the string of the member name of v.
func (a *AnswerTexts) member(b []byte, key string, v JSONValue, name string) {
	if m, ok := v.Get(name); ok {
		a.str(b, key, m)
	}
}

// Body reads a whole answer.
func (a *AnswerTexts) Body(b []byte) {
	root, ok := ReadJSON(b)
	if !ok {
		return
	}
	switch a.operation {
	case "chat.completions":
		choices, _ := root.Get("choices")
		for _, choice := range choices.Items {
			message, _ := choice.Get("message")
			a.chat(b, "", "", message)
		}
	case "responses":
		output, _ := root.Get("output")
		for _, item := range output.Items {
			switch item.Field(b, "type") {
			case "message":
				content, _ := item.Get("content")
				for _, part := range content.Items {
					switch part.Field(b, "type") {
					case "output_text":
						a.member(b, "", part, "text")
					case "refusal":
						a.member(b, "", part, "refusal")
					}
				}
			case "function_call":
				a.member(b, "", item, "arguments")
			case "custom_tool_call":
				a.member(b, "", item, "input")
			}
		}
	case "messages":
		content, _ := root.Get("content")
		for _, block := range content.Items {
			switch block.Field(b, "type") {
			case "text":
				a.member(b, "", block, "text")
			case "tool_use":
				if input, ok := block.Get("input"); ok {
					a.add("", string(b[input.Start:input.End]))
				}
			}
		}
	}
}

// chat reads a message of a chat completion, or a delta of one, whose pieces are joined under prefix.
func (a *AnswerTexts) chat(b []byte, prefix, index string, message JSONValue) {
	key := func(name string) string {
		if prefix == "" {
			return ""
		}
		return prefix + name
	}
	if content, ok := message.Get("content"); ok {
		if content.Kind == '[' {
			for _, part := range content.Items {
				if part.Field(b, "type") == "text" {
					a.member(b, key("content"), part, "text")
				}
			}
		} else {
			a.str(b, key("content"), content)
		}
	}
	a.member(b, key("refusal"), message, "refusal")
	if call, ok := message.Get("function_call"); ok {
		a.member(b, key("function"), call, "arguments")
	}
	calls, _ := message.Get("tool_calls")
	for i, call := range calls.Items {
		number := index + strconv.Itoa(call.Index(b, "index", i))
		if function, ok := call.Get("function"); ok {
			a.member(b, key("tool/"+number), function, "arguments")
		}
		if custom, ok := call.Get("custom"); ok {
			a.member(b, key("custom/"+number), custom, "input")
		}
	}
}

// Write takes the next bytes of a stream.
func (a *AnswerTexts) Write(p []byte) {
	if !a.lost && a.framing.Split(p, a.event) != nil {
		a.cut, a.lost = true, true
	}
}

func (a *AnswerTexts) event(raw []byte) {
	b := a.framing.Data(raw)
	root, ok := ReadJSON(b)
	if !ok {
		return
	}
	switch a.operation {
	case "chat.completions":
		choices, _ := root.Get("choices")
		for i, choice := range choices.Items {
			if delta, ok := choice.Get("delta"); ok {
				a.chat(b, strconv.Itoa(choice.Index(b, "index", i))+"/", "", delta)
			}
		}
	case "responses":
		switch name := root.Field(b, "type"); name {
		case "response.output_text.delta", "response.refusal.delta", "response.function_call_arguments.delta",
			"response.custom_tool_call_input.delta":
			a.member(b, strconv.Itoa(root.Index(b, "output_index", 0))+"/"+
				strconv.Itoa(root.Index(b, "content_index", 0))+"/"+name, root, "delta")
		}
	case "messages":
		index := root.Index(b, "index", 0)
		key := strconv.Itoa(index)
		switch root.Field(b, "type") {
		case "content_block_start":
			block, _ := root.Get("content_block")
			kind := block.Field(b, "type")
			a.blocks[index] = kind == "text" || kind == "tool_use"
			if kind == "text" {
				a.member(b, key, block, "text")
			}
		case "content_block_delta":
			if !a.blocks[index] {
				return
			}
			delta, _ := root.Get("delta")
			switch delta.Field(b, "type") {
			case "text_delta":
				a.member(b, key, delta, "text")
			case "input_json_delta":
				a.member(b, key, delta, "partial_json")
			}
		}
	}
}

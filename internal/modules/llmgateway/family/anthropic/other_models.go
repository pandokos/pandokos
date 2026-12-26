package anthropic

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// inlineToolsBeta starts the value of Anthropic-Beta under which a tool can be defined inside the conversation.
const inlineToolsBeta = "inline-tools-"

// definesToolsInline reports whether the caller switched that on, in any line and any entry of the header.
func definesToolsInline(h http.Header) bool {
	for _, line := range h.Values("Anthropic-Beta") {
		for v := range strings.SplitSeq(line, ",") {
			v = strings.TrimSpace(v)
			if len(v) >= len(inlineToolsBeta) && strings.EqualFold(v[:len(inlineToolsBeta)], inlineToolsBeta) {
				return true
			}
		}
	}
	return false
}

// otherModel refuses a body that names another model than "model": a member of OtherModelMembers, a tool of
// "tools" with a model and, when inline, a tool with a model defined inside the conversation or the system prompt.
// Every occurrence of a member is looked at, so a repeated one hides none, and null means "not set". A "model"
// elsewhere is content.
func otherModel(body []byte, members []family.Member, inline bool) error {
	for _, name := range OtherModelMembers {
		for _, m := range family.MembersNamed(members, name) {
			if !family.IsNull(body, m) {
				return family.OtherModel(name)
			}
		}
	}
	for _, m := range family.MembersNamed(members, memberTools) {
		for _, tool := range elements(body[m.Start:m.End]) {
			if namesModel(tool) {
				return family.OtherModel(ToolModel)
			}
		}
	}
	if inline && inlineNamesModel(body, members) {
		return family.OtherModel(InlineToolModel)
	}
	return nil
}

// inlineNamesModel reports whether the conversation or the system prompt defines a tool with a model.
func inlineNamesModel(body []byte, members []family.Member) bool {
	for _, name := range []string{memberMessages, memberSystem} {
		for _, m := range family.MembersNamed(members, name) {
			if (&toolSearch{b: body[m.Start:m.End]}).value(false) {
				return true
			}
		}
	}
	return false
}

// notBlocks are the members of a block or of a tool that hold content and never a block: the arguments of a
// call, the schema and the examples of a tool, and the tools that a tool server listed.
var notBlocks = []string{"input", "input_schema", "input_examples", "tools"}

// toolSearch looks for a tool with a model in a value that is known to be valid JSON, reading each byte once. It
// goes into every member but notBlocks, whatever the type of the block, so that a block it does not know hides
// none. A tool is what "tool" or "definition" holds, or an element of an array there.
type toolSearch struct {
	b  []byte
	at int
}

// value reads one value and reports whether it holds a tool with a model; tool says that the value is a tool.
// After a find the rest is not read.
func (s *toolSearch) value(tool bool) bool {
	s.space()
	switch s.b[s.at] {
	case '"':
		s.pass()
	case '[':
		s.at++
		for s.space(); s.b[s.at] != ']'; s.space() {
			if s.value(tool) {
				return true
			}
		}
		s.at++
	case '{':
		s.at++
		for s.space(); s.b[s.at] != '}'; s.space() {
			name := s.text()
			s.space()
			switch {
			case slices.Contains(notBlocks, name):
				s.skip()
			case tool && family.SameName(name, memberModel) && s.b[s.at] != 'n':
				return true
			case s.value(family.SameName(name, "tool") || family.SameName(name, "definition")):
				return true
			}
		}
		s.at++
	default: // a number or a word
		s.word()
	}
	return false
}

// skip passes over one value.
func (s *toolSearch) skip() {
	for depth := 0; ; {
		s.space()
		switch s.b[s.at] {
		case '"':
			s.pass()
		case '{', '[':
			depth++
			s.at++
		case '}', ']':
			depth--
			s.at++
		default:
			s.word()
		}
		if depth == 0 {
			return
		}
	}
}

// space passes over white space and the signs between values.
func (s *toolSearch) space() {
	for s.at < len(s.b) {
		switch s.b[s.at] {
		case ' ', '\t', '\n', '\r', ',', ':':
			s.at++
		default:
			return
		}
	}
}

func (s *toolSearch) word() {
	for s.at < len(s.b) {
		switch s.b[s.at] {
		case ' ', '\t', '\n', '\r', ',', ':', ']', '}':
			return
		}
		s.at++
	}
}

// pass goes over a string and reports whether it has an escape.
func (s *toolSearch) pass() (escaped bool) {
	for s.at++; s.b[s.at] != '"'; s.at++ {
		if s.b[s.at] == '\\' {
			escaped = true
			s.at++
		}
	}
	s.at++
	return escaped
}

// text reads the name of a member.
func (s *toolSearch) text() string {
	start := s.at
	if !s.pass() {
		return string(s.b[start+1 : s.at-1])
	}
	var name string
	_ = json.Unmarshal(s.b[start:s.at], &name) // cannot fail: the value is valid JSON
	return name
}

// namesModel reports whether v is an object with a member "model" that is not null.
func namesModel(v []byte) bool {
	for _, model := range valuesNamed(v, memberModel) {
		if string(model) != "null" {
			return true
		}
	}
	return false
}

// valuesNamed returns the values of the members of the object v with the name; nil when v is not an object,
// which the provider refuses and which can name nothing.
func valuesNamed(v []byte, name string) [][]byte {
	members, _, err := family.ScanObject(v)
	if err != nil {
		return nil
	}
	var out [][]byte
	for _, m := range family.MembersNamed(members, name) {
		out = append(out, v[m.Start:m.End])
	}
	return out
}

// elements returns the elements of the array v; nil when v is not an array.
func elements(v []byte) [][]byte {
	ranges, err := family.ScanArray(v)
	if err != nil {
		return nil
	}
	out := make([][]byte, len(ranges))
	for i, r := range ranges {
		out[i] = v[r.Start:r.End]
	}
	return out
}

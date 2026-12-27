package anthropic

import (
	"net/http"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
)

// inlineToolsBetas start the values of Anthropic-Beta under which a tool can be defined inside the conversation: in a
// block of its own, or among the changes of tools that a compaction block holds.
var inlineToolsBetas = []string{"inline-tools-", "compact-"}

// definesToolsInline reports whether the caller switched one on, in any line and any entry of the header.
func definesToolsInline(h http.Header) bool {
	for _, line := range h.Values("Anthropic-Beta") {
		for v := range strings.SplitSeq(line, ",") {
			v = strings.TrimSpace(v)
			if slices.ContainsFunc(inlineToolsBetas, func(beta string) bool {
				return len(v) >= len(beta) && strings.EqualFold(v[:len(beta)], beta)
			}) {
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
	if name := family.RouterModelMember(body, members); name != "" {
		return family.OtherModel(name)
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
			if definesToolWithModel(family.NewCursor(body[m.Start:m.End]), false) {
				return true
			}
		}
	}
	return false
}

// notBlocks are the members of a block or of a tool that hold content and never a block: the arguments of a
// call, the schema and the examples of a tool, and the tools that a tool server listed.
var notBlocks = []string{"input", "input_schema", "input_examples", "tools"}

// definesToolWithModel reads one value and reports whether it holds a tool with a model; tool says that the value is
// a tool. It goes into every member but notBlocks, whatever the type of the block, so that a block it does not know
// hides none. A tool is what "tool" or "definition" holds, or an element of an array there. After a find the rest is
// not read.
func definesToolWithModel(c *family.Cursor, tool bool) bool {
	switch c.Next() {
	case '[':
		c.Step()
		for c.Next() != ']' {
			if definesToolWithModel(c, tool) {
				return true
			}
		}
		c.Step()
	case '{':
		c.Step()
		for c.Next() != '}' {
			name := c.Text()
			switch {
			case slices.Contains(notBlocks, name):
				c.Skip()
			case tool && family.SameName(name, memberModel) && c.Next() != 'n':
				return true
			case definesToolWithModel(c, family.SameName(name, "tool") || family.SameName(name, "definition")):
				return true
			}
		}
		c.Step()
	default:
		c.Skip()
	}
	return false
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

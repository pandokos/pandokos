package anthropic

import (
	"net/http"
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
// "tools" with a model and, when inline, a tool with a model defined inside the conversation. Every occurrence
// of a member is looked at, so a repeated one hides none, and null means "not set". Nothing deeper than these
// places is looked at: a "model" elsewhere is content.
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

// inlineNamesModel reports whether a block of a message, or a change of tools that a block holds, carries the
// definition of a tool with a model.
func inlineNamesModel(body []byte, members []family.Member) bool {
	for _, m := range family.MembersNamed(members, "messages") {
		for _, message := range elements(body[m.Start:m.End]) {
			for _, content := range valuesNamed(message, "content") {
				for _, block := range elements(content) {
					places := [][]byte{block}
					for _, changes := range valuesNamed(block, "tool_changes") {
						places = append(places, elements(changes)...)
					}
					for _, p := range places {
						for _, tool := range valuesNamed(p, "tool") {
							for _, definition := range valuesNamed(tool, "definition") {
								if namesModel(definition) {
									return true
								}
							}
						}
					}
				}
			}
		}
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

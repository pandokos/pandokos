package anthropic_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
)

// set reads the object v a second, slow way and returns the values, other than null, of the members whose
// name is name when case is ignored. Of members written twice with the same letters it sees the last one.
func set(v []byte, name string) []json.RawMessage {
	var members map[string]json.RawMessage
	if json.Unmarshal(v, &members) != nil {
		return nil
	}
	var out []json.RawMessage
	for k, value := range members {
		if sameIgnoringCase(k, name) && string(bytes.TrimSpace(value)) != "null" {
			out = append(out, value)
		}
	}
	return out
}

// entries are the elements of v when it is an array.
func entries(v []byte) []json.RawMessage {
	var out []json.RawMessage
	if json.Unmarshal(v, &out) != nil {
		return nil
	}
	return out
}

// setAt returns the values, other than null, that the object v holds at the path, case ignored, read the slow way.
func setAt(v []byte, path string) []json.RawMessage {
	name, below, nested := strings.Cut(path, ".")
	name, list := strings.CutSuffix(name, "[]")
	found := set(v, name)
	if !nested {
		return found
	}
	var out []json.RawMessage
	for _, inner := range found {
		objects := []json.RawMessage{inner}
		if list {
			objects = entries(inner)
		}
		for _, object := range objects {
			out = append(out, setAt(object, below)...)
		}
	}
	return out
}

// checkOtherModels is the invariant of an accepted body: no listed place holds a value other than null. With
// inline, the tools defined inside the conversation or the system prompt are places too.
func checkOtherModels(t *testing.T, in []byte, inline bool) {
	t.Helper()
	for _, name := range anthropic.OtherModelMembers {
		if len(setAt(in, name)) != 0 {
			t.Fatalf("accepted with %q: %q", name, in)
		}
	}
	for _, tools := range set(in, "tools") {
		for _, tool := range entries(tools) {
			if len(set(tool, "model")) != 0 {
				t.Fatalf("accepted with a tool that names a model: %q", in)
			}
		}
	}
	if !inline {
		return
	}
	for _, name := range []string{"messages", "system"} {
		for _, v := range set(in, name) {
			var value any
			if json.Unmarshal(v, &value) != nil {
				t.Fatalf("accepted with a value that is not JSON: %q", in)
			}
			if definesToolWithModel(value, false) {
				t.Fatalf("accepted with a tool of the conversation that names a model: %q", in)
			}
		}
	}
}

// definesToolWithModel is the slow reading of a decoded value; tool says that the value is a tool.
func definesToolWithModel(v any, tool bool) bool {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			if definesToolWithModel(e, tool) {
				return true
			}
		}
	case map[string]any:
		for name, member := range v {
			switch name {
			case "input", "input_schema", "input_examples", "tools":
				continue
			}
			if tool && sameIgnoringCase(name, "model") && member != nil {
				return true
			}
			if definesToolWithModel(member, sameIgnoringCase(name, "tool") || sameIgnoringCase(name, "definition")) {
				return true
			}
		}
	}
	return false
}

// checkInline runs the invariant on a body read with tools defined inside the conversation switched on.
func checkInline(t *testing.T, operation string, in []byte) {
	t.Helper()
	a := anthropic.Adapter()
	if _, err := a.ParseRequest(opNamed(t, a, operation), in, http.Header{"Anthropic-Beta": {"inline-tools-2026-09-15"}}); err == nil {
		checkOtherModels(t, in, true)
	}
}

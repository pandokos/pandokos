package openai

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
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
		if !list {
			return found
		}
		var out []json.RawMessage
		for _, inner := range found {
			out = append(out, entries(inner)...)
		}
		return out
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

// checkOtherModels is the invariant of an accepted body: no listed place holds a value other than null, and no tool
// that the provider or a router runs has a model; an image tool may have the one that makes the images.
func checkOtherModels(t *testing.T, operation string, in []byte) {
	t.Helper()
	for _, path := range OtherModelMembers {
		if len(setAt(in, path)) != 0 {
			t.Fatalf("accepted with %q: %s", path, in)
		}
	}
	for _, place := range ToolPlaces {
		if operation == OperationResponses || !strings.HasPrefix(place, "input") {
			checkTools(t, setAt(in, place))
		}
	}
}

func checkTools(t *testing.T, tools []json.RawMessage) {
	t.Helper()
	for _, tool := range tools {
		ran, images := false, true
		for _, v := range set(tool, "type") {
			var name string
			if json.Unmarshal(v, &name) != nil || name == "function" || name == "custom" {
				continue
			}
			ran = true
			images = images && (name == "image_generation" || name == "openrouter:image_generation")
		}
		if !ran {
			continue
		}
		if len(setAt(tool, "svg.model")) != 0 {
			t.Fatalf("accepted with a tool that names the model of an SVG: %s", tool)
		}
		if !images {
			for _, path := range []string{"model", "parameters.model", "parameters.analysis_models"} {
				if len(setAt(tool, path)) != 0 {
					t.Fatalf("accepted with a tool that names a model: %s", tool)
				}
			}
		}
		for _, path := range []string{"tools[]", "parameters.tools[]"} {
			checkTools(t, setAt(tool, path))
		}
	}
}

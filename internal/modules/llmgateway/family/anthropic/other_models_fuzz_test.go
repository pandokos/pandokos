package anthropic_test

import (
	"bytes"
	"encoding/json"
	"net/http"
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

// checkOtherModels is the invariant of an accepted body: no listed place holds a value other than null. With
// inline, the tools defined inside the conversation are places too.
func checkOtherModels(t *testing.T, in []byte, inline bool) {
	t.Helper()
	for _, name := range anthropic.OtherModelMembers {
		if len(set(in, name)) != 0 {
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
	for _, messages := range set(in, "messages") {
		for _, message := range entries(messages) {
			for _, content := range set(message, "content") {
				for _, block := range entries(content) {
					places := []json.RawMessage{block}
					for _, changes := range set(block, "tool_changes") {
						places = append(places, entries(changes)...)
					}
					for _, p := range places {
						for _, tool := range set(p, "tool") {
							for _, definition := range set(tool, "definition") {
								if len(set(definition, "model")) != 0 {
									t.Fatalf("accepted with a tool of the conversation that names a model: %q", in)
								}
							}
						}
					}
				}
			}
		}
	}
}

// checkInline runs the invariant on a body read with tools defined inside the conversation switched on.
func checkInline(t *testing.T, operation string, in []byte) {
	t.Helper()
	a := anthropic.Adapter()
	if _, err := a.ParseRequest(opNamed(t, a, operation), in, http.Header{"Anthropic-Beta": {"inline-tools-2026-09-15"}}); err == nil {
		checkOtherModels(t, in, true)
	}
}

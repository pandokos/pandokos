package pseudonymization_test

// The marked parts of a body as programs write them: what is marked is replaced, or the call is refused.

import (
	"encoding/json"
	"net/http"
	"testing"
)

const markerHeader = "X-Pandokos-Marker"

// marking puts the markers of a code around a text.
func marking(code, text string) string {
	return "<<pandokos:" + code + ":protect>>" + text + "<<pandokos:" + code + ":end>>"
}

// The markers inside what a tool is given or gave, in each place of the three operations. Written with their
// characters they are honoured; written with the escapes that the encoder of Go makes, the call is refused and
// nothing is sent.
func TestGatewayMarkersInTools(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, obj{"kinds": []string{"email"}, "scope_required": false, "analyse": "marked"})
	g.ai.emails(address(1), address(2))
	const code = "k7f3q9"
	first, second := address(1), address(2)
	marked := obj{"to": marking(code, second)}
	text := "Riassumi: " + marking(code, first)
	escaped := func(t *testing.T, v any) string {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	turns := func(more ...obj) []obj { return append(userTurn(text), more...) }

	for name, c := range map[string]struct {
		path string
		body func(document func(any) string) obj
	}{
		"the arguments of a chat tool": {chatPath, func(document func(any) string) obj {
			return obj{"model": chatModel, "messages": turns(obj{"role": "assistant", "tool_calls": []obj{
				{"id": "c1", "type": "function", "function": obj{"name": "f", "arguments": document(marked)}}}})}
		}},
		"the arguments of a function call": {respPath, func(document func(any) string) obj {
			return obj{"model": chatModel, "input": turns(obj{"type": "function_call", "call_id": "c1", "name": "f", "arguments": document(marked)})}
		}},
		"the input of a tool": {msgPath, func(document func(any) string) obj {
			return obj{"model": claudeModel, "max_tokens": 9, "messages": turns(obj{"role": "assistant", "content": []obj{
				{"type": "tool_use", "id": "t1", "name": "f", "input": json.RawMessage(document(marked))}}})}
		}},
		"the result of a tool": {msgPath, func(document func(any) string) obj {
			return obj{"model": claudeModel, "max_tokens": 9, "messages": turns(obj{"role": "user", "content": []obj{
				{"type": "tool_result", "tool_use_id": "t1", "content": document(marked)}}})}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			g.served(t, "with their characters", g.call(t, a, c.path, c.body(jsonOf), markerHeader, code), first, second)
			before := g.up.count()
			body := escaped(t, c.body(func(v any) string { return escaped(t, v) }))
			r := g.call(t, a, c.path, body, markerHeader, code)
			g.refusedCall(t, "with escapes", r, before, http.StatusUnprocessableEntity, "content_not_protectable")
			g.leftInClear(t, first, second)
		})
	}
}

// A marker in a part of the body that is never changed refuses the call; the same part without one is forwarded.
func TestGatewayMarkersWhereNoneIsRead(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, obj{"kinds": []string{"email"}, "scope_required": false, "analyse": "marked"})
	g.ai.emails(address(1), address(2))
	const code = "k7f3q9"
	word := "Zanzibar"
	turn := userTurn("Riassumi: " + marking(code, address(1)))[0]
	for name, c := range map[string]struct {
		path string
		body func(value string) obj
	}{
		"the summary of a reasoning": {respPath, func(v string) obj {
			return obj{"model": chatModel, "input": []obj{turn, {"type": "reasoning", "id": "r1", "summary": []obj{{"type": "summary_text", "text": v}}}}}
		}},
		"a thinking block without a signature": {msgPath, func(v string) obj {
			return obj{"model": claudeModel, "max_tokens": 9, "messages": []obj{turn,
				{"role": "assistant", "content": []obj{{"type": "thinking", "thinking": v, "signature": ""}}}}}
		}},
		"the name of a participant": {chatPath, func(v string) obj {
			return obj{"model": chatModel, "messages": []obj{turn, {"role": "user", "name": v, "content": "ciao"}}}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			headers := []string{markerHeader, code, scopeHeader, "marked-places"}
			g.served(t, "without a marker", g.call(t, a, c.path, c.body(word), headers...), address(1))
			before := g.up.count()
			r := g.call(t, a, c.path, c.body(marking(code, word)), headers...)
			g.refusedCall(t, "with a marker", r, before, http.StatusUnprocessableEntity, "content_not_protectable")
		})
	}
}

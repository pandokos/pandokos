package pseudonymization_test

// A model that writes the name words of a person in one pair of brackets without the person, through the gateway.

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/wire"
)

var nameToken = regexp.MustCompile(`<((?:NAME|SURNAME)_[0-9]+)>`)

// wholeOf is a whole answer of a protocol with a text and a call of a tool.
func wholeOf(protocol, text, args string) obj {
	switch protocol {
	case "messages":
		return obj{"id": "msg_1", "type": "message", "role": "assistant", "model": "m", "stop_reason": "tool_use",
			"content": []obj{{"type": "text", "text": text}, {"type": "tool_use", "id": "t1", "name": "f", "input": obj{"a": args}}},
			"usage":   obj{"input_tokens": 3, "output_tokens": 3}}
	case "chat":
		return obj{"id": "chatcmpl-1", "object": "chat.completion", "created": 1, "model": "m",
			"choices": []obj{{"index": 0, "finish_reason": "tool_calls", "message": obj{"role": "assistant", "content": text,
				"tool_calls": []obj{{"id": "c1", "type": "function", "function": obj{"name": "f", "arguments": jsonOf(obj{"a": args})}}}}}},
			"usage": obj{"prompt_tokens": 3, "completion_tokens": 3, "total_tokens": 6}}
	}
	return obj{"id": "resp_1", "object": "response", "created_at": 1, "status": "completed", "model": "m",
		"output": []obj{{"type": "message", "id": "msg_1", "role": "assistant", "status": "completed",
			"content": []obj{{"type": "output_text", "text": text, "annotations": []any{}}}},
			{"type": "function_call", "id": "fc_1", "call_id": "c1", "name": "f", "arguments": jsonOf(obj{"a": args})}},
		"usage": obj{"input_tokens": 3, "output_tokens": 3, "total_tokens": 6}}
}

func TestGatewayJoinedNameWords(t *testing.T) {
	t.Parallel()
	g := newGateway(t)
	a := g.bound(t, withNames())
	g.ai.people("Zelmira Quantobelli")

	routes := []struct{ protocol, path string }{{"chat", chatPath}, {"responses", respPath}, {"messages", msgPath}}
	var joined, unknown string
	for _, route := range routes {
		for _, stream := range []bool{false, true} {
			what := route.protocol
			if stream {
				what += " stream"
			}
			g.up.answer(func(w http.ResponseWriter, _ *http.Request, body []byte) bool {
				words := nameToken.FindAllStringSubmatch(string(body), -1)
				if len(words) < 2 {
					return false
				}
				joined = "<" + words[0][1] + " " + words[1][1] + ">"
				unknown = "<" + words[0][1] + " SURNAME_999>"
				text := "x " + joined + " y " + unknown + " z"
				args := joined + " e " + unknown
				if !stream {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, jsonOf(wholeOf(route.protocol, text, args)))
					return true
				}
				sc := wire.Script{Specs: []wire.Spec{{}, {Tool: true}}, Closed: true}
				for i, s := range []string{text, jsonOf(obj{"a": args})} {
					for _, p := range pieces(s) {
						sc.Steps = append(sc.Steps, wire.Step{Text: i, Piece: p})
					}
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write(wire.Build(route.protocol, sc))
				return true
			})
			r := g.call(t, a, route.path, bodyFor(route.path, "Zelmira Quantobelli attende", stream), scopeHeader, "joined")
			g.served(t, what, r, "Zelmira", "Quantobelli")

			const full = "Zelmira Quantobelli"
			wantText, wantArgs := "x "+full+" y "+unknown+" z", jsonOf(obj{"a": full + " e " + unknown})
			if !stream {
				var said []string
				if route.protocol == "messages" {
					said = []string{jsonOf(wantText), jsonOf(obj{"a": full + " e " + unknown})}
				} else {
					said = []string{jsonOf(wantText), jsonOf(wantArgs)}
				}
				for i, s := range said {
					if !strings.Contains(r.body, s) {
						t.Errorf("%s: text %d is not restored", what, i)
					}
				}
				if got := r.header.Get("X-Pandokos-Tokens-Not-Restored"); got != unknown {
					t.Errorf("%s: the tokens reported take %d bytes, want %d", what, len(got), len(unknown))
				}
				continue
			}
			read, err := wire.ReadStream(route.protocol, []byte(r.body))
			if err != nil {
				t.Fatalf("%s: the stream is not read: %v", what, err)
			}
			var got []string
			for _, b := range read.Blocks {
				got = append(got, b.Text())
			}
			if len(got) != 2 || got[0] != wantText || got[1] != wantArgs {
				t.Errorf("%s: %d texts, not the two restored", what, len(got))
			}
			if !strings.Contains(r.body, `"tokens_not_restored":[`+jsonOf(unknown)+`]`) {
				t.Errorf("%s: the token that was left is not reported", what)
			}
		}
	}

	// What a caller typed. In a text that the direct API is told is protected, a token of known words is kept and
	// one with an unknown word is a text like any other; the gateway is told so of no text, so there both are.
	var out protectOut
	g.must(t, "/protect", obj{"scope": "joined", "texts": []obj{{"text": joined + " e " + unknown, "protected": true}}}, &out)
	if len(out.Texts) != 1 || !strings.HasPrefix(out.Texts[0], joined+" e <TEXT_") {
		t.Error("the direct API does not keep the known token alone")
	}
	g.up.answer(nil)
	typed := "vedi " + joined + " e " + unknown
	r := g.call(t, a, chatPath, bodyFor(chatPath, typed, false), scopeHeader, "joined")
	g.served(t, "a typed one", r)
	if sent := g.up.last(t).body; strings.Contains(sent, joined) || strings.Contains(sent, unknown) || !strings.Contains(sent, "<TEXT_") {
		t.Error("what a caller typed is sent as typed")
	}
	if textOf(chatPath, r) != typed {
		t.Error("the answer is not the typed text")
	}
}

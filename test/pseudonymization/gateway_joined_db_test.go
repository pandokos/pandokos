package pseudonymization_test

// A model that writes the name words of a person in one pair of brackets without the person, through the gateway.

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/otlptest"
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
	collector := otlptest.New(t)
	g := newGateway(t, "PANDOKOS_TELEMETRY_OTLP_ENDPOINT="+collector.URL().String(), "PANDOKOS_TELEMETRY_METRICS_OTLP=true",
		"PANDOKOS_TELEMETRY_METRICS_EXPORT_INTERVAL=5s", "PANDOKOS_TELEMETRY_OTLP_TIMEOUT=2s")
	a := g.bound(t, withNames())
	g.ai.people("Zelmira Quantobelli")

	routes := []struct{ protocol, path string }{{"chat", chatPath}, {"responses", respPath}, {"messages", msgPath}}
	// What a model writes near a token is its own text: here a word that nothing but the answer holds.
	const planted = "Vattelapesca"
	const altered = "<nome 5 " + planted + ">"
	var joined, unknown, mixed string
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
				mixed = "<" + words[0][1] + " PHONE_2>"
				text := "x " + joined + " y " + unknown + " z " + altered + " " + mixed
				args := joined + " e " + unknown + " e " + altered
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
			wantText := "x " + full + " y " + unknown + " z " + altered + " " + mixed
			wantArgs := jsonOf(obj{"a": full + " e " + unknown + " e " + altered})
			left := []string{unknown, altered, mixed}
			if !stream {
				said := []string{jsonOf(wantText), jsonOf(wantArgs)}
				if route.protocol == "messages" { // the arguments are an object, not a string
					said[1] = wantArgs
				}
				for i, s := range said {
					if !strings.Contains(r.body, s) {
						t.Errorf("%s: text %d is not restored", what, i)
					}
				}
				if got := r.header.Get("X-Pandokos-Tokens-Not-Restored"); got != strings.Join(left, ", ") {
					t.Errorf("%s: the tokens reported take %d bytes, want %d", what, len(got), len(strings.Join(left, ", ")))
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
			if !strings.Contains(r.body, `"tokens_not_restored":`+jsonOf(left)) {
				t.Errorf("%s: the token that was left is not reported", what)
			}
		}
	}

	// The six answers were counted, and the text near the token went to the caller and nowhere else.
	for i, u := range g.records(t, a, 6) {
		if number(u.NotRestored) != 3 {
			t.Errorf("record %d counts %d tokens left, want 3", i, number(u.NotRestored))
		}
	}
	for i, row := range g.auditRows(t) {
		if strings.Contains(row, planted) {
			t.Errorf("audit row %d holds the text near a token", i)
		}
	}
	if n := g.count(t, `SELECT count(*)::int FROM pandokos.usage_record u WHERE position($1 in to_jsonb(u)::text) > 0`, planted); n != 0 {
		t.Errorf("%d usage records hold the text near a token", n)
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

	g.proc.Stop(t) // the spans and the metrics are all sent when the process has ended
	if strings.Contains(g.proc.Stdout.String(), planted) || strings.Contains(g.proc.Stderr.String(), planted) {
		t.Error("the log holds the text near a token")
	}
	spans, metrics := collector.Spans(), collector.Metrics()
	if len(spans) == 0 || len(metrics) == 0 {
		t.Fatalf("%d spans and %d metrics arrived", len(spans), len(metrics))
	}
	for i, span := range spans {
		if strings.Contains(span.String(), planted) {
			t.Errorf("span %d holds the text near a token", i)
		}
	}
	for i, m := range metrics {
		if strings.Contains(m.String(), planted) {
			t.Errorf("metrics %d hold the text near a token", i)
		}
	}
}

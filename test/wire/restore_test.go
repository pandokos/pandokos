package wire_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/test/wire"
	"github.com/pandokos/pandokos/test/wire/families"
)

// TestWholeAnswers: of a whole answer every text is restored and every other byte kept; the reasoning stays.
func TestWholeAnswers(t *testing.T) {
	for _, c := range []struct{ protocol, body, want string }{
		{"messages",
			`{"id":"msg_1", "content":[{"type":"thinking","thinking":"<NAME_1>","signature":"<NAME_1>"},` +
				`{"type":"text","text":"hi \u003cNAME_1>"},{"type":"tool_use","name":"f","input":{ "a" : "<NAME_1>"}}], "usage":{"input_tokens":1}}`,
			`{"id":"msg_1", "content":[{"type":"thinking","thinking":"<NAME_1>","signature":"<NAME_1>"},` +
				`{"type":"text","text":"hi Ada"},{"type":"tool_use","name":"f","input":{ "a" : "Ada"}}], "usage":{"input_tokens":1}}`},
		{"chat",
			`{"choices":[{"message":{"content":"hi <NAME_1>","reasoning_content":"<NAME_1>",` +
				`"tool_calls":[{"function":{"name":"f","arguments":"{\"a\":\"<NAME_1>\"}"}}]}}]}`,
			`{"choices":[{"message":{"content":"hi Ada","reasoning_content":"<NAME_1>",` +
				`"tool_calls":[{"function":{"name":"f","arguments":"{\"a\":\"Ada\"}"}}]}}]}`},
		{"responses",
			`{"object":"response","instructions":"to <NAME_1>","output":[{"type":"reasoning","summary":[{"text":"<NAME_1>"}]},` +
				`{"type":"message","content":[{"type":"output_text","text":"hi <NAME_1>"}]}]}`,
			`{"object":"response","instructions":"to Ada","output":[{"type":"reasoning","summary":[{"text":"<NAME_1>"}]},` +
				`{"type":"message","content":[{"type":"output_text","text":"hi Ada"}]}]}`},
	} {
		o := operations[c.protocol]
		op := families.Operation(t, o.adapter, o.operation)
		texts := &families.Restorers{Values: values}
		got, err := o.adapter.RestoreBody(op, []byte(c.body), texts.New)
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %d bytes, %d wanted, %v", c.protocol, len(got), len(c.want), err)
		}
		echoes := 0
		for _, a := range texts.Asked {
			if a.Echo {
				echoes++
			}
		}
		if want := strings.Count(c.body, "instructions"); echoes != want {
			t.Errorf("%s: %d echoes, %d wanted", c.protocol, echoes, want)
		}
		if _, err := o.adapter.RestoreBody(op, []byte(c.body[:len(c.body)-1]), texts.New); err == nil {
			t.Errorf("%s: a body that is not JSON is restored", c.protocol)
		}
	}
}

// failing gives restorers that refuse to hold more than a few bytes of a document.
func failing(kind family.TextKind, _ bool) family.TextRestorer {
	limit := 100
	if kind == family.Document {
		limit = 10
	}
	return &families.Failing{Limit: limit}
}

// TestStreamThatCannotGoOn: when a text cannot be held, or an event is too large, nothing more is written, and
// the family gives the event that says so.
func TestStreamThatCannotGoOn(t *testing.T) {
	for _, protocol := range protocols {
		o := operations[protocol]
		op := families.Operation(t, o.adapter, o.operation)
		sc := wire.Script{Specs: []wire.Spec{{Tool: true}}, Closed: true,
			Steps: []wire.Step{{Piece: `{"a":"`}, {Piece: `<NAME_1><NAME_1>`}, {Piece: `"}`}}}
		body := wire.Build(protocol, sc)
		r := o.adapter.NewStreamRestorer(op, failing, o.adapter.NewStreamReader(op, false))
		out := append(bytes.Clone(r.Filter(body)), r.Filter(body)...)
		out = append(out, r.Flush()...)
		if r.Err() == nil || bytes.Contains(out, []byte("NAME_1")) || bytes.Contains(out, []byte("[DONE]")) {
			t.Fatalf("%s: the stream goes on, %v", protocol, r.Err())
		}
		last := o.adapter.StreamError(op, family.CodeRestorationFailed, r.Sequence())
		got := read(t, protocol, append(bytes.Clone(out), last...))
		event := got.Events[len(got.Events)-1]
		if protocol == "responses" && event["sequence_number"] != float64(got.Numbers[len(got.Numbers)-2]+1) {
			t.Errorf("%s: the number of the last event", protocol)
		}
		if !bytes.Contains(last, []byte(family.CodeRestorationFailed.Message())) {
			t.Errorf("%s: the message of the last event", protocol)
		}

		large := []byte(`data: {"delta":"` + strings.Repeat("a", 16<<20) + `"}` + "\n\n")
		r = o.adapter.NewStreamRestorer(op, failing, o.adapter.NewStreamReader(op, false))
		if out := r.Filter(large); r.Err() == nil || len(out) != 0 || len(r.Flush()) != 0 {
			t.Errorf("%s: an event over the bound is written", protocol)
		}
	}
}

// TestMemberOfEveryLastEvent: a response that ends cut short or failed says the tokens left too.
func TestMemberOfEveryLastEvent(t *testing.T) {
	for _, name := range []string{"response.incomplete", "response.failed"} {
		body := []byte("event: " + name + "\ndata: {\"type\":\"" + name + "\",\"sequence_number\":0,\"response\":{\"object\":\"response\",\"output\":[]}}\n\n")
		r := restorer(t, "responses", &families.Restorers{Values: values}, false)
		r.Report(func() []string { return []string{"<NAME_7>"} })
		got := read(t, "responses", append(bytes.Clone(r.Filter(body)), r.Flush()...))
		if len(got.Members) != 1 {
			t.Errorf("%s: %d members", name, len(got.Members))
		}
	}
}

package anthropic_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family/anthropic"
)

// TestStreamText: the text of the content events is measured in bytes of what the model wrote, and not in bytes of the
// event. A signature is not text.
func TestStreamText(t *testing.T) {
	t.Parallel()
	block := func(delta string) string {
		return "event: content_block_delta\ndata: " + `{"type":"content_block_delta","index":0,"delta":` + delta + `}` + "\n\n"
	}
	for _, c := range []struct {
		name, stream string
		events, text int64
	}{
		{"text", block(`{"type":"text_delta","text":"hello"}`) + block(`{"type":"text_delta","text":" \u00e8"}`), 2, 8},
		{"thinking", block(`{"type":"thinking_delta","thinking":"hmm"}`), 1, 3},
		{"the input of a tool", block(`{"type":"input_json_delta","partial_json":"{\"a\":1}"}`), 1, 7},
		{"a signature", block(`{"type":"signature_delta","signature":"QUJDREVGR0hJSktM"}`), 1, 0},
		{"a shape that is not known", block(`{"type":"text_delta","text":7,"thinking":"ab"}`) + block(`"abc"`), 2, 2},
		{"no content", "event: ping\ndata: {\"type\":\"ping\"}\n\n", 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := anthropic.NewStreamReader()
			r.Filter([]byte(c.stream))
			if r.Deltas() != c.events || r.Text() != c.text {
				t.Errorf("%d events with %d bytes of text, want %d with %d", r.Deltas(), r.Text(), c.events, c.text)
			}
		})
	}
}

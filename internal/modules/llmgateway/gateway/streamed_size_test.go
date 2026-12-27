package gateway_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestLargeEventsAreEstimatedByTheirSize: an answer of which the provider reports no usage settles about the same whether it
// comes whole or as a stream of a few large events.
func TestLargeEventsAreEstimatedByTheirSize(t *testing.T) {
	t.Parallel()
	half := strings.Repeat("a", 10_000)
	type wire struct {
		name, path, event, plain string
		body                     func(model string, stream bool) []byte
		hdr                      func() http.Header
	}
	for _, w := range []wire{
		{"chat", route, `{"choices":[{"index":0,"delta":{"content":"HALF"}}],"usage":null}`,
			`{"choices":[{"index":0,"message":{"role":"assistant","content":"HALFHALF"}}]}`, chat, authed},
		{"responses", opResponses.path, `{"type":"response.output_text.delta","delta":"HALF"}`,
			`{"output":[{"type":"message","content":[{"type":"output_text","text":"HALFHALF"}]}]}`, opResponses.body, authed},
		{"messages", anthropicRoute, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"HALF"}}`,
			`{"type":"message","content":[{"type":"text","text":"HALFHALF"}]}`, messages, anthropicHdr},
	} {
		t.Run(w.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if b, _ := io.ReadAll(r.Body); strings.Contains(string(b), `"stream":true`) {
					rw.Header().Set("Content-Type", "text/event-stream")
					event := "data: " + strings.ReplaceAll(w.event, "HALF", half) + "\n\n"
					_, _ = io.WriteString(rw, event+event)
					return
				}
				rw.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(rw, strings.ReplaceAll(w.plain, "HALF", half))
			}))
			defer ts.Close()
			base, err := url.Parse(ts.URL)
			if err != nil {
				t.Fatal(err)
			}
			settled := func(stream bool) (output, tokens int64) {
				lim := testutil.NewStaticLimits()
				h := newFamilies(t, func(o *gateway.Options) { o.Limits = lim })
				for k, tgt := range h.targets {
					tgt.BaseURL, tgt.StreamUsage = base, false
					h.targets[k] = tgt
				}
				if c := h.send(t, http.MethodPost, w.path, w.body("fake-basic", stream), w.hdr()); c.status != http.StatusOK {
					t.Fatalf("status %d: %s", c.status, c.body)
				}
				u := onlySettle(t, lim)
				r := h.oneRecord(t)
				if r.OutputSource != usage.SourceEstimated {
					t.Fatalf("output source %q", r.OutputSource)
				}
				return r.Estimated.OutputTokens, u.Tokens
			}
			streamed, tokens := settled(true)
			plain, _ := settled(false)
			if streamed != 5000 || tokens < streamed {
				t.Errorf("the stream: estimated output %d, settled %d, want 5000 and more", streamed, tokens)
			}
			if plain < streamed || plain > streamed+100 {
				t.Errorf("the plain answer: estimated output %d, the stream %d", plain, streamed)
			}
		})
	}
}

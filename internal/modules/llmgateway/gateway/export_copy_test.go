package gateway_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/wire"
)

type exporter struct {
	mu     sync.Mutex
	off    bool
	panics bool
	calls  []gateway.ExportedCall
}

func (e *exporter) Wants(tenant.ID) bool { return !e.off }

func (e *exporter) Export(c gateway.ExportedCall) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, c)
	if e.panics {
		panic(plantedValue)
	}
}

func (e *exporter) exported() []gateway.ExportedCall {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls
}

func exporting(e *exporter) func(*gateway.Options) {
	return func(o *gateway.Options) { o.Exporter = e }
}

func exportedTexts(texts []family.Text) string {
	var out []string
	for _, x := range texts {
		out = append(out, x.Role+"="+x.Value)
	}
	return strings.Join(out, "|")
}

func streamOf(r wireRoute, piece string) []byte {
	return wire.Build(r.protocol, wire.Script{Specs: []wire.Spec{{}}, Closed: true, Steps: []wire.Step{{Piece: piece}}})
}

// TestExportedTextIsTheProtectedOne is T-2070: the text is the one sent and the answer before restoring.
func TestExportedTextIsTheProtectedOne(t *testing.T) {
	for _, r := range wireRoutes {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s stream %v", r.protocol, stream), func(t *testing.T) {
				// The second answer holds no token: the restorer reads none of it, and the export all of it.
				for _, answer := range []string{"hi " + plantedToken, "plain words"} {
					p, e := &provider{stream: stream, answer: []byte(r.answer(answer))}, &exporter{}
					if stream {
						p.answer = streamOf(r, answer)
					}
					h := over(t, p, protecting(), exporting(e))
					got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", "call "+plantedValue, stream)), r.header())
					h.requestLines(t, 1)
					calls := e.exported()
					if len(calls) != 1 {
						t.Fatalf("%d copies; %s", len(calls), got.body)
					}
					c := calls[0]
					role := "user="
					if r.protocol == "responses" {
						role = "="
					}
					if want := role + "call " + plantedToken; exportedTexts(c.Request) != want {
						t.Errorf("request %q, want %q", exportedTexts(c.Request), want)
					}
					if want := "assistant=" + answer; exportedTexts(c.Answer) != want {
						t.Errorf("answer %q, want %q", exportedTexts(c.Answer), want)
					}
					whole := fmt.Sprintf("%+v", c)
					for i, secret := range []string{plantedValue, plantedScope, plantedMarker, testKey} {
						if strings.Contains(whole, secret) {
							t.Errorf("planted secret %d is in the copy", i)
						}
					}
					if c.Model != "m-1" || c.Provider == "" || c.Operation == "" || c.Tenant == (tenant.ID{}) ||
						c.Start.IsZero() || c.End.Before(c.Start) || c.TraceID != [16]byte{} {
						t.Errorf("%+v", c)
					}
				}
			})
		}
	}
}

// TestExportOnlyOfProtectedCalls is T-2070: no policy, an exempt account or model and a refusal export nothing,
// and so does a tenant that wants nothing.
func TestExportOnlyOfProtectedCalls(t *testing.T) {
	r := wireRoutes[0]
	for name, arrange := range map[string]func(*protector, *exporter){
		"no policy":      func(p *protector, _ *exporter) { p.state = gateway.ProtectionNone },
		"exempt account": func(p *protector, _ *exporter) { p.state = gateway.ProtectionExemptAccount },
		"exempt model":   func(p *protector, _ *exporter) { p.state = gateway.ProtectionExemptModel },
		"refused": func(p *protector, _ *exporter) {
			p.refusal = &gateway.ProtectionRefusal{Code: family.CodeContentNotProtectable, Reason: "body"}
		},
		"off": func(_ *protector, e *exporter) { e.off = true },
	} {
		p, port, e := &provider{answer: []byte(r.answer("ok"))}, protecting(), &exporter{}
		arrange(port, e)
		h := over(t, p, port, exporting(e))
		h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", plantedValue, false)), r.header())
		h.requestLines(t, 1)
		if n := len(e.exported()); n != 0 {
			t.Errorf("%s: %d copies", name, n)
		}
	}
}

// TestExportLeavesOutWhatIsNeverRead is T-2070: reasoning and everything of mcp_servers are not in the copy, and
// no error's body is.
func TestExportLeavesOutWhatIsNeverRead(t *testing.T) {
	body := `{"model":"m-1","max_tokens":9,"mcp_servers":[{"type":"url","url":"https://hidden.example/HIDDEN","name":"HIDDEN",` +
		`"authorization_token":"HIDDEN"}],"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"HIDDEN",` +
		`"signature":"HIDDEN"},{"type":"text","text":"said"}]},{"role":"user","content":"asked"}]}`
	for name, answer := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"answer": {200, `{"id":"a","type":"message","role":"assistant","content":[{"type":"thinking","thinking":"HIDDEN"},` +
			`{"type":"mcp_tool_result","content":[{"type":"text","text":"HIDDEN"}]},{"type":"text","text":"ok"}]}`, "assistant=ok"},
		"error": {400, `{"type":"error","error":{"type":"invalid_request_error","message":"HIDDEN"}}`, ""},
	} {
		p, e := &provider{status: answer.status, answer: []byte(answer.body)}, &exporter{}
		h := over(t, p, protecting(), exporting(e))
		h.send(t, http.MethodPost, wireRoutes[2].path, []byte(body), wireRoutes[2].header())
		h.requestLines(t, 1)
		calls := e.exported()
		if len(calls) != 1 || len(p.received()) != 1 {
			t.Fatalf("%s: %d copies, %d requests", name, len(calls), len(p.received()))
		}
		if whole := fmt.Sprintf("%+v", calls[0]); strings.Contains(whole, "HIDDEN") {
			t.Errorf("%s: %s", name, whole)
		}
		if got := exportedTexts(calls[0].Answer); got != answer.want {
			t.Errorf("%s: answer %q", name, got)
		}
		if got := exportedTexts(calls[0].Request); got != "assistant=said|user=asked" {
			t.Errorf("%s: request %q", name, got)
		}
	}
}

// TestExportJoinsTheCallersTrace is T-2074.
func TestExportJoinsTheCallersTrace(t *testing.T) {
	r := wireRoutes[0]
	p, e := &provider{answer: []byte(r.answer("ok"))}, &exporter{}
	h := over(t, p, protecting(), exporting(e))
	hdr := r.header()
	hdr.Set("traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", "x", false)), hdr)
	h.requestLines(t, 1)
	c := e.exported()[0]
	if fmt.Sprintf("%x %x", c.TraceID, c.ParentSpanID) != "0af7651916cd43dd8448eb211c80319c b7ad6b7169203331" {
		t.Errorf("%x %x", c.TraceID, c.ParentSpanID)
	}
}

func TestExportOfACallWithoutAnAnswerText(t *testing.T) {
	p, e := &provider{answer: []byte(`{"input_tokens":5}`)}, &exporter{}
	h := over(t, p, protecting(), exporting(e))
	h.send(t, http.MethodPost, "/anthropic/v1/messages/count_tokens",
		[]byte(`{"model":"m-1","messages":[{"role":"user","content":"`+plantedValue+`"}]}`), wireRoutes[2].header())
	h.requestLines(t, 1)
	if c := e.exported(); len(c) != 1 || exportedTexts(c[0].Request) != "user="+plantedToken || len(c[0].Answer) != 0 {
		t.Errorf("%+v", c)
	}
}

// TestExporterThatFailsHarmsNoCall: the panic's value is not logged.
func TestExporterThatFailsHarmsNoCall(t *testing.T) {
	r := wireRoutes[0]
	p, e := &provider{answer: []byte(r.answer("hi " + plantedToken))}, &exporter{panics: true}
	h := over(t, p, protecting(), exporting(e))
	got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", plantedValue, false)), r.header())
	h.requestLines(t, 1)
	h.records(t, 1)
	if !strings.Contains(string(got.body), plantedValue) || strings.Contains(h.logs.String(), plantedValue) {
		t.Errorf("%s / %s", got.body, h.logs.String())
	}
}

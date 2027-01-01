package gateway_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/wire"
	"github.com/pandokos/pandokos/test/wire/families"
)

// The port of these tests replaces one planted value with one token, and remembers what it was asked.
const (
	plantedValue  = "Ada Verdi-Canary"
	plantedToken  = "<NAME_1>"
	plantedScope  = "scope-Canary7"
	plantedMarker = "mark-Canary9"
)

type protector struct {
	mu      sync.Mutex
	calls   []gateway.ProtectedCall
	state   gateway.ProtectionState
	refusal *gateway.ProtectionRefusal
	left    []string
	failing int // when over 0, a restorer holds no more bytes than this
}

func protecting() *protector { return &protector{state: gateway.ProtectionProtected} }

func (p *protector) Begin(_ context.Context, c gateway.ProtectedCall) (gateway.Protection, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, c)
	if p.refusal != nil {
		return nil, p.refusal
	}
	out := &protection{p: p}
	if p.state == gateway.ProtectionProtected {
		for _, x := range c.Texts {
			out.texts = append(out.texts, strings.ReplaceAll(x.Value, plantedValue, plantedToken))
		}
	}
	return out, nil
}

func (p *protector) last(t *testing.T) gateway.ProtectedCall {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.calls) == 0 {
		t.Fatal("the port was not asked")
	}
	return p.calls[len(p.calls)-1]
}

type protection struct {
	p     *protector
	texts []string
}

func (p *protector) MayProtect(context.Context, authz.Principal) bool { return true }

func (x *protection) State() gateway.ProtectionState { return x.p.state }
func (x *protection) Texts() []string                { return x.texts }
func (x *protection) NewText(kind family.TextKind, echo bool) family.TextRestorer {
	if x.p.failing > 0 {
		return &families.Failing{Limit: x.p.failing}
	}
	return (&families.Restorers{Values: map[string]string{"NAME_1": plantedValue}}).New(kind, echo)
}
func (x *protection) Report() gateway.ProtectionReport {
	return gateway.ProtectionReport{ValuesProtected: 1, TokensNotRestored: len(x.p.left), NotRestored: x.p.left}
}
func (x *protection) End(context.Context, bool) error { return nil }

// provider is a provider that answers with one body and remembers what it was sent.
type provider struct {
	mu     sync.Mutex
	answer []byte
	stream bool
	status int // 0 is 200
	// encoding, when set, is the Content-Encoding of the answer, which is written as it is.
	encoding string
	bodies   [][]byte
	headers  []http.Header
}

func (p *provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	p.bodies, p.headers = append(p.bodies, body), append(p.headers, r.Header.Clone())
	answer, stream, status, encoding := p.answer, p.stream, p.status, p.encoding
	p.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if stream {
		w.Header().Set("Content-Type", "text/event-stream")
	}
	if encoding != "" {
		w.Header().Set("Content-Encoding", encoding)
	}
	if status != 0 {
		w.WriteHeader(status)
	}
	_, _ = w.Write(answer)
}

func (p *provider) received() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bodies
}

type seenObservations struct {
	mu  sync.Mutex
	all []gateway.RequestObservation
}

func (o *seenObservations) Observe(x gateway.RequestObservation) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.all = append(o.all, x)
}

// written waits for the n observations, which are made after the request line, and writes them out.
func (o *seenObservations) written(t *testing.T, n int) (out string) {
	t.Helper()
	testutil.Eventually(t, 5*time.Second, "the observation", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		out = fmt.Sprintf("%+v", o.all)
		return len(o.all) >= n
	})
	return out
}

// over builds a gateway with both families over a provider: "openai" and "anthropic", each with the model "m-1"
// and an alias of it.
func over(t *testing.T, p *provider, port gateway.Pseudonymizer, change func(*gateway.Options)) *harness {
	t.Helper()
	ts := httptest.NewServer(p)
	t.Cleanup(ts.Close)
	base, _ := url.Parse(ts.URL)
	targets := map[string]gateway.Target{}
	for _, name := range []string{"openai", "anthropic"} {
		target := gateway.Target{Provider: name, Endpoint: "synthetic-endpoint", ModelID: "synthetic-model-m-1", Model: "m-1",
			UpstreamModel: "m-1", BaseURL: base, Private: true}
		targets[name+"/m-1"], targets[name+"/alias-1"] = target, target
	}
	return build(t, targets, testutil.TestGuard(t), func(o *gateway.Options) {
		o.Families = gateway.Families()
		o.Catalogue = testutil.StaticCatalogue(map[string]string{"openai": "openai", "anthropic": "anthropic"}, targets)
		o.Credentials = testutil.StaticCredentials(map[string]string{"openai": "k-1", "anthropic": "k-1"})
		o.Pseudonymizer = port
		if change != nil {
			change(o)
		}
	})
}

type wireRoute struct {
	protocol, path string
	body           func(model, text string, stream bool) string
	answer         func(text string) string
}

var wireRoutes = []wireRoute{
	{"chat", "/openai/v1/chat/completions",
		func(model, text string, stream bool) string {
			return fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":%s}],"stream":%t}`, model, wire.Quote(text), stream)
		},
		func(text string) string {
			return fmt.Sprintf(`{"id":"c","object":"chat.completion","model":"m-1","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"stop"}]}`, wire.Quote(text))
		}},
	{"responses", "/openai/v1/responses",
		func(model, text string, stream bool) string {
			return fmt.Sprintf(`{"model":%q,"input":%s,"stream":%t}`, model, wire.Quote(text), stream)
		},
		func(text string) string {
			return fmt.Sprintf(`{"id":"r","object":"response","output":[{"type":"message","id":"m","role":"assistant","content":[{"type":"output_text","text":%s,"annotations":[]}]}]}`, wire.Quote(text))
		}},
	{"messages", "/anthropic/v1/messages",
		func(model, text string, stream bool) string {
			return fmt.Sprintf(`{"model":%q,"max_tokens":9,"messages":[{"role":"user","content":%s}],"stream":%t}`, model, wire.Quote(text), stream)
		},
		func(text string) string {
			return fmt.Sprintf(`{"id":"a","type":"message","role":"assistant","content":[{"type":"text","text":%s}]}`, wire.Quote(text))
		}},
}

func (r wireRoute) header() http.Header {
	h := anthropicHdr()
	if r.protocol != "messages" {
		h = http.Header{"Authorization": {"Bearer " + testKey}, "Content-Type": {"application/json"}}
	}
	h.Set("X-Pandokos-Scope", plantedScope)
	h.Set("X-Pandokos-Marker", plantedMarker)
	return h
}

// TestNoPolicyChangesNothing is T-2028.
func TestNoPolicyChangesNothing(t *testing.T) {
	recs, err := wire.Recordings()
	if err != nil {
		t.Fatal(err)
	}
	p := &provider{}
	h := over(t, p, testutil.NoPseudonymizer{}, nil)
	paths := map[string]wireRoute{}
	for _, r := range wireRoutes {
		paths[r.protocol] = r
	}
	check := func(name string, r wireRoute, stream bool, answer []byte) {
		p.mu.Lock()
		p.answer, p.stream, p.bodies = answer, stream, nil
		p.mu.Unlock()
		body := []byte(r.body("m-1", "text "+plantedValue+" <NAME_1>", stream))
		if r.protocol == "chat" && stream {
			body = bytes.Replace(body, []byte(`"stream":true`), []byte(`"stream":true,"stream_options":{"include_usage":true}`), 1)
		}
		got := h.send(t, http.MethodPost, r.path, body, r.header())
		if got.status != 200 || !bytes.Equal(got.body, answer) {
			t.Errorf("%s: status %d, the answer is not byte for byte", name, got.status)
		}
		if sent := p.received(); len(sent) != 1 || !bytes.Equal(sent[0], body) {
			t.Errorf("%s: the request is not byte for byte", name)
		}
		if got.header.Get("X-Pandokos-Protection") != "" {
			t.Errorf("%s: a header of protection with no policy", name)
		}
	}
	for _, r := range recs {
		check(r.Name, paths[r.Protocol], true, r.Body)
	}
	for _, r := range wireRoutes {
		check(r.protocol+" whole", r, false, []byte(r.answer("hi <NAME_1>")))
	}
}

// TestWhatThePortIsTold is the gateway's half of T-2029: the provider and model the catalogue resolved, never
// what the caller wrote, and the two headers. A request that says other models may answer does not get this far.
func TestWhatThePortIsTold(t *testing.T) {
	p, port := &provider{}, protecting()
	p.answer = []byte(wireRoutes[2].answer("ok"))
	h := over(t, p, port, nil)
	h.send(t, http.MethodPost, wireRoutes[2].path, []byte(wireRoutes[2].body("alias-1", "x", false)), wireRoutes[2].header())
	c := port.last(t)
	if c.Provider != "anthropic" || c.Model != "m-1" || c.Operation != "messages" || c.Fallbacks {
		t.Errorf("the port was told provider %q, model %q, operation %q", c.Provider, c.Model, c.Operation)
	}
	if c.Scope != plantedScope || c.Marker != plantedMarker {
		t.Error("the two headers were not given to the port")
	}
	for _, sent := range p.headers {
		if sent.Get("X-Pandokos-Scope") != "" || sent.Get("X-Pandokos-Marker") != "" {
			t.Error("a header of protection was forwarded")
		}
	}
}

// TestLanguageAndCountryOfACall is the gateway's half of T-2770: the port is given the two headers as the
// caller wrote them, a provider is never sent them, and a refusal of one names the header and nothing of it.
func TestLanguageAndCountryOfACall(t *testing.T) {
	const language, country = "X-Pandokos-Language", "X-Pandokos-Country"
	for _, state := range []gateway.ProtectionState{gateway.ProtectionProtected, gateway.ProtectionNone,
		gateway.ProtectionExemptAccount, gateway.ProtectionExemptModel} {
		p, port := &provider{}, protecting()
		port.state = state
		h := over(t, p, port, nil)
		for _, r := range wireRoutes {
			p.answer = []byte(r.answer("ok"))
			send := func(header http.Header) gateway.ProtectedCall {
				t.Helper()
				if got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", "x", false)), header); got.status != 200 {
					t.Fatalf("%s, %s: status %d", state, r.protocol, got.status)
				}
				return port.last(t)
			}
			if c := send(r.header()); c.Language != "" || c.Country != "" {
				t.Errorf("%s, %s: without the headers the port was told %q and %q", state, r.protocol, c.Language, c.Country)
			}
			header := r.header()
			header.Set(language, "it")
			header.Set(country, "IT")
			if c := send(header); c.Language != "it" || c.Country != "IT" {
				t.Errorf("%s, %s: the port was told %q and %q", state, r.protocol, c.Language, c.Country)
			}
			// A header given twice is joined, which is no language: it is not for the gateway to choose one.
			header.Add(language, "en")
			header.Add(country, "GB")
			if c := send(header); c.Language != "it,en" || c.Country != "IT,GB" {
				t.Errorf("%s, %s: given twice, the port was told %q and %q", state, r.protocol, c.Language, c.Country)
			}
		}
		for _, sent := range p.headers {
			if len(sent.Values(language)) != 0 || len(sent.Values(country)) != 0 {
				t.Errorf("%s: a header of protection was forwarded", state)
			}
		}
	}
	for _, name := range []string{language, country} {
		p, port := &provider{}, protecting()
		port.refusal = &gateway.ProtectionRefusal{Code: family.CodeInvalidRequest, Member: name, Reason: "test"}
		h := over(t, p, port, nil)
		for _, r := range wireRoutes {
			header := r.header()
			header.Set(name, plantedValue)
			got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", "x", false)), header)
			if got.status != 400 || got.header.Get("X-Pandokos-Error") != string(family.CodeInvalidRequest) ||
				!bytes.Contains(got.body, []byte(name)) || bytes.Contains(got.body, []byte(plantedValue)) {
				t.Errorf("%s on %s: status %d, or the answer does not name the header alone", name, r.protocol, got.status)
			}
		}
		if n := len(p.received()); n != 0 {
			t.Errorf("%s: the provider received %d requests", name, n)
		}
	}
}

// TestRefusalsInTheFormOfEachFamily is T-2030.
func TestRefusalsInTheFormOfEachFamily(t *testing.T) {
	for _, c := range []struct {
		code       family.ErrorCode
		status     int
		retryAfter string
	}{
		{family.CodeScopeRequired, 400, ""},
		{family.CodeContentNotProtectable, 422, ""},
		{family.CodeProtectionLimit, 413, ""},
		{family.CodeProtectionUnavailable, 503, "5"},
		{family.CodeRestorationFailed, 502, ""},
	} {
		p, port := &provider{}, protecting()
		port.refusal = &gateway.ProtectionRefusal{Code: c.code, Reason: "test"}
		h := over(t, p, port, nil)
		for _, r := range wireRoutes {
			got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", plantedValue, false)), r.header())
			var body struct {
				Type  string
				Error struct{ Type, Code, Message string }
			}
			if err := json.Unmarshal(got.body, &body); err != nil || got.status != c.status || body.Error.Message == "" ||
				got.header.Get("X-Pandokos-Error") != string(c.code) || got.header.Get("Retry-After") != c.retryAfter ||
				(r.protocol == "messages") != (body.Type == "error") {
				t.Errorf("%s on %s: status %d, or not the form of the family", c.code, r.protocol, got.status)
			}
		}
		if n := len(p.received()); n != 0 {
			t.Errorf("%s: the provider received %d requests", c.code, n)
		}
	}
}

// TestProtectedBodyIsTheOnlyBody is T-2035 and T-2036 as far as they are seen from outside, and T-2037.
func TestProtectedBodyIsTheOnlyBody(t *testing.T) {
	text := strings.Repeat(plantedValue+" ", 50)
	estimate := map[bool]int64{}
	for _, protected := range []bool{false, true} {
		port := protecting()
		if !protected {
			port.state = gateway.ProtectionNone
		}
		p := &provider{answer: []byte(wireRoutes[0].answer("ok"))} // no usage: it is estimated
		h := over(t, p, port, nil)
		body := []byte(wireRoutes[0].body("m-1", text, false))
		h.send(t, http.MethodPost, wireRoutes[0].path, body, wireRoutes[0].header())
		rec := h.oneRecord(t)
		estimate[protected] = rec.Estimated.InputTokens
		if rec.RequestBytes == nil || *rec.RequestBytes != int64(len(body)) {
			t.Error("request_bytes is not what the caller sent")
		}
		sent := p.received()
		if protected && (len(sent) != 1 || bytes.Contains(sent[0], []byte(plantedValue)) || !bytes.Contains(sent[0], []byte(plantedToken))) {
			t.Error("the provider did not receive the protected body")
		}
	}
	if estimate[true] >= estimate[false] {
		t.Errorf("the estimate reads the bytes sent: %d protected, %d not", estimate[true], estimate[false])
	}
	p, port := &provider{answer: []byte(`{"input_tokens":5}`)}, protecting()
	h := over(t, p, port, nil)
	h.send(t, http.MethodPost, "/anthropic/v1/messages/count_tokens",
		[]byte(`{"model":"m-1","messages":[{"role":"user","content":"`+plantedValue+`"}]}`), wireRoutes[2].header())
	if sent := p.received(); len(sent) != 1 || bytes.Contains(sent[0], []byte(plantedValue)) {
		t.Error("count_tokens does not send the protected body")
	}
}

// TestHeldTextOverItsBound is T-2047: the error event of the family, then the end; no argument with a token.
func TestHeldTextOverItsBound(t *testing.T) {
	for _, r := range wireRoutes {
		p, port := &provider{stream: true}, protecting()
		port.failing = 4
		p.answer = wire.Build(r.protocol, wire.Script{Specs: []wire.Spec{{Tool: true}}, Closed: true,
			Steps: []wire.Step{{Piece: `{"to":"`}, {Piece: plantedToken}, {Piece: `"}`}}})
		h := over(t, p, port, nil)
		got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", "x", true)), r.header())
		events := wire.EventsOf(got.body)
		if got.status != 200 || len(events) == 0 {
			t.Fatalf("%s: status %d, %d events", r.protocol, got.status, len(events))
		}
		last := string(events[len(events)-1])
		want := map[string]string{"chat": `"code":"restoration_failed"`, "messages": "event: error", "responses": `"code":"restoration_failed"`}
		if !strings.Contains(last, want[r.protocol]) || bytes.Contains(got.body, []byte("[DONE]")) {
			t.Errorf("%s: the stream does not end with the error event", r.protocol)
		}
		if bytes.Contains(got.body, []byte("NAME_1")) {
			t.Errorf("%s: an argument with a token was written", r.protocol)
		}
	}
}

// An encoded answer cannot be restored: a protected call is refused and the caller is given nothing of it. The
// gateway asks for no encoding, so a provider that sends one does so on its own.
func TestEncodedAnswerOfAProtectedCall(t *testing.T) {
	const word = "answer-Canary3"
	for _, r := range wireRoutes {
		for _, stream := range []bool{false, true} {
			answer := []byte(r.answer(word + " " + plantedToken))
			if stream {
				answer = wire.Build(r.protocol, wire.Script{Specs: []wire.Spec{{}}, Closed: true,
					Steps: []wire.Step{{Piece: word + " " + plantedToken}}})
			}
			var zipped bytes.Buffer
			z := gzip.NewWriter(&zipped)
			_, _ = z.Write(answer)
			_ = z.Close()
			// br is written as plain bytes: what would be passed on is then readable.
			for encoding, body := range map[string][]byte{"br": answer, "gzip": zipped.Bytes()} {
				p, port := &provider{stream: stream, answer: body, encoding: encoding}, protecting()
				h := over(t, p, port, nil)
				got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", "x", stream)), r.header())
				what := fmt.Sprintf("%s, stream %t, %s", r.protocol, stream, encoding)
				if got.status != http.StatusBadGateway || got.header.Get("X-Pandokos-Error") != string(family.CodeRestorationFailed) ||
					got.header.Get("Content-Encoding") != "" {
					t.Errorf("%s: %d %q, encoding %q, want 502 restoration_failed", what, got.status,
						got.header.Get("X-Pandokos-Error"), got.header.Get("Content-Encoding"))
				}
				if bytes.Contains(got.body, []byte(word)) || bytes.Contains(got.body, []byte("NAME_1")) ||
					bytes.Contains(got.body, []byte(plantedValue)) || bytes.Contains(got.body, body) {
					t.Errorf("%s: something of the answer was given to the caller", what)
				}
			}
		}
	}
}

// TestProtectionHeaders is the whole answers' half of T-2051.
func TestProtectionHeaders(t *testing.T) {
	for _, r := range wireRoutes {
		for _, c := range []struct {
			state        gateway.ProtectionState
			left         []string
			header, list string
		}{
			{gateway.ProtectionNone, nil, "", ""},
			{gateway.ProtectionExemptAccount, nil, "exempt-account", ""},
			{gateway.ProtectionExemptModel, nil, "exempt-model", ""},
			{gateway.ProtectionProtected, nil, "protected", ""},
			{gateway.ProtectionProtected, []string{"<NAME_7>", "<PERSON_2>"}, "protected", "<NAME_7>, <PERSON_2>"},
			// One with the comma that parts the items would read as two, one that is not ASCII is no header.
			{gateway.ProtectionProtected, []string{"<NAME_7>", "<name 5, x>", "<nome 5 \u00ec>", "<PERSON_2>"}, "protected",
				"<NAME_7>, <PERSON_2>"},
		} {
			p, port := &provider{answer: []byte(r.answer("hi " + plantedToken))}, protecting()
			port.state, port.left = c.state, c.left
			h := over(t, p, port, nil)
			got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", "x", false)), r.header())
			if got.header.Get("X-Pandokos-Protection") != c.header || got.header.Get("X-Pandokos-Tokens-Not-Restored") != c.list {
				t.Errorf("%s %s: headers %q and %q", r.protocol, c.state, got.header.Get("X-Pandokos-Protection"),
					got.header.Get("X-Pandokos-Tokens-Not-Restored"))
			}
			restored := c.state == gateway.ProtectionProtected
			if bytes.Contains(got.body, []byte(plantedValue)) != restored {
				t.Errorf("%s %s: restored is not %t", r.protocol, c.state, restored)
			}
		}
	}
}

// What the header leaves out, the member of a stream names: it is a list of JSON.
func TestAStreamNamesWhatAHeaderCannot(t *testing.T) {
	for _, r := range wireRoutes {
		answer := wire.Build(r.protocol, wire.Script{Specs: []wire.Spec{{}}, Steps: []wire.Step{{Piece: "hi"}}, Closed: true})
		p, port := &provider{answer: answer, stream: true}, protecting()
		port.state, port.left = gateway.ProtectionProtected, []string{"<name 5, x>"}
		h := over(t, p, port, nil)
		got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", "x", true)), r.header())
		if !bytes.Contains(got.body, []byte(`"tokens_not_restored":["<name 5, x>"]`)) &&
			!bytes.Contains(got.body, []byte(`"tokens_not_restored":["\u003cname 5, x\u003e"]`)) {
			t.Errorf("%s: the stream does not name it", r.protocol)
		}
	}
}

// TestCanaryOfTheOutputs is T-2050 for what the gateway writes; the audit rows are the module's.
func TestCanaryOfTheOutputs(t *testing.T) {
	for _, r := range wireRoutes {
		for _, c := range []struct {
			name    string
			stream  bool
			refused bool
		}{{"whole", false, false}, {"stream", true, false}, {"refused", false, true}} {
			p, port := &provider{stream: c.stream, answer: []byte(r.answer("hi " + plantedToken))}, protecting()
			if c.stream {
				p.answer = wire.Build(r.protocol, wire.Script{Specs: []wire.Spec{{}}, Closed: true, Steps: []wire.Step{{Piece: plantedToken}}})
			}
			if c.refused {
				port.refusal = &gateway.ProtectionRefusal{Code: family.CodeContentNotProtectable, Reason: "test"}
			}
			metrics := &seenObservations{}
			h := over(t, p, port, func(o *gateway.Options) { o.Metrics = metrics })
			got := h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", plantedValue, c.stream)), r.header())
			var records []usage.Record
			if !c.refused {
				records = h.records(t, 1)
				if !bytes.Contains(got.body, []byte(plantedValue)) {
					t.Errorf("%s %s: the answer is not restored", r.protocol, c.name)
				}
				if sent := p.received(); len(sent) != 1 || bytes.Contains(sent[0], []byte(plantedValue)) {
					t.Errorf("%s %s: the value left in clear", r.protocol, c.name)
				}
			}
			h.requestLines(t, 1)
			// One row for each output of a call; a new output is a new row.
			outputs := map[string]string{
				"log":              h.logs.String(),
				"spans":            renderSpans(h.spans.Ended()),
				"metrics":          metrics.written(t, 1),
				"usage record":     fmt.Sprintf("%+v", records),
				"response headers": fmt.Sprintf("%v", got.header),
			}
			if c.refused {
				outputs["error body"] = string(got.body)
			}
			for where, text := range outputs {
				for i, secret := range []string{plantedValue, plantedScope, plantedMarker} {
					if strings.Contains(text, secret) {
						t.Errorf("%s %s: planted value %d is in the %s", r.protocol, c.name, i, where)
					}
				}
			}
		}
	}
	// A protection that panics with the value in hand, and a call that ends before its metadata were searched.
	r := wireRoutes[0]
	for name, c := range map[string]struct {
		port     gateway.Pseudonymizer
		change   func(*gateway.Options)
		metadata string
	}{
		"a panic": {port: &counted{inner: protecting(), panicsAt: "text"}},
		"an early end": {port: protecting(), metadata: plantedValue, change: func(o *gateway.Options) {
			credentials := testutil.StaticCredentials(map[string]string{"openai": "k-1"})
			credentials.Err = gateway.ErrNoCredential
			o.Credentials = credentials
		}},
	} {
		h := over(t, &provider{answer: []byte(r.answer("hi " + plantedToken))}, c.port, c.change)
		hdr := r.header()
		if c.metadata != "" {
			hdr.Set("X-Pandokos-Metadata-Who", c.metadata)
		}
		h.send(t, http.MethodPost, r.path, []byte(r.body("m-1", plantedValue, false)), hdr)
		record := fmt.Sprintf("%+v", h.oneRecord(t))
		h.requestLines(t, 1)
		for where, text := range map[string]string{"log": h.logs.String(), "usage record": record} {
			if strings.Contains(text, plantedValue) {
				t.Errorf("%s: the planted value is in the %s", name, where)
			}
		}
	}
}

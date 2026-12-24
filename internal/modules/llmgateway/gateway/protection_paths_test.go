package gateway_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/test/testutil"
)

// counted counts what the port is asked, and can fail or wait at each of its steps.
type counted struct {
	inner *protector
	mu    sync.Mutex
	ends  []bool // delivered, one for each End

	waits       chan struct{} // when set, Begin waits for the end of the request
	panicsAt    string        // "begin", "text", "restorer" or "end"
	missesAText bool
}

func (c *counted) Begin(ctx context.Context, call gateway.ProtectedCall) (gateway.Protection, error) {
	p, err := c.inner.Begin(ctx, call)
	if c.waits != nil {
		close(c.waits)
		<-ctx.Done()
	}
	if c.panicsAt == "begin" {
		panic(plantedValue)
	}
	if err != nil {
		return nil, err
	}
	return &countedProtection{p, c}, nil
}

func (c *counted) MayProtect(ctx context.Context, p authz.Principal) bool {
	return c.inner.MayProtect(ctx, p)
}

func (c *counted) seen() (begins int, ends []bool) {
	c.inner.mu.Lock()
	defer c.inner.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.inner.calls), c.ends
}

type countedProtection struct {
	gateway.Protection
	c *counted
}

func (p *countedProtection) Texts() []string {
	texts := p.Protection.Texts()
	if p.c.missesAText && len(texts) > 0 {
		return texts[1:]
	}
	return texts
}

func (p *countedProtection) NewText(kind family.TextKind, echo bool) family.TextRestorer {
	if p.c.panicsAt == "text" {
		panic(plantedValue)
	}
	return p.Protection.NewText(kind, echo)
}

func (p *countedProtection) End(_ context.Context, delivered bool) error {
	p.c.mu.Lock()
	p.c.ends = append(p.c.ends, delivered)
	p.c.mu.Unlock()
	if p.c.panicsAt == "end" {
		panic(plantedValue)
	}
	return nil
}

// overHandler is over with any provider.
func overHandler(t *testing.T, provider http.Handler, port gateway.Pseudonymizer) *harness {
	t.Helper()
	ts := httptest.NewServer(provider)
	t.Cleanup(ts.Close)
	base, _ := url.Parse(ts.URL)
	targets := map[string]gateway.Target{}
	for _, name := range []string{"openai", "anthropic"} {
		targets[name+"/m-1"] = gateway.Target{Provider: name, Endpoint: "synthetic-endpoint", ModelID: "synthetic-model-m-1",
			Model: "m-1", UpstreamModel: "m-1", BaseURL: base, Private: true}
	}
	return build(t, targets, testutil.TestGuard(t), func(o *gateway.Options) {
		o.Families = gateway.Families()
		o.Catalogue = testutil.StaticCatalogue(map[string]string{"openai": "openai", "anthropic": "anthropic"}, targets)
		o.Credentials = testutil.StaticCredentials(map[string]string{"openai": "k-1", "anthropic": "k-1"})
		o.Pseudonymizer = port
	})
}

// allRoutes is a request with a planted value for each route of the gateway.
var allRoutes = map[string]string{
	"/openai/v1/chat/completions":         `{"model":"m-1","messages":[{"role":"user","content":"` + plantedValue + `"}]}`,
	"/openai/v1/responses":                `{"model":"m-1","input":"` + plantedValue + `"}`,
	"/openai/v1/embeddings":               `{"model":"m-1","input":["` + plantedValue + `"]}`,
	"/anthropic/v1/messages":              `{"model":"m-1","max_tokens":1,"messages":[{"role":"user","content":"` + plantedValue + `"}]}`,
	"/anthropic/v1/messages/count_tokens": `{"model":"m-1","messages":[{"role":"user","content":"` + plantedValue + `"}]}`,
}

// headerFor is the header of the family of a route.
func headerFor(path string) http.Header {
	if strings.HasPrefix(path, "/anthropic/") {
		return wireRoutes[2].header()
	}
	return wireRoutes[0].header()
}

// TestEveryRouteAsksThePortOnce: on every route the port is asked once and told once that the call ended, the
// provider gets the protected body, and an error of the provider passes as it came.
func TestEveryRouteAsksThePortOnce(t *testing.T) {
	if len(allRoutes) != len(gateway.Routes()) {
		t.Fatalf("%d requests for %d routes", len(allRoutes), len(gateway.Routes()))
	}
	for path, body := range allRoutes {
		for _, status := range []int{200, 400, 500} {
			var sent string
			port := &counted{inner: protecting()}
			h := overHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				sent = string(b)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":{"message":"`+plantedToken+`"}}`)
			}), port)
			got := h.send(t, http.MethodPost, path, []byte(body), headerFor(path))
			h.requestLines(t, 1)
			begins, ends := port.seen()
			if got.status != status || begins != 1 || len(ends) != 1 {
				t.Errorf("%s %d: status %d, %d begins, %d ends", path, status, got.status, begins, len(ends))
			}
			if strings.Contains(sent, plantedValue) || !strings.Contains(sent, plantedToken) {
				t.Errorf("%s %d: the provider did not get the protected body", path, status)
			}
			if status != 200 && !strings.Contains(string(got.body), plantedToken) {
				t.Errorf("%s %d: the error of the provider was changed", path, status)
			}
		}
	}
}

// TestProtectionThatFails: whatever fails between Begin and End, nothing is sent that was not protected, nothing
// half restored is delivered, and the port is told once.
func TestProtectionThatFails(t *testing.T) {
	const path = "/openai/v1/chat/completions"
	for _, c := range []*struct {
		name   string
		port   counted
		stream bool
		sends  bool
		status int
		ends   int
	}{
		{name: "a text is missing", port: counted{missesAText: true}, status: 422, ends: 1},
		{name: "Begin panics", port: counted{panicsAt: "begin"}, status: 500},
		{name: "a restorer panics", port: counted{panicsAt: "text"}, sends: true, status: 502, ends: 1},
		{name: "a restorer panics in a stream", port: counted{panicsAt: "text"}, stream: true, sends: true, status: 200, ends: 1},
		{name: "End panics", port: counted{panicsAt: "end"}, sends: true, status: 502, ends: 1},
		{name: "End panics after a stream", port: counted{panicsAt: "end"}, stream: true, sends: true, status: 200, ends: 1},
	} {
		port := &c.port
		port.inner = protecting()
		p := &provider{stream: c.stream, answer: []byte(wireRoutes[0].answer("hi " + plantedToken))}
		if c.stream {
			p.answer = []byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"" + plantedToken + "\"}}]}\n\ndata: [DONE]\n\n")
		}
		h := overHandler(t, p, port)
		got := h.send(t, http.MethodPost, path, []byte(allRoutes[path]), wireRoutes[0].header())
		h.requestLines(t, 1)
		_, ends := port.seen()
		if got.status != c.status || len(ends) != c.ends || (len(p.received()) == 1) != c.sends {
			t.Errorf("%s: status %d, %d ends, %d sent", c.name, got.status, len(ends), len(p.received()))
		}
		if c.name != "End panics after a stream" && (strings.Contains(string(got.body), plantedValue) || strings.Contains(string(got.body), "NAME_1")) {
			t.Errorf("%s: the answer of the provider was delivered", c.name)
		}
		if strings.Contains(h.logs.String(), plantedValue) {
			t.Errorf("%s: the value of a panic is in the log", c.name)
		}
	}
}

// TestCallerThatLeaves: during Begin nothing is sent; during a stream the call ends; in both the port is told
// once, and that the answer was not delivered.
func TestCallerThatLeaves(t *testing.T) {
	const path = "/openai/v1/chat/completions"
	for _, during := range []string{"Begin", "the stream"} {
		ctx, cancel := context.WithCancel(context.Background())
		port := &counted{inner: protecting()}
		var received sync.WaitGroup
		sent := 0
		if during == "Begin" {
			port.waits = make(chan struct{})
			go func(waits chan struct{}) { <-waits; cancel() }(port.waits)
		}
		h := overHandler(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sent++
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"a\"}}]}\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}), port)
		received.Add(1)
		go func() {
			defer received.Done()
			resp, err := h.request(ctx, t, http.MethodPost, path, []byte(allRoutes[path]), wireRoutes[0].header())
			if err == nil {
				_, _ = resp.Body.Read(make([]byte, 16))
				cancel()
				_ = resp.Body.Close()
			}
		}()
		received.Wait()
		h.requestLines(t, 1)
		_, ends := port.seen()
		if len(ends) != 1 || ends[0] || (sent == 0) != (during == "Begin") {
			t.Errorf("a caller that leaves during %s: ends %v, %d sent", during, ends, sent)
		}
		cancel()
	}
}

// TestStateHoldsNoClearText is T-2036 as far as the state of a request goes: after protection no string of it
// holds what the caller sent.
func TestStateHoldsNoClearText(t *testing.T) {
	for path, body := range allRoutes {
		p := &provider{answer: []byte(`{}`)}
		h := overHandler(t, p, protecting())
		found := make(chan bool, 1)
		gateway.SeeState(h.handler, func(state any) {
			found <- holds(reflect.ValueOf(state), plantedValue, map[uintptr]bool{})
		})
		h.send(t, http.MethodPost, path, []byte(body), headerFor(path))
		select {
		case clear := <-found:
			if clear {
				t.Errorf("%s: the state of the request holds the text in clear", path)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the request did not end", path)
		}
	}
}

// holds searches everything v reaches for text, but what protection holds, which has the values by design.
func holds(v reflect.Value, text string, seen map[uintptr]bool) bool {
	switch v.Kind() {
	case reflect.String:
		return strings.Contains(v.String(), text)
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return false
		}
		seen[v.Pointer()] = true
		return holds(v.Elem(), text, seen)
	case reflect.Interface:
		return !v.IsNil() && holds(v.Elem(), text, seen)
	case reflect.Struct:
		for i := range v.NumField() {
			// The writer and the contexts lead to the server's own buffers, which hold the request as it came; the
			// handler and the provider's body lead to the connections, which other goroutines write.
			switch v.Type().Field(i).Name {
			case "protection", "protector", "sw", "callerCx", "outCx", "serverCx", "trailers", "h", "src":
				continue
			}
			if holds(v.Field(i), text, seen) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
			return strings.Contains(string(v.Bytes()), text)
		}
		for i := range v.Len() {
			if holds(v.Index(i), text, seen) {
				return true
			}
		}
	case reflect.Map:
		if seen[v.Pointer()] {
			return false
		}
		seen[v.Pointer()] = true
		for it := v.MapRange(); it.Next(); {
			if holds(it.Key(), text, seen) || holds(it.Value(), text, seen) {
				return true
			}
		}
	}
	return false
}

// TestRefusalNamesTheMemberAndKeepsNoMetadata: the message names the member the refusal is about, the values of
// the metadata headers are searched, and a refused call records none of them.
func TestRefusalNamesTheMemberAndKeepsNoMetadata(t *testing.T) {
	for path := range allRoutes {
		port := protecting()
		port.refusal = &gateway.ProtectionRefusal{Code: family.CodeContentNotProtectable, Reason: "test", Member: "messages[].name"}
		p := &provider{}
		h := overHandler(t, p, port)
		hdr := headerFor(path)
		hdr.Set("X-Pandokos-Metadata-Who", plantedValue)
		got := h.send(t, http.MethodPost, path, []byte(allRoutes[path]), hdr)
		if !strings.Contains(string(got.body), "The member is messages[].name.") {
			t.Errorf("%s: the message does not name the member", path)
		}
		if c := port.last(t); !strings.Contains(strings.Join(c.Metadata, " "), plantedValue) {
			t.Errorf("%s: the metadata header is not searched", path)
		}
		if rec := h.oneRecord(t); len(rec.Metadata) != 0 {
			t.Errorf("%s: a refused call keeps metadata", path)
		}
		if len(p.received()) != 0 {
			t.Errorf("%s: the provider was asked", path)
		}
	}
}

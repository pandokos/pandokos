package pseudonymization_test

// What the tests of a protected call share: the vault world, a gateway process of the built binary on the same
// database, a provider of the test that records what it receives and answers with it, and a recognizer of the test
// that records what it is asked. The tests see what a caller, a provider and an operator see.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	chatPath  = "/openai/v1/chat/completions"
	respPath  = "/openai/v1/responses"
	embPath   = "/openai/v1/embeddings"
	msgPath   = "/anthropic/v1/messages"
	countPath = "/anthropic/v1/messages/count_tokens"

	chatModel, smallModel, claudeModel = "proto-chat", "proto-small", "proto-claude"

	scopeHeader      = "X-Pandokos-Scope"
	protectionHeader = "X-Pandokos-Protection"
	errorHeader      = "X-Pandokos-Error"
)

// received is one request that reached the provider.
type received struct {
	path   string
	body   string
	header http.Header
}

// echoProvider answers every operation with the text of the last user turn of the request, so that the answer holds
// the tokens the request held. reply, when set, answers instead.
type echoProvider struct {
	srv   *httptest.Server
	mu    sync.Mutex
	got   []received
	reply func(w http.ResponseWriter, r *http.Request, body []byte) bool
}

func newEchoProvider(t testing.TB) *echoProvider {
	t.Helper()
	p := &echoProvider{}
	p.srv = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(func() { p.srv.CloseClientConnections(); p.srv.Close() })
	return p
}

func (p *echoProvider) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	p.got = append(p.got, received{r.URL.Path, string(body), r.Header.Clone()})
	reply := p.reply
	p.mu.Unlock()
	if reply != nil && reply(w, r, body) {
		return
	}
	echo(w, r.URL.Path, body)
}

func (p *echoProvider) calls() []received {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.got)
}

func (p *echoProvider) count() int { return len(p.calls()) }

func (p *echoProvider) last(t testing.TB) received {
	t.Helper()
	all := p.calls()
	if len(all) == 0 {
		t.Fatal("the provider received nothing")
	}
	return all[len(all)-1]
}

func (p *echoProvider) answer(f func(w http.ResponseWriter, r *http.Request, body []byte) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reply = f
}

// stringOf is the text of a content: a string, or the text members of its parts joined.
func stringOf(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var out []string
		for _, x := range c {
			if s, ok := x.(string); ok {
				out = append(out, s)
			} else if m, ok := x.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					out = append(out, s)
				}
			}
		}
		return strings.Join(out, " ")
	}
	return ""
}

// lastUser is the text of the last user turn of a request of messages or of input.
func lastUser(req map[string]any) string {
	if s, ok := req["input"].(string); ok {
		return s
	}
	for _, member := range []string{"messages", "input"} {
		list, _ := req[member].([]any)
		for i := len(list) - 1; i >= 0; i-- {
			if m, ok := list[i].(map[string]any); ok && m["role"] == "user" {
				return stringOf(m["content"])
			}
		}
	}
	return ""
}

// pieces cuts a text into pieces of a few characters, so that a token arrives in several events.
func pieces(s string) (out []string) {
	for len(s) > 0 {
		n := 0
		for i := 0; i < 3 && n < len(s); i++ {
			_, size := utf8.DecodeRuneInString(s[n:])
			n += size
		}
		out, s = append(out, s[:n]), s[n:]
	}
	return out
}

// jsonOf writes a value with the brackets of a token as they are.
func jsonOf(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

type sse struct{ w http.ResponseWriter }

func (s sse) start() {
	s.w.Header().Set("Content-Type", "text/event-stream")
	s.w.WriteHeader(http.StatusOK)
}

func (s sse) send(event string, data any) {
	out := ""
	if event != "" {
		out = "event: " + event + "\n"
	}
	if d, ok := data.(string); ok {
		out += "data: " + d + "\n\n"
	} else {
		out += "data: " + jsonOf(data) + "\n\n"
	}
	_, _ = io.WriteString(s.w, out)
	_ = http.NewResponseController(s.w).Flush()
}

func echo(w http.ResponseWriter, path string, body []byte) {
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	text, model, stream := lastUser(req), req["model"], req["stream"] == true
	s := sse{w}
	whole := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, jsonOf(v))
	}
	switch {
	case strings.HasSuffix(path, "/embeddings"):
		whole(obj{"object": "list", "model": model, "data": []obj{{"object": "embedding", "index": 0, "embedding": []float64{0.5}}},
			"usage": obj{"prompt_tokens": 3, "total_tokens": 3}})
	case strings.HasSuffix(path, "/count_tokens"):
		whole(obj{"input_tokens": 7})
	case strings.HasSuffix(path, "/chat/completions"):
		chunk := func(delta obj, finish any) obj {
			return obj{"id": "chatcmpl-1", "object": "chat.completion.chunk", "created": 1, "model": model,
				"choices": []obj{{"index": 0, "delta": delta, "finish_reason": finish}}}
		}
		if !stream {
			whole(obj{"id": "chatcmpl-1", "object": "chat.completion", "created": 1, "model": model,
				"choices": []obj{{"index": 0, "message": obj{"role": "assistant", "content": text}, "finish_reason": "stop"}},
				"usage":   obj{"prompt_tokens": 3, "completion_tokens": 3, "total_tokens": 6}})
			return
		}
		s.start()
		s.send("", chunk(obj{"role": "assistant"}, nil))
		for _, p := range pieces(text) {
			s.send("", chunk(obj{"content": p}, nil))
		}
		s.send("", chunk(obj{}, "stop"))
		s.send("", "[DONE]")
	case strings.HasSuffix(path, "/responses"):
		part := obj{"type": "output_text", "text": text, "annotations": []any{}}
		item := obj{"type": "message", "id": "msg_1", "status": "completed", "role": "assistant", "content": []obj{part}}
		done := obj{"id": "resp_1", "object": "response", "created_at": 1, "status": "completed", "model": model,
			"instructions": req["instructions"], "output": []obj{item},
			"usage": obj{"input_tokens": 3, "output_tokens": 3, "total_tokens": 6}}
		if !stream {
			whole(done)
			return
		}
		s.start()
		n := 0
		event := func(name string, members obj) {
			members["type"], members["sequence_number"] = name, n
			n++
			s.send(name, members)
		}
		started := obj{"id": "resp_1", "object": "response", "created_at": 1, "status": "in_progress", "model": model,
			"instructions": req["instructions"], "output": []any{}}
		event("response.created", obj{"response": started})
		event("response.output_item.added", obj{"output_index": 0, "item": obj{"type": "message", "id": "msg_1", "role": "assistant", "content": []any{}}})
		event("response.content_part.added", obj{"item_id": "msg_1", "output_index": 0, "content_index": 0, "part": obj{"type": "output_text", "text": "", "annotations": []any{}}})
		for _, p := range pieces(text) {
			event("response.output_text.delta", obj{"item_id": "msg_1", "output_index": 0, "content_index": 0, "delta": p})
		}
		event("response.output_text.done", obj{"item_id": "msg_1", "output_index": 0, "content_index": 0, "text": text})
		event("response.content_part.done", obj{"item_id": "msg_1", "output_index": 0, "content_index": 0, "part": part})
		event("response.output_item.done", obj{"output_index": 0, "item": item})
		event("response.completed", obj{"response": done})
	case strings.HasSuffix(path, "/messages"):
		if !stream {
			whole(obj{"id": "msg_1", "type": "message", "role": "assistant", "model": model, "content": []obj{{"type": "text", "text": text}},
				"stop_reason": "end_turn", "usage": obj{"input_tokens": 3, "output_tokens": 3}})
			return
		}
		s.start()
		s.send("message_start", obj{"type": "message_start", "message": obj{"id": "msg_1", "type": "message", "role": "assistant",
			"model": model, "content": []any{}, "usage": obj{"input_tokens": 3, "output_tokens": 1}}})
		s.send("content_block_start", obj{"type": "content_block_start", "index": 0, "content_block": obj{"type": "text", "text": ""}})
		for _, p := range pieces(text) {
			s.send("content_block_delta", obj{"type": "content_block_delta", "index": 0, "delta": obj{"type": "text_delta", "text": p}})
		}
		s.send("content_block_stop", obj{"type": "content_block_stop", "index": 0})
		s.send("message_delta", obj{"type": "message_delta", "delta": obj{"stop_reason": "end_turn"}, "usage": obj{"output_tokens": 3}})
		s.send("message_stop", obj{"type": "message_stop"})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// ask is one request that reached the recognizer.
type ask struct {
	at    time.Time
	texts []string
}

// askedRecognizer is the fake recognizer of the vault tests behind a server that records each request, answers the
// probe, and can take time for each character.
type askedRecognizer struct {
	*fakeRecognizer
	mu          sync.Mutex
	asks        []ask
	perChar     time.Duration
	inFlight    int
	maxInFlight int
}

func newAskedRecognizer(t testing.TB) *askedRecognizer {
	t.Helper()
	a := &askedRecognizer{fakeRecognizer: &fakeRecognizer{catalogue: apitest.NewRecognizerCatalogue()}}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"contract":"1.0","engine":{"name":"pandokos-recognizer","version":"0.7.0"},`+
				`"model":{"name":"test-model","digest":"`+fakeDigest+`"},"languages":["it"],"kinds":["person","address","other"],`+
				`"parameters":{"part_chars":400,"part_overlap":80,"floor":0.05},`+
				`"limits":{"max_body_bytes":1048576,"max_texts":256,"max_text_chars":20000,"max_total_chars":60000}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var req struct{ Texts []string }
		_ = json.Unmarshal(body, &req)
		chars := 0
		for _, s := range req.Texts {
			chars += utf8.RuneCountInString(s)
		}
		a.mu.Lock()
		a.asks = append(a.asks, ask{time.Now(), req.Texts})
		a.inFlight++
		a.maxInFlight = max(a.maxInFlight, a.inFlight)
		wait := a.perChar * time.Duration(chars)
		a.mu.Unlock()
		defer func() {
			a.mu.Lock()
			a.inFlight--
			a.mu.Unlock()
		}()
		select {
		case <-time.After(wait):
		case <-r.Context().Done():
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		a.serve(w, r)
	}))
	t.Cleanup(func() { a.srv.CloseClientConnections(); a.srv.Close() })
	return a
}

func (a *askedRecognizer) slow(perChar time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.perChar = perChar
}

func (a *askedRecognizer) asked() []ask {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.asks)
}

func (a *askedRecognizer) most() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.maxInFlight
}

// saw reports whether a text the recognizer was given holds s.
func (a *askedRecognizer) saw(s string) bool {
	for _, x := range a.asked() {
		for _, text := range x.texts {
			if strings.Contains(text, s) {
				return true
			}
		}
	}
	return false
}

// gw is a world with a catalogue pointed at the provider of the test and a gateway process.
type gw struct {
	*world
	ai     *askedRecognizer
	up     *echoProvider
	proc   *instance.Process
	client *http.Client
}

// account is a service account that calls models.
type account struct{ id, key string }

// newGateway makes the world, its catalogue and a gateway process with the extra environment.
func newGateway(t *testing.T, env ...string) *gw {
	t.Helper()
	ai := newAskedRecognizer(t)
	d := newDB(t)
	s := newServer(t, d, ai.fakeRecognizer)
	d.CompleteUpgrade(t)
	g := &gw{world: worldOn(t, d, s), ai: ai, up: newEchoProvider(t), client: &http.Client{Timeout: 2 * time.Minute}}
	g.rec = ai.fakeRecognizer
	g.catalogue(t)
	g.proc = g.start(t, env...)
	return g
}

func (g *gw) catalogue(t *testing.T) {
	t.Helper()
	ctx := ctxFor(t)
	c := g.api.Client(g.api.PlatformKey())
	for _, provider := range []string{"openai", "anthropic"} {
		if _, err := c.UpdateEndpoint(ctx, adminapi.UpdateEndpointInput{Provider: provider, Endpoint: "default",
			Body: adminapi.EndpointUpdate{BaseURL: adminapi.Some(g.up.srv.URL), Private: adminapi.Some(true)}}); err != nil {
			t.Fatalf("the endpoint of %s: %v", provider, err)
		}
		g.api.Credential(t, g.tid, g.owner, provider, "main")
	}
	g.models(t)
}

func (g *gw) models(t *testing.T) {
	t.Helper()
	c := g.api.Client(g.api.PlatformKey())
	for provider, names := range map[string][]string{"openai": {chatModel, smallModel}, "anthropic": {claudeModel}} {
		for _, name := range names {
			if _, err := c.CreateModel(ctxFor(t), adminapi.CreateModelInput{Body: adminapi.ModelCreate{Provider: provider, Name: name,
				Availability: adminapi.ModelAvailabilityAll}}); err != nil {
				t.Fatalf("model %s: %v", name, err)
			}
		}
	}
}

// start runs one more gateway process on the database of the world.
func (g *gw) start(t *testing.T, env ...string) *instance.Process {
	t.Helper()
	base := append(g.d.Env(t), "PANDOKOS_LOG_LEVEL=debug", "PANDOKOS_SHUTDOWN_DRAIN_TIMEOUT=2s",
		"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS="+g.ai.srv.URL)
	p := instance.Build(t).Serve(t, append(base, env...))
	p.Ready(t)
	return p
}

// account makes a service account that may call models.
func (g *gw) account(t *testing.T) account {
	t.Helper()
	id, c := g.caller(t, perm.ModelInvoke, perm.CredentialUse)
	return account{id, c.Key}
}

// bound makes an account that follows a policy of these members, written under a new name.
func (g *gw) bound(t *testing.T, policy obj) account {
	t.Helper()
	name := apitest.UniqueName("p")
	g.putPolicy(t, name, policy)
	a := g.account(t)
	g.bind(t, a.id, obj{"policy": name})
	return a
}

// emails is a policy of e-mail addresses alone; withNames adds the names of people. The calls of these tests name a
// scope only where it is what they look at, so the policies do not require one.
func emails() obj    { return obj{"kinds": []string{"email"}, "scope_required": false} }
func withNames() obj { return obj{"kinds": []string{"email", "person"}, "scope_required": false} }

// address is an invented e-mail address of this number.
func address(n int) string {
	return strings.Join([]string{"persona" + strconv.Itoa(n), "esempio.test"}, "@")
}

// reply is what a caller got.
type reply struct {
	status int
	header http.Header
	body   string
}

func (r reply) code() string { return r.header.Get(errorHeader) }

func (g *gw) request(ctx context.Context, p *instance.Process, a account, path string, body any, hdr ...string) (*http.Response, error) {
	var raw []byte
	if s, ok := body.(string); ok {
		raw = []byte(s)
	} else {
		raw = []byte(jsonOf(body))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+p.Inference+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.key)
	req.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(path, "/anthropic/") {
		req.Header.Set("Anthropic-Version", "2023-06-01")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	return g.client.Do(req)
}

// call posts to the gateway of the world. hdr is pairs of a header name and its value.
func (g *gw) call(t testing.TB, a account, path string, body any, hdr ...string) reply {
	t.Helper()
	return g.callOn(t, g.proc, a, path, body, hdr...)
}

func (g *gw) callOn(t testing.TB, p *instance.Process, a account, path string, body any, hdr ...string) reply {
	t.Helper()
	res, err := g.request(context.Background(), p, a, path, body, hdr...)
	if err != nil {
		t.Errorf("the call: %v", err)
		return reply{header: http.Header{}}
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		t.Errorf("reading the answer: %v", err)
	}
	return reply{res.StatusCode, res.Header, string(out)}
}

func userTurn(text string) []obj { return []obj{{"role": "user", "content": text}} }

// bodyFor is a request of one user turn for the operation of the path.
func bodyFor(path, text string, stream bool) obj {
	var b obj
	switch path {
	case chatPath:
		b = obj{"model": chatModel, "messages": userTurn(text)}
	case respPath:
		b = obj{"model": chatModel, "input": text}
	case embPath:
		return obj{"model": chatModel, "input": text}
	case countPath:
		return obj{"model": claudeModel, "messages": userTurn(text)}
	case msgPath:
		b = obj{"model": claudeModel, "max_tokens": 100, "messages": userTurn(text)}
	}
	if stream {
		b["stream"] = true
	}
	return b
}

// textOf is the text a client reads in an answer, whole or stream.
func textOf(path string, r reply) string {
	var out strings.Builder
	read := func(v map[string]any) {
		at := func(m map[string]any, name string) map[string]any { x, _ := m[name].(map[string]any); return x }
		list := func(m map[string]any, name string) []any { x, _ := m[name].([]any); return x }
		switch {
		case path == chatPath:
			for _, c := range list(v, "choices") {
				m, _ := c.(map[string]any)
				for _, member := range []string{"delta", "message"} {
					out.WriteString(stringOf(at(m, member)["content"]))
				}
			}
		case path == respPath && v["type"] == "response.output_text.delta":
			out.WriteString(stringOf(v["delta"]))
		case path == respPath && v["object"] == "response":
			for _, item := range list(v, "output") {
				m, _ := item.(map[string]any)
				out.WriteString(stringOf(m["content"]))
			}
		case path == msgPath && v["type"] == "content_block_delta":
			out.WriteString(stringOf(at(v, "delta")["text"]))
		case path == msgPath && v["type"] == "message":
			out.WriteString(stringOf(v["content"]))
		}
	}
	if !strings.HasPrefix(r.header.Get("Content-Type"), "text/event-stream") {
		var v map[string]any
		_ = json.Unmarshal([]byte(r.body), &v)
		read(v)
		return out.String()
	}
	lines := bufio.NewScanner(strings.NewReader(r.body))
	lines.Buffer(nil, 1<<24)
	for lines.Scan() {
		if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok && data != "[DONE]" {
			var v map[string]any
			_ = json.Unmarshal([]byte(data), &v)
			read(v)
		}
	}
	return out.String()
}

// leftInClear ends the test when the provider received one of the values. The failure names a position and no
// value.
func (g *gw) leftInClear(t testing.TB, values ...string) {
	t.Helper()
	for n, c := range g.up.calls() {
		for i, v := range values {
			if strings.Contains(c.body, v) {
				t.Fatalf("the provider received value %d in clear in its request %d", i, n)
			}
		}
	}
}

// served demands a protected answer: status 200, the header, no value at the provider.
func (g *gw) served(t testing.TB, what string, r reply, values ...string) {
	t.Helper()
	if r.status != http.StatusOK {
		t.Fatalf("%s: %d %q, want 200", what, r.status, r.code())
	}
	g.leftInClear(t, values...)
	if got := r.header.Get(protectionHeader); got != "protected" {
		t.Fatalf("%s: the header of protection is %q, want protected", what, got)
	}
}

// refusedCall demands a refusal and that nothing reached the provider since before.
func (g *gw) refusedCall(t testing.TB, what string, r reply, before int, status int, code string) {
	t.Helper()
	if n := g.up.count() - before; n != 0 {
		t.Errorf("%s: the provider received %d requests", what, n)
	}
	if r.status != status || r.code() != code {
		t.Errorf("%s: %d %q, want %d %q", what, r.status, r.code(), status, code)
	}
}

func (g *gw) unavailable(t testing.TB, what string, r reply, before int) {
	t.Helper()
	g.refusedCall(t, what, r, before, http.StatusServiceUnavailable, "protection_unavailable")
}

// usage is the usage record of the newest call of an account.
type usageRow struct {
	Protection                       *string
	Protected, Restored, NotRestored *int
	Audited                          *bool
	Outcome, ErrorCode               string
}

// records returns the usage records of the account, the oldest first, once there are n of them.
func (g *gw) records(t testing.TB, a account, n int) (out []usageRow) {
	t.Helper()
	testutil.Eventually(t, 20*time.Second, "the usage records", func() bool {
		return g.count(t, `SELECT count(*)::int FROM pandokos.usage_record WHERE principal_id = $1`, a.id) >= n
	})
	rows, err := g.api.Super(t).Query(ctxFor(t), `SELECT protection, values_protected, tokens_restored, tokens_not_restored,
		restoration_audited, outcome, coalesce(error_code, '') FROM pandokos.usage_record WHERE principal_id = $1
		ORDER BY started_at, id`, a.id)
	if err != nil {
		t.Fatalf("the usage records: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var u usageRow
		if err := rows.Scan(&u.Protection, &u.Protected, &u.Restored, &u.NotRestored, &u.Audited, &u.Outcome, &u.ErrorCode); err != nil {
			t.Fatal(err)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("the usage records: %v", err)
	}
	return out
}

func word(p *string) string {
	if p == nil {
		return "null"
	}
	return *p
}

func number(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// auditRows is the tenant's audit rows, the oldest first, each as one text of all its columns.
func (g *gw) auditRows(t testing.TB) (out []string) {
	t.Helper()
	rows, err := g.api.Super(t).Query(ctxFor(t), `SELECT to_jsonb(a)::text FROM pandokos.audit_event a
		WHERE a.tenant_id = $1::uuid ORDER BY occurred_at, id`, g.tid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, strings.ReplaceAll(strings.ReplaceAll(s, `\u003c`, "<"), `\u003e`, ">"))
	}
	return out
}

// restorationRows are the audit rows written since before that hold a token.
func (g *gw) restorationRows(t testing.TB, before int) (out []string) {
	t.Helper()
	for _, row := range g.auditRows(t)[before:] {
		if strings.Contains(row, "<EMAIL_") || strings.Contains(row, "<NAME_") {
			out = append(out, row)
		}
	}
	return out
}

func (g *gw) super(t testing.TB, sql string, args ...any) {
	t.Helper()
	g.exec(t, sql, args...)
}

// revoke takes a privilege from the gateway role, and returns what gives it back. The migrations grant to the group
// role, of which the user of the process is a member: the privilege is taken there.
func (g *gw) revoke(t testing.TB, privilege, object string) (restore func()) {
	t.Helper()
	role := pgx.Identifier{"pandokos_gateway"}.Sanitize()
	g.exec(t, "REVOKE "+privilege+" ON "+object+" FROM "+role)
	return func() { g.exec(t, "GRANT "+privilege+" ON "+object+" TO "+role) }
}

// relay is a TCP relay to the database that a test can cut.
type relay struct {
	l     net.Listener
	to    string
	mu    sync.Mutex
	down  bool
	conns []net.Conn
}

func newRelay(t testing.TB, to string) *relay {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &relay{l: l, to: to}
	t.Cleanup(func() { _ = l.Close(); r.cut(true) })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			r.mu.Lock()
			if r.down {
				r.mu.Unlock()
				_ = c.Close()
				continue
			}
			u, err := net.Dial("tcp", r.to)
			if err != nil {
				r.mu.Unlock()
				_ = c.Close()
				continue
			}
			r.conns = append(r.conns, c, u)
			r.mu.Unlock()
			go func() { _, _ = io.Copy(u, c); _ = u.Close() }()
			go func() { _, _ = io.Copy(c, u); _ = c.Close() }()
		}
	}()
	return r
}

func (r *relay) cut(down bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.down = down
	if down {
		for _, c := range r.conns {
			_ = c.Close()
		}
		r.conns = nil
	}
}

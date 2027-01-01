package topology

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/pandokos/pandokos/internal/kernel/vault/transittest"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/otlptest"
	"github.com/pandokos/pandokos/test/personal"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// The behaviours of the two servers of the failure test.
const (
	pass int32 = iota
	down
	slow
	garbage
	echoing
	held
	providerError
	cut
	hang
	stall
)

type switched struct {
	mu      sync.Mutex
	mode    int32
	after   int // the events a cut or a stalled stream sends
	asked   int
	release chan struct{}
}

func (s *switched) set(mode int32, after int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode, s.after = mode, after
	s.release = make(chan struct{})
}

func (s *switched) now() (int32, int, chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked++
	return s.mode, s.after, s.release
}

func (s *switched) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked
}

// failingRecognizer stands in front of the recognizer of the test and fails as it is told.
func failingRecognizer(t *testing.T, real *personal.Recognizer) (*httptest.Server, *switched) {
	t.Helper()
	address := strings.TrimPrefix(real.Env()[0], "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=")
	s := &switched{release: make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mode, _, release := s.now()
		switch mode {
		case down:
			panic(http.ErrAbortHandler)
		case slow:
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		case garbage:
			_, _ = io.WriteString(w, "no answer at all")
			return
		case echoing:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write(body)
			return
		case held:
			<-release
		}
		req, err := http.NewRequestWithContext(context.Background(), r.Method, address+r.URL.Path, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header = r.Header.Clone()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	t.Cleanup(srv.Close)
	return srv, s
}

// failingProvider answers chat completions with the text of the last message, so tokens come back as they arrived,
// or fails as it is told.
type failingProvider struct {
	switched
	srv      *httptest.Server
	received [][]byte
}

func newFailingProvider(t *testing.T) *failingProvider {
	t.Helper()
	p := &failingProvider{switched: switched{release: make(chan struct{})}}
	p.srv = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *failingProvider) requests() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([][]byte(nil), p.received...)
}

func (p *failingProvider) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if r.Method != http.MethodPost {
		_, _ = io.WriteString(w, `{"object":"list","data":[]}`)
		return
	}
	p.mu.Lock()
	p.received = append(p.received, body)
	p.mu.Unlock()
	var req struct {
		Stream   bool
		Messages []struct{ Content string }
	}
	_ = json.Unmarshal(body, &req)
	text := ""
	if n := len(req.Messages); n > 0 {
		text = req.Messages[n-1].Content
	}
	mode, after, release := p.now()
	wait := func() {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case mode == providerError:
		w.WriteHeader(http.StatusBadRequest)
		b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": "refused: " + string(body), "type": "invalid_request_error"}})
		_, _ = w.Write(b)
	case mode == hang:
		wait()
	case !req.Stream:
		b, _ := json.Marshal(map[string]any{"id": "chatcmpl-1", "object": "chat.completion", "created": 1, "model": "fake-basic",
			"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": text}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 3, "completion_tokens": 3, "total_tokens": 6}})
		_, _ = w.Write(b)
	default:
		w.Header().Set("Content-Type", "text/event-stream")
		var events []string
		send := func(delta map[string]any, finish any) {
			b, _ := json.Marshal(map[string]any{"id": "chatcmpl-1", "object": "chat.completion.chunk", "created": 1, "model": "fake-basic",
				"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
			events = append(events, "data: "+string(b)+"\n\n")
		}
		send(map[string]any{"role": "assistant"}, nil)
		for i := 0; i < len(text); {
			// Pieces of a few bytes, so that a token arrives in several events.
			j := min(i+4, len(text))
			for j < len(text) && text[j]&0xC0 == 0x80 {
				j++
			}
			send(map[string]any{"content": text[i:j]}, nil)
			i = j
		}
		send(map[string]any{}, "stop")
		events = append(events, "data: [DONE]\n\n")
		for i, e := range events {
			if (mode == cut || mode == stall) && i == after {
				if mode == stall {
					wait()
				}
				panic(http.ErrAbortHandler)
			}
			_, _ = io.WriteString(w, e)
			_ = http.NewResponseController(w).Flush()
		}
	}
}

// protectedAnswer is what the caller of a protected call got.
type protectedAnswer struct {
	status  int
	head    http.Header
	body    []byte
	content string // the text of the answer, the pieces of a stream joined
}

func contentOf(body []byte) string {
	var out strings.Builder
	for _, line := range strings.Split(string(body), "\n") {
		var doc struct {
			Choices []struct {
				Delta, Message struct{ Content string }
			}
		}
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &doc) == nil && len(doc.Choices) > 0 {
			out.WriteString(doc.Choices[0].Delta.Content + doc.Choices[0].Message.Content)
		}
	}
	return out.String()
}

// head is what a cut can leave of a token that was being held: its start, never closed.
var head = regexp.MustCompile(`^<[A-Z]*(_[0-9]*)?$`)

// startOf says whether what arrived of a cut stream is the start of the restored text, which may end in the start of
// a token where one of its values stands.
func startOf(got string, values []personal.Value, text string) bool {
	i := strings.IndexByte(got, '<')
	if i < 0 {
		return strings.HasPrefix(text, got)
	}
	rest, ok := strings.CutPrefix(text, got[:i])
	// A name is a token for each of its words.
	return ok && head.MatchString(got[i:]) && slices.ContainsFunc(values, func(v personal.Value) bool {
		return slices.ContainsFunc(strings.Fields(v.Text), func(word string) bool { return strings.HasPrefix(rest, word) })
	})
}

// TestPersonalFailures is T-2089: protected calls while something outside the product fails, each followed by the
// search of everything the installation wrote. It is not parallel: it takes the database away.
func TestPersonalFailures(t *testing.T) {
	dbtest.Require(t)
	db := dbtest.New(t)
	database := valkeytest.NewProxy(t, net.JoinHostPort(db.Host, strconv.Itoa(db.Port)))
	keys := transittest.New(t)
	kek := vaulttest.Transit(t, keys, vaulttest.TransitSetup{})
	// In front of the key service: it can refuse to open a data key, repeating in its error what it was asked.
	var refuseKeys atomic.Bool
	target, err := url.Parse(keys.URL())
	if err != nil {
		t.Fatal(err)
	}
	forward := httputil.NewSingleHostReverseProxy(target)
	front := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if refuseKeys.Load() && strings.Contains(r.URL.Path, "/decrypt/") {
			body, _ := io.ReadAll(r.Body)
			rw.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(rw).Encode(map[string]any{"errors": []string{"permission denied: " + string(body)}})
			return
		}
		forward.ServeHTTP(rw, r)
	}))
	t.Cleanup(front.Close)
	collector := otlptest.New(t)
	recognizer := personal.NewRecognizer(t)
	detector, recognizing := failingRecognizer(t, recognizer)
	provider := newFailingProvider(t)
	env := []string{
		"PANDOKOS_DATABASE_ADDRESS=" + database.Addr(),
		"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=" + detector.URL,
		"PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_REQUEST_TIMEOUT=2s",
		"PANDOKOS_VAULT_KEK_PROVIDER=transit",
		"PANDOKOS_VAULT_KEK_TRANSIT_ADDRESS=" + front.URL,
		"PANDOKOS_VAULT_KEK_TRANSIT_MOUNT=" + kek.Mount, "PANDOKOS_VAULT_KEK_TRANSIT_KEY_NAME=" + kek.Key,
		"PANDOKOS_VAULT_KEK_TRANSIT_AUTH_METHOD=token", "PANDOKOS_VAULT_KEK_TRANSIT_AUTH_TOKEN_FILE=" + kek.TokenFile,
		"PANDOKOS_TELEMETRY_OTLP_ENDPOINT=" + collector.URL().String(), "PANDOKOS_TELEMETRY_METRICS_OTLP=true",
		"PANDOKOS_TELEMETRY_METRICS_EXPORT_INTERVAL=5s", "PANDOKOS_TELEMETRY_OTLP_TIMEOUT=2s",
	}
	w := NewCustom(t, Custom{Database: db, Env: env})
	c := personal.NewCanary()
	w.Inst.Canaries.AddSearch(c)
	w.Inst.Canaries.Add(kek.Token)
	adm := w.Start("admin")
	w.Catalogue()
	wk := w.Start("worker")
	a := w.AddTenant("failures")
	w.CLI(w.Inst.PlatformKey, "endpoint", "update", "--base-url", provider.srv.URL, "--private", "openai", "default")
	w.Tenants.ReenterCredential(a)
	client := &http.Client{Timeout: 30 * time.Second}
	req, _ := http.NewRequest(http.MethodPut, "http://"+adm.Admin+"/v1/tenants/"+a.ID+"/pseudonymization/policies/main",
		strings.NewReader(`{"default":true,"kinds":["person","email"]}`))
	req.Header.Set("Authorization", "Bearer "+fixture.ReadTrim(a.Admin))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		t.Fatalf("the policy: %d", resp.StatusCode)
	}

	// The values of each scope: a name that the recognizer finds and an address of e-mail.
	values := map[string][]personal.Value{}
	of := func(scope string) []personal.Value {
		if v, ok := values[scope]; ok {
			return v
		}
		set := personal.For("failures", scope)
		v := []personal.Value{set.Value(personal.Unknown), set.Value(personal.Email)}
		values[scope] = v
		recognizer.Person(v[0].Text)
		recognizer.Canonical("email", v[1].Text, v[1].Text)
		c.Plant(v...)
		return v
	}
	var errorAnswers bytes.Buffer
	var gw *instance.Process
	start := func() { gw = w.Start("gateway") }
	// call makes a protected call of the scope; it gives no error for a stream that the other side cuts.
	call := func(ctx context.Context, scope string, stream bool, model string, seen func(string)) protectedAnswer {
		t.Helper()
		v := of(scope)
		body, _ := json.Marshal(map[string]any{"model": model, "stream": stream,
			"messages": []any{map[string]any{"role": "user", "content": "scrive " + v[0].Text + " a " + v[1].Text + " oggi e poi ancora domani"}}})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+gw.Inference+"/openai/v1/chat/completions", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+a.Key)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Pandokos-Scope", scope)
		resp, err := client.Do(req)
		if err != nil {
			return protectedAnswer{}
		}
		defer resp.Body.Close()
		out := protectedAnswer{status: resp.StatusCode, head: resp.Header}
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			out.body = append(out.body, buf[:n]...)
			if seen != nil {
				seen(contentOf(out.body))
			}
			if err != nil {
				break
			}
		}
		out.content = contentOf(out.body)
		if out.status >= 400 {
			errorAnswers.Write(answer(out.head, out.body))
		}
		return out
	}
	model := fakeprovider.ModelBasic
	ordinary := func(ctx context.Context, scope string, stream bool) protectedAnswer {
		t.Helper()
		return call(ctx, scope, stream, model, nil)
	}
	whole := func(scope string) string {
		v := of(scope)
		return "scrive " + v[0].Text + " a " + v[1].Text + " oggi e poi ancora domani"
	}
	ctx := context.Background()
	var killed []*instance.Process

	// search reads everything the installation wrote so far; what the provider received holds no value either.
	search := func(label string) {
		t.Helper()
		out := map[string][]byte{"error answers": errorAnswers.Bytes()}
		for i, p := range append([]*instance.Process{adm, wk, gw}, killed...) {
			out[fmt.Sprintf("process %d", i)] = []byte(p.Stdout.String() + p.Stderr.String())
		}
		var provided, telemetry, service, counters bytes.Buffer
		for _, b := range provider.requests() {
			provided.Write(b)
			provided.WriteByte('\n')
		}
		for _, r := range collector.Requests() {
			telemetry.Write(answer(r.Header, r.Body))
		}
		for _, r := range keys.Requests() {
			service.Write(answer(r.Header, r.Body))
		}
		for k, v := range w.Valkey.Keys(t) {
			fmt.Fprintf(&counters, "%s %s\n", k, v)
		}
		out["the provider"], out["telemetry"], out["the key service"], out["the counters"] = provided.Bytes(), telemetry.Bytes(), service.Bytes(), counters.Bytes()
		out["the columns"], _ = everyColumn(t, db.Super(t), nil, nil)
		// The administration may refuse for a moment after the key service or the database came back.
		testutil.Eventually(t, time.Minute, "the administration after "+label, func() bool {
			code, _, _ := w.Inst.Bin.Run(t, []string{"PANDOKOS_CLI_SERVER=http://" + adm.Admin, "PANDOKOS_CLI_KEY_FILE=" + a.Admin},
				"usage", "export", "--tenant", a.ID)
			return code == 0
		})
		for _, args := range [][]string{{"usage", "export"}, {"audit", "export"}, {"event", "export"}} {
			out[args[0]+" export"] = []byte(w.CLI(a.Admin, append(args, "--tenant", a.ID)...))
		}
		for source, data := range out {
			for _, problem := range c.Find(data) {
				t.Errorf("after %s: %s: %s", label, source, problem)
			}
		}
	}
	refused := func(label string, got protectedAnswer, before int) {
		t.Helper()
		if got.status != http.StatusServiceUnavailable || !bytes.Contains(got.body, []byte("protection_unavailable")) {
			t.Errorf("%s: status %d, want 503 protection_unavailable: %s", label, got.status, got.body)
		}
		if n := len(provider.requests()) - before; n != 0 {
			t.Errorf("%s: the provider received %d requests", label, n)
		}
	}
	succeeds := func(label, scope string, stream bool) protectedAnswer {
		t.Helper()
		got := ordinary(ctx, scope, stream)
		if got.status != http.StatusOK || got.content != whole(scope) {
			t.Fatalf("%s: status %d, and the answer is the restored text: %t", label, got.status, got.content == whole(scope))
		}
		return got
	}
	super := db.Super(t)
	count := func(query string, args ...any) (n int) {
		t.Helper()
		if err := super.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// F-1: the key service refuses to open a data key. The gateway keeps an opened data key for one second, so the
	// call has to open that of the vault again; the credential of the provider is still in its memory.
	gw = w.Start("gateway", "PANDOKOS_CACHE_DATA_KEY_TTL=1s")
	succeeds("before F-1", "f-one", false)
	refuseKeys.Store(true)
	time.Sleep(2 * time.Second)
	before := len(provider.requests())
	refused("F-1", ordinary(ctx, "f-one", false), before)
	refuseKeys.Store(false)
	search("F-1")
	w.Stop(gw)
	start()

	// F-2: the database goes away in the middle of a call, and comes back.
	succeeds("before F-2", "f-one", false)
	before = len(provider.requests())
	recognizing.set(held, 0)
	asked := recognizing.count()
	done := make(chan protectedAnswer)
	of("f-two")
	go func() { done <- ordinary(ctx, "f-two", false) }()
	testutil.Eventually(t, 10*time.Second, "the call at the recognizer", func() bool { return recognizing.count() > asked })
	database.Set(valkeytest.Cut)
	close(recognizing.release)
	got := <-done
	database.Set(valkeytest.Pass)
	recognizing.set(pass, 0)
	refused("F-2", got, before)
	if n := count(`SELECT count(*) FROM pandokos.pseudonymization_entry e JOIN pandokos.pseudonymization_scope s
		ON s.tenant_id = e.tenant_id AND s.id = e.scope_id WHERE s.name = 'f-two'`); n != 0 {
		t.Errorf("F-2: the scope holds %d entries of the call that failed", n)
	}
	testutil.Eventually(t, 30*time.Second, "the database again", func() bool { return ordinary(ctx, "f-two", false).status == http.StatusOK })
	search("F-2")

	// F-3: the recognizer is down, slow, answers bytes that are no answer, repeats its request in an error.
	for i, mode := range []int32{down, slow, garbage, echoing} {
		name := []string{"down", "slow", "garbage", "echo"}[i]
		recognizing.set(mode, 0)
		before = len(provider.requests())
		refused("F-3 "+name, ordinary(ctx, "f-three-"+name, false), before)
		close(recognizing.release)
	}
	recognizing.set(pass, 0)
	search("F-3")

	// F-4: the provider repeats the prompt in an error, cuts a stream at each event, hangs.
	succeeds("before F-4", "f-four-other", false)
	succeeds("before F-4", "f-four", true)
	foreign := of("f-four-other")
	onlyOwn := func(label string, got protectedAnswer) {
		t.Helper()
		if len(personal.Search(got.body, foreign)) > 0 || len(personal.Search([]byte(got.content), foreign)) > 0 {
			t.Errorf("%s: the answer holds a value of another scope", label)
		}
	}
	provider.set(providerError, 0)
	got = ordinary(ctx, "f-four", false)
	onlyOwn("F-4 error", got)
	if got.status != http.StatusBadRequest {
		t.Errorf("F-4 error: status %d", got.status)
	}
	text := whole("f-four")
	for after := 0; after < len(text)/4+3; after++ {
		provider.set(cut, after)
		got = ordinary(ctx, "f-four", true)
		onlyOwn("F-4 cut", got)
		if !startOf(got.content, of("f-four"), text) {
			t.Errorf("F-4: cut after %d events: the answer is not a start of the text", after)
		}
	}
	provider.set(hang, 0)
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	onlyOwn("F-4 hang", ordinary(short, "f-four", false))
	cancel()
	close(provider.release)
	provider.set(pass, 0)
	search("F-4")

	// F-5: SIGQUIT in the middle of a protected stream: the dump of the goroutines holds no value.
	inTheMiddle := func(label, scope string, stop func()) protectedAnswer {
		t.Helper()
		// Enough events for the first token, and not the end of the text.
		provider.set(stall, 12)
		value := of(scope)[0].Text
		var once sync.Once
		got := call(ctx, scope, true, model, func(content string) {
			if strings.Contains(content, value) {
				once.Do(stop)
			}
		})
		if !strings.Contains(got.content, value) || bytes.Contains(got.body, []byte("[DONE]")) {
			t.Fatalf("%s: the process did not stop in the middle of a stream of restored values", label)
		}
		close(provider.release)
		provider.set(pass, 0)
		return got
	}
	quit := gw
	inTheMiddle("F-5 SIGQUIT", "f-five-quit", func() { w.Quit(quit) })
	killed = append(killed, quit)
	dump := quit.Stderr.String()
	c.Collect(personal.OutGoroutines, "the dump of the goroutines", []byte(dump))
	c.Control(personal.OutGoroutines, "net/http.(*conn).serve")
	leak := personal.For("failures", "leak").Value(personal.Name)
	c.WriteLeak(personal.OutGoroutines, leak, jsonLine(leak))
	for _, problem := range c.Verify(personal.OutGoroutines) {
		t.Error(problem)
	}
	start()
	search("F-5 SIGQUIT")

	// F-5: a replica killed in the middle of a protected stream. The limit: the caller has restored values, and no
	// audit row and no usage record says so.
	replica := gw
	got = inTheMiddle("F-5 kill", "f-five-kill", func() { w.Kill(replica) })
	killed = append(killed, replica)
	id := got.head.Get(family.HeaderRequestID)
	if id == "" {
		t.Fatal("F-5: the answer names no request")
	}
	start()
	later := succeeds("after the kill", "f-five-kill", false).head.Get(family.HeaderRequestID)
	// Once the records of a later call are written, those of the killed one would be there too.
	testutil.Eventually(t, 30*time.Second, "the records of the later call", func() bool {
		return count(`SELECT count(*) FROM pandokos.audit_event WHERE request_id = $1`, later) > 0 &&
			count(`SELECT count(*) FROM pandokos.usage_record WHERE request_id = $1`, later) > 0
	})
	if n := count(`SELECT count(*) FROM pandokos.audit_event WHERE request_id = $1`, id); n != 0 {
		t.Errorf("F-5: the killed call has %d audit rows: the stated limit no longer holds", n)
	}
	if n := count(`SELECT count(*) FROM pandokos.usage_record WHERE request_id = $1 AND tokens_restored > 0`, id); n != 0 {
		t.Errorf("F-5: %d usage records say that the killed call restored values", n)
	}
	search("F-5 kill")

	// F-7: the destination of the export of the text is down, refused by the egress guard, or answers an error that
	// repeats what it was sent. The call is answered as before, and nothing of the text, tokens included, is in the
	// log or the telemetry of the operator.
	var echoed atomic.Pointer[[]byte]
	echo := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		echoed.Store(&body)
		rw.WriteHeader(http.StatusInternalServerError)
		_, _ = rw.Write(body)
	}))
	t.Cleanup(echo.Close)
	_, echoPort, _ := net.SplitHostPort(echo.Listener.Addr().String())
	gone, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, gonePort, _ := net.SplitHostPort(gone.Addr().String())
	if err := gone.Close(); err != nil {
		t.Fatal(err)
	}
	logged := func() string { return gw.Stdout.String() + gw.Stderr.String() }
	logsBefore, spansBefore := len(logged()), len(collector.Requests())
	since := uint64(time.Now().UnixNano())
	exportTo := func(endpoint string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"export_enabled": true, "export_endpoint": endpoint})
		req, _ := http.NewRequest(http.MethodPatch, "http://"+adm.Admin+"/v1/tenants/"+a.ID+"/pseudonymization/settings", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+fixture.ReadTrim(a.Admin))
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("the setting of the export: %d", resp.StatusCode)
		}
	}
	for _, x := range []struct{ name, endpoint, reason string }{
		{"down", "http://localhost:" + gonePort, `"reason":"unreachable"`},
		// An address that the write of the setting refuses, as a name that resolves inside would be at the connection.
		{"guard", "", `"reason":"blocked_`},
		{"echo", "http://localhost:" + echoPort, `"reason":"status"`},
	} {
		if x.endpoint == "" {
			if _, err := super.Exec(ctx, `UPDATE pandokos.pseudonymization_settings SET export_endpoint = 'https://127.0.0.1:9'`); err != nil {
				t.Fatal(err)
			}
		} else {
			exportTo(x.endpoint)
		}
		testutil.Eventually(t, 30*time.Second, "the line of the export that fails: "+x.name, func() bool {
			succeeds("F-7 "+x.name, "f-seven", false)
			return strings.Contains(logged()[logsBefore:], x.reason)
		})
		succeeds("F-7 "+x.name+" stream", "f-seven", true)
	}
	token := regexp.MustCompile(`<(NAME|SURNAME|EMAIL)_[0-9]+>|<PERSON_[0-9]+[:>]|\\u003c(NAME|SURNAME|EMAIL|PERSON)_[0-9]+`)
	if got := echoed.Load(); got == nil || !token.Match(*got) {
		t.Fatal("F-7: the destination that echoes received no token")
	}
	if token.MatchString(logged()[logsBefore:]) {
		t.Error("F-7: a token of the text is in the log")
	}
	// A control of the search below: the operator's collector has a span of a model call made since.
	testutil.Eventually(t, 30*time.Second, "F-7: a span of the calls at the operator's collector", func() bool {
		return slices.ContainsFunc(collector.Spans(), func(s *tracepb.Span) bool {
			return s.StartTimeUnixNano >= since && slices.ContainsFunc(s.Attributes, func(a *commonpb.KeyValue) bool {
				return a.Key == "gen_ai.operation.name"
			})
		})
	})
	for _, r := range collector.Requests()[spansBefore:] {
		if token.Match(r.Body) || bytes.Contains(r.Body, []byte("gen_ai.input.messages")) {
			t.Error("F-7: the text is in the telemetry of the operator")
		}
	}
	search("F-7")

	// F-6: the audit row of a restoration cannot be written.
	for _, q := range []string{
		`CREATE FUNCTION public.no_restoration() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no row'; END $$`,
		`CREATE TRIGGER no_restoration BEFORE INSERT ON pandokos.audit_event FOR EACH ROW
			WHEN (NEW.action = 'pseudonymization.restore_gateway') EXECUTE FUNCTION public.no_restoration()`,
	} {
		if _, err := super.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	got = ordinary(ctx, "f-six", false)
	if got.status != http.StatusBadGateway || !bytes.Contains(got.body, []byte("restoration_failed")) || len(personal.Search(got.body, of("f-six"))) > 0 {
		t.Errorf("F-6 whole: status %d, and the answer holds a value: %t", got.status, len(personal.Search(got.body, of("f-six"))) > 0)
	}
	got = succeeds("F-6 stream", "f-six", true)
	id = got.head.Get(family.HeaderRequestID)
	testutil.Eventually(t, 30*time.Second, "the usage record of the stream", func() bool {
		return count(`SELECT count(*) FROM pandokos.usage_record WHERE request_id = $1`, id) > 0
	})
	if n := count(`SELECT count(*) FROM pandokos.usage_record WHERE request_id = $1 AND restoration_audited = false`, id); n != 1 {
		t.Error("F-6: the usage record of the stream does not say that its restoration is not audited")
	}
	search("F-6")

}

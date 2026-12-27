//go:build failures

package failures

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
	"github.com/pandokos/pandokos/test/valkeytest"
)

// recognizer is a recognizer of the contract that finds nothing, behind a proxy.
type recognizer struct {
	proxy *valkeytest.Proxy
	// received counts the requests for the spans of texts.
	received atomic.Int64
	// late, in nanoseconds, is how late the answer to such a request is; below zero, there is none.
	late atomic.Int64
}

func newRecognizer(t *testing.T) *recognizer {
	t.Helper()
	rec := &recognizer{}
	release := make(chan struct{})
	model := map[string]any{"name": "test-model", "digest": "sha256:" + strings.Repeat("a", 64)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{"contract": "1.0",
				"engine": map[string]any{"name": "pandokos-recognizer", "version": "0.7.0"}, "model": model,
				"languages": []string{"it"}, "kinds": []string{"person", "address", "other"},
				"parameters": map[string]any{"part_chars": 400, "part_overlap": 80, "floor": 0.05},
				"limits":     map[string]any{"max_body_bytes": 1 << 20, "max_texts": 256, "max_text_chars": 20000, "max_total_chars": 60000}})
			return
		}
		var in struct{ Texts []string }
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &in)
		rec.received.Add(1)
		if late := time.Duration(rec.late.Load()); late != 0 {
			var answerAt <-chan time.Time
			if late > 0 {
				answerAt = time.After(late)
			}
			select {
			case <-answerAt:
			case <-release:
				return
			case <-r.Context().Done():
				return
			}
		}
		results := make([]any, len(in.Texts))
		for i := range results {
			results[i] = map[string]any{"spans": []any{}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": model, "results": results})
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	rec.proxy = valkeytest.NewProxy(t, hostOf(t, srv.URL))
	return rec
}

// namedAccount adds an account of the first tenant whose policy needs the recognizer, and returns its key.
func (w *world) namedAccount() string {
	tb := w.tb
	tb.Helper()
	policy := testutil.WriteSecret(tb, "people", `{"name":"people","kinds":["email","name"],"scope_required":false}`)
	w.cli(w.first.Admin, "pseudonymization", "policy", "apply", "--tenant", w.first.ID, "--file", policy)
	account := fixture.IDOf(tb, w.cli(w.first.Admin, "service-account", "create", "--tenant", w.first.ID, "--role", "inference", "named"))
	w.cli(w.first.Admin, "pseudonymization", "account", "bind", "--tenant", w.first.ID, "--policy", "people", account)
	file := filepath.Join(tb.TempDir(), "named.key")
	w.cli(w.first.Admin, "key", "create", "--tenant", w.first.ID, "--service-account", account, "--key-out", file)
	key := fixture.ReadTrim(file)
	w.inst.Canaries.Add(key)
	return key
}

// recognizerCase is a world whose calls under a policy with names go to a recognizer behind a proxy.
type recognizerCase struct {
	w      *world
	fake   *recognizer
	proxy  *valkeytest.Proxy
	p      *instance.Process
	named  string
	n      atomic.Int64
	mu     sync.Mutex
	served []string
	before int
}

func newRecognizerCase(t *testing.T) *recognizerCase {
	t.Helper()
	fake := newRecognizer(t)
	w := newWorld(t, "PANDOKOS_PSEUDONYMIZATION_RECOGNIZER_ADDRESS=http://"+fake.proxy.Addr())
	c := &recognizerCase{w: w, fake: fake, proxy: fake.proxy, named: w.namedAccount()}
	c.p = w.serve()
	c.before = len(w.provider.Requests())
	return c
}

// call makes one call of the account, with a text that no call had: nothing of the recognizer's answers is kept.
func (c *recognizerCase) call(account, key string) answer {
	content := "a note number " + strconv.FormatInt(c.n.Add(1), 10) + " for the meeting"
	a := send(newClient(), c.p, account, key, chatPath, chat(content, false))
	if a.status == http.StatusOK {
		c.mu.Lock()
		c.served = append(c.served, a.requestID)
		c.mu.Unlock()
	}
	return a
}

func (c *recognizerCase) ok(t *testing.T, what, account, key string, bound time.Duration) {
	t.Helper()
	expect(t, what, c.call(account, key), http.StatusOK, "", "", bound)
}

// others are the calls that no failure of the recognizer touches: accounts without a policy, or whose policy
// does not need it, of both tenants.
func (c *recognizerCase) others(t *testing.T, what string) {
	t.Helper()
	const bound = 3 * time.Second
	c.ok(t, what+", no policy", "plain", c.w.first.Key, bound)
	c.ok(t, what+", a policy without names", "protected", c.w.protected, bound)
	c.ok(t, what+", another tenant", "other tenant", c.w.second.Key, bound)
}

// refused requires n calls at once of the account that needs the recognizer to be refused. A protected call has
// 20 s, waiting for its turn at the recognizer included; the second more is what the rest of a call may take.
func (c *recognizerCase) refused(t *testing.T, what string, n int) {
	t.Helper()
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			expect(t, what, c.call("named", c.named), http.StatusServiceUnavailable, "protection_unavailable", "5", 21*time.Second)
		}()
	}
	wg.Wait()
}

// TestRecognizerStopped: a call that needs the recognizer is refused, the others are served, and readiness does
// not depend on it.
func TestRecognizerStopped(t *testing.T) {
	t.Parallel()
	c := newRecognizerCase(t)
	defer c.p.Stop(t)
	c.ok(t, "before the failure", "named", c.named, 5*time.Second)
	requireLog(t, c.p, "recognizer available")

	c.proxy.Set(valkeytest.Refuse)
	defer c.proxy.Set(valkeytest.Pass)
	c.refused(t, "stopped", 5)
	c.others(t, "stopped")
	if code, _ := c.w.health(c.p, "/readyz"); code != http.StatusOK {
		t.Errorf("/readyz %d: the recognizer is not part of readiness", code)
	}
	// The probe asks every 30 s.
	testutil.Eventually(t, 45*time.Second, "the line of the recognizer away", func() bool { return logged(c.p, `"msg":"recognizer unavailable"`) })
	if up := c.w.counter(c.p, "pandokos_recognizer_up"); up != 0 {
		t.Errorf("pandokos_recognizer_up %v while it is stopped", up)
	}

	c.proxy.Set(valkeytest.Pass)
	c.ok(t, "after the failure", "named", c.named, 5*time.Second)
	testutil.Eventually(t, 45*time.Second, "the recognizer reported up", func() bool { return c.w.counter(c.p, "pandokos_recognizer_up") == 1 })
	c.w.forwardedAsServed(t, c.before, c.served)
}

// TestRecognizerSlowAndSilent: a call that needs the recognizer is refused within 20 s, the others are not
// slower, and the calls after the end are served.
func TestRecognizerSlowAndSilent(t *testing.T) {
	t.Parallel()
	c := newRecognizerCase(t)
	defer c.p.Stop(t)
	c.ok(t, "before the failure", "named", c.named, 5*time.Second)
	// The time of one request to the recognizer is 10 s by default.
	// The recognizer itself is slow or silent, so that it says when a request has reached it.
	for name, late := range map[string]time.Duration{"slow": 12 * time.Second, "silent": -1} {
		c.fake.late.Store(int64(late))
		received := c.fake.received.Load()
		done := make(chan struct{})
		go func() {
			defer close(done)
			c.refused(t, name, 6)
		}()
		testutil.Eventually(t, 20*time.Second, "a refused call at the recognizer", func() bool { return c.fake.received.Load() > received })
		c.others(t, name)
		<-done
		c.fake.late.Store(0)
		var wg sync.WaitGroup
		for range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c.ok(t, "after it was "+name, "named", c.named, 5*time.Second)
			}()
		}
		wg.Wait()
	}
	c.w.forwardedAsServed(t, c.before, c.served)
}

// TestDatabaseCutDuringProtectedStream: the database is refused while the answer of a protected stream arrives,
// so the audit row of the values restored cannot be written. The stream is delivered whole with its values, and
// its usage record, written when the database is back, says that the restoration was not audited.
func TestDatabaseCutDuringProtectedStream(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	token := regexp.MustCompile(`<EMAIL_[0-9]+>`)
	release := make(chan struct{})
	var received atomic.Int64
	// A provider that says the token it was given, waits, and ends.
	provider := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received.Add(1)
		var doc map[string]any
		_ = json.Unmarshal(body, &doc)
		// A JSON body may escape the brackets of the token.
		plain, _ := json.Marshal(doc)
		text := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(plain))
		said := token.FindString(text)
		rw.Header().Set("Content-Type", "text/event-stream")
		event := func(delta map[string]any, finish any) {
			b, _ := json.Marshal(map[string]any{"id": "c", "object": "chat.completion.chunk", "created": 1,
				"model": fakeprovider.ModelBasic, "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
			_, _ = rw.Write([]byte("data: " + strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(b)) + "\n\n"))
			_ = http.NewResponseController(rw).Flush()
		}
		event(map[string]any{"role": "assistant", "content": said + " first, "}, nil)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		event(map[string]any{"content": "then the end"}, "stop")
		_, _ = io.WriteString(rw, "data: [DONE]\n\n")
	}))
	t.Cleanup(provider.Close)
	w.cli(w.inst.PlatformKey, "endpoint", "update", "--base-url", provider.URL, "--private", "openai", "default")
	w.tenants.ReenterCredential(w.first)
	p := w.serve()
	defer p.Stop(t)
	defer w.postgres.Set(valkeytest.Pass)
	client := newClient()
	value := "persona" + strconv.Itoa(int(time.Now().UnixNano()%1e6)) + "@esempio.test"

	resp, err := request(p, client, w.protected, chatPath, chat("write to "+value, true))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var got []byte
	buf := make([]byte, 4096)
	for !strings.Contains(string(got), "first") {
		n, err := resp.Body.Read(buf)
		got = append(got, buf[:n]...)
		if err != nil {
			t.Fatalf("the stream ended after %d bytes: %v", len(got), err)
		}
	}
	w.postgres.Set(valkeytest.Refuse)
	start := time.Now()
	close(release)
	rest, err := io.ReadAll(resp.Body)
	got = append(got, rest...)
	if err != nil || time.Since(start) > 10*time.Second {
		t.Errorf("the end of the stream: %v after %v", err, time.Since(start))
	}
	if text := string(got); !strings.Contains(text, value) && !strings.Contains(text, strings.Split(value, "@")[0]) ||
		token.MatchString(text) || !strings.Contains(text, "then the end") || !strings.Contains(text, "[DONE]") ||
		strings.Contains(text, `"error"`) {
		t.Errorf("the stream was not delivered whole with its value (%d bytes)", len(got))
	}
	requireLog(t, p, "restoration not audited")
	w.postgres.Set(valkeytest.Pass)

	id := resp.Header.Get("X-Pandokos-Request-Id")
	if l := w.ledgerOf(t, id); l.audited == nil || *l.audited || l.outcome != "ok" {
		t.Errorf("the record: outcome %q, restoration_audited %v, want ok and false", l.outcome, l.audited)
	}
	var rows int
	if err := w.db.Super(t).QueryRow(t.Context(), `SELECT count(*) FROM pandokos.audit_event WHERE position($1 in row_to_json(audit_event)::text) > 0`, id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Errorf("%d audit rows name the call, although the record says it was not audited", rows)
	}
	if n := received.Load(); n != 1 {
		t.Errorf("the provider received %d calls", n)
	}
}

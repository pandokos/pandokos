package call_test

// A caller that stops sending or stops reading does not keep its slot beyond max_duration (sprint 15.2, section
// 5.7: at most max_concurrent calls, each for at most max_duration).

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
)

func TestStalledCaller(t *testing.T) {
	t.Parallel()
	short := func(o *call.Options) {
		o.Timeout, o.MaxDuration, o.MaxConcurrent = 200*time.Millisecond, 200*time.Millisecond, 1
	}
	t.Run("a body that never ends", func(t *testing.T) {
		t.Parallel()
		api := newAPI(t)
		api.script(func(_ http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) })
		b := newBroker(t, api, short)
		w := b.dial(t)
		w.send(t, "POST /-/connections/crm HTTP/1.1\r\nHost: g\r\nAuthorization: Bearer "+b.key+"\r\nContent-Length: 1000\r\n\r\nhalf")
		ownAnswer(t, "stalled body", w.response(t, "POST"), 504, call.CodeUpstreamTimeout)
		b.finished(t, 1)
		api.script(nil)
		apiAnswer(t, "after", b.get(t, ""), 200)
	})
	t.Run("an answer that is not read", func(t *testing.T) {
		t.Parallel()
		api := newAPI(t)
		block := make([]byte, 64<<10)
		api.script(func(w http.ResponseWriter, _ *http.Request) {
			for range 1 << 12 { // more than the buffers of the connections hold
				if _, err := w.Write(block); err != nil {
					return
				}
			}
		})
		b := newBroker(t, api, short)
		w := b.dial(t)
		w.send(t, "GET /-/connections/crm HTTP/1.1\r\nHost: g\r\nAuthorization: Bearer "+b.key+"\r\nContent-Length: "+strconv.Itoa(0)+"\r\n\r\n")
		b.finished(t, 1) // nothing is read: the handler returns all the same
		if l := b.line(t); l["outcome"] != "timeout" {
			t.Errorf("the line %v", l)
		}
		api.script(nil)
		apiAnswer(t, "after", b.get(t, ""), 200)
	})
}

// The same over HTTP/2, where the deadlines are those of one stream: the stalled call is answered at max_duration and
// another call of the same connection goes on.
func TestStalledStream(t *testing.T) {
	t.Parallel()
	const maxDuration = 2 * time.Second
	api := newAPI(t)
	held, release := make(chan struct{}), make(chan struct{})
	api.script(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/held") {
			close(held)
			<-release
		}
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, "ok")
	})
	b := newBroker(t, api, func(o *call.Options) { o.Timeout, o.MaxDuration = maxDuration, maxDuration })
	srv := httptest.NewUnstartedServer(b.srv.Config.Handler)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)

	type result struct {
		a      answer
		proto  string
		conn   net.Conn
		err    error
		lasted time.Duration
	}
	do := func(method, rest string, body io.Reader, length int64) <-chan result {
		out := make(chan result, 1)
		var res result
		ctx, cancel := context.WithTimeout(context.Background(), long)
		ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { res.conn = i.Conn }})
		req, err := http.NewRequestWithContext(ctx, method, srv.URL+"/-/connections/crm"+rest, body)
		if err != nil {
			t.Fatal(err)
		}
		req.ContentLength = length
		req.Header.Set("Authorization", "Bearer "+b.key)
		go func() {
			defer cancel()
			start := time.Now()
			resp, err := srv.Client().Do(req)
			if res.err = err; err == nil {
				res.proto, res.a = resp.Proto, read(resp)
			}
			res.lasted = time.Since(start)
			out <- res
		}()
		return out
	}
	first := await(t, do(http.MethodGet, "", nil, 0), "the first call")

	body, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	stalled := do(http.MethodPost, "", body, 1000)
	if _, err := io.WriteString(writer, "half"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(maxDuration / 2) // the other stream starts late enough to outlive the stalled one
	other := do(http.MethodGet, "/held", nil, 0)
	await(t, held, "the other call to reach the API")

	got := await(t, stalled, "the answer of the stalled call")
	if got.err != nil {
		t.Fatalf("the stalled call: %v", got.err)
	}
	ownAnswer(t, "stalled stream", got.a, 504, call.CodeUpstreamTimeout)
	if got.lasted < maxDuration || got.lasted > maxDuration+3*time.Second {
		t.Errorf("answered after %v, want max_duration %v", got.lasted, maxDuration)
	}
	close(release)
	held2 := await(t, other, "the answer of the other stream")
	if held2.err != nil {
		t.Fatalf("the other stream: %v", held2.err)
	}
	apiAnswer(t, "the other stream", held2.a, 200)
	for name, r := range map[string]result{"the stalled call": got, "the other stream": held2} {
		if r.proto != "HTTP/2.0" || r.conn != first.conn {
			t.Errorf("%s: protocol %s, same connection %t", name, r.proto, r.conn == first.conn)
		}
	}
	b.finished(t, 3)
}

package call_test

// The bodies in both directions (sprint 15.2, section 5.7): T-1719 and T-1720. Streaming is proved by the order of
// events: neither side can go on until the other has read.

import (
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/credentialbroker/call"
)

// T-1719: the request body is streamed under its limit.
func TestRequestBody(t *testing.T) {
	t.Parallel()
	const piece, limit = 64 << 10, 128 << 10
	api := newAPI(t)
	b := newBroker(t, api, func(o *call.Options) { o.MaxRequestBodyBytes = limit })

	t.Run("streamed, and the limit itself passes", func(t *testing.T) {
		first, total := make(chan struct{}, 1), make(chan int64, 1)
		api.script(func(w http.ResponseWriter, r *http.Request) {
			n, err := io.CopyN(io.Discard, r.Body, piece)
			if err != nil {
				return
			}
			first <- struct{}{}
			m, _ := io.Copy(io.Discard, r.Body)
			total <- n + m
			_, _ = io.WriteString(w, "ok")
		})
		w := b.dial(t)
		w.send(t, "POST /-/connections/crm HTTP/1.1\r\nHost: g\r\nAuthorization: Bearer "+b.key+"\r\nContent-Length: "+strconv.Itoa(limit)+"\r\n\r\n"+strings.Repeat("a", piece))
		await(t, first, "the API to read the first piece while the caller holds the rest")
		w.send(t, strings.Repeat("b", limit-piece))
		apiAnswer(t, "the limit", w.response(t, "POST"), 200)
		b.finished(t, 1)
		if n := await(t, total, "the whole body"); n != limit {
			t.Errorf("the API read %d bytes, want %d", n, limit)
		}
	})

	t.Run("a declared length over the limit dials nothing", func(t *testing.T) {
		before := api.count()
		w := b.dial(t)
		w.send(t, "POST /-/connections/crm HTTP/1.1\r\nHost: g\r\nAuthorization: Bearer "+b.key+"\r\nContent-Length: 1073741824\r\n\r\n")
		ownAnswer(t, "declared", w.response(t, "POST"), 413, call.CodeRequestTooLarge)
		b.finished(t, 1)
		if api.count() != before {
			t.Error("the API got the request")
		}
	})

	t.Run("a chunked body over the limit aborts the outgoing request", func(t *testing.T) {
		failed := make(chan error, 1)
		api.script(func(_ http.ResponseWriter, r *http.Request) {
			_, err := io.Copy(io.Discard, r.Body)
			failed <- err
		})
		w := b.dial(t)
		w.send(t, "POST /-/connections/crm HTTP/1.1\r\nHost: g\r\nAuthorization: Bearer "+b.key+"\r\nTransfer-Encoding: chunked\r\n\r\n")
		w.send(t, strconv.FormatInt(limit+1, 16)+"\r\n"+strings.Repeat("c", limit+1)+"\r\n0\r\n\r\n")
		ownAnswer(t, "chunked", w.response(t, "POST"), 413, call.CodeRequestTooLarge)
		b.finished(t, 1)
		if err := await(t, failed, "the API to see the request"); err == nil {
			t.Error("the API read a whole body that is over the limit")
		}
	})
}

// T-1720: the answer is streamed as it arrives and has no size limit; the memory it takes is bounded. Serial: it
// measures the process.
func TestAnswerBody(t *testing.T) {
	api := newAPI(t)
	b := newBroker(t, api)

	release := make(chan struct{})
	api.script(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first")
		_ = http.NewResponseController(w).Flush()
		<-release
		_, _ = io.WriteString(w, "second")
	})
	resp, err := client.Do(b.request(t.Context(), t, "GET", "/-/connections/crm", nil))
	if err != nil {
		t.Fatal(err)
	}
	piece := make(chan string, 1)
	go func() {
		p := make([]byte, 5)
		_, _ = io.ReadFull(resp.Body, p)
		piece <- string(p)
	}()
	got := await(t, piece, "the first piece while the API holds the rest")
	close(release)
	rest, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || got != "first" || string(rest) != "second" || err != nil {
		t.Fatalf("%d %q %q %v", resp.StatusCode, got, rest, err)
	}
	b.finished(t, 1)

	const size = 64 << 20
	block := make([]byte, 32<<10)
	api.script(func(w http.ResponseWriter, _ *http.Request) {
		for range size / len(block) {
			if _, err := w.Write(block); err != nil {
				return
			}
		}
	})
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	resp, err = client.Do(b.request(t.Context(), t, "GET", "/-/connections/crm", nil))
	if err != nil {
		t.Fatal(err)
	}
	n, err := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	runtime.ReadMemStats(&after)
	b.finished(t, 1)
	if resp.StatusCode != 200 || n != size || err != nil {
		t.Fatalf("%d, %d bytes, %v", resp.StatusCode, n, err)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > size/2 {
		t.Errorf("%d bytes allocated to pass %d: the body is held", allocated, size)
	}
}

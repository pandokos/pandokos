package call_test

// A caller that stops sending or stops reading does not keep its slot beyond max_duration (sprint 15.2, section
// 5.7: at most max_concurrent calls, each for at most max_duration).

import (
	"io"
	"net/http"
	"strconv"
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

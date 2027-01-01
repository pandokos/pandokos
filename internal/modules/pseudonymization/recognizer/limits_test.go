package recognizer_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// TestClientLimits is T-1875: the limit of a body is that of the JSON; a recognizer that is slow to answer, or to
// end its answer, gives ErrTimeout within the deadline.
func TestClientLimits(t *testing.T) {
	t.Run("a text that is over the limit once escaped", func(t *testing.T) {
		f := answering(t, http.StatusOK, replyOf(digestA, found()))
		c, _, _ := client(t, f.URL, func(o *recognizer.Options) { o.MaxRequestBytes = 1024 })
		// 600 line feeds are 1200 bytes of JSON.
		_, err := c.Ask(context.Background(), question(nil, strings.Repeat("\n", 600)))
		if !errors.Is(err, recognizer.ErrTooLarge) {
			t.Errorf("%v, want ErrTooLarge", err)
		}
		if n := f.count.Load(); n != 0 {
			t.Errorf("%d requests were sent", n)
		}
	})

	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	wait := func(r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}
	for name, h := range map[string]func(http.ResponseWriter, *http.Request){
		"no header": func(_ http.ResponseWriter, r *http.Request) { wait(r) },
		"no body": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			wait(r)
		},
		"a slow body": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			for range 200 {
				if _, err := io.WriteString(w, " "); err != nil || r.Context().Err() != nil {
					return
				}
				w.(http.Flusher).Flush()
				time.Sleep(50 * time.Millisecond)
			}
		},
	} {
		for _, by := range []string{"request timeout", "context"} {
			t.Run(name+", "+by, func(t *testing.T) {
				f := newFake(t, func(w http.ResponseWriter, r *http.Request, _ []byte) { h(w, r) })
				c, _, seen := client(t, f.URL, func(o *recognizer.Options) {
					if by == "request timeout" {
						o.RequestTimeout = 500 * time.Millisecond
					}
				})
				ctx := context.Background()
				if by == "context" {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, 500*time.Millisecond)
					defer cancel()
				}
				start := time.Now()
				_, err := c.Ask(ctx, question(nil, "ok"))
				if d := time.Since(start); d > 2*time.Second {
					t.Errorf("returned after %s", d)
				}
				if !errors.Is(err, recognizer.ErrTimeout) {
					t.Errorf("%v, want ErrTimeout", err)
				}
				if got := seen.all(); len(got) != 1 || got[0] != "timeout" {
					t.Errorf("observed %v", got)
				}
			})
		}
	}
}

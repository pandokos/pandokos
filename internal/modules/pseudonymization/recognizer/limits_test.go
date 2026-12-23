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

// TestClientLimits is T-1875: a body over the limit is not sent; a slow recognizer ends in ErrTimeout within the
// deadline; an answer over 4 MiB is invalid.
func TestClientLimits(t *testing.T) {
	t.Run("a body over MaxRequestBytes", func(t *testing.T) {
		f := answering(t, http.StatusOK, answerOf(digestA, ""))
		c, _, _ := client(t, f.URL, func(o *recognizer.Options) { o.MaxRequestBytes = 1024 })
		_, err := c.Analyze(context.Background(), []string{strings.Repeat("a", 1100)})
		if !errors.Is(err, recognizer.ErrTooLarge) {
			t.Errorf("%v, want ErrTooLarge", err)
		}
		if n := f.count.Load(); n != 0 {
			t.Errorf("%d requests were sent", n)
		}
		// The limit is of the JSON body, not of the text: 600 line feeds are 1200 bytes once escaped.
		if _, err := c.Analyze(context.Background(), []string{strings.Repeat("\n", 600)}); !errors.Is(err, recognizer.ErrTooLarge) {
			t.Errorf("escaped text: %v, want ErrTooLarge", err)
		}
		if _, err := c.Analyze(context.Background(), []string{strings.Repeat("a", 900)}); err != nil {
			t.Errorf("under the limit: %v", err)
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
				_, err := c.Analyze(ctx, []string{"ok"})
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

	t.Run("an answer over 4 MiB", func(t *testing.T) {
		good := answerOf(digestA, "")
		for size, wantErr := range map[int]bool{3 << 20: false, 4<<20 + 1: true} {
			f := answering(t, http.StatusOK, good+strings.Repeat(" ", size-len(good)))
			c, _, _ := client(t, f.URL)
			_, err := c.Analyze(context.Background(), []string{"ok"})
			if wantErr && !errors.Is(err, recognizer.ErrInvalidResponse) || !wantErr && err != nil {
				t.Errorf("%d bytes: %v", size, err)
			}
		}
	})
}

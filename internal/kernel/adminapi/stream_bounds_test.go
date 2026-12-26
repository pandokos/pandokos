package adminapi_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// The bounds of these tests are either far above what a loopback exchange takes, or waited for by a server
// that never answers: no case depends on how fast the machine is.
const (
	silence = 500 * time.Millisecond
	ample   = 30 * time.Second
)

func boundsClient(t *testing.T, h http.HandlerFunc) *adminapi.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &adminapi.Client{BaseURL: srv.URL, HTTP: srv.Client(), Key: func() string { return "k" }}
}

// hang waits until the client gives the request up.
func hang(r *http.Request) { <-r.Context().Done() }

func sendNow(w http.ResponseWriter, s string) {
	_, _ = io.WriteString(w, s)
	w.(http.Flusher).Flush()
}

func export(t *testing.T, c *adminapi.Client) (*adminapi.StreamBody, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ample)
	t.Cleanup(cancel)
	return c.ExportAuditEvents(ctx, adminapi.ExportAuditEventsInput{Tenant: "t"})
}

func readAll(t *testing.T, c *adminapi.Client) (string, error) {
	t.Helper()
	body, err := export(t, c)
	if err != nil {
		return "", err
	}
	defer body.Body.Close()
	raw, err := io.ReadAll(body.Body)
	return string(raw), err
}

func TestStreamStalled(t *testing.T) {
	t.Run("no status line", func(t *testing.T) {
		c := boundsClient(t, func(_ http.ResponseWriter, r *http.Request) { hang(r) })
		c.StreamIdle = silence
		_, err := export(t, c)
		var broken *adminapi.BrokenStreamError
		if !errors.Is(err, adminapi.ErrStreamStalled) || errors.As(err, &broken) ||
			!strings.Contains(err.Error(), "the server sent nothing for 500ms") {
			t.Errorf("err: %v", err)
		}
	})
	t.Run("after three lines", func(t *testing.T) {
		c := boundsClient(t, func(w http.ResponseWriter, r *http.Request) {
			sendNow(w, "1\n2\n3\n")
			hang(r)
		})
		c.StreamIdle = silence
		got, err := readAll(t, c)
		var broken *adminapi.BrokenStreamError
		if got != "1\n2\n3\n" || !errors.Is(err, adminapi.ErrStreamStalled) || !errors.As(err, &broken) ||
			err.Error() != "the server sent nothing for 500ms" {
			t.Errorf("got %q, err: %v", got, err)
		}
	})
	t.Run("in the body of a problem", func(t *testing.T) {
		c := boundsClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			sendNow(w, `{"code":`)
			hang(r)
		})
		c.StreamIdle = silence
		if _, err := export(t, c); !errors.Is(err, adminapi.ErrStreamStalled) {
			t.Errorf("err: %v", err)
		}
	})
}

// A caller that takes long over what it read is not a silent server: the bound counts only while a read waits.
func TestStreamSlowReader(t *testing.T) {
	const size = 4 << 20
	c := boundsClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", size))
	})
	c.StreamIdle = silence
	body, err := export(t, c)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Body.Close()
	r := bufio.NewReaderSize(body.Body, 4<<10)
	if _, err := r.ReadByte(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * silence)
	n, err := io.Copy(io.Discard, r)
	if err != nil || n != size-1 {
		t.Errorf("read %d more bytes, err: %v", n, err)
	}
}

func TestStreamCut(t *testing.T) {
	cut := func(w http.ResponseWriter, _ *http.Request) {
		sendNow(w, "1\n")
		panic(http.ErrAbortHandler)
	}
	for _, c := range []struct {
		name  string
		http2 bool
	}{{"HTTP/1.1", false}, {"HTTP/2", true}} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewUnstartedServer(http.HandlerFunc(cut))
			srv.EnableHTTP2 = c.http2
			srv.StartTLS()
			t.Cleanup(srv.Close)
			cl := &adminapi.Client{BaseURL: srv.URL, HTTP: srv.Client(), Key: func() string { return "k" }, StreamIdle: ample}
			_, err := readAll(t, cl)
			var broken *adminapi.BrokenStreamError
			if !errors.As(err, &broken) || !errors.Is(err, adminapi.ErrStreamCut) ||
				err.Error() != "the server closed the stream before its end" {
				t.Errorf("err: %v", err)
			}
		})
	}
}

// A call that is not streamed has one bound for the whole of it. Zero is no bound, for both kinds of call.
func TestClientTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), ample)
	defer cancel()
	never := func(_ http.ResponseWriter, r *http.Request) { hang(r) }
	half := func(w http.ResponseWriter, r *http.Request) {
		sendNow(w, "{")
		hang(r)
	}
	for name, h := range map[string]http.HandlerFunc{"no answer": never, "half an answer": half} {
		c := boundsClient(t, h)
		c.Timeout = silence
		if _, err := c.GetMe(ctx, adminapi.GetMeInput{}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: %v", name, err)
		}
	}
	c := boundsClient(t, never)
	c.Timeout = silence
	if _, err := c.CompleteOidcSignIn(ctx, adminapi.CompleteOidcSignInInput{State: "s"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a redirect: %v", err)
	}
	// The bound is not one of a stream, and no bound lets a late answer in.
	late := func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(2 * silence)
		_, _ = io.WriteString(w, "{}")
	}
	c = boundsClient(t, late)
	c.Timeout = silence
	if got, err := readAll(t, c); err != nil || got != "{}" {
		t.Errorf("a stream beyond Timeout: %q, %v", got, err)
	}
	c = boundsClient(t, late)
	if _, err := c.GetMe(ctx, adminapi.GetMeInput{}); err != nil {
		t.Errorf("no bound, a plain call: %v", err)
	}
	if got, err := readAll(t, c); err != nil || got != "{}" {
		t.Errorf("no bound, a stream: %q, %v", got, err)
	}
	c = boundsClient(t, late)
	c.Timeout = ample
	if _, err := c.GetMe(ctx, adminapi.GetMeInput{}); err != nil {
		t.Errorf("an answer within the bound: %v", err)
	}
}

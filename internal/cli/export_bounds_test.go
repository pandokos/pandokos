package cli_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/cli"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
	"github.com/pandokos/pandokos/test/testutil"
)

// The bounds of these tests are either far above what a loopback exchange takes, or waited for by a server
// that sends nothing more: no case depends on how fast the machine is.
const (
	silence = 500 * time.Millisecond
	ample   = 30 * time.Second
)

const boundsTenant = "11111111-1111-4111-8111-111111111111"

func boundsEnviron(t *testing.T, h http.HandlerFunc) []string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return []string{"PANDOKOS_CLI_SERVER=" + srv.URL, "PANDOKOS_CLI_KEY_FILE=" + testutil.WriteSecret(t, "key", testutil.NewKey(t))}
}

// runTo runs the CLI with stdout going to a writer of the test.
func runTo(t *testing.T, environ []string, stdout io.Writer, args ...string) (int, string) {
	t.Helper()
	var errb bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), ample)
	defer cancel()
	code := cli.Run(ctx, args, stdout, &errb, environ, cli.Options{ExportKinds: tenantexport.Kinds})
	return code, errb.String()
}

func sendNow(w http.ResponseWriter, s string) {
	_, _ = io.WriteString(w, s)
	w.(http.Flusher).Flush()
}

func hang(r *http.Request) { <-r.Context().Done() }

const threeLines = "{\"seq\":1}\n{\"seq\":2}\n{\"seq\":3}\n"

func stallsAfterThree(w http.ResponseWriter, r *http.Request) {
	sendNow(w, threeLines)
	hang(r)
}

func neverAnswers(_ http.ResponseWriter, r *http.Request) { hang(r) }

func abortsAfterThree(w http.ResponseWriter, _ *http.Request) {
	sendNow(w, threeLines)
	panic(http.ErrAbortHandler)
}

// closesMidChunk announces a chunk of 100 bytes, sends four and closes the connection.
func closesMidChunk(w http.ResponseWriter, _ *http.Request) {
	conn, buf, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: application/x-ndjson\r\nTransfer-Encoding: chunked\r\n\r\n64\r\nhalf")
	_ = buf.Flush()
	_ = conn.Close()
}

func leftNothing(t *testing.T, out string) {
	t.Helper()
	for _, p := range []string{out, out + ".partial"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s was left behind (%v)", filepath.Base(p), err)
		}
	}
}

// A stream that never stalls runs for longer than the bound of a plain call.
func TestExportLongerThanTheRequestBound(t *testing.T) {
	defer cli.SetBounds(silence, ample)()
	const lines = 20
	environ := boundsEnviron(t, func(w http.ResponseWriter, r *http.Request) {
		for n := range lines {
			sendNow(w, "{\"seq\":"+strconv.Itoa(n+1)+"}\n")
			select {
			case <-r.Context().Done():
				return
			case <-time.After(silence / 10):
			}
		}
	})
	out := filepath.Join(t.TempDir(), "audit.ndjson")
	code, stdout, stderr := runFree(t, environ, "audit", "export", "--tenant", boundsTenant, "--out", out)
	b, _ := os.ReadFile(out) //nolint:gosec // a test path
	if code != 0 || stdout != "" || strings.Count(string(b), "\n") != lines {
		t.Errorf("exit %d, %d of %d lines, stderr %q", code, strings.Count(string(b), "\n"), lines, stderr)
	}
}

func runFree(t *testing.T, environ []string, args ...string) (int, string, string) {
	t.Helper()
	var out bytes.Buffer
	code, errs := runTo(t, environ, &out, args...)
	return code, out.String(), errs
}

func TestExportBroken(t *testing.T) {
	const (
		stalled = "the server sent nothing for 500ms"
		cut     = "the server closed the stream before its end"
	)
	for _, c := range []struct {
		name, cause string
		serve       http.HandlerFunc
		stdout      string
	}{
		{"it stalls", stalled, stallsAfterThree, threeLines},
		{"it is cut", cut, abortsAfterThree, threeLines},
		{"the connection closes mid chunk", cut, closesMidChunk, "half"},
	} {
		t.Run(c.name, func(t *testing.T) {
			defer cli.SetBounds(ample, silence)()
			environ := boundsEnviron(t, c.serve)
			out := filepath.Join(t.TempDir(), "audit.ndjson")
			code, stdout, stderr := runFree(t, environ, "audit", "export", "--tenant", boundsTenant, "--out", out)
			want := "error: the export is incomplete: " + c.cause + "; " + out + " was not written\n"
			if code != 1 || stdout != "" || stderr != want {
				t.Errorf("--out: exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
			}
			leftNothing(t, out)
			code, stdout, stderr = runFree(t, environ, "audit", "export", "--tenant", boundsTenant)
			want = "error: the export is incomplete: " + c.cause + "; standard output holds a part of it\n"
			if code != 1 || stdout != c.stdout || stderr != want {
				t.Errorf("standard output: exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
			}
		})
	}
}

// A server that accepts the request and sends no status line: nothing was exported.
func TestExportWithoutAnAnswer(t *testing.T) {
	defer cli.SetBounds(ample, silence)()
	environ := boundsEnviron(t, neverAnswers)
	out := filepath.Join(t.TempDir(), "audit.ndjson")
	code, stdout, stderr := runFree(t, environ, "audit", "export", "--tenant", boundsTenant, "--out", out)
	if code != 1 || stdout != "" || stderr != "error: the server sent nothing for 500ms\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	leftNothing(t, out)
}

// slowOnce holds the first write for longer than the bound on silence, as a full pipe does.
type slowOnce struct {
	wait    time.Duration
	written int
}

func (s *slowOnce) Write(p []byte) (int, error) {
	if s.written == 0 {
		time.Sleep(s.wait)
	}
	s.written += len(p)
	return len(p), nil
}

func TestExportToASlowPipe(t *testing.T) {
	defer cli.SetBounds(ample, silence)()
	const size = 4 << 20
	environ := boundsEnviron(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", size))
	})
	w := &slowOnce{wait: 2 * silence}
	code, stderr := runTo(t, environ, w, "audit", "export", "--tenant", boundsTenant)
	if code != 0 || w.written != size {
		t.Errorf("exit %d, %d of %d bytes, stderr %q", code, w.written, size, stderr)
	}
}

// auditServer answers the head and the list of the audit log, and serves the export with export.
func auditServer(export http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		zero := strings.Repeat("0", 64)
		switch {
		case strings.HasSuffix(r.URL.Path, "/export"):
			export(w, r)
		case strings.HasSuffix(r.URL.Path, "/audit-events/head"), strings.HasSuffix(r.URL.Path, "/audit-head"):
			_, _ = io.WriteString(w, `{"seq":9,"hash":"`+zero+`","anchor_seq":0,"anchor_hash":"`+zero+`"}`)
		default:
			_, _ = io.WriteString(w, `{"items":[]}`)
		}
	}
}

func TestVerifyBroken(t *testing.T) {
	zero := strings.Repeat("0", 64)
	// A row whose hash is not its own: a break that was found before the stream broke.
	row := `{"seq":1,"prev_hash":"` + zero + `","hash":"` + zero + `","detail":{}}` + "\n"
	for name, c := range map[string]struct {
		cause string
		send  string
		end   func(http.ResponseWriter, *http.Request)
		out   string
	}{
		"stalls":               {"the server sent nothing for 500ms", "", func(_ http.ResponseWriter, r *http.Request) { hang(r) }, ""},
		"stalls in a line":     {"the server sent nothing for 500ms", row + row[:20], func(_ http.ResponseWriter, r *http.Request) { hang(r) }, "break at seq 1: hash_mismatch\n"},
		"cut in a line":        {"the server closed the stream before its end", row[:20], func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, ""},
		"cut after a bad line": {"the server closed the stream before its end", row, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, "break at seq 1: hash_mismatch\n"},
	} {
		t.Run(name, func(t *testing.T) {
			defer cli.SetBounds(ample, silence)()
			environ := boundsEnviron(t, auditServer(func(w http.ResponseWriter, r *http.Request) {
				sendNow(w, c.send)
				c.end(w, r)
			}))
			code, stdout, stderr := runFree(t, environ, "audit", "verify", "--tenant", boundsTenant)
			// Only what was found in the rows that arrived: the head was not reached, so it is not a break.
			if want := "error: the export is incomplete: " + c.cause + "\n"; code != 1 || stderr != want || stdout != c.out {
				t.Errorf("exit %d, stdout %q, stderr %q, want %q and %q", code, stdout, stderr, c.out, want)
			}
		})
	}
}

func TestTenantExportBroken(t *testing.T) {
	for name, sent := range map[string]string{"between two lines": threeLines, "in a line": threeLines + `{"se`} {
		t.Run(name, func(t *testing.T) {
			defer cli.SetBounds(ample, silence)()
			environ := boundsEnviron(t, auditServer(func(w http.ResponseWriter, r *http.Request) {
				sendNow(w, sent)
				hang(r)
			}))
			dir := filepath.Join(t.TempDir(), "export")
			code, stdout, stderr := runFree(t, environ, "tenant-export", "--tenant", boundsTenant, "--out", dir)
			want := "error: the export is incomplete: the server sent nothing for 500ms; " + dir + ".partial holds a part of it and has no manifest\n"
			if code != 1 || stdout != "" || stderr != want {
				t.Errorf("exit %d, stdout %q, stderr %q, want %q", code, stdout, stderr, want)
			}
			if _, err := os.Stat(filepath.Join(dir+".partial", "audit_events.ndjson")); err != nil {
				t.Error(err)
			}
			for _, p := range []string{dir, filepath.Join(dir+".partial", "manifest.json")} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Errorf("%s exists (%v)", p, err)
				}
			}
		})
	}
}

// The checks of a deletion read the platform's log as a stream.
func TestTenantDeletionVerifyBroken(t *testing.T) {
	defer cli.SetBounds(ample, silence)()
	logs := auditServer(stallsAfterNothing)
	environ := boundsEnviron(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/deletion") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"state":"completed","audit":{},"completion_seq":1}`)
			return
		}
		logs(w, r)
	})
	code, stdout, stderr := runFree(t, environ, "tenant", "deletion", "verify", boundsTenant)
	if code != 1 || strings.Contains(stdout, "verified") || stderr != "error: the export is incomplete: the server sent nothing for 500ms\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func stallsAfterNothing(w http.ResponseWriter, r *http.Request) {
	sendNow(w, "")
	hang(r)
}

func TestPlainCallBound(t *testing.T) {
	answer := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"seq":1}`)
	}
	t.Run("never answered", func(t *testing.T) {
		defer cli.SetBounds(silence, ample)()
		code, _, stderr := runFree(t, boundsEnviron(t, neverAnswers), "audit", "head", "--tenant", boundsTenant)
		if code != 1 || !strings.Contains(stderr, "context deadline exceeded") {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
	})
	t.Run("answered within it", func(t *testing.T) {
		defer cli.SetBounds(ample, silence)()
		code, _, stderr := runFree(t, boundsEnviron(t, answer), "audit", "head", "--tenant", boundsTenant)
		if code != 0 {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
	})
}

package recognizer_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/testutil"
)

// letters returns n random lower-case letters.
func letters(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	for i := range b {
		b[i] = 'a' + b[i]%26
	}
	return string(b)
}

// canaries are six invented values made at run time, and every word of them longer than four letters.
func canaries(t *testing.T) (values, search []string) {
	t.Helper()
	title := func(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
	n, err := strconv.ParseUint(fmt.Sprintf("%x", []byte(letters(t, 4))), 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	values = []string{
		title(letters(t, 9)),
		title(letters(t, 11)),
		"via " + title(letters(t, 10)) + " 1" + fmt.Sprint(n%90),
		letters(t, 8) + "@" + letters(t, 8) + ".example",
		"+39 395 " + fmt.Sprintf("%07d", n%10_000_000),
		letters(t, 16),
	}
	for _, v := range values {
		search = append(search, v)
		for _, w := range strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == '@' || r == '.' || r == '+' }) {
			if len(w) > 4 {
				search = append(search, w)
			}
		}
	}
	return values, search
}

// TestClientCanary is T-1879: a recognizer that puts the texts back in everything it answers reaches no error, log
// line, metric or span of the client.
func TestClientCanary(t *testing.T) {
	values, search := canaries(t)
	text := "Sono " + values[0] + " " + values[1] + ", " + values[2] + ", " + values[3] + ", " + values[4] + " " + values[5]
	all := strings.Join(values, " | ")
	provider, recorder := testutil.SpanRecorder(t)
	before := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(before) })
	res, err := telemetry.NewResource(map[string]string{}, "test")
	if err != nil {
		t.Fatal(err)
	}
	metrics, err := telemetry.NewMetrics(telemetry.MetricsOptions{Resource: res, Prometheus: true, Interval: time.Minute, ServiceVersion: "test",
		Logger: telemetry.NewLogger(&testutil.LogBuffer{}, "debug")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = metrics.Shutdown(context.Background()) })

	target := answering(t, http.StatusOK, replyOf(digestA, found()))
	quoted := strconv.Quote(all)
	echo := func(status int, body string) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Echo", all)
			reply(w, status, body)
		}
	}
	for name, c := range map[string]struct {
		h    func(http.ResponseWriter, *http.Request)
		want error
	}{
		"an error body":         {echo(400, `{"error":{"code":"invalid_request","message":`+quoted+`}}`), recognizer.ErrRefused},
		"an error code":         {echo(500, `{"error":{"code":`+quoted+`,"message":`+quoted+`}}`), recognizer.ErrUnavailable},
		"a body that is text":   {echo(503, all), recognizer.ErrUnavailable},
		"a broken document":     {echo(200, `{"results":[{"findings":[{"start":`+quoted), recognizer.ErrInvalidResponse},
		"a wrong type":          {echo(200, `{"results":`+quoted+`}`), recognizer.ErrInvalidResponse},
		"a wrong span":          {echo(200, replyOf(digestA, found(`{"start":`+quoted+`,"end":1}`))), recognizer.ErrInvalidResponse},
		"a number out of reach": {echo(200, `{"model":{"name":`+quoted+`},"results":1e999999}`), recognizer.ErrInvalidResponse},
		"the content type": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/"+values[5])
			_, _ = io.WriteString(w, all)
		}, recognizer.ErrInvalidResponse},
		"a redirect": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", target.URL+"/"+values[5])
			w.WriteHeader(http.StatusTemporaryRedirect)
			_, _ = io.WriteString(w, all)
		}, recognizer.ErrInvalidResponse},
		"a header that is no header": {func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\n"+all+"\r\n\r\n")
				_ = conn.Close()
			}
		}, recognizer.ErrUnavailable},
		"a status line": {func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				_, _ = io.WriteString(conn, values[5]+" "+all+"\r\n\r\n")
				_ = conn.Close()
			}
		}, recognizer.ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			f := httptest.NewServer(http.HandlerFunc(c.h))
			defer f.Close()
			var seen []string
			client, logs, _ := client(t, f.URL, func(o *recognizer.Options) {
				o.Observe = func(outcome string, d time.Duration) {
					seen = append(seen, outcome)
					metrics.ObserveRecognizerRequest(outcome, d)
				}
			})
			ctx, span := provider.Tracer("test").Start(context.Background(), "call")
			_, err := client.Ask(ctx, question([]string{"person"}, text))
			span.End()
			if !errors.Is(err, c.want) {
				t.Fatalf("%d seen; the error is not %v", len(seen), c.want)
			}
			outputs := map[string]string{
				"Error()": err.Error(), "%+v": fmt.Sprintf("%+v", err), "%#v": fmt.Sprintf("%#v", err),
				"the log": logs.String(), "the outcomes": strings.Join(seen, " "),
			}
			for e := errors.Unwrap(err); e != nil; e = errors.Unwrap(e) {
				outputs["a wrapped error"] += e.Error()
			}
			for where, out := range outputs {
				testutil.AssertAbsent(t, where, out, search...)
			}
		})
	}
	if n := target.count.Load(); n != 0 {
		t.Errorf("a redirect was followed: %d requests", n)
	}
	rec := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	testutil.AssertAbsent(t, "the metrics", rec.Body.String(), search...)
	if !strings.Contains(rec.Body.String(), "pandokos_recognizer_requests_total") {
		t.Error("the metrics text has no recognizer request: nothing was searched")
	}
	spans := recorder.Ended()
	if len(spans) == 0 {
		t.Fatal("no span")
	}
	for _, s := range spans {
		out := fmt.Sprintf("%s %v %v %s", s.Name(), s.Attributes(), s.Status().Description, "")
		for _, e := range s.Events() {
			out += fmt.Sprintf(" %s %v", e.Name, e.Attributes)
		}
		testutil.AssertAbsent(t, "a span", out, search...)
	}
}

// TestNoFormattedBodies is T-1879, the source: no error or text of the package is built from a body or a message
// that the recognizer sent.
func TestNoFormattedBodies(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		seen[name] = true
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := fn.X.(*ast.Ident)
			if !ok || pkg.Name != "fmt" && pkg.Name != "errors" {
				return true
			}
			for _, arg := range call.Args {
				ast.Inspect(arg, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok && id.Name != "context" { // the package "context" holds "text"
						for _, bad := range []string{"body", "raw", "payload", "message", "text"} {
							if strings.Contains(strings.ToLower(id.Name), bad) {
								t.Errorf("%s: %s.%s with %q", fset.Position(call.Pos()), pkg.Name, fn.Sel.Name, id.Name)
							}
						}
					}
					return true
				})
			}
			return true
		})
	}
	for _, want := range []string{"ask.go", "catalogue.go", "client.go", "contract.go", "decode.go", "errors.go"} {
		if !seen[want] {
			t.Errorf("the package has no %s", want)
		}
	}
}

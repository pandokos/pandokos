package recognizer_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
	"github.com/pandokos/pandokos/internal/telemetry"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	modelName = "rizzo-pii-0.3b-it-q8"
	digestA   = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	digestB   = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// request is what the fake recognizer received.
type request struct {
	Method, Path string
	Header       http.Header
	Body         []byte
}

// fake is a recognizer of the test.
type fake struct {
	*httptest.Server
	count atomic.Int64
	mu    sync.Mutex
	last  request
}

func newFake(t *testing.T, h func(w http.ResponseWriter, r *http.Request, body []byte)) *fake {
	t.Helper()
	f := &fake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.count.Add(1)
		f.mu.Lock()
		f.last = request{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body}
		f.mu.Unlock()
		h(w, r, body)
	}))
	t.Cleanup(func() {
		f.CloseClientConnections()
		f.Close()
	})
	return f
}

func (f *fake) received() request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

// reply answers status with a JSON body.
func reply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// answering is a fake that answers every request with status and body.
func answering(t *testing.T, status int, body string) *fake {
	t.Helper()
	return newFake(t, func(w http.ResponseWriter, _ *http.Request, _ []byte) { reply(w, status, body) })
}

// answerOf is a good answer of /v1/analyze with the digest and one list of spans for each text.
func answerOf(digest string, results ...string) string {
	out := `{"model":{"name":"` + modelName + `","digest":"` + digest + `"},"results":[`
	for i, spans := range results {
		if i > 0 {
			out += ","
		}
		out += `{"spans":[` + spans + `]}`
	}
	return out + "]}"
}

// infoOf is a good answer of /v1/info.
func infoOf(contract, digest string) string {
	b, _ := json.Marshal(map[string]any{
		"contract": contract, "engine": map[string]any{"name": "pandokos-recognizer", "version": "0.7.0"},
		"model": map[string]any{"name": modelName, "digest": digest}, "languages": []string{"it"},
		"kinds":      []string{"person", "address", "other"},
		"parameters": map[string]any{"part_chars": 400, "part_overlap": 80, "part_tokens": 512, "floor": 0.05},
		"limits":     map[string]any{"max_body_bytes": 1048576, "max_texts": 256, "max_text_chars": 20000, "max_total_chars": 60000},
	})
	return string(b)
}

type observed struct {
	mu       sync.Mutex
	outcomes []string
}

func (o *observed) observe(outcome string, _ time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.outcomes = append(o.outcomes, outcome)
}

func (o *observed) all() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.outcomes...)
}

// client is a Client on address, with the options of the defaults unless edit changes them.
func client(t *testing.T, address string, edit ...func(*recognizer.Options)) (*recognizer.Client, *testutil.LogBuffer, *observed) {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	logs, seen := &testutil.LogBuffer{}, &observed{}
	tr := &http.Transport{DisableCompression: true}
	t.Cleanup(tr.CloseIdleConnections)
	o := recognizer.Options{Transport: tr, Address: u, RequestTimeout: 5 * time.Second, MaxRequestBytes: 262144,
		Logger: telemetry.NewLogger(logs, "debug"), Observe: seen.observe}
	for _, e := range edit {
		e(&o)
	}
	return recognizer.New(o), logs, seen
}

// byteSpan is where the first sub of text is, in bytes and in code points.
func byteSpan(t *testing.T, text, sub string) (from, to, cpFrom, cpTo int) {
	t.Helper()
	for i := range text {
		if len(text)-i >= len(sub) && text[i:i+len(sub)] == sub {
			from, to = i, i+len(sub)
			return from, to, utf8.RuneCountInString(text[:from]), utf8.RuneCountInString(text[:to])
		}
	}
	t.Fatalf("%q is not in %q", sub, text)
	return 0, 0, 0, 0
}

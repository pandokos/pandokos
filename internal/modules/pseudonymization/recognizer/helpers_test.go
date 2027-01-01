package recognizer_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func errorBody(code string) string {
	return `{"error":{"code":"` + code + `","message":"a fixed text"}}`
}

// The answers here are written from docs/reference/recognizer-contract.md, not from the types of the client.

const (
	pathInfo    = "/v2/info"
	pathAnalyze = "/v2/analyze"
)

// catalogueOf is a good answer of /v2/info with the contract and the digest.
func catalogueOf(contract, digest string) string {
	return `{"contract":"` + contract + `","engine":{"name":"pandokos-recognizer","version":"9.9.9"},` +
		`"digest":"` + digest + `","model":{"name":"` + modelName + `","digest":"` + digestB + `"},` +
		`"languages":{"it":{"roles":true,"similar":true},"nl":{"roles":false,"similar":false}},` +
		`"countries":["DE","IT"],"kinds":{` +
		`"person":{"level":"measured","measured":["de-DE","it-IT"]},` +
		`"vat":{"level":"measured","measured":["it-IT"],"countries":["DE","IT"]},` +
		`"organization":{"level":"declared"}},` +
		`"limits":{"max_body_bytes":1048576,"max_texts":256,"max_text_chars":20000,"max_total_chars":20000,` +
		`"max_candidates":4096},"later":{"a":1}}`
}

// replyOf is a good answer of /v2/analyze with the digest and the results, each a JSON object.
func replyOf(digest string, results ...string) string {
	return `{"digest":"` + digest + `","model":{"name":"` + modelName + `","digest":"` + digestB + `"},"results":[` +
		strings.Join(results, ",") + `]}`
}

// found is a result with the findings, each a JSON object, and no verdicts.
func found(findings ...string) string { return `{"findings":[` + strings.Join(findings, ",") + `]}` }

// finding is a finding at code points; more is further members, each after a comma.
func finding(start, end int, kind, more string) string {
	return fmt.Sprintf(`{"start":%d,"end":%d,"kind":%q%s}`, start, end, kind, more)
}

// stub is a fake whose two answers a test can change.
type stub struct {
	*fake
	mu                     sync.Mutex
	infoStatus, status     int
	info, answer           string
	infoCount, answerCount int
}

func newStub(t *testing.T) *stub {
	t.Helper()
	r := &stub{infoStatus: 200, status: 200, info: catalogueOf("2.0", digestA), answer: replyOf(digestA, found())}
	r.fake = newFake(t, func(w http.ResponseWriter, req *http.Request, _ []byte) {
		r.mu.Lock()
		defer r.mu.Unlock()
		switch req.URL.Path {
		case pathInfo:
			r.infoCount++
			reply(w, r.infoStatus, r.info)
		case pathAnalyze:
			r.answerCount++
			reply(w, r.status, r.answer)
		default:
			reply(w, http.StatusNotFound, errorBody("not_found"))
		}
	})
	return r
}

// set changes what the fake answers.
func (r *stub) set(edit func(r *stub)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	edit(r)
}

func (r *stub) counts() (info, answer int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.infoCount, r.answerCount
}

// question is a question of the kinds about the texts.
func question(kinds []string, texts ...string) recognizer.Question {
	return recognizer.Question{Texts: texts, Kinds: slices.Clone(kinds)}
}

// infoOf is the answer of a recognizer of the first contract to its /v1/info.
func infoOf(contract, digest string) string {
	return `{"contract":"` + contract + `","model":{"name":"` + modelName + `","digest":"` + digest + `"}}`
}

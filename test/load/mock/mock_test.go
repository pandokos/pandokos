package mock

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	reAt   = regexp.MustCompile(`at=(\d+)`)
	reKept = regexp.MustCompile(`kept=(\d+)`)
)

func numbers(re *regexp.Regexp, s string) []int64 {
	var out []int64
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		out = append(out, n)
	}
	return out
}

// slowWriter is a reader that stops for a while at one event: its flush blocks.
type slowWriter struct {
	*httptest.ResponseRecorder
	flushes int
	stall   time.Duration
}

func (w *slowWriter) FlushError() error {
	if w.flushes++; w.flushes == 2 { // the first event (the first flush is of the headers)
		time.Sleep(w.stall)
	}
	return nil
}

func TestScheduleDoesNotSlipForASlowReader(t *testing.T) {
	const events, period, stall = 20, 20 * time.Millisecond, 300 * time.Millisecond
	for _, path := range []string{"/v1/chat/completions", "/v1/messages"} {
		s := New(Options{FirstEvent: 10 * time.Millisecond, Period: period, Events: events, Size: 64})
		w := &slowWriter{ResponseRecorder: httptest.NewRecorder(), stall: stall}
		s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"m","stream":true}`)))
		at := numbers(reAt, w.Body.String())
		if len(at) != events || len(numbers(reKept, w.Body.String())) != 1 {
			t.Fatalf("%s: %d events", path, len(at))
		}
		// On a schedule relative to the previous event the last one would come after the stall and 19 periods.
		if got := time.Duration(at[events-1] - at[0]); got < (events-1)*period-20*time.Millisecond || got > (events-1)*period+150*time.Millisecond {
			t.Errorf("%s: the last event came %v after the first, want about %v", path, got, (events-1)*period)
		}
		if st := s.Stats(); st.Requests != 1 || st.Events != events || st.StreamsOpen != 0 {
			t.Errorf("%s: stats %+v", path, st)
		}
	}
}

func post(t *testing.T, url, body string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %v %s", resp.StatusCode, err, b)
	}
	return string(b)
}

func TestKeptTimeIsRightAndNothingIsKept(t *testing.T) {
	const delay = 20 * time.Millisecond
	srv := httptest.NewServer(New(Options{AnswerDelay: delay, Size: 200}))
	defer srv.Close()
	const planted = "planted-content-of-a-request"
	calls := 0
	for _, path := range []string{"/v1/chat/completions", "/v1/messages", "/api"} {
		// The smallest difference of several calls, and of many more while the machine is busy: one good call is
		// enough to show that the time said is right.
		best := time.Hour
		for i := 0; i < 15 || i < 300 && best > time.Millisecond; i++ {
			calls++
			start := time.Now()
			out := post(t, srv.URL+path, `{"model":"m","messages":[{"role":"user","content":"`+planted+`"}]}`)
			took := time.Since(start)
			kept := numbers(reKept, out)
			if len(kept) != 1 || time.Duration(kept[0]) < delay || time.Duration(kept[0]) > took {
				t.Fatalf("%s: kept %v of a call of %v", path, kept, took)
			}
			best = min(best, took-time.Duration(kept[0]))
			if strings.Contains(out, planted) {
				t.Fatalf("%s: the answer holds the request", path)
			}
		}
		if best > time.Millisecond {
			t.Errorf("%s: the time said differs by %v from the time of the call", path, best)
		}
	}
	resp, err := http.Get(srv.URL + "/stats") //nolint:noctx // test
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if string(b) != fmt.Sprintf(`{"requests":%d,"streams_open":0,"events":0}`, calls) {
		t.Errorf("stats: %s", b)
	}
}

func TestStreamEndsAsItsFamily(t *testing.T) {
	srv := httptest.NewServer(New(Options{Events: 3, Period: time.Millisecond}))
	defer srv.Close()
	openai := post(t, srv.URL+"/v1/chat/completions", `{"model":"m","stream":true,"stream_options":{"include_usage":true}}`)
	if !strings.HasSuffix(openai, "data: [DONE]\n\n") || !strings.Contains(openai, `"total_tokens":150`) {
		t.Errorf("openai: %s", openai)
	}
	if out := post(t, srv.URL+"/v1/chat/completions", `{"model":"m","stream":true}`); strings.Contains(out, "usage") {
		t.Errorf("usage that was not asked for: %s", out)
	}
	anthropic := post(t, srv.URL+"/v1/messages", `{"model":"m","stream":true}`)
	if !strings.HasSuffix(anthropic, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n") {
		t.Errorf("anthropic: %s", anthropic)
	}
}

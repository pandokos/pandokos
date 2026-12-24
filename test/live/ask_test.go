package live

// What each answer of the gateway does to the money and to the run, with a server that plays the gateway.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const answered = `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":2}}`

func TestWhatACallCostsAndStops(t *testing.T) {
	// At these prices a call is reserved at about four dollars, and an answer with usage costs two thousandths.
	price := Price{In: 1e-9, Out: 1000}
	type answer struct {
		status     int
		code, body string
		protection string
	}
	ok := answer{status: 200, body: answered, protection: "protected"}
	for name, c := range map[string]struct {
		answers []answer // one for each attempt; the last one again
		stream  bool
		want    error
		calls   int
		spent   float64
		stopped bool
		kept    bool
	}{
		"an answer":                         {answers: []answer{ok}, calls: 1, spent: .002, kept: true},
		"a limit, then an answer":           {answers: []answer{{status: 429}, ok}, calls: 2, spent: .002, kept: true},
		"a limit four times":                {answers: []answer{{status: 429}}, want: errStopped, calls: 4, stopped: true},
		"an overload four times":            {answers: []answer{{status: 529}}, want: errStopped, calls: 4, stopped: true},
		"a spent quota":                     {answers: []answer{{status: 429, body: `{"error":{"code":"insufficient_quota"}}`}}, want: errStopped, calls: 1, stopped: true},
		"a time out four times":             {answers: []answer{{status: 504, code: "upstream_timeout"}}, want: errGivenUp, calls: 4, spent: 16},
		"a stream that does not end":        {answers: []answer{{status: 200, protection: "protected", body: "data: {}\n\n"}}, stream: true, want: errGivenUp, calls: 4, spent: 16},
		"refused":                           {answers: []answer{{status: 422, code: "content_not_protectable"}}, want: errRefused, calls: 1},
		"not available four times":          {answers: []answer{{status: 503, code: "protection_unavailable"}}, want: errRefused, calls: 4},
		"not restored":                      {answers: []answer{{status: 502, code: "restoration_failed"}}, want: errRefused, calls: 1, spent: 4, kept: true},
		"not restored in a stream":          {answers: []answer{{status: 200, protection: "protected", body: "data: {\"error\":{\"code\":\"restoration_failed\"}}\n\n"}}, stream: true, want: errRefused, calls: 1, spent: 4, kept: true},
		"a key that the provider takes not": {answers: []answer{{status: 401, body: "no"}}, want: errStopped, calls: 1, stopped: true},
		"an answer without protection":      {answers: []answer{{status: 200, body: answered}}, want: errStopped, calls: 1, stopped: true, spent: 4},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				a := c.answers[min(calls, len(c.answers)-1)]
				calls++
				if a.code != "" {
					w.Header().Set("X-Pandokos-Error", a.code)
				}
				if a.protection != "" {
					w.Header().Set("X-Pandokos-Protection", a.protection)
				}
				w.WriteHeader(a.status)
				_, _ = w.Write([]byte(a.body))
			}))
			defer gateway.Close()
			r, err := newRun(settings{fake: true, dir: t.TempDir(), prices: map[string]Price{Anthropic: price, OpenAI: price},
				caps: map[string]float64{Anthropic: 1000, OpenAI: 1000}})
			if err != nil {
				t.Fatal(err)
			}
			r.inference = gateway.URL
			j := job{target: targets[1], arm: "prose", protocol: chatProtocol, stream: c.stream,
				c: Case{ID: "x", Messages: []Message{{Role: "user", Text: "ciao"}}}}
			_, err = r.ask(j, "s", "", j.history())
			if !errors.Is(err, c.want) || calls != c.calls {
				t.Errorf("%v after %d calls", err, calls)
			}
			if got := r.ledgers[OpenAI].Spent(); got < c.spent-.01 || got > c.spent+.01 || (c.spent == 0) != (got == 0) {
				t.Errorf("spent %v, want %v", got, c.spent)
			}
			if r.isStopped(OpenAI) != c.stopped || (len(r.answers.answers) == 1) != c.kept {
				t.Errorf("stopped %q, %d kept", r.stopped, len(r.answers.answers))
			}
			// A kept answer is not asked again.
			if c.kept {
				_, again := r.ask(j, "s", "", j.history())
				if !errors.Is(again, c.want) || calls != c.calls {
					t.Errorf("asked again: %v, %d calls", again, calls)
				}
			}
		})
	}
}

// An error of a provider is quoted without the key.
func TestAStopQuotesNoKey(t *testing.T) {
	key := "key-" + strings.Repeat("v", 20)
	r := &run{settings: settings{keys: map[string]string{OpenAI: key}}, stopped: map[string]string{}}
	r.stop(OpenAI, "401 wrong key "+key)
	if got := r.stopped[OpenAI]; got != "401 wrong key <hidden>" {
		t.Errorf("%q", got)
	}
}

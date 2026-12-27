package gateway_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/limitstest"
	"github.com/pandokos/pandokos/test/testutil"
)

// leaveBeforeHeaders sends a call and closes its connection once the provider holds the whole request and has answered
// nothing.
func (h *harness) leaveBeforeHeaders(t *testing.T, path string, body []byte, hdr http.Header) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if resp, err := h.request(ctx, t, http.MethodPost, path, body, hdr); err == nil {
			resp.Body.Close()
		}
	}()
	testutil.Eventually(t, 5*time.Second, "the provider to hold the request", func() bool { return h.up.InFlight() == 1 })
	cancel()
	<-done
	if !h.up.WaitCancelled(5 * time.Second) {
		t.Fatal("the provider request was not cancelled")
	}
}

// TestCallerLeavesBeforeTheAnswer: a call that its caller leaves after the whole request was sent, and before the provider
// answered anything, is recorded and settled with an estimate that the record marks as one: the input of what was sent
// and, unless the answer would be streamed, the output that was reserved, within the bound of
// TestWhatACallerCanLeaveIsBounded.
func TestCallerLeavesBeforeTheAnswer(t *testing.T) {
	t.Parallel()
	hang := fakeprovider.ModelHang
	const defaultOutput = 4096 // of the harness
	cases := []struct {
		name, path, body string
		anthropic        bool
		output           int64
		none             bool // an operation without usage
	}{
		{name: "chat with an output limit", path: route, body: `{"model":"` + hang + `","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`, output: 100},
		{name: "chat with choices", path: route, body: `{"model":"` + hang + `","max_tokens":100,"n":3,"messages":[{"role":"user","content":"hi"}]}`, output: 300},
		{name: "chat without an output limit", path: route, body: string(chat(hang, false)), output: defaultOutput},
		{name: "a streamed chat", path: route, body: string(chat(hang, true))},
		{name: "a response", path: opResponses.path, body: `{"model":"` + hang + `","max_output_tokens":70,"input":"hi"}`, output: 70},
		{name: "embeddings", path: opEmbeddings.path, body: string(opEmbeddings.body(hang, false))},
		{name: "messages", path: anthropicRoute, body: string(messages(hang, false)), anthropic: true, output: 16},
		{name: "streamed messages", path: anthropicRoute, body: string(messages(hang, true)), anthropic: true},
		{name: "a count of tokens", path: anthropicRoute + "/count_tokens", body: string(messages(hang, false)), anthropic: true, none: true},
	}
	for _, c := range cases {
		for _, limited := range []bool{true, false} {
			name := c.name + "/without limits"
			if limited {
				name = c.name + "/with limits"
			}
			t.Run(name, func(t *testing.T) {
				lim := testutil.NewStaticLimits()
				mutate := func(o *gateway.Options) {
					if limited {
						o.Limits = lim
					}
				}
				h, hdr := (*harness)(nil), authed()
				if c.anthropic {
					h, hdr = newFamilies(t, mutate), anthropicHdr()
				} else {
					h = newHarness(t, mutate)
				}
				h.leaveBeforeHeaders(t, c.path, []byte(c.body), hdr)
				r := h.settle(t, 1)[0]
				source, input := usage.SourceEstimated, ceil4(len(c.body))
				if c.none {
					source, input = usage.SourceNone, 0
				}
				if r.Outcome != usage.OutcomeCancelled || r.UpstreamStatus != 0 || r.ResponseBytes != nil {
					t.Errorf("outcome %q, upstream status %d, response bytes %v", r.Outcome, r.UpstreamStatus, r.ResponseBytes)
				}
				if r.InputSource != source || r.OutputSource != source || r.Usage.InputTokens != 0 || r.Usage.OutputTokens != 0 {
					t.Errorf("sources %q %q, provider usage %+v", r.InputSource, r.OutputSource, r.Usage)
				}
				if r.Estimated.InputTokens != input || r.Estimated.OutputTokens != c.output {
					t.Errorf("estimated %d in and %d out, want %d and %d", r.Estimated.InputTokens, r.Estimated.OutputTokens, input, c.output)
				}
				if (r.CostStatus == "none") != c.none {
					t.Errorf("cost status %q", r.CostStatus)
				}
				if limited {
					if u := onlySettle(t, lim); u.Tokens != input+c.output {
						t.Errorf("settled %d tokens, want %d", u.Tokens, input+c.output)
					}
				}
			})
		}
	}
}

// partOfAnswer is the body of a provider's answer: the text, and then what next says, once.
type partOfAnswer struct {
	text io.Reader
	next func() error
}

func (b *partOfAnswer) Read(p []byte) (int, error) {
	if n, err := b.text.Read(p); err == nil {
		return n, nil
	}
	return 0, b.next()
}
func (b *partOfAnswer) Close() error { return nil }

// answering is a transport that answers 200 with a type and what body makes of the request.
func answering(contentType string, body func(*http.Request) io.ReadCloser) roundTripFunc {
	return func(r *http.Request) (*http.Response, error) {
		_, _ = io.Copy(io.Discard, r.Body)
		return &http.Response{StatusCode: http.StatusOK, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, ContentLength: -1,
			Header: http.Header{"Content-Type": {contentType}}, Body: body(r), Request: r}, nil
	}
}

// TestCallerLeavesAPlainAnswerBeforeItsEnd: a call whose answer is not streamed, and that its caller leaves after the
// header of the answer and before its end, settles as one that is left before the header: the estimated input and the output
// that was reserved, within the same bound, or what was received when that is more.
func TestCallerLeavesAPlainAnswerBeforeItsEnd(t *testing.T) {
	t.Parallel()
	const model = fakeprovider.ModelBasic
	limited := `{"model":"` + model + `","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`
	for _, c := range []struct {
		name, path, body, received, contentType string
		anthropic, none                         bool
		output                                  int64
	}{
		{name: "nothing received", path: route, body: limited, output: 100},
		{name: "white space received", path: route, body: limited, received: " ", output: 100},
		{name: "more received than reserved", path: route, body: limited, received: `{"choices":[` + strings.Repeat(" ", 1000), output: 253},
		{name: "without an output limit", path: route, body: string(chat(model, false)), received: `{"id":"x"`, output: 4096},
		{name: "a plain answer to a call for a stream", path: route, body: `{"model":"` + model + `","stream":true,"max_tokens":100,"messages":[]}`, received: " ", output: 100},
		{name: "another type", path: route, body: limited, received: "x", contentType: "text/plain", output: 100},
		{name: "a response", path: opResponses.path, body: `{"model":"` + model + `","max_output_tokens":70,"input":"hi"}`, received: " ", output: 70},
		{name: "embeddings", path: opEmbeddings.path, body: string(opEmbeddings.body(model, false)), received: " "},
		{name: "messages", path: anthropicRoute, body: string(messages(model, false)), received: " ", anthropic: true, output: 16},
		{name: "a count of tokens", path: anthropicRoute + "/count_tokens", body: string(messages(model, false)), received: " ", anthropic: true, none: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			lim := testutil.NewStaticLimits()
			ctx, leave := context.WithCancel(context.Background())
			defer leave()
			contentType := "application/json"
			if c.contentType != "" {
				contentType = c.contentType
			}
			mutate := func(o *gateway.Options) {
				o.Limits = lim
				o.Private = answering(contentType, func(r *http.Request) io.ReadCloser {
					return &partOfAnswer{text: strings.NewReader(c.received), next: func() error {
						leave()
						<-r.Context().Done()
						return r.Context().Err()
					}}
				})
			}
			h, hdr := (*harness)(nil), authed()
			if c.anthropic {
				h, hdr = newFamilies(t, mutate), anthropicHdr()
			} else {
				h = newHarness(t, mutate)
			}
			if resp, err := h.request(ctx, t, http.MethodPost, c.path, []byte(c.body), hdr); err == nil {
				resp.Body.Close()
			}
			r := h.settle(t, 1)[0]
			source := usage.SourceEstimated
			if c.none {
				source = usage.SourceNone
			}
			if r.Outcome != usage.OutcomeCancelled || r.UpstreamStatus != 200 || r.ResponseBytes == nil || *r.ResponseBytes != int64(len(c.received)) {
				t.Errorf("outcome %q, upstream status %d, response bytes %v", r.Outcome, r.UpstreamStatus, r.ResponseBytes)
			}
			if r.InputSource != source || r.OutputSource != source || r.Estimated.OutputTokens != c.output || (r.Estimated.InputTokens != 0) == c.none {
				t.Errorf("sources %q %q, estimated %+v, want an output of %d", r.InputSource, r.OutputSource, r.Estimated, c.output)
			}
			if u := onlySettle(t, lim); u.Tokens != r.Estimated.InputTokens+c.output {
				t.Errorf("settled %d tokens, want %d", u.Tokens, r.Estimated.InputTokens+c.output)
			}
		})
	}
}

// TestCallerLeavesAProtectedAnswerBeforeItsEnd: the same holds for a protected call, whose answer the gateway reads whole
// before the caller is sent any of it.
func TestCallerLeavesAProtectedAnswerBeforeItsEnd(t *testing.T) {
	t.Parallel()
	lim := testutil.NewStaticLimits()
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	h := over(t, &provider{}, protecting(), func(o *gateway.Options) {
		o.Limits = lim
		o.Private = answering("application/json", func(r *http.Request) io.ReadCloser {
			return &partOfAnswer{text: strings.NewReader(" "), next: func() error {
				leave()
				<-r.Context().Done()
				return r.Context().Err()
			}}
		})
	})
	if resp, err := h.request(ctx, t, http.MethodPost, wireRoutes[0].path, []byte(wireRoutes[0].body("m-1", "x", false)), wireRoutes[0].header()); err == nil {
		resp.Body.Close()
	}
	r := h.settle(t, 1)[0]
	if r.Outcome != usage.OutcomeCancelled || r.UpstreamStatus != 200 || r.OutputSource != usage.SourceEstimated || r.Estimated.OutputTokens != 4096 {
		t.Errorf("outcome %q, upstream status %d, output source %q, estimated %+v", r.Outcome, r.UpstreamStatus, r.OutputSource, r.Estimated)
	}
	if u := onlySettle(t, lim); u.Tokens != r.Estimated.InputTokens+4096 {
		t.Errorf("settled %d tokens", u.Tokens)
	}
}

// leavingWriter is a caller that leaves when the first bytes of the answer reach it.
type leavingWriter struct {
	http.ResponseWriter
	leave context.CancelFunc
}

func (w leavingWriter) Write([]byte) (int, error) {
	w.leave()
	return 0, io.ErrClosedPipe
}

// TestWhatAnAnswerHasWhenItIsNotLeftBeforeItsEnd: the reservation is not settled for an answer that the provider ended,
// nor for one that ended for another reason than its caller; usage that was read is taken as it is.
func TestWhatAnAnswerHasWhenItIsNotLeftBeforeItsEnd(t *testing.T) {
	t.Parallel()
	whole := `{"id":"` + strings.Repeat("a", 391) + `"}` // 400 bytes
	reported := `{"usage":{"prompt_tokens":3,"completion_tokens":5,"total_tokens":8}}`
	short := func(o *gateway.Options) { o.MaxRequestDuration = 200 * time.Millisecond }
	for _, c := range []struct {
		name, text string
		leaves     bool // when the answer reaches the caller
		ends       bool // the provider ends its answer; it waits otherwise
		cut        bool // the provider closes the connection
		mutate     func(*gateway.Options)
		outcome    usage.Outcome
		reported   bool
		output     int64
	}{
		{name: "the whole answer was received", text: whole, leaves: true, ends: true, outcome: usage.OutcomeCancelled, output: 100},
		{name: "the whole answer was received, with usage", text: reported, leaves: true, ends: true, outcome: usage.OutcomeCancelled, reported: true, output: 5},
		{name: "the provider closes the connection", text: whole, cut: true, outcome: usage.OutcomeUpstreamError, output: 100},
		{name: "the longest duration of a call ended", text: whole, mutate: short, outcome: usage.OutcomeTimeout, output: 100},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The proxy aborts a call whose answer cannot be copied only below a server.
			ctx, leave := context.WithCancel(context.WithValue(context.Background(), http.ServerContextKey, &http.Server{}))
			defer leave()
			h := newHarness(t, func(o *gateway.Options) {
				o.Private = answering("application/json", func(r *http.Request) io.ReadCloser {
					if c.ends { // the end comes with the last bytes, as it does for an answer with a length
						return io.NopCloser(iotest.DataErrReader(strings.NewReader(c.text)))
					}
					return &partOfAnswer{text: strings.NewReader(c.text), next: func() error {
						if c.cut {
							return io.ErrUnexpectedEOF
						}
						<-r.Context().Done()
						return r.Context().Err()
					}}
				})
				if c.mutate != nil {
					c.mutate(o)
				}
			})
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, route, strings.NewReader(string(chat(fakeprovider.ModelBasic, false))))
			req.Header = authed()
			w := newDiscard()
			if c.leaves {
				w = leavingWriter{ResponseWriter: w, leave: leave}
			}
			func() {
				defer func() { _ = recover() }()
				h.handler.ServeHTTP(w, req)
			}()
			r := h.settle(t, 1)[0]
			got, source := r.Estimated.OutputTokens, usage.SourceEstimated
			if c.reported {
				got, source = r.Usage.OutputTokens, usage.SourceProvider
			}
			if r.Outcome != c.outcome || r.OutputSource != source || got != c.output {
				t.Errorf("outcome %q (want %q), source %q, output %d (want %d)", r.Outcome, c.outcome, r.OutputSource, got, c.output)
			}
		})
	}
}

// TestCallsLeftBeforeTheAnswerReachTheTokenLimit: such calls fill a token limit as the others do.
func TestCallsLeftBeforeTheAnswerReachTheTokenLimit(t *testing.T) {
	t.Parallel()
	real := limitstest.New(t, testPrincipal, limits.Rule{SubjectKind: limits.SubjectTenant, Metric: limits.TokensPerMinute, Value: 3000, Enforce: true})
	h := newHarness(t, func(o *gateway.Options) { o.Limits = real })
	body := func(model string) []byte {
		return []byte(`{"model":"` + model + `","max_tokens":100,"messages":[{"role":"user","content":"` + strings.Repeat("word ", 1600) + `"}]}`)
	}
	h.leaveBeforeHeaders(t, route, body(fakeprovider.ModelHang), authed())
	testutil.Eventually(t, 5*time.Second, "the reservation to end", func() bool { return real.Outstanding() == 0 })
	c := h.sendAuthed(t, route, body(fakeprovider.ModelBasic))
	if c.status != http.StatusTooManyRequests || c.header.Get(family.HeaderLimitMetric) != string(limits.TokensPerMinute) {
		t.Errorf("the next call of the same size: %d, metric %q, want a refusal by the token limit", c.status, c.header.Get(family.HeaderLimitMetric))
	}
}

// TestNothingIsEstimatedForACallThatWasNotAnswered: a call that ends without an answer for another reason than its caller
// has no usage and settles no tokens.
func TestNothingIsEstimatedForACallThatWasNotAnswered(t *testing.T) {
	t.Parallel()
	short := func(o *gateway.Options) { o.MaxRequestDuration = 200 * time.Millisecond }
	check := func(t *testing.T, h *harness, lim *testutil.StaticLimits, outcome usage.Outcome) {
		t.Helper()
		r := h.settle(t, 1)[0]
		if r.Outcome != outcome || r.InputSource != usage.SourceNone || r.OutputSource != usage.SourceNone || r.CostStatus != "none" {
			t.Errorf("outcome %q (want %q), sources %q %q, cost %q", r.Outcome, outcome, r.InputSource, r.OutputSource, r.CostStatus)
		}
		if u := onlySettle(t, lim); u.Tokens != 0 || u.Cost.Known {
			t.Errorf("settled %+v, want nothing", u)
		}
	}
	for name, c := range map[string]struct {
		model   string
		mutate  func(*gateway.Options)
		outcome usage.Outcome
	}{
		"the provider answers 500":             {fakeprovider.ModelError500Echo, nil, usage.OutcomeUpstreamError},
		"the provider closes the connection":   {fakeprovider.ModelClose, nil, usage.OutcomeUpstreamError},
		"the longest duration of a call ended": {fakeprovider.ModelHang, short, usage.OutcomeTimeout},
	} {
		t.Run(name, func(t *testing.T) {
			lim := testutil.NewStaticLimits()
			h := newHarness(t, func(o *gateway.Options) {
				o.Limits = lim
				if c.mutate != nil {
					c.mutate(o)
				}
			})
			h.sendAuthed(t, route, chat(c.model, false))
			check(t, h, lim, c.outcome)
		})
	}
	t.Run("the process is forced down", func(t *testing.T) {
		lim := testutil.NewStaticLimits()
		h := newHarness(t, func(o *gateway.Options) { o.Limits = lim })
		ctx, stop := context.WithCancelCause(context.Background())
		defer stop(nil)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, route, strings.NewReader(string(chat(fakeprovider.ModelHang, false))))
		req.Header = authed()
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer func() { _ = recover() }()
			h.handler.ServeHTTP(newDiscard(), req)
		}()
		testutil.Eventually(t, 5*time.Second, "the provider to hold the request", func() bool { return h.up.InFlight() == 1 })
		stop(gateway.ErrShutdown)
		<-done
		check(t, h, lim, usage.OutcomeCancelled)
	})
	t.Run("the caller left while the request was being sent", func(t *testing.T) {
		lim := testutil.NewStaticLimits()
		sending := make(chan struct{})
		h := newHarness(t, func(o *gateway.Options) {
			o.Limits = lim
			o.Private = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				_, _ = io.CopyN(io.Discard, r.Body, 1)
				close(sending)
				<-r.Context().Done()
				return nil, r.Context().Err()
			})
		})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() { <-sending; cancel() }()
		if resp, err := h.request(ctx, t, http.MethodPost, route, chat(fakeprovider.ModelBasic, false), authed()); err == nil {
			resp.Body.Close()
		}
		check(t, h, lim, usage.OutcomeCancelled)
	})
}

// boundedCatalogue gives every model the same output figures.
type boundedCatalogue struct {
	gateway.Catalogue
	maximum, model int64
}

func (c boundedCatalogue) Resolve(ctx context.Context, p authz.Principal, provider, model string) (gateway.Target, error) {
	t, err := c.Catalogue.Resolve(ctx, p, provider, model)
	t.MaxOutputTokens, t.DefaultOutputTokens = c.maximum, c.model
	return t, err
}

// TestWhatACallerCanLeaveIsBounded: the output that is settled for a plain answer that its caller left is at most the
// model's max_output_tokens for each choice and, for a model that has none, limits.default_output_tokens. What was
// received is never settled for less, and what is reserved while the call is under way does not change.
func TestWhatACallerCanLeaveIsBounded(t *testing.T) {
	t.Parallel()
	const huge = 999_999_900
	for _, c := range []struct {
		name             string
		limit, choices   string // members of the body
		maximum, model   int64
		received         string // of the answer; empty: the caller leaves before its header
		reserved, output int64
	}{
		{name: "a large output limit", limit: `"max_tokens":999999900,`, reserved: huge, output: 4096},
		{name: "a large output limit and choices", limit: `"max_tokens":999999900,`, choices: `"n":3,`, reserved: 3 * huge, output: 3 * 4096},
		{name: "an output limit below the default", limit: `"max_tokens":100,`, choices: `"n":3,`, reserved: 300, output: 300},
		{name: "a model with a larger default", model: 20_000, reserved: 20_000, output: 4096},
		{name: "a model with a maximum", limit: `"max_tokens":999999900,`, choices: `"n":2,`, maximum: 30_000, reserved: 60_000, output: 60_000},
		{name: "a model with a maximum and a default", maximum: 30_000, model: 20_000, reserved: 20_000, output: 20_000},
		{name: "a part of the answer", limit: `"max_tokens":999999900,`, received: " ", reserved: huge, output: 4096},
		{name: "more received than the bound", limit: `"max_tokens":999999900,`, received: strings.Repeat(" ", 20_000), reserved: huge, output: 5000},
		{name: "a part of the answer of a model with a maximum", limit: `"max_tokens":999999900,`, maximum: 30_000, received: " ", reserved: 30_000, output: 30_000},
	} {
		t.Run(c.name, func(t *testing.T) {
			lim := testutil.NewStaticLimits()
			ctx, leave := context.WithCancel(context.Background())
			defer leave()
			h := newHarness(t, func(o *gateway.Options) {
				o.Limits = lim
				o.Catalogue = boundedCatalogue{Catalogue: o.Catalogue, maximum: c.maximum, model: c.model}
				if c.received != "" {
					o.Private = answering("application/json", func(r *http.Request) io.ReadCloser {
						return &partOfAnswer{text: strings.NewReader(c.received), next: func() error {
							leave()
							<-r.Context().Done()
							return r.Context().Err()
						}}
					})
				}
			})
			body := []byte(`{"model":"` + fakeprovider.ModelHang + `",` + c.limit + c.choices + `"messages":[{"role":"user","content":"hi"}]}`)
			if c.received == "" {
				h.leaveBeforeHeaders(t, route, body, authed())
			} else if resp, err := h.request(ctx, t, http.MethodPost, route, body, authed()); err == nil {
				resp.Body.Close()
			}
			r := h.settle(t, 1)[0]
			if r.Outcome != usage.OutcomeCancelled || r.OutputSource != usage.SourceEstimated || r.Estimated.OutputTokens != c.output {
				t.Errorf("outcome %q, output source %q, estimated %+v, want an output of %d", r.Outcome, r.OutputSource, r.Estimated, c.output)
			}
			if u := onlySettle(t, lim); u.Tokens != r.Estimated.InputTokens+c.output {
				t.Errorf("settled %d tokens, want %d", u.Tokens, r.Estimated.InputTokens+c.output)
			}
			if got := lim.Of("reserve")[0].Estimate.OutputTokens; got != c.reserved {
				t.Errorf("reserved an output of %d, want %d", got, c.reserved)
			}
		})
	}
}

// TestACallThatIsLeftDoesNotUseUpALimit: a caller that asks for the whole of a token limit and leaves does not take it
// from the calls that follow.
func TestACallThatIsLeftDoesNotUseUpALimit(t *testing.T) {
	t.Parallel()
	real := limitstest.New(t, testPrincipal, limits.Rule{SubjectKind: limits.SubjectTenant, Metric: limits.TokensPerMinute, Value: 1_000_000_000, Enforce: true})
	h := newHarness(t, func(o *gateway.Options) { o.Limits = real })
	h.leaveBeforeHeaders(t, route, []byte(`{"model":"`+fakeprovider.ModelHang+`","max_tokens":999999900,"messages":[{"role":"user","content":"hi"}]}`), authed())
	testutil.Eventually(t, 5*time.Second, "the reservation to end", func() bool { return real.Outstanding() == 0 })
	if c := h.sendAuthed(t, route, chat(fakeprovider.ModelBasic, false)); c.status != http.StatusOK {
		t.Errorf("the next call: %d %s", c.status, c.body)
	}
}

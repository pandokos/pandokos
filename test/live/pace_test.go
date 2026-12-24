package live

// The pace against a clock that the test moves: Sleep adds to the time and returns.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var epoch = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)

func header(values ...string) http.Header {
	h := http.Header{}
	for i := 0; i+1 < len(values); i += 2 {
		h.Set(values[i], values[i+1])
	}
	return h
}

func noJitter() float64 { return 0 }

func TestThePaceIsNeverPassedInAnyMinute(t *testing.T) {
	type made struct {
		start, end time.Time
		in, out    int
	}
	for name, limits := range map[string]Limits{
		"apart":    {Requests: 30, Input: 20000, Output: 9000},
		"requests": {Requests: 7, Input: 1000000, Output: 1000000},
		"together": {Requests: 60, Total: 30000},
	} {
		t.Run(name, func(t *testing.T) {
			clock := &VirtualClock{now: epoch}
			p := NewPacer(limits, clock, noJitter)
			var calls []made
			for i := range 200 {
				in, out := 500+(i*937)%3000, 100+(i*613)%3900
				s := p.Acquire(in, 4000)
				c := made{start: clock.Now(), in: in, out: out}
				clock.Sleep(time.Duration(i%4) * time.Second) // the answer takes its time
				p.Done(s, in, out)
				c.end = clock.Now()
				calls = append(calls, c)
			}
			// A window that begins where a call ends or starts is the fullest there is.
			for i, first := range calls {
				var requests, input, output, total int
				for _, c := range calls[i:] {
					if c.start.Sub(first.start) < time.Minute {
						requests++
					}
					if c.start.Sub(first.end) < time.Minute {
						input, output, total = input+c.in, output+c.out, total+c.in+4000
					}
				}
				if requests > limits.Requests || limits.Input > 0 && input > limits.Input ||
					limits.Output > 0 && output > limits.Output || limits.Total > 0 && total > limits.Total {
					t.Fatalf("the minute from call %d holds %d requests, %d in, %d out, %d together", i, requests, input, output, total)
				}
			}
			for i := 1; i < len(calls); i++ {
				if gap := calls[i].start.Sub(calls[i-1].start); gap < time.Minute/time.Duration(limits.Requests) {
					t.Fatalf("calls %d and %d start %v apart: a burst", i-1, i, gap)
				}
			}
			// The pace holds the run back, and not for ever.
			if took := clock.Now().Sub(epoch); took < 6*time.Minute || took > 100*time.Minute {
				t.Errorf("200 calls took %v", took)
			}
		})
	}
}

// A provider may hold a limit of a minute over some seconds, so calls under way at once do not start together:
// each one starts when what the call before it reserved has had its time. An answer that used less frees it.
func TestNoBurstOfSomeSeconds(t *testing.T) {
	clock := &VirtualClock{now: epoch}
	p := NewPacer(Limits{Requests: 1000, Input: 500000, Output: 100000}, clock, noJitter)
	var starts []time.Time
	var slots []*Slot
	for range 4 {
		slots = append(slots, p.Acquire(1000, 4000))
		starts = append(starts, clock.Now())
	}
	for i := 1; i < len(starts); i++ {
		// 4000 tokens of output at 100000 a minute are 2.4 seconds.
		if gap := starts[i].Sub(starts[i-1]); gap != 2400*time.Millisecond {
			t.Errorf("calls %d and %d under way start %v apart", i-1, i, gap)
		}
	}
	p.Done(slots[3], 1000, 100)
	before := clock.Now()
	p.Done(p.Acquire(1000, 4000), 1000, 100)
	// The last call used 100: the next one waits for its input alone, 0.12 seconds after it started.
	if waited := clock.Now().Sub(before); waited > time.Second {
		t.Errorf("after a short answer the next call waited %v", waited)
	}
	// Over any five seconds of a long run, no more than five seconds of the limit and one call.
	clock = &VirtualClock{now: epoch}
	p = NewPacer(Limits{Requests: 1000, Input: 500000, Output: 100000}, clock, noJitter)
	type made struct {
		at      time.Time
		in, out int
	}
	var calls []made
	for i := range 300 {
		in, out := 500+(i*937)%30000, 100+(i*613)%3900
		s := p.Acquire(in, 4000)
		calls = append(calls, made{clock.Now(), in, out})
		p.Done(s, in, out)
	}
	for i, first := range calls {
		var in, out int
		for _, c := range calls[i:] {
			if c.at.Sub(first.at) < 5*time.Second {
				in, out = in+c.in, out+c.out
			}
		}
		if in > 500000/12+30500 || out > 100000/12+4000 {
			t.Fatalf("five seconds from call %d hold %d in and %d out", i, in, out)
		}
	}
}

// limited is an answer of a limit to a call that starts now, after every hold.
func limited(p *Pacer, status int, h http.Header) error {
	s := p.Acquire(1, 1)
	p.Done(s, 0, 0)
	return p.Limited(s, status, h)
}

func TestALimitHoldsTheWholeProvider(t *testing.T) {
	clock := &VirtualClock{now: epoch}
	p := NewPacer(Limits{Requests: 600}, clock, noJitter)
	if err := limited(p, 429, header("Retry-After", "30")); err != nil {
		t.Fatal(err)
	}
	before := clock.Now()
	p.Done(p.Acquire(1, 1), 1, 1) // another call of the same provider
	if waited := clock.Now().Sub(before); waited < 30*time.Second || waited > 31*time.Second {
		t.Errorf("the next call waited %v", waited)
	}
	// Without the header the wait grows, and has some chance in it.
	for name, jitter := range map[string]float64{"none": 0, "all": 1} {
		var waits []time.Duration
		c := &VirtualClock{now: epoch}
		q := NewPacer(Limits{Requests: 600000}, c, func() float64 { return jitter })
		s := q.Acquire(1, 1)
		for range 3 {
			if err := q.Limited(s, 529, http.Header{}); err != nil {
				t.Fatal(err)
			}
			at := c.Now()
			s = q.Acquire(1, 1)
			waits = append(waits, c.Now().Sub(at).Round(time.Second))
		}
		want := map[string][]time.Duration{"none": {5 * time.Second, 10 * time.Second, 20 * time.Second},
			"all": {10 * time.Second, 20 * time.Second, 40 * time.Second}}[name]
		for i := range want {
			if waits[i] != want[i] {
				t.Errorf("%s: waits %v", name, waits)
				break
			}
		}
		if err := q.Limited(s, 429, http.Header{}); !errors.Is(err, errTooManyLimits) {
			t.Errorf("the fourth in a row: %v", err)
		}
		if limited, overloaded := q.Seen(); limited != 1 || overloaded != 3 {
			t.Errorf("%d limited, %d overloaded", limited, overloaded)
		}
	}
	// A wait of an hour and "do not retry" stop at once.
	for name, h := range map[string]http.Header{"long": header("Retry-After", "3600"), "told not to": header("X-Should-Retry", "false")} {
		if err := limited(NewPacer(Limits{}, &VirtualClock{now: epoch}, noJitter), 429, h); err == nil {
			t.Errorf("%s: goes on", name)
		}
	}
}

// A limit, an answer, a limit, an answer does not go on for ever: each halves the pace, and the tenth of a run
// stops the provider.
func TestTheLimitsOfARunHaveABound(t *testing.T) {
	p := NewPacer(Limits{Requests: 1000, Input: 500000, Output: 100000}, &VirtualClock{now: epoch}, noJitter)
	for i := range 9 {
		if err := limited(p, 429, header("Retry-After", "1")); err != nil {
			t.Fatalf("limit %d: %v", i+1, err)
		}
		if i == 0 && p.Limits() != (Limits{Requests: 500, Input: 250000, Output: 50000}) {
			t.Errorf("after one limit: %+v", p.Limits())
		}
		p.Served()
	}
	if err := limited(p, 429, header("Retry-After", "1")); !errors.Is(err, errTooManyLimits) {
		t.Errorf("the tenth: %v", err)
	}
	// The pace stays one that lets a call through: a request a minute and the room of one call.
	if got := p.Limits(); got != (Limits{Requests: 1, Input: 10000, Output: outputLimit}) {
		t.Errorf("after ten limits: %+v", got)
	}
	// An overload says nothing of the pace.
	q := NewPacer(Limits{Requests: 1000}, &VirtualClock{now: epoch}, noJitter)
	for range 20 {
		if err := limited(q, 529, header("Retry-After", "1")); err != nil {
			t.Fatal(err)
		}
		q.Served()
	}
	if q.Limits().Requests != 1000 {
		t.Errorf("after overloads: %+v", q.Limits())
	}
}

// The limits that answer the calls under way at one moment are one: they neither stop the run nor halve the pace
// more than once.
func TestLimitsOfOneMomentCountOnce(t *testing.T) {
	clock := &VirtualClock{now: epoch}
	p := NewPacer(Limits{Requests: 1000, Input: 500000, Output: 100000}, clock, noJitter)
	var under []*Slot
	for range 4 {
		under = append(under, p.Acquire(1000, 4000))
	}
	for i, s := range under {
		clock.Sleep(10 * time.Millisecond)
		p.Done(s, 0, 0)
		if err := p.Limited(s, 429, header("Retry-After", "20")); err != nil {
			t.Fatalf("answer %d: %v", i+1, err)
		}
	}
	last := clock.Now()
	if got := p.Limits(); got != (Limits{Requests: 500, Input: 250000, Output: 50000}) {
		t.Errorf("halved more than once: %+v", got)
	}
	// Each of them is still seen and obeyed: the wait is the one of the last answer.
	if limited, _ := p.Seen(); limited != 4 {
		t.Errorf("%d seen", limited)
	}
	s := p.Acquire(1, 1)
	if waited := clock.Now().Sub(last); waited < 20*time.Second {
		t.Errorf("the next call waited %v", waited)
	}
	// A call that started after the hold is a new one.
	if err := p.Limited(s, 429, header("Retry-After", "20")); err != nil || p.Limits().Requests != 250 {
		t.Errorf("%v %+v", err, p.Limits())
	}
}

func TestThePaceSlowsBeforeTheLimit(t *testing.T) {
	soon := epoch.Add(40 * time.Second).Format(time.RFC3339)
	for name, h := range map[string]http.Header{
		"anthropic": header("Anthropic-Ratelimit-Output-Tokens-Limit", "100000",
			"Anthropic-Ratelimit-Output-Tokens-Remaining", "9000", "Anthropic-Ratelimit-Output-Tokens-Reset", soon),
		"openai": header("X-Ratelimit-Limit-Tokens", "100000", "X-Ratelimit-Remaining-Tokens", "9000",
			"X-Ratelimit-Reset-Tokens", "40s"),
	} {
		clock := &VirtualClock{now: epoch}
		p := NewPacer(Limits{Requests: 600}, clock, noJitter)
		p.Done(p.Acquire(1, 1), 1, 1)
		p.Observe(h)
		p.Done(p.Acquire(1, 1), 1, 1)
		if waited := clock.Now().Sub(epoch); waited < 40*time.Second || waited > 41*time.Second {
			t.Errorf("%s: little left, and the next call waited %v", name, waited)
		}
		if limited, _ := p.Seen(); limited != 0 {
			t.Errorf("%s: %d limited", name, limited)
		}
	}
	// A provider that allows less than the pace lowers it, to a quarter of what it says; more does not raise it.
	p := NewPacer(Limits{Requests: 50, Input: 50000, Output: 20000}, &VirtualClock{now: epoch}, noJitter)
	p.Observe(header("Anthropic-Ratelimit-Requests-Limit", "10", "Anthropic-Ratelimit-Input-Tokens-Limit", "30000",
		"Anthropic-Ratelimit-Output-Tokens-Limit", "900000"))
	if got := p.Limits(); got != (Limits{Requests: 2, Input: 7500, Output: 20000}) {
		t.Errorf("%+v", got)
	}
}

// A run that goes on after another one waits a minute, which the provider may still count, and then starts one
// call after the other.
func TestAResumedRunStartsWithoutABurst(t *testing.T) {
	s := fakeSettings(t, nil)
	first, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	clock := first.pacers[Anthropic].clock
	before := clock.Now()
	first.pacers[Anthropic].Done(first.pacers[Anthropic].Acquire(1, 1), 1, 1)
	if waited := clock.Now().Sub(before); waited > time.Second {
		t.Errorf("a new run waited %v", waited)
	}
	held, err := first.ledgers[Anthropic].Reserve(Planned{BodyBytes: 10, OutputLimit: 10})
	if err != nil || first.ledgers[Anthropic].Settle(held, Usage{In: 1, Out: 1}) != nil {
		t.Fatal(err)
	}
	first.close()
	second, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	clock = second.pacers[Anthropic].clock
	before = clock.Now()
	var starts []time.Duration
	for range 3 {
		second.pacers[Anthropic].Done(second.pacers[Anthropic].Acquire(1000, 4000), 1000, 100)
		starts = append(starts, clock.Now().Sub(before))
	}
	if starts[0] < time.Minute || starts[1]-starts[0] < 100*time.Millisecond || starts[2]-starts[1] < 100*time.Millisecond {
		t.Errorf("the calls of a resumed run start after %v", starts)
	}
}

// Through the calls of a run: a limit of one provider keeps its next call waiting and not the other's, and a few
// in a row stop the provider with the reason, without a further request.
func TestALimitThroughTheCalls(t *testing.T) {
	var r *run
	var at []time.Duration
	limits := 1
	var began time.Time
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		at = append(at, r.pacers[OpenAI].clock.Now().Sub(began))
		if limits > 0 {
			limits--
			w.Header().Set("Retry-After", "45")
			w.WriteHeader(429)
			return
		}
		w.Header().Set("X-Pandokos-Protection", "protected")
		_, _ = w.Write([]byte(answered))
	}))
	defer gateway.Close()
	r, err := newRun(fakeSettings(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	r.inference, began = gateway.URL, r.pacers[OpenAI].clock.Now()
	call := func(text string) error {
		j := job{target: targets[1], arm: "prose", protocol: chatProtocol, c: Case{ID: text, Messages: []Message{{Role: "user", Text: text}}}}
		_, err := r.ask(j, "s", "", j.history())
		return err
	}
	other := r.pacers[Anthropic].clock.Now()
	if err := call("one"); err != nil {
		t.Fatal(err)
	}
	if len(at) != 2 || at[1]-at[0] < 45*time.Second {
		t.Errorf("requests at %v", at)
	}
	r.pacers[Anthropic].Done(r.pacers[Anthropic].Acquire(1, 1), 1, 1)
	if waited := r.pacers[Anthropic].clock.Now().Sub(other); waited > time.Second {
		t.Errorf("the other provider waited %v", waited)
	}
	at, limits = nil, 1000
	if err := call("two"); !errors.Is(err, errStopped) || len(at) != 4 || r.stopped[OpenAI] == "" || r.stopped[Anthropic] != "" {
		t.Errorf("%v after %d requests: %q", err, len(at), r.stopped)
	}
	if err := call("three"); !errors.Is(err, errStopped) || len(at) != 4 {
		t.Errorf("a call after the stop: %v, %d requests", err, len(at))
	}
	if limited, _ := r.pacers[OpenAI].Seen(); limited != 5 {
		t.Errorf("%d limits counted", limited)
	}
}

// Without a variable Anthropic keeps to a quarter of the limits of its lowest tier, four calls at once at most,
// and OpenAI, whose tier is not known, to a careful pace.
func TestTheDefaultPace(t *testing.T) {
	s, err := settingsFrom(environment(map[string]string{"PANDOKOS_LIVE_PROVIDER": "fake"}), "root")
	if err != nil {
		t.Fatal(err)
	}
	if s.parallel[Anthropic] != 4 || s.parallel[OpenAI] != 2 ||
		s.limits[Anthropic] != (Limits{Requests: 1000, Input: 500000, Output: 100000}) || s.limits[OpenAI] != (Limits{Requests: 60, Total: 100000}) {
		t.Errorf("%v %+v", s.parallel, s.limits)
	}
	s = fakeSettings(t, map[string]string{"RPM_ANTHROPIC": "3200", "ITPM_ANTHROPIC": "1600000", "OTPM_ANTHROPIC": "320000",
		"RPM_OPENAI": "4000", "TPM_OPENAI": "1600000"})
	if s.limits[Anthropic] != (Limits{Requests: 3200, Input: 1600000, Output: 320000}) || s.limits[OpenAI] != (Limits{Requests: 4000, Total: 1600000}) {
		t.Errorf("%+v", s.limits)
	}
	// The lines before the first call name the pace and a duration for the full run.
	r, err := newRun(fakeSettings(t, map[string]string{"PARALLEL_ANTHROPIC": "4", "PARALLEL_OPENAI": "2"}))
	if err != nil {
		t.Fatal(err)
	}
	jobs, _, err := jobsOf(0)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := r.paceLines(jobs)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{"anthropic: at most 4 calls at a time, 1000 requests, 500000 tokens of input and 100000 of output a minute",
		"openai: at most 2 calls at a time, 60 requests and 100000 tokens a minute", "1262 calls", "about "} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in\n%s", want, all)
		}
	}
	t.Log(all)
}

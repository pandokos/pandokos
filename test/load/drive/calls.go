package drive

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/test/load/hist"
)

// CallsOptions are calls with whole answers at a rate.
type CallsOptions struct {
	Callers    []Caller // taken in turn
	Rate       float64  // calls a second
	Duration   time.Duration
	Warmup     time.Duration // before the measured time; its calls are sent and not measured
	WarmupRate float64       // a tenth of Rate when 0
	Seed       uint64
	Timeout    time.Duration // of one call, 30 s when 0
	Client     *http.Client  // NewClient when nil
}

// CallsResult is what a run of calls measured. Sent counts every call, the warm-up included; the other counts are of
// the measured time.
type CallsResult struct {
	Start                        time.Time  // the arrivals count from it, the warm-up first
	Waiting                      *hist.Hist // last byte received less due, less the time the mock kept the call
	Sent, Measured, Failed, Late int64
	Failures                     map[string]int64
}

// Calls makes the run. It returns when every call has ended.
func Calls(ctx context.Context, o CallsOptions) (*CallsResult, error) {
	if o.Timeout == 0 {
		o.Timeout = 30 * time.Second
	}
	if o.WarmupRate == 0 {
		o.WarmupRate = o.Rate / 10
	}
	if o.Client == nil {
		o.Client = NewClient(int(o.Rate) * 2)
	}
	warm := Arrivals(o.WarmupRate, o.Warmup, o.Seed+1)
	due := Arrivals(o.Rate, o.Duration, o.Seed)
	r := &CallsResult{Waiting: &hist.Hist{}}
	var (
		mu    sync.Mutex
		fails failures
		wg    sync.WaitGroup
		late  atomic.Int64
		sent  atomic.Int64
	)
	start := time.Now()
	r.Start = start
	call := func(i int, at time.Time, measured bool) {
		defer wg.Done()
		isLate := time.Since(at) > lateAfter
		waiting, failure := oneCall(ctx, o, o.Callers[i%len(o.Callers)], at)
		sent.Add(1)
		if failure != "" {
			fails.add(failure) // a failed call of the warm-up is counted too: nothing is left out
		}
		if !measured {
			return
		}
		if isLate {
			late.Add(1)
		}
		mu.Lock()
		defer mu.Unlock()
		r.Measured++
		if failure != "" {
			r.Failed++
			return
		}
		r.Waiting.Record(waiting)
	}
	n := 0
	for _, phase := range []struct {
		from     time.Duration
		offsets  []time.Duration
		measured bool
	}{{0, warm, false}, {o.Warmup, due, true}} {
		for _, d := range phase.offsets {
			at := start.Add(phase.from + d)
			if !sleepUntil(ctx, at) {
				wg.Wait()
				return nil, ctx.Err()
			}
			wg.Add(1)
			go call(n, at, phase.measured)
			n++
		}
	}
	wg.Wait()
	r.Sent, r.Late, r.Failures = sent.Load(), late.Load(), fails.counts()
	return r, ctx.Err()
}

func oneCall(ctx context.Context, o CallsOptions, c Caller, due time.Time) (time.Duration, string) {
	ctx, cancel := context.WithDeadline(ctx, time.Now().Add(o.Timeout))
	defer cancel()
	resp, failure := send(ctx, o.Client, c)
	if failure != "" {
		return 0, failure
	}
	defer resp.Body.Close() //nolint:errcheck // read to the end below
	var body bytes.Buffer
	_, err := io.Copy(&body, resp.Body)
	ended := time.Now()
	if err != nil {
		return 0, transport(err, failCut)
	}
	if c.Untimed {
		return ended.Sub(due), ""
	}
	kept, ok := number(body.Bytes(), "kept=")
	if !ok {
		return 0, failNoTiming
	}
	return ended.Sub(due) - time.Duration(kept), ""
}

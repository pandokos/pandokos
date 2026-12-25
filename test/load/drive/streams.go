package drive

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/test/load/hist"
	"github.com/pandokos/pandokos/test/load/mock"
)

// StreamsOptions are streams opened over a ramp and held through a plateau. The mock must send events for longer than
// ramp and plateau together.
type StreamsOptions struct {
	Callers       []Caller
	Streams       int
	Ramp, Plateau time.Duration
	Seed          uint64
	// SameHost says that the driver and the mock run on one host, so that the delay of an event can be measured with the
	// monotonic clock they share. Without it the delay is left out, not estimated.
	SameHost bool
	Timeout  time.Duration // of a stream beyond ramp and plateau, 60 s when 0
	Client   *http.Client
}

// StreamsResult is what a run of streams measured.
type StreamsResult struct {
	FirstEvent *hist.Hist // received less due, less the time the mock kept the call before its first event
	Delay      *hist.Hist // of an event of the plateau, received less sent; nil when not on one host
	Sent       int64      // streams opened
	Failed     int64      // streams refused, lost or ended early
	Late       int64
	Events     int64 // events received, of the whole run
	PeakOpen   int64
	Failures   map[string]int64
}

// shards is how many histograms of delays there are: a stream writes to one of them, so that the streams do not wait for
// one another.
const shards = 32

type shard struct {
	mu   sync.Mutex
	hist hist.Hist
}

type streamRun struct {
	o                    StreamsOptions
	plateauFrom, plateau time.Time // the start and the end of the plateau
	delays               [shards]shard
	mu                   sync.Mutex
	first                hist.Hist
	open, peak, events   atomic.Int64
	late, failed         atomic.Int64
	fails                failures
}

// Streams makes the run. It returns when every stream has ended.
func Streams(ctx context.Context, o StreamsOptions) (*StreamsResult, error) {
	if o.Timeout == 0 {
		o.Timeout = time.Minute
	}
	if o.Client == nil {
		o.Client = NewClient(o.Streams)
	}
	offsets := rampArrivals(o.Streams, o.Ramp, o.Seed)
	start := time.Now()
	s := &streamRun{o: o, plateauFrom: start.Add(o.Ramp), plateau: start.Add(o.Ramp + o.Plateau)}
	ctx, cancel := context.WithDeadline(ctx, s.plateau.Add(o.Timeout))
	defer cancel()
	var wg sync.WaitGroup
	for i, d := range offsets {
		at := start.Add(d)
		if !sleepUntil(ctx, at) {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.stream(ctx, i, at)
		}()
	}
	wg.Wait()
	r := &StreamsResult{FirstEvent: &s.first, Sent: int64(len(offsets)), Failed: s.failed.Load(), Late: s.late.Load(),
		Events: s.events.Load(), PeakOpen: s.peak.Load(), Failures: s.fails.counts()}
	if o.SameHost {
		r.Delay = &hist.Hist{}
		for i := range s.delays {
			r.Delay.Merge(&s.delays[i].hist)
		}
	}
	if err := ctx.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return r, err
	}
	return r, nil
}

func (s *streamRun) fail(kind string) {
	s.failed.Add(1)
	s.fails.add(kind)
}

func (s *streamRun) stream(ctx context.Context, i int, due time.Time) {
	if time.Since(due) > lateAfter {
		s.late.Add(1)
	}
	resp, failure := send(ctx, s.o.Client, s.o.Callers[i%len(s.o.Callers)])
	if failure != "" {
		s.fail(failure)
		return
	}
	defer resp.Body.Close() //nolint:errcheck // nothing to do
	open := s.open.Add(1)
	defer s.open.Add(-1)
	for p := s.peak.Load(); open > p && !s.peak.CompareAndSwap(p, open); p = s.peak.Load() {
	}
	br := bufio.NewReaderSize(resp.Body, 4096)
	sh := &s.delays[i%shards]
	firstSeen, done := false, false
	var line []byte
	for {
		// A line longer than the buffer is put together in line; the buffer is reused from one line to the next.
		part, err := br.ReadSlice('\n')
		line = append(line, part...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if at, ok := number(line, "at="); ok {
			now, received := mock.Now(), time.Now()
			s.events.Add(1)
			if !firstSeen {
				firstSeen = true
				if kept, ok := number(line, "kept="); ok {
					s.mu.Lock()
					s.first.Record(received.Sub(due) - time.Duration(kept))
					s.mu.Unlock()
				}
			}
			if s.o.SameHost && !received.Before(s.plateauFrom) && received.Before(s.plateau) {
				sh.mu.Lock()
				sh.hist.Record(time.Duration(now - at))
				sh.mu.Unlock()
			}
		}
		if bytes.HasPrefix(line, []byte("data: [DONE]")) || bytes.Contains(line, []byte(`"type":"message_stop"`)) {
			done = true
		}
		line = line[:0]
		if err != nil {
			switch {
			case !done:
				s.fail(transport(ctx.Err(), failCut))
			case !firstSeen:
				s.fail(failNoTiming)
			case time.Now().Before(s.plateau):
				s.fail(failEarly)
			}
			return
		}
	}
}

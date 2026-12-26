// Package hist is a complete histogram of durations: log-linear buckets less than 1% wide from 1 µs to 10 min, every
// value counted, and two histograms merged by adding their buckets. A percentile of merged runs is computed from the
// merged buckets, never from the percentiles of the runs.
package hist

import (
	"encoding/json"
	"fmt"
	"math"
	"math/bits"
	"time"
)

const (
	// subBits gives 128 buckets for each power of two, each less than 1/128 of its value wide.
	subBits = 7
	sub     = 1 << subBits
	// Lowest and Highest bound the buckets; a value outside is counted in the first or the last one.
	Lowest = time.Microsecond
	// Highest is the upper bound.
	Highest = 10 * time.Minute

	lowExp  = 9  // the exponent of Lowest in nanoseconds
	highExp = 39 // the exponent of Highest
	size    = (highExp - lowExp + 1) * sub
)

// Hist is a histogram. It is used by one goroutine at a time. Record allocates nothing.
type Hist struct {
	counts [size]int64
	count  int64
	max    time.Duration
}

func index(v time.Duration) int {
	n := uint64(min(max(v, Lowest), Highest)) //nolint:gosec // bounded and positive
	e := bits.Len64(n) - 1
	return (e-lowExp)*sub + int(n>>(e-subBits)) - sub //nolint:gosec // below 2*sub
}

// value is the middle of the bucket i.
func value(i int) time.Duration {
	e := i/sub + lowExp
	low := uint64(sub+i%sub) << (e - subBits)            //nolint:gosec // i is not negative
	return time.Duration(low + uint64(1)<<(e-subBits)/2) //nolint:gosec // below 2^41
}

// Record counts one duration.
func (h *Hist) Record(v time.Duration) {
	h.counts[index(v)]++
	h.count++
	h.max = max(h.max, v)
}

// Merge adds what other counted.
func (h *Hist) Merge(other *Hist) {
	for i, n := range other.counts {
		h.counts[i] += n
	}
	h.count += other.count
	h.max = max(h.max, other.max)
}

// Count is the number of values recorded.
func (h *Hist) Count() int64 { return h.count }

// Max is the highest value recorded, exact.
func (h *Hist) Max() time.Duration { return h.max }

// Quantile is the value at the fraction q (0 to 1) of the values in order (the nearest rank), 0 when there is none.
func (h *Hist) Quantile(q float64) time.Duration {
	if h.count == 0 {
		return 0
	}
	rank := min(max(int64(math.Ceil(q*float64(h.count))), 1), h.count)
	var seen int64
	for i, n := range h.counts {
		if seen += n; seen >= rank {
			return min(value(i), h.max)
		}
	}
	return h.max
}

type wire struct {
	Max     time.Duration `json:"max_ns"`
	Buckets [][2]int64    `json:"buckets"` // index and count, the empty ones left out
}

// MarshalJSON writes the buckets that are not empty.
func (h *Hist) MarshalJSON() ([]byte, error) {
	w := wire{Max: h.max, Buckets: [][2]int64{}}
	for i, n := range h.counts {
		if n != 0 {
			w.Buckets = append(w.Buckets, [2]int64{int64(i), n})
		}
	}
	return json.Marshal(w)
}

// UnmarshalJSON replaces the histogram with the one written by MarshalJSON.
func (h *Hist) UnmarshalJSON(b []byte) error {
	var w wire
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	*h = Hist{max: w.Max}
	for _, p := range w.Buckets {
		if p[0] < 0 || p[0] >= size || p[1] < 0 {
			return fmt.Errorf("hist: bucket %d with %d values", p[0], p[1])
		}
		h.counts[p[0]] += p[1]
		h.count += p[1]
	}
	return nil
}

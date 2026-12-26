package hist

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

var quantiles = []float64{0.001, 0.5, 0.9, 0.99, 0.999, 1}

// random is a set of durations spread over the whole range, evenly in their logarithm.
func random(r *rand.Rand, n int) []time.Duration {
	out := make([]time.Duration, n)
	span := math.Log(float64(Highest) / float64(Lowest))
	for i := range out {
		out[i] = time.Duration(float64(Lowest) * math.Exp(r.Float64()*span))
	}
	return out
}

func exact(sorted []time.Duration, q float64) time.Duration {
	return sorted[max(int(math.Ceil(q*float64(len(sorted)))), 1)-1]
}

func check(t *testing.T, h *Hist, values []time.Duration) {
	t.Helper()
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	if h.Count() != int64(len(values)) || h.Max() != sorted[len(sorted)-1] {
		t.Fatalf("count %d max %v, want %d %v", h.Count(), h.Max(), len(values), sorted[len(sorted)-1])
	}
	for _, q := range quantiles {
		want, got := exact(sorted, q), h.Quantile(q)
		if math.Abs(float64(got-want)) > 0.01*float64(want) {
			t.Errorf("quantile %v of %d values: %v, want %v within 1%%", q, len(values), got, want)
		}
	}
}

func TestPercentileWithinOnePercent(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // test data
	for _, n := range []int{1, 2, 10, 1000, 20000} {
		values := random(r, n)
		h := &Hist{}
		for _, v := range values {
			h.Record(v)
		}
		check(t, h, values)
	}
}

func TestMergeEqualsOneHistogramOfAll(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4)) //nolint:gosec // test data
	values := random(r, 5000)
	all, merged := &Hist{}, &Hist{}
	parts := []*Hist{{}, {}, {}}
	for i, v := range values {
		all.Record(v)
		parts[i%7%3].Record(v)
	}
	for _, p := range parts {
		merged.Merge(p)
	}
	if *merged != *all {
		t.Error("the merge differs from one histogram of all")
	}
	check(t, merged, values)
}

func TestNeverShort(t *testing.T) {
	h := &Hist{}
	values := []time.Duration{-time.Second, 0, 1, Lowest, Highest, Highest * 3}
	for _, v := range values {
		h.Record(v)
	}
	if h.Count() != int64(len(values)) || h.Max() != Highest*3 {
		t.Fatalf("count %d max %v", h.Count(), h.Max())
	}
	if got := h.Quantile(0.01); got > Lowest+Lowest/100 {
		t.Errorf("a value under the range is in the first bucket: %v", got)
	}
	if got := (&Hist{}).Quantile(0.5); got != 0 {
		t.Errorf("an empty histogram: %v", got)
	}
}

func TestJSON(t *testing.T) {
	h := &Hist{}
	for _, v := range random(rand.New(rand.NewPCG(5, 6)), 300) { //nolint:gosec // test data
		h.Record(v)
	}
	b, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	var back Hist
	if err := json.Unmarshal(b, &back); err != nil || back != *h {
		t.Fatalf("round trip: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"buckets":[[99999,1]]}`), &back); err == nil {
		t.Error("a bucket outside the range was accepted")
	}
}

func TestRecordAllocatesNothing(t *testing.T) {
	h := &Hist{}
	if n := testing.AllocsPerRun(100, func() { h.Record(3 * time.Millisecond) }); n != 0 {
		t.Errorf("%v allocations", n)
	}
}

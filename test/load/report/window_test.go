package report

import (
	"testing"
	"time"
)

// The driver starts 20 s after the sampler: nothing of those seconds is part of the load.
func TestLedgerFiguresAreOfTheLoadOfTheDriver(t *testing.T) {
	sampled := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	at := func(second int) time.Time { return sampled.Add(time.Duration(second) * time.Second) }
	// 5 s of warm-up and 30 s of load: the load is from second 25 to second 55. 100 records are written a second from
	// second 25 on, and all that are queued are written after the load until second 70.
	r := &Report{LoadStarted: at(20).Format(time.RFC3339Nano), Seconds: map[string]float64{"warmup": 5, "duration": 30}}
	var samples []LedgerSample
	var ages []float64
	for second := range 71 {
		s := LedgerSample{At: at(second), Written: float64(100 * max(0, min(second, 55)-25))}
		if second >= 25 {
			s.Queued = float64(10 * (min(second, 55) - 25))
		}
		if second > 55 {
			s.Written += float64(20 * (second - 55))
			s.Queued = float64(20 * (70 - second))
		}
		samples = append(samples, s)
		ages = append(ages, float64(second)/10)
	}
	got, err := r.Ledger(samples, ages, at(70))
	if err != nil {
		t.Fatal(err)
	}
	if want := (LedgerFigures{PerSecond: 100, QueuedAtEnd: 300, AgeAtEnd: 5.5, Emptied: 15 * time.Second}); got != want {
		t.Errorf("figures %+v, want %+v", got, want)
	}
}

func TestLoadWindowNeedsTheStartOfTheLoad(t *testing.T) {
	if _, _, err := (&Report{Started: "2030-01-01T12:00:00Z"}).LoadWindow(); err == nil {
		t.Error("a report without the start of its load has a window")
	}
}

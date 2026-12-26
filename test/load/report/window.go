package report

import (
	"fmt"
	"time"
)

// An experiment that samples Pandokos starts before the driver does: the machine has to be quiet first, and the driver
// has to start. What it says of the load is read from its samples over the times of the driver's report.

// LoadWindow is the time over which the driver offered the measured calls of a run of calls: from the end of the
// warm-up until the last call was due.
func (r *Report) LoadWindow() (from, to time.Time, err error) {
	start, err := time.Parse(time.RFC3339Nano, r.LoadStarted)
	if err != nil {
		return from, to, fmt.Errorf("the report does not say when the load started: %w", err)
	}
	from = start.Add(time.Duration(r.Seconds["warmup"] * float64(time.Second)))
	return from, from.Add(time.Duration(r.Seconds["duration"] * float64(time.Second))), nil
}

// Reading is the value of a counter at a time.
type Reading struct {
	At    time.Time
	Value float64
}

// PerSecond is how much a counter grew a second, from the first to the last of its readings, in order of time, that
// lie from from to to. It is 0 with fewer than two of them.
func PerSecond(readings []Reading, from, to time.Time) float64 {
	first, last := -1, -1
	for i, v := range readings {
		if !v.At.Before(from) && !v.At.After(to) {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first == last {
		return 0
	}
	return (readings[last].Value - readings[first].Value) / readings[last].At.Sub(readings[first].At).Seconds()
}

// LedgerSample is what the metrics of the usage ledger showed at a time.
type LedgerSample struct {
	At                             time.Time
	Written, Queued, InUse, Limits float64
}

// LedgerFigures is what the ledger did under the load of a run.
type LedgerFigures struct {
	PerSecond             float64 // records written a second while the load was offered
	QueuedAtEnd, AgeAtEnd float64 // at the last sample of the load
	Emptied               time.Duration
}

// Ledger reads the figures of the load from the samples of a run. ages is the age in seconds of the oldest unwritten
// record, for each second from the first sample; emptied is when the ledger held no record any more.
func (r *Report) Ledger(samples []LedgerSample, ages []float64, emptied time.Time) (LedgerFigures, error) {
	from, to, err := r.LoadWindow()
	if err != nil || len(samples) == 0 {
		return LedgerFigures{}, err
	}
	f := LedgerFigures{Emptied: emptied.Sub(to)}
	written := make([]Reading, len(samples))
	for i, v := range samples {
		written[i] = Reading{At: v.At, Value: v.Written}
		if v.At.Before(from) || v.At.After(to) {
			continue
		}
		f.QueuedAtEnd, f.AgeAtEnd = v.Queued, 0
		if second := int(v.At.Sub(samples[0].At).Round(time.Second) / time.Second); second < len(ages) {
			f.AgeAtEnd = ages[second]
		}
	}
	f.PerSecond = PerSecond(written, from, to)
	return f, nil
}

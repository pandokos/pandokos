package report

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pandokos/pandokos/test/load/hist"
)

// MachineLoad is how busy the machine was.
type MachineLoad struct {
	Start         float64 `json:"load_at_start"` // load of the last minute
	Max           float64 `json:"load_highest"`
	StolenPercent float64 `json:"stolen_cpu_percent"`
	// BusyBefore is the number of CPUs at work just before the run, measured by whoever started it, for a run that
	// follows others: the load of the last minute still holds what the runs before it did.
	BusyBefore *float64 `json:"busy_cpus_before,omitempty"`
}

// Counts are the calls (or streams) of a run.
type Counts struct {
	Sent       int64 `json:"sent"`     // every one, the warm-up included
	Measured   int64 `json:"measured"` // of the measured time (all the streams)
	Failed     int64 `json:"failed"`
	LateStarts int64 `json:"late_starts"` // started more than 1 ms after they were due
	Events     int64 `json:"events"`
	PeakOpen   int64 `json:"peak_open_streams"`
}

// Figure is a number that is not a histogram: rows a second, a size, an age.
type Figure struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
	// MoreThan is set when the run was stopped at its limit of time: the value is that limit, not a measure.
	MoreThan bool `json:"more_than,omitempty"`
}

// ModeData is the mode of a run over a data set: its figures are not calls at a rate.
const ModeData = "data"

// Report is the report of one run.
type Report struct {
	Experiment string `json:"experiment"`
	Variant    string `json:"variant"` // direct, through, or a setup of the experiment
	Commit     string `json:"commit"`
	Clean      bool   `json:"clean_tree"`
	Started    string `json:"started"`
	// LoadStarted is the time from which the arrivals of the calls count (calls), to the nanosecond.
	LoadStarted string `json:"load_started,omitempty"`

	Machine  Machine           `json:"machine"`
	Pinned   bool              `json:"pinned"`
	Forced   bool              `json:"forced"`
	Short    bool              `json:"short"` // a short form that proves the experiment runs; not a figure
	Load     MachineLoad       `json:"load"`
	Versions map[string]string `json:"versions"`
	Config   map[string]string `json:"configuration"` // what is not the default

	Mode    string             `json:"mode"` // calls, streams or data
	Rate    float64            `json:"rate"`
	Streams int                `json:"streams"`
	Size    string             `json:"size,omitempty"` // of the data set (data)
	Seconds map[string]float64 `json:"durations_seconds"`

	Calls      Counts                `json:"calls"`
	Histograms map[string]*hist.Hist `json:"histograms"`
	Failures   map[string]int64      `json:"failures"`
	Expected   []string              `json:"expected_failures"` // prefixes of the kinds the experiment expects
	Processes  []Process             `json:"processes"`
	Figures    []Figure              `json:"figures,omitempty"`
	Notes      []string              `json:"notes,omitempty"` // for example the file that holds a query plan
}

// Unexpected is the failures of kinds the experiment does not expect.
func (r *Report) Unexpected() int64 {
	var n int64
	for kind, k := range r.Failures {
		if !slices.ContainsFunc(r.Expected, func(p string) bool { return strings.HasPrefix(kind, p) }) {
			n += k
		}
	}
	return n
}

// SetPinned says the run was pinned when every watched process may use only some of the CPUs.
func (r *Report) SetPinned() {
	r.Pinned = len(r.Processes) > 0 && !slices.ContainsFunc(r.Processes, func(p Process) bool { return p.CPUs == 0 || p.CPUs >= r.Machine.CPUs })
}

// Write writes the report to a new file of dir and returns its path.
func (r *Report) Write(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	pattern := fmt.Sprintf("%s-%s-%s-*.json", clean(r.Experiment), clean(r.Variant), time.Now().UTC().Format("20060102T150405"))
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // the error of the write is returned
	if _, err := f.Write(append(b, '\n')); err != nil {
		return "", err
	}
	return filepath.Clean(f.Name()), f.Close()
}

func clean(s string) string {
	return strings.Map(func(c rune) rune {
		if c == '-' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			return c
		}
		return '_'
	}, strings.ToLower(s))
}

// Read reads a report written by Write.
func Read(path string) (*Report, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a report the operator names
	if err != nil {
		return nil, err
	}
	var r Report
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return &r, nil
}

// Errors is what Print returns: the failed calls, and those among them that no experiment expected.
type Errors struct{ Failed, Unexpected int64 }

// group is the runs of one setup of an experiment.
type group struct {
	name string
	runs []*Report
}

// groups puts together the runs that may be merged: the same experiment, variant, load and configuration.
func groups(reports []*Report) []group {
	by := map[string]*group{}
	var order []string
	for _, r := range reports {
		key := fmt.Sprint(r.Experiment, "|", r.Variant, "|", r.Mode, "|", r.Rate, "|", r.Streams, "|", r.Size, "|", r.Config)
		if by[key] == nil {
			load := fmt.Sprintf("%g calls/s", r.Rate)
			switch r.Mode {
			case "streams":
				load = fmt.Sprintf("%d streams", r.Streams)
			case ModeData:
				load = r.Size
			}
			by[key] = &group{name: fmt.Sprintf("%s | %s | %s", r.Experiment, r.Variant, load)}
			order = append(order, key)
		}
		by[key].runs = append(by[key].runs, r)
	}
	out := make([]group, len(order))
	for i, key := range order {
		out[i] = *by[key]
	}
	return out
}

func ms(d time.Duration) string { return fmt.Sprintf("%.2f", float64(d)/float64(time.Millisecond)) }

// Spread is over 2 when the runs disagree enough for that to be a result by itself.
const Spread = 2.0

// Print writes the tables of the reports, merging the runs of one setup by adding their histograms. Its first line says
// whether any call failed.
func Print(w io.Writer, reports []*Report) (Errors, error) {
	var e Errors
	for _, r := range reports {
		for _, n := range r.Failures {
			e.Failed += n
		}
		e.Unexpected += r.Unexpected()
	}
	var b strings.Builder
	if e.Failed > 0 {
		fmt.Fprintf(&b, "FAILURES: %d calls failed, %d of them not expected.\n\n", e.Failed, e.Unexpected)
	} else {
		b.WriteString("No call failed.\n\n")
	}
	var seen []string
	for _, r := range reports {
		line := fmt.Sprintf("- %s, %d CPUs, %.1f GiB, kernel %s%s; %s; commit %s%s", r.Machine.CPUModel, r.Machine.CPUs,
			float64(r.Machine.MemoryBytes)/(1<<30), r.Machine.Kernel, pick(r.Machine.Virtualised, ", virtualised", ""),
			pick(r.Pinned, "CPUs pinned", "nothing was pinned"), r.Commit, pick(r.Clean, "", " (tree not clean)"))
		if r.Short {
			line += "; short: not a figure"
		}
		if r.Forced {
			line += "; FORCED on a machine at work: these figures count for nothing"
		}
		if !slices.Contains(seen, line) {
			seen = append(seen, line)
			b.WriteString(line + "\n")
		}
	}
	all := groups(reports)
	if slices.ContainsFunc(reports, func(r *Report) bool { return len(r.Histograms) > 0 }) {
		b.WriteString("\n| Experiment | Variant | Load | Measure (ms) | Runs | Count | p50 | p90 | p99 | p99.9 | Max | p99 of each run | Highest load | Stolen % |\n")
		b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	}
	for _, g := range all {
		var names []string
		for _, r := range g.runs {
			names = append(names, slices.Collect(maps.Keys(r.Histograms))...)
		}
		slices.Sort(names)
		var load, stolen float64
		for _, r := range g.runs {
			load, stolen = max(load, r.Load.Max), max(stolen, r.Load.StolenPercent)
		}
		for _, name := range slices.Compact(names) {
			merged := &hist.Hist{}
			var each []string
			var lowest, highest time.Duration
			for _, r := range g.runs {
				h := r.Histograms[name]
				if h == nil || h.Count() == 0 {
					continue
				}
				merged.Merge(h)
				p := h.Quantile(0.99)
				each = append(each, ms(p))
				if lowest == 0 || p < lowest {
					lowest = p
				}
				highest = max(highest, p)
			}
			spread := strings.Join(each, ", ")
			if float64(highest) > Spread*float64(lowest) {
				spread += " (spread over 2)"
			}
			fmt.Fprintf(&b, "| %s | %s | %d | %d | %s | %s | %s | %s | %s | %s | %.2f | %.1f |\n", g.name, name, len(g.runs), merged.Count(),
				ms(merged.Quantile(0.5)), ms(merged.Quantile(0.9)), ms(merged.Quantile(0.99)), ms(merged.Quantile(0.999)), ms(merged.Max()),
				spread, load, stolen)
		}
	}
	if slices.ContainsFunc(reports, func(r *Report) bool { return r.Mode != ModeData }) {
		b.WriteString("\n| Experiment | Variant | Load | Sent | Measured | Failed | Late starts | Events | Peak open |\n|---|---|---|---|---|---|---|---|---|\n")
	}
	for _, g := range all {
		if g.runs[0].Mode == ModeData {
			continue // a data set has no calls to count
		}
		var c Counts
		for _, r := range g.runs {
			c.Sent, c.Measured, c.Failed = c.Sent+r.Calls.Sent, c.Measured+r.Calls.Measured, c.Failed+r.Calls.Failed
			c.LateStarts, c.Events, c.PeakOpen = c.LateStarts+r.Calls.LateStarts, c.Events+r.Calls.Events, max(c.PeakOpen, r.Calls.PeakOpen)
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d |\n", g.name, c.Sent, c.Measured, c.Failed, c.LateStarts, c.Events, c.PeakOpen)
	}
	b.WriteString("\n| Experiment | Variant | Load | Process | CPU s | CPU s per 1000 sent | Peak RSS MiB | RSS growth MiB | RSS growth KiB per stream | High water RSS MiB | Sockets |\n|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, g := range all {
		var names []string
		var sent int64
		type used struct {
			cpu                float64
			peak, growth, high int64
			sockets            int
		}
		sum := map[string]*used{}
		for _, r := range g.runs {
			sent += r.Calls.Sent
			for _, p := range r.Processes {
				u := sum[p.Name]
				if u == nil {
					u = &used{}
					sum[p.Name] = u
					names = append(names, p.Name)
				}
				u.cpu += p.CPUSeconds
				u.peak, u.high, u.sockets = max(u.peak, p.PeakBytes), max(u.high, p.HighBytes), max(u.sockets, p.Sockets)
				u.growth = max(u.growth, p.PeakBytes-p.StartBytes)
			}
		}
		for _, name := range names {
			u := sum[name]
			per := "-"
			if sent > 0 {
				per = fmt.Sprintf("%.3f", 1000*u.cpu/float64(sent))
			}
			// The growth of one run over the streams it held: the runs of a setup open the same number.
			perStream := "-"
			if n := g.runs[0].Streams; n > 0 {
				perStream = fmt.Sprintf("%.1f", float64(u.growth)/(1<<10)/float64(n))
			}
			fmt.Fprintf(&b, "| %s | %s | %.2f | %s | %.1f | %.1f | %s | %.1f | %d |\n", g.name, name, u.cpu, per,
				float64(u.peak)/(1<<20), float64(u.growth)/(1<<20), perStream, float64(u.high)/(1<<20), u.sockets)
		}
	}
	if e.Failed > 0 {
		b.WriteString("\n| Experiment | Variant | Load | Failure | Count |\n|---|---|---|---|---|\n")
		for _, g := range all {
			sum := map[string]int64{}
			for _, r := range g.runs {
				for k, n := range r.Failures {
					sum[k] += n
				}
			}
			for _, k := range slices.Sorted(maps.Keys(sum)) {
				fmt.Fprintf(&b, "| %s | %s | %d |\n", g.name, k, sum[k])
			}
		}
	}
	printFigures(&b, all)
	_, err := io.WriteString(w, b.String())
	return e, err
}

// printFigures writes the figures of the runs, the values of the runs of one setup side by side, and then the notes.
func printFigures(b *strings.Builder, all []group) {
	header := false
	for _, g := range all {
		var names []string
		values := map[string][]string{}
		units := map[string]string{}
		for _, r := range g.runs {
			for _, f := range r.Figures {
				if _, ok := values[f.Name]; !ok {
					names = append(names, f.Name)
					units[f.Name] = f.Unit
				}
				v := number(f.Value)
				if f.MoreThan {
					v = "more than " + v
				}
				values[f.Name] = append(values[f.Name], v)
			}
		}
		for _, name := range names {
			if !header {
				b.WriteString("\n| Experiment | Variant | Load | Figure | Value | Unit |\n|---|---|---|---|---|---|\n")
				header = true
			}
			fmt.Fprintf(b, "| %s | %s | %s | %s |\n", g.name, name, strings.Join(values[name], ", "), units[name])
		}
	}
	first := true
	for _, g := range all {
		for _, r := range g.runs {
			for _, n := range r.Notes {
				if first {
					b.WriteString("\n")
					first = false
				}
				fmt.Fprintf(b, "- %s: %s\n", g.name, n)
			}
		}
	}
}

// number writes a whole number without decimals, any other with three.
func number(v float64) string {
	if v == math.Trunc(v) {
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	return strconv.FormatFloat(v, 'f', 3, 64)
}

func pick(c bool, yes, no string) string {
	if c {
		return yes
	}
	return no
}

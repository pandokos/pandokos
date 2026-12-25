package report

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/load/hist"
)

func run(p99 time.Duration, failures map[string]int64, expected ...string) *Report {
	h := &hist.Hist{}
	for range 100 {
		h.Record(p99)
	}
	return &Report{Experiment: "added-latency", Variant: "through", Mode: "calls", Rate: 500, Commit: "abc", Clean: true,
		Machine: Machine{CPUModel: "a cpu", CPUs: 4, MemoryBytes: 1 << 34, Virtualised: true},
		Calls:   Counts{Sent: 110, Measured: 100}, Histograms: map[string]*hist.Hist{"waiting": h}, Failures: failures, Expected: expected,
		Processes: []Process{{Name: "pandokos", CPUSeconds: 1, PeakBytes: 3 << 20, StartBytes: 1 << 20, CPUs: 2}}}
}

func TestPrintMergesRunsAndSaysWhatFailed(t *testing.T) {
	dir := t.TempDir()
	var read []*Report
	for _, r := range []*Report{run(time.Millisecond, nil), run(10*time.Millisecond, map[string]int64{"status 429 rate_limited": 3}, "status 429")} {
		r.SetPinned()
		path, err := r.Write(dir)
		if err != nil {
			t.Fatal(err)
		}
		back, err := Read(path)
		if err != nil {
			t.Fatal(err)
		}
		read = append(read, back)
	}
	var out strings.Builder
	e, err := Print(&out, read)
	if err != nil || e != (Errors{Failed: 3}) {
		t.Fatalf("%+v %v", e, err)
	}
	s := out.String()
	for _, want := range []string{"FAILURES: 3 calls failed, 0 of them not expected.", "| 2 | 200 |", "(spread over 2)", "status 429 rate_limited", "CPUs pinned", "virtualised"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if !strings.HasPrefix(s, "FAILURES") || strings.Contains(s, "count for nothing") {
		t.Errorf("first line:\n%s", s)
	}
}

func TestAFailureThatIsNotExpected(t *testing.T) {
	var out strings.Builder
	r := run(time.Millisecond, map[string]int64{"cut": 1, "status 429": 2}, "status 429")
	r.Forced = true
	e, err := Print(&out, []*Report{r})
	if err != nil || e != (Errors{Failed: 3, Unexpected: 1}) {
		t.Fatalf("%+v %v", e, err)
	}
	if !strings.Contains(out.String(), "count for nothing") {
		t.Error("a forced run is not said")
	}
	if e, _ := Print(&out, []*Report{run(time.Millisecond, nil)}); e != (Errors{}) {
		t.Errorf("%+v", e)
	}
}

func TestFiguresOfADataSet(t *testing.T) {
	var reports []*Report
	for _, v := range []float64{1500, 2500.5} {
		reports = append(reports, &Report{Experiment: "writers", Variant: "4 sessions", Mode: ModeData, Size: "1000 records",
			Figures: []Figure{{Name: "rows a second", Value: v, Unit: "rows/s"}}, Processes: []Process{{Name: "runner", CPUSeconds: 1}}})
	}
	reports = append(reports, &Report{Experiment: "writers", Variant: "stopped", Mode: ModeData, Size: "1000 records",
		Figures: []Figure{{Name: "time", Value: 5, Unit: "min", MoreThan: true}}, Notes: []string{"the plan is in plan.txt"}})
	var out strings.Builder
	if e, err := Print(&out, reports); err != nil || e != (Errors{}) {
		t.Fatalf("%+v %v", e, err)
	}
	s := out.String()
	for _, want := range []string{"| writers | 4 sessions | 1000 records | rows a second | 1500, 2500.500 | rows/s |",
		"| time | more than 5 | min |", "- writers | stopped | 1000 records: the plan is in plan.txt",
		"| runner | 2.00 | - |"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "| writers | 4 sessions | 1000 records | 0 | 0 |") {
		t.Errorf("a data set is counted as calls:\n%s", s)
	}
}

func TestAMachineAtWorkIsRefused(t *testing.T) {
	if err := CheckQuiet(1.2, false); err == nil || !strings.Contains(err.Error(), "FORCE=1") {
		t.Errorf("refused: %v", err)
	}
	if err := CheckQuiet(1.2, true); err != nil {
		t.Error(err)
	}
	if err := CheckQuiet(0.5, false); err != nil {
		t.Error(err)
	}
}

func TestProcParsers(t *testing.T) {
	if l, err := parseLoad("0.42 0.1 0.1 1/100 5\n"); err != nil || l != 0.42 {
		t.Error(l, err)
	}
	if total, stolen := cpuTicks("cpu  1 2 3 4 5 6 7 8 9 10\ncpu0 1 1 1 1 1 1 1 1\n"); total != 36 || stolen != 8 {
		t.Error(total, stolen)
	}
	if s, ok := processCPU("12 (a) b) S 1 2 3 4 5 6 7 8 9 10 250 50 0 0"); !ok || s != 3 {
		t.Error(s, ok)
	}
	if n := allowedCPUs("0-1,4\n"); n != 3 {
		t.Error(n)
	}
	if m := parseCPUInfo("processor\t: 0\nmodel name\t: X CPU\nflags\t\t: fpu hypervisor sse\nprocessor\t: 1\n"); m.CPUModel != "X CPU" || !m.Virtualised || m.CPUs != 2 {
		t.Error(m)
	}
}

func TestWatchThisProcess(t *testing.T) {
	stop := Watch([]Named{{Name: "self", PID: os.Getpid()}})
	for start := time.Now(); time.Since(start) < 600*time.Millisecond; {
	}
	p, load := stop()
	if len(p) != 1 || p[0].CPUSeconds <= 0 || p[0].PeakBytes == 0 || p[0].HighBytes == 0 || p[0].CPUs == 0 || load.Max < load.Start {
		t.Errorf("%+v %+v", p, load)
	}
	m := ReadMachine()
	if m.CPUs == 0 || m.MemoryBytes == 0 || m.Kernel == "" {
		t.Errorf("%+v", m)
	}
}

func TestAShortRunAndTheMemoryOfAStream(t *testing.T) {
	r := run(time.Millisecond, nil)
	r.Mode, r.Streams, r.Short = "streams", 100, true
	var out strings.Builder
	if _, err := Print(&out, []*Report{r}); err != nil {
		t.Fatal(err)
	}
	// 2 MiB of growth over 100 streams.
	for _, want := range []string{"short: not a figure", "RSS growth KiB per stream", "| 20.5 |"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
}

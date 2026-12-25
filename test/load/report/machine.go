// Package report writes and reads the report of one run: what was run, on which machine, what was measured and what
// failed. It holds no address, no name of a tenant and no secret. It reads Linux's /proc.
package report

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Machine is what a figure was taken on.
type Machine struct {
	CPUModel    string `json:"cpu_model"`
	CPUs        int    `json:"cpus"`
	MemoryBytes int64  `json:"memory_bytes"`
	Kernel      string `json:"kernel"`
	Virtualised bool   `json:"virtualised"`
}

// ReadMachine reads the machine from /proc; what cannot be read is left empty.
func ReadMachine() Machine {
	m := parseCPUInfo(readFile("/proc/cpuinfo"))
	// The CPUs of the machine, not those this process may use: a pinned driver must not report a machine of two.
	if m.CPUs == 0 {
		m.CPUs = runtime.NumCPU()
	}
	if n, ok := field(readFile("/proc/meminfo"), "MemTotal:"); ok {
		m.MemoryBytes = n * 1024
	}
	m.Kernel = strings.TrimSpace(readFile("/proc/sys/kernel/osrelease"))
	return m
}

func readFile(path string) string {
	b, err := os.ReadFile(path) //nolint:gosec // a file of /proc
	if err != nil {
		return ""
	}
	return string(b)
}

func parseCPUInfo(text string) Machine {
	var m Machine
	for line := range strings.Lines(text) {
		name, value, _ := strings.Cut(line, ":")
		switch strings.TrimSpace(name) {
		case "processor":
			m.CPUs++
		case "model name":
			m.CPUModel = strings.TrimSpace(value)
		case "flags":
			m.Virtualised = strings.Contains(" "+strings.TrimSpace(value)+" ", " hypervisor ")
		}
	}
	return m
}

// field is the integer after the name at the start of a line.
func field(text, name string) (int64, bool) {
	for line := range strings.Lines(text) {
		if rest, ok := strings.CutPrefix(line, name); ok {
			f := strings.Fields(rest)
			if len(f) == 0 {
				return 0, false
			}
			n, err := strconv.ParseInt(f[0], 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

// QuietLoad is the load of the last minute above which a machine is at work and no figure is taken.
const QuietLoad = 0.5

// CheckQuiet refuses a machine at work, unless force is set (and then the report says so).
func CheckQuiet(load float64, force bool) error {
	if load > QuietLoad && !force {
		return fmt.Errorf("the load is %.2f, over %.1f: the machine is at work and nothing was run (FORCE=1 runs anyway and the report says so)", load, QuietLoad)
	}
	return nil
}

// Load is the load of the last minute.
func Load() (float64, error) { return parseLoad(readFile("/proc/loadavg")) }

func parseLoad(text string) (float64, error) {
	f := strings.Fields(text)
	if len(f) == 0 {
		return 0, errors.New("/proc/loadavg cannot be read")
	}
	return strconv.ParseFloat(f[0], 64)
}

// cpuTicks are the time of every CPU together and the part of it stolen by the host, from the "cpu" line of /proc/stat.
func cpuTicks(stat string) (total, stolen int64) {
	for line := range strings.Lines(stat) {
		f := strings.Fields(line)
		if len(f) > 8 && f[0] == "cpu" {
			for i, v := range f[1:9] { // the guest times that follow are already in user and nice
				n, _ := strconv.ParseInt(v, 10, 64)
				total += n
				if i == 7 {
					stolen = n
				}
			}
		}
	}
	return total, stolen
}

// Process is what one process used during a run.
type Process struct {
	Name       string  `json:"name"`
	CPUSeconds float64 `json:"cpu_seconds"`
	// StartBytes is the resident memory at the start of the run, PeakBytes the highest seen during it, HighBytes the
	// highest of the life of the process.
	StartBytes int64 `json:"start_rss_bytes"`
	PeakBytes  int64 `json:"peak_rss_bytes"`
	HighBytes  int64 `json:"high_water_rss_bytes"`
	Sockets    int   `json:"sockets_peak"`
	CPUs       int   `json:"cpus_allowed"`
}

// ticksPerSecond is the unit of the CPU times of /proc (USER_HZ, 100 on Linux).
const ticksPerSecond = 100

// processCPU is the user and system time of a /proc/<pid>/stat line, in seconds.
func processCPU(stat string) (float64, bool) {
	// The name of the process is in parentheses and may hold spaces: the fields are counted after it.
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return 0, false
	}
	f := strings.Fields(stat[i+1:])
	if len(f) < 13 {
		return 0, false
	}
	user, err1 := strconv.ParseInt(f[11], 10, 64)
	system, err2 := strconv.ParseInt(f[12], 10, 64)
	return float64(user+system) / ticksPerSecond, err1 == nil && err2 == nil
}

// allowedCPUs counts the CPUs of a list such as "0-1,4".
func allowedCPUs(list string) int {
	n := 0
	for part := range strings.SplitSeq(strings.TrimSpace(list), ",") {
		from, to, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(from)
		if err != nil {
			continue
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(to); err != nil {
				continue
			}
		}
		n += b - a + 1
	}
	return n
}

type sample struct {
	cpu           float64
	rss, high     int64
	sockets, cpus int
}

func readProcess(pid int) (sample, bool) {
	dir := "/proc/" + strconv.Itoa(pid)
	cpu, ok := processCPU(readFile(dir + "/stat"))
	if !ok {
		return sample{}, false
	}
	s := sample{cpu: cpu}
	status := readFile(dir + "/status")
	if n, ok := field(status, "VmRSS:"); ok {
		s.rss = n * 1024
	}
	if n, ok := field(status, "VmHWM:"); ok {
		s.high = n * 1024
	}
	for line := range strings.Lines(status) {
		if list, ok := strings.CutPrefix(line, "Cpus_allowed_list:"); ok {
			s.cpus = allowedCPUs(list)
		}
	}
	fds, _ := os.ReadDir(dir + "/fd")
	for _, fd := range fds {
		if to, err := os.Readlink(dir + "/fd/" + fd.Name()); err == nil && strings.HasPrefix(to, "socket:") {
			s.sockets++
		}
	}
	return s, true
}

// Named is a process to watch.
type Named struct {
	Name string
	PID  int
}

// Watch watches the processes and the machine from now on. The returned function ends the watch and gives what each
// process used and the load: its highest value of a minute and the part of the CPU time that was stolen.
func Watch(processes []Named) func() ([]Process, MachineLoad) {
	load, _ := Load()
	out := make([]Process, len(processes))
	first := make([]float64, len(processes))
	last := make([]float64, len(processes))
	read := func(start bool) {
		for i, p := range processes {
			s, ok := readProcess(p.PID)
			if !ok {
				continue // it ended: what was seen stays
			}
			o := &out[i]
			if start {
				first[i], o.StartBytes, o.CPUs = s.cpu, s.rss, s.cpus
			}
			last[i] = s.cpu
			o.PeakBytes, o.HighBytes, o.Sockets = max(o.PeakBytes, s.rss), max(o.HighBytes, s.high), max(o.Sockets, s.sockets)
		}
	}
	for i, p := range processes {
		out[i].Name = p.Name
	}
	total0, stolen0 := cpuTicks(readFile("/proc/stat"))
	read(true)
	peak := load
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				read(false)
				if l, err := Load(); err == nil {
					peak = max(peak, l)
				}
			}
		}
	}()
	var once sync.Once
	return func() ([]Process, MachineLoad) {
		once.Do(func() {
			close(stop)
			<-done
			read(false)
		})
		for i := range out {
			out[i].CPUSeconds = last[i] - first[i]
		}
		ml := MachineLoad{Start: load, Max: peak}
		if total, stolen := cpuTicks(readFile("/proc/stat")); total > total0 {
			ml.StolenPercent = 100 * float64(stolen-stolen0) / float64(total-total0)
		}
		return out, ml
	}
}

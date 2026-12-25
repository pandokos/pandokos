//go:build load

package load_test

// What an experiment reads beside the reports of the driver: the metrics of Pandokos, bursts of calls sent together,
// and tables of its own, written beside the others.

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/load/drive"
	"github.com/pandokos/pandokos/test/load/hist"
	"github.com/pandokos/pandokos/test/load/report"
)

// metricsEnv makes Pandokos serve its metrics on the administration listener.
const metricsEnv = "PANDOKOS_TELEMETRY_METRICS_PROMETHEUS=true"

// metrics reads the metrics of a process: the value of each series, by its name with its labels.
func (w *world) metrics(p *instance.Process) (map[string]float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Scheme+"://"+p.Admin+"/metrics", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+fixture.ReadTrim(w.inst.PlatformKey))
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // read to the end below
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("metrics: status %d", resp.StatusCode)
	}
	out := map[string]float64{}
	lines := bufio.NewScanner(resp.Body)
	for lines.Scan() {
		line := lines.Text()
		i := strings.LastIndexByte(line, ' ')
		if i < 0 || strings.HasPrefix(line, "#") {
			continue
		}
		if v, err := strconv.ParseFloat(line[i+1:], 64); err == nil {
			out[line[:i]] = v
		}
	}
	return out, lines.Err()
}

// series adds the values of the series of a metric whose labels hold all of the given texts.
func series(m map[string]float64, name string, labels ...string) float64 {
	var sum float64
next:
	for k, v := range m {
		if k != name && !strings.HasPrefix(k, name+"{") {
			continue
		}
		for _, l := range labels {
			if !strings.Contains(k, l) {
				continue next
			}
		}
		sum += v
	}
	return sum
}

// burstResult is what calls sent together took. Each time is from the release of them all to the end of the answer.
type burstResult struct {
	times    *hist.Hist
	failures map[string]int64
}

func (r *burstResult) failed() (n int64) {
	for _, k := range r.failures {
		n += k
	}
	return n
}

// burst sends one call of each caller. With parallel 0 they are all sent at once; else that many at a time, and each
// time is that of its own call.
func burst(t *testing.T, client *http.Client, callers []drive.Caller, parallel int) burstResult {
	t.Helper()
	together := parallel <= 0
	if together {
		parallel = len(callers)
	}
	if client == nil {
		client = drive.NewClient(parallel)
		defer client.CloseIdleConnections()
	}
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		next  = make(chan drive.Caller)
		out   = burstResult{times: &hist.Hist{}, failures: map[string]int64{}}
		start = make(chan struct{})
		from  time.Time
	)
	for range parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for c := range next {
				began := time.Now()
				if together {
					began = from
				}
				kind := post(client, c)
				took := time.Since(began)
				mu.Lock()
				if kind == "" {
					out.times.Record(took)
				} else {
					out.failures[kind]++
				}
				mu.Unlock()
			}
		}()
	}
	from = time.Now()
	close(start)
	for _, c := range callers {
		next <- c
	}
	close(next)
	wg.Wait()
	return out
}

// post makes one call; "" for a 200 read to its end.
func post(client *http.Client, c drive.Caller) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, strings.NewReader(c.Body))
	if err != nil {
		return "connection"
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "connection"
	}
	defer resp.Body.Close() //nolint:errcheck // read to the end below
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return "cut"
	}
	if resp.StatusCode != http.StatusOK {
		return "status " + strconv.Itoa(resp.StatusCode) + " " + resp.Header.Get("X-Pandokos-Error")
	}
	return ""
}

func msText(d time.Duration) string { return fmt.Sprintf("%.2f", float64(d)/float64(time.Millisecond)) }

var tablesMu sync.Mutex

// table adds rows to a table of the experiment's own, in <experiment>-<name>.md beside the reports, with a first line
// that says what the figures are worth. The columns are the same from run to run, so that two runs are easy to compare.
func (e *experiment) table(t *testing.T, name string, header []string, rows ...[]string) {
	t.Helper()
	tablesMu.Lock()
	defer tablesMu.Unlock()
	file := filepath.Join(e.out, e.name+"-"+name+".md")
	var b strings.Builder
	if _, err := os.Stat(file); err != nil {
		m := report.ReadMachine()
		commit := strings.TrimSpace(e.command(t, "git", "rev-parse", "HEAD"))
		if strings.TrimSpace(e.command(t, "git", "status", "--porcelain")) != "" {
			commit += " (tree not clean)"
		}
		fmt.Fprintf(&b, "%s, %d CPUs, kernel %s; commit %s", m.CPUModel, m.CPUs, m.Kernel, commit)
		if e.short {
			b.WriteString("; short: not a figure")
		}
		if e.force {
			b.WriteString("; FORCED on a machine at work: these figures count for nothing")
		}
		b.WriteString("\n\n| " + strings.Join(header, " | ") + " |\n|" + strings.Repeat("---|", len(header)) + "\n")
	}
	for _, r := range rows {
		b.WriteString("| " + strings.Join(r, " | ") + " |\n")
		t.Logf("%s: %s", name, strings.Join(pairs(header, r), ", "))
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // the error of the write is checked
	if _, err := f.WriteString(b.String()); err != nil {
		t.Fatal(err)
	}
}

func pairs(names, values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = names[i] + " " + v
	}
	return out
}

// kindsText is the failures by kind, in a fixed order.
func kindsText(failures map[string]int64) string {
	var kinds []string
	for k, v := range failures {
		kinds = append(kinds, k+": "+strconv.FormatInt(v, 10))
	}
	slices.Sort(kinds)
	return strings.Join(kinds, "; ")
}

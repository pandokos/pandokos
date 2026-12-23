//go:build recognizer

package recognizer_test

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), b, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
}

// budgetProject starts PostgreSQL, Pandokos and the recognizer of the reference deployment with the limits of the
// budget, and returns the recognizer.
func budgetProject(t *testing.T) *container {
	t.Helper()
	image(t)
	if os.Getenv("PANDOKOS_TEST_IMAGE") == "" {
		t.Fatal("PANDOKOS_TEST_IMAGE is not set: make image")
	}
	root := testutil.RepoRoot(t)
	dir := t.TempDir()
	for _, sub := range []string{"compose", "postgres"} {
		copyTree(t, filepath.Join(root, "deploy", sub), filepath.Join(dir, sub))
	}
	override, err := os.ReadFile(filepath.Join(root, "test", "recognizer", "budget", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(dir, "compose")
	if err := os.WriteFile(filepath.Join(work, "budget.yaml"), override, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "recognizer", "compose.yaml")); err != nil {
		t.Fatalf("%v (step D1 writes it)", err)
	}
	run := func(name string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir = work
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run("./setup.sh"); err != nil {
		t.Fatalf("setup.sh: %v\n%s", err, out)
	}
	compose := []string{"compose", "-p", unique(t, "pdk-budget"), "-f", "compose.yaml", "-f", "recognizer/compose.yaml", "-f", "budget.yaml"}
	t.Cleanup(func() {
		_, _ = run("docker", append(compose, "down", "-v", "--remove-orphans")...)
	})
	if out, err := run("docker", append(compose, "up", "-d", "--wait", "--wait-timeout", "180")...); err != nil {
		t.Fatalf("compose up: %v\n%s", err, out)
	}
	id, err := run("docker", append(compose, "ps", "-q", "recognizer")...)
	if err != nil {
		t.Fatal(err)
	}
	c := &container{ID: strings.TrimSpace(id)}
	first, _, _ := strings.Cut(strings.TrimSpace(mustDocker(t, "port", c.ID, "8090/tcp")), "\n")
	c.API = first
	return c
}

type load struct {
	Name     string  `json:"name"`
	Requests int     `json:"requests"`
	Failed   int     `json:"failed"`
	P95      float64 `json:"p95_ms"`
}

// measure sends n requests of texts with callers at a time, or at rate per second when rate is not zero.
func (c *container) measure(t *testing.T, name string, texts []string, n, callers, rate int) load {
	t.Helper()
	body := requestOf(t, texts, nil)
	var mu sync.Mutex
	var times []time.Duration
	l := load{Name: name, Requests: n}
	one := func() {
		began := time.Now()
		status, _, _, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v1/analyze", body, nil)
		d := time.Since(began)
		mu.Lock()
		defer mu.Unlock()
		if err != nil || status != 200 {
			l.Failed++
			return
		}
		times = append(times, d)
	}
	var wg sync.WaitGroup
	if rate > 0 {
		tick := time.NewTicker(time.Second / time.Duration(rate))
		defer tick.Stop()
		for range n {
			<-tick.C
			wg.Add(1)
			go func() { defer wg.Done(); one() }()
		}
	} else {
		for w := range callers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := w; i < n; i += callers {
					one()
				}
			}()
		}
	}
	wg.Wait()
	if len(times) > 0 {
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		l.P95 = float64(times[(len(times)*95+99)/100-1].Microseconds()) / 1000
	}
	return l
}

// memoryPeak is the peak of the container's memory in bytes, and fails the test when it was killed, restarted or
// went over its limit of 600 MB.
func (c *container) memoryPeak(t *testing.T) int64 {
	t.Helper()
	if out := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.State.OOMKilled}} {{.State.Running}} {{.RestartCount}}", c.ID)); out != "false true 0" {
		t.Fatalf("killed, running, restarts: %s\n%s", out, c.log(t))
	}
	peak := strings.TrimSpace(mustDocker(t, "exec", c.ID, python, "-I", "-c",
		"import os\nfor p in ('/sys/fs/cgroup/memory.peak','/sys/fs/cgroup/memory/memory.max_usage_in_bytes'):\n    if os.path.exists(p):\n        print(open(p).read()); break\n"))
	bytes, err := strconv.ParseInt(peak, 10, 64)
	if err != nil || bytes <= 0 || bytes > 600<<20 {
		t.Errorf("the memory peak: %q %v", peak, err)
	}
	return bytes
}

// TestT1899Budget is T-1899: beside PostgreSQL and Pandokos on two CPUs the recognizer serves every load, is never
// killed, and its memory peak is reported. Times are asserted only with PANDOKOS_TEST_BUDGET=enforce.
func TestT1899Budget(t *testing.T) {
	c := budgetProject(t)
	const chat = "Buongiorno, sono Maria Bianchi e abito in via Roma 5 a Milano: la pratica e' ferma?"
	fill := func(s string) string { return strings.Repeat(s, 15000/len(s)+1) }
	prose := fill("La signora Giulia Conti chiede notizie della pratica aperta a Ferrara. ")[:1500]
	codes := fill("AB12-CD34 rif. 0099/ZZ; lotto 7Q8-R; cod. X1Y2Z3; ")[:1500]
	history := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = chat + " " + strconv.Itoa(i)
		}
		return out
	}
	// The API answers once the model is loaded.
	testutil.Eventually(t, time.Minute, "an answer", func() bool {
		status, _, _, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v1/analyze", requestOf(t, []string{chat}, nil), nil)
		return err == nil && status == 200
	})
	var loads []load
	loads = append(loads, c.measure(t, "a chat message", []string{chat}, 100, 1, 0))
	for _, n := range []int{1, 10, 50} {
		loads = append(loads, c.measure(t, fmt.Sprintf("a history of %d", n), history(n), 20, 1, 0))
	}
	for _, n := range []int{4, 8} {
		loads = append(loads, c.measure(t, fmt.Sprintf("a chat message, %d callers", n), []string{chat}, 200, n, 0))
	}
	loads = append(loads,
		c.measure(t, "1,500 characters of prose", []string{prose}, 40, 1, 0),
		c.measure(t, "1,500 characters of codes", []string{codes}, 40, 1, 0),
		c.measure(t, "15,000 characters", []string{fill(prose)[:15000]}, 10, 1, 0))
	largest := 0
	for _, rate := range []int{1, 2, 3, 4, 5, 10, 20, 40, 80} {
		l := c.measure(t, fmt.Sprintf("chat messages at %d a second", rate), []string{chat}, max(10*rate, 50), 0, rate)
		loads = append(loads, l)
		if l.Failed != 0 || l.P95 >= 100 {
			break
		}
		largest = rate
	}
	bytes := c.memoryPeak(t)
	text := fmt.Sprintf("memory peak %.0f MiB\nlargest rate of chat messages with p95 under 100 ms: %d a second\n", float64(bytes)/(1<<20), largest)
	enforce := os.Getenv("PANDOKOS_TEST_BUDGET") == "enforce"
	for i, l := range loads {
		text += fmt.Sprintf("%-36s %4d requests, %3d failed, p95 %.0f ms\n", l.Name, l.Requests, l.Failed, l.P95)
		if i < 9 && l.Failed != 0 {
			t.Errorf("%s: %d requests failed", l.Name, l.Failed)
		}
		if enforce && (l.Name == "a chat message" && l.P95 >= 100 || l.Name == "1,500 characters of prose" && l.P95 >= 1000) {
			t.Errorf("%s: p95 %.0f ms", l.Name, l.P95)
		}
	}
	size, overlap := c.parts(t)
	report(t, fmt.Sprintf("budget, parts %d/%d", size, overlap), text, map[string]any{"memory_peak_bytes": bytes, "largest_rate": largest, "loads": loads})
}

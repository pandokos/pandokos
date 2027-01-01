//go:build recognizer2

package recognizer2_test

import (
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

const budgetVar = "PANDOKOS_TEST_BUDGET"

// asserted says whether the times are asserted, which holds on the reference server alone.
func asserted(t *testing.T) bool {
	t.Helper()
	switch v := os.Getenv(budgetVar); v {
	case "", "report":
		return false
	case "assert":
		return true
	default:
		t.Fatalf("%s is %q: report or assert", budgetVar, v)
		return false
	}
}

type load struct {
	Name     string  `json:"name"`
	Requests int     `json:"requests"`
	Failed   int     `json:"failed"`
	P95      float64 `json:"p95_ms"`
}

// measure sends n requests q one after the other, or at rate per second when rate is not zero.
func (c *container) measure(t *testing.T, name string, q query, n, rate int) load {
	t.Helper()
	body := q.body(t)
	var mu sync.Mutex
	var times []time.Duration
	l := load{Name: name, Requests: n}
	one := func() {
		began := time.Now()
		status, _, _, err := call(http.DefaultClient, http.MethodPost, "http://"+c.API+"/v2/analyze", body, nil)
		d := time.Since(began)
		mu.Lock()
		defer mu.Unlock()
		if err != nil || status != http.StatusOK {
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
		for range n {
			one()
		}
	}
	wg.Wait()
	if len(times) > 0 {
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		l.P95 = float64(times[(len(times)*95+99)/100-1].Microseconds()) / 1000
	}
	return l
}

// repeated is s again and again, cut at n characters.
func repeated(s string, n int) string {
	return string([]rune(strings.Repeat(s, n/utf8.RuneCountInString(s)+1))[:n])
}

// atLimit is unit repeated in as many texts as a request at the limit of characters needs.
func atLimit(unit string, l limitsOf) []string {
	var out []string
	for left := l.MaxTotalChars; left > 0; left -= l.MaxTextChars {
		out = append(out, repeated(unit, min(left, l.MaxTextChars)))
	}
	return out
}

// machine names what the figures were taken on.
func machine() string {
	b, _ := os.ReadFile("/proc/cpuinfo")
	name, count := "", 0
	for _, line := range strings.Split(string(b), "\n") {
		if key, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(key) == "model name" {
			name, count = strings.TrimSpace(value), count+1
		}
	}
	return fmt.Sprintf("%s, %d CPUs", name, count)
}

const (
	// The chat message of 85 characters that the budget of v0.7 is measured with.
	chat = "Buongiorno, sono Maria Bianchi e abito in via Roma 5 a Milano: la pratica e' ferma?"
	// A chat message of 200 characters.
	longerChat = "Buongiorno, sono Maria Bianchi e abito in via Roma 5 a Milano: la pratica e' ferma? Ho scritto due " +
		"volte a Giulia Conti di Ferrara senza risposta; potete richiamarmi al mattino, prima delle 10, grazie"
)

// TestT2741Time is T-2741: the time of each load with the recognizer on two CPUs. The bar, 100 ms at the 95th
// percentile for the chat message, is asserted only with PANDOKOS_TEST_BUDGET=assert.
func TestT2741Time(t *testing.T) {
	enforce := asserted(t)
	c := start(t, startOptions{Args: []string{"--cpuset-cpus", "0,1"}})
	limits := c.limits(t)
	ask := func(texts []string, kinds []string) query {
		return query{Texts: texts, Kinds: kinds, Language: "it", Country: "IT", TimeoutMS: 120000}
	}
	of := func(text string) query { return ask([]string{text}, measuredKinds) }
	prose := "La signora Giulia Conti chiede notizie della pratica aperta a Ferrara. "
	codes := "AB12-CD34 rif. 0099/ZZ; lotto 7Q8-R; cod. X1Y2Z3; "
	loads := []load{
		c.measure(t, "a chat message of 85 characters", of(chat), 100, 0),
		c.measure(t, "a chat message of 200 characters", of(longerChat), 100, 0),
		c.measure(t, "1,500 characters of prose", of(repeated(prose, 1500)), 20, 0),
		c.measure(t, "1,500 characters of codes", of(repeated(codes, 1500)), 20, 0),
		c.measure(t, "a request at the limit, "+strconv.Itoa(limits.MaxTotalChars)+" characters",
			ask(atLimit(prose, limits), measuredKinds), 3, 0),
		c.measure(t, "tax_code alone", ask([]string{chat}, []string{"tax_code"}), 100, 0),
	}
	for _, rate := range []int{1, 2, 5} {
		loads = append(loads, c.measure(t, fmt.Sprintf("chat messages at %d a second", rate), of(chat), max(10*rate, 50), rate))
	}
	c.running(t)
	text := "machine: " + machine() + "; the recognizer on 2 CPUs\n"
	for _, l := range loads {
		text += fmt.Sprintf("%-42s %4d requests, %3d failed, p95 %.0f ms\n", l.Name, l.Requests, l.Failed, l.P95)
		if l.Failed != 0 {
			t.Errorf("%s: %d requests failed", l.Name, l.Failed)
		}
	}
	report(t, "T2741", text, map[string]any{"machine": machine(), "loads": loads})
	if enforce && loads[0].P95 >= 100 {
		t.Errorf("a chat message: p95 %.0f ms, the bar is 100", loads[0].P95)
	}
}

const python = "/usr/bin/python3"

// processPeak is the most memory the server itself has had resident, in bytes. The peak of the control group also
// counts the pages of files that the kernel holds in its cache and gives back under pressure.
func (c *container) processPeak(t *testing.T) int64 {
	t.Helper()
	out := strings.TrimSpace(mustDocker(t, "exec", c.ID, python, "-I", "-c",
		"print(next(l.split()[1] for l in open('/proc/1/status') if l.startswith('VmHWM:')))"))
	kib, err := strconv.ParseInt(out, 10, 64)
	if err != nil {
		t.Fatalf("the peak of the process: %q %v", out, err)
	}
	return kib << 10
}

// memoryPeak is the peak of the container's control group in bytes, to be reported; it fails the test when the
// container was killed or restarted.
func (c *container) memoryPeak(t *testing.T) int64 {
	t.Helper()
	if out := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{.State.OOMKilled}} {{.State.Running}} {{.RestartCount}}", c.ID)); out != "false true 0" {
		t.Fatalf("killed, running, restarts: %s\n%s", out, c.log(t))
	}
	peak := strings.TrimSpace(mustDocker(t, "exec", c.ID, python, "-I", "-c",
		"import os\nfor p in ('/sys/fs/cgroup/memory.peak','/sys/fs/cgroup/memory/memory.max_usage_in_bytes'):\n    if os.path.exists(p):\n        print(open(p).read()); break\n"))
	bytes, err := strconv.ParseInt(peak, 10, 64)
	if err != nil || bytes <= 0 {
		t.Errorf("the memory peak: %q %v", peak, err)
	}
	return bytes
}

// TestT2742Memory is T-2742: under the heaviest load, five callers each with a request at the limit of text of many
// tokens, the container is never killed. That is the whole proof that 1,000 MB are enough, on any machine: the group
// cannot pass its limit, so its peak and that of the server are only reported.
func TestT2742Memory(t *testing.T) {
	c := start(t, startOptions{})
	limits := c.limits(t)
	// Characters that the model reads as one token or more each.
	body := query{Texts: atLimit("龘𓀀 x9§😀 ", limits), Kinds: measuredKinds, Language: "it", Country: "IT",
		TimeoutMS: 120000}.body(t)
	var wg sync.WaitGroup
	statuses := make([]int, 5)
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i], _, _, _ = call(http.DefaultClient, http.MethodPost, "http://"+c.API+"/v2/analyze", body, nil)
		}()
	}
	wg.Wait()
	peak, own := c.memoryPeak(t), c.processPeak(t)
	for _, s := range statuses {
		// Such a text can pass the time of the request: the answer is then 504, and the memory was taken all the same.
		if s != http.StatusOK && s != http.StatusGatewayTimeout {
			t.Errorf("an answer %d", s)
		}
	}
	report(t, "T2742", fmt.Sprintf("memory peak %.0f MiB of a limit of 1000 (the server's own %.0f MiB), answers %v",
		float64(peak)/(1<<20), float64(own)/(1<<20), statuses),
		map[string]any{"memory_peak_bytes": peak, "server_peak_bytes": own, "statuses": statuses})
}

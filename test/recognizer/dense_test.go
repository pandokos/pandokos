//go:build recognizer

package recognizer_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// dense are texts whose characters are many tokens each, or nearly so.
var dense = []struct{ name, text string }{
	{"emoji", "😀👨‍👩‍👧‍👦🇮🇹🧑🏽‍⚕️ "},
	{"Chinese", "张伟住在北京市朝阳区建国路八十八号。"},
	{"Korean", "김민준은 서울특별시 강남구 테헤란로에 삽니다. "},
	{"Cyrillic", "Иван Петрович Соколов живёт в Москве на улице Ленина. "},
	{"codes", "AB12-CD34/ZZ;7Q8-R|X1Y2Z3#0099_QJ.K8+"},
}

// long is pattern repeated to n characters.
func long(pattern string, n int) string {
	return string([]rune(strings.Repeat(pattern, n/utf8.RuneCountInString(pattern)+1))[:n])
}

// TestT1903DenseTexts is T-1903: within 600 MB and two CPUs, texts of many tokens at the limit of one text and of a
// request, from several callers at once, never have the recognizer killed, and its memory peak is reported. A text
// that dense is slow: a request ends by its time (504) or is answered, and both are accepted.
func TestT1903DenseTexts(t *testing.T) {
	c := start(t, startOptions{Args: []string{"--cpus", "2", "--memory-swap", "600m"}})
	send := func(texts []string, timeout int) (int, []byte, error) {
		status, _, body, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v1/analyze",
			requestOf(t, texts, map[string]any{"timeout_ms": timeout}), nil)
		return status, body, err
	}
	var text strings.Builder
	for _, d := range dense {
		began := time.Now()
		status, body, err := send([]string{long(d.text, 20000)}, 60000)
		took := time.Since(began)
		var a answer
		switch {
		case err != nil || status != 200 && status != 504:
			t.Errorf("%s, one text of 20,000 characters: %d %v %.200s", d.name, status, err, body)
		case status == 200 && (json.Unmarshal(body, &a) != nil || len(a.Results) != 1):
			t.Errorf("%s: %.200s", d.name, body)
		case status == 200:
			for _, s := range a.Results[0].Spans {
				if s.Start < 0 || s.End <= s.Start || s.End > 20000 {
					t.Errorf("%s: span %+v outside the text", d.name, s)
				}
			}
		}
		fmt.Fprintf(&text, "one text of 20,000 characters, %-8s %d after %.0f s, peak %.0f MiB\n", d.name, status, took.Seconds(),
			float64(c.memoryPeak(t))/(1<<20))
	}
	// Each caller sends three texts of the limit, which is the total of a request. They wait for one another, so
	// that some end by their time: what is asked here is the memory.
	var wg sync.WaitGroup
	var mu sync.Mutex
	statuses := map[int]int{}
	for i := range len(dense) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			texts := []string{long(dense[i].text, 20000), long(dense[(i+1)%len(dense)].text, 20000), long(dense[(i+2)%len(dense)].text, 20000)}
			status, body, err := send(texts, 30000)
			mu.Lock()
			defer mu.Unlock()
			statuses[status]++
			if err != nil || status != 200 && status != 504 {
				t.Errorf("a request at the total limit: %d %v %.200s", status, err, body)
			}
		}()
	}
	wg.Wait()
	peak := c.memoryPeak(t)
	fmt.Fprintf(&text, "%d callers of 60,000 characters at once: answers %v, peak %.0f MiB\n", len(dense), statuses, float64(peak)/(1<<20))
	report(t, "dense texts", text.String(), map[string]any{"memory_peak_bytes": peak, "statuses": statuses})
}

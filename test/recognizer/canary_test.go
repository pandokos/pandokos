//go:build recognizer

package recognizer_test

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/testutil"
)

// TestT1890QueueAndTime is T-1890: the surplus of callers is refused at once, a timeout stops a long text, health
// answers throughout, and a short message is answered before a long text.
func TestT1890QueueAndTime(t *testing.T) {
	long := strings.Repeat("La pratica resta aperta in attesa del documento richiesto. ", 260)[:15000]
	t.Run("a full queue", func(t *testing.T) {
		c := start(t, startOptions{Env: []string{"RECOGNIZER_QUEUE=1"}})
		stop := make(chan struct{})
		slowest := make(chan time.Duration, 1)
		go func() {
			var worst time.Duration
			client := &http.Client{Timeout: 5 * time.Second}
			for {
				select {
				case <-stop:
					slowest <- worst
					return
				case <-time.After(50 * time.Millisecond):
				}
				began := time.Now()
				status, _, _, err := call(client, "GET", "http://"+c.Health+"/healthz", nil, nil)
				d := time.Since(began)
				if err != nil || status != 200 {
					d = time.Hour
				}
				worst = max(worst, d)
			}
		}()
		body := requestOf(t, []string{long}, nil)
		var wg sync.WaitGroup
		var mu sync.Mutex
		counts := map[string]int{}
		for range 10 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				status, header, out, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v1/analyze", body, nil)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err != nil:
					counts["error "+err.Error()]++
				case status == 503 && strings.Contains(string(out), `"overloaded"`) && header.Get("Retry-After") == "1":
					counts["overloaded"]++
				case status == 200 || status == 504:
					counts["answered"]++
				default:
					counts[fmt.Sprintf("%d %s", status, out)]++
				}
			}()
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(90 * time.Second):
			t.Fatal("a caller hangs")
		}
		close(stop)
		if d := <-slowest; d > 100*time.Millisecond {
			t.Errorf("/healthz took %s", d)
		}
		if counts["overloaded"] == 0 || counts["answered"] == 0 || counts["overloaded"]+counts["answered"] != 10 {
			t.Errorf("the answers: %v", counts)
		}
	})

	// Peers that send a body a byte at a time hold the places of reading for ten seconds in all, and no longer.
	t.Run("peers that send a byte at a time", func(t *testing.T) {
		c := start(t, startOptions{})
		var wg sync.WaitGroup
		began := time.Now()
		for range 32 {
			conn, err := net.Dial("tcp", c.API)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := conn.Write([]byte("POST /v1/analyze HTTP/1.1\r\nContent-Type: application/json\r\nContent-Length: 1000\r\n\r\n")); err != nil {
					return
				}
				for range 1000 {
					if _, err := conn.Write([]byte(" ")); err != nil {
						return
					}
					_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
					var b [256]byte
					var timeout net.Error
					if _, err := conn.Read(b[:]); err != nil && (!errors.As(err, &timeout) || !timeout.Timeout()) {
						return // closed
					}
				}
			}()
		}
		time.Sleep(time.Second)
		status, header, body, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v1/analyze", requestOf(t, []string{"Buongiorno"}, nil), nil)
		if err != nil || status != 503 || !strings.Contains(string(body), `"overloaded"`) || header.Get("Retry-After") != "1" {
			t.Errorf("one more than are read: %d %v %s", status, err, body)
		}
		if status, _, _, err := call(http.DefaultClient, "GET", "http://"+c.Health+"/healthz", nil, nil); err != nil || status != 200 {
			t.Errorf("/healthz meanwhile: %d %v", status, err)
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("a slow peer is still read after 20 s")
		}
		if d := time.Since(began); d > 15*time.Second {
			t.Errorf("the slow peers were read for %s", d)
		}
		c.analyze(t, "Sono Maria Bianchi")
	})

	// More silent connections than bodies may be read: both listeners answer, and close them after three seconds.
	t.Run("silent peers", func(t *testing.T) {
		c := start(t, startOptions{})
		for _, u := range []string{c.Health, c.API} {
			for range 100 {
				conn, err := net.Dial("tcp", u)
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
			}
		}
		time.Sleep(200 * time.Millisecond)
		for _, u := range []string{c.Health + "/healthz", c.API + "/v1/info"} {
			if status, _, body, err := call(http.DefaultClient, "GET", "http://"+u, nil, nil); err != nil || status != 200 {
				t.Errorf("%s with silent peers: %d %v %s", u, status, err, body)
			}
		}
	})

	t.Run("timeout_ms and a short message", func(t *testing.T) {
		c := start(t, startOptions{})
		status, _, body, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v1/analyze", requestOf(t, []string{long}, map[string]any{"timeout_ms": 1}), nil)
		if err != nil || status != 504 || !strings.Contains(string(body), `"timeout"`) {
			t.Errorf("timeout_ms 1: %d %v %s", status, err, body)
		}
		var longDone time.Time
		var longStatus int
		done := make(chan struct{})
		longBody := requestOf(t, []string{long}, nil)
		go func() {
			defer close(done)
			longStatus, _, _, _ = call(http.DefaultClient, "POST", "http://"+c.API+"/v1/analyze", longBody, nil)
			longDone = time.Now()
		}()
		time.Sleep(100 * time.Millisecond)
		c.analyze(t, "Sono Maria Bianchi")
		shortDone := time.Now()
		<-done
		if longStatus != 200 || !shortDone.Before(longDone) {
			t.Errorf("the long text: %d, done %s after the short message", longStatus, longDone.Sub(shortDone))
		}
	})
}

// letters returns n random lower-case letters.
func letters(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	for i := range b {
		b[i] = 'a' + b[i]%26
	}
	return string(b)
}

// canaries are six invented values made at run time, and every word of them longer than four letters.
func canaries(t *testing.T) (values, search []string) {
	t.Helper()
	title := func(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
	var n [8]byte
	if _, err := rand.Read(n[:]); err != nil {
		t.Fatal(err)
	}
	number := binary.BigEndian.Uint64(n[:])
	values = []string{
		title(letters(t, 9)), title(letters(t, 11)),
		"via " + title(letters(t, 10)) + " " + fmt.Sprint(number%90+10),
		letters(t, 8) + "@" + letters(t, 8) + ".example",
		"+39 395 " + fmt.Sprintf("%07d", number%10_000_000),
		letters(t, 16),
	}
	for _, v := range values {
		search = append(search, v)
		for _, w := range strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == '@' || r == '.' || r == '+' }) {
			if len(w) > 4 {
				search = append(search, w)
			}
		}
	}
	return values, search
}

// TestT1891Canary is T-1891: values planted in valid and in refused requests appear in no answer, header or line
// of the log, and the container writes no file and has no volume.
func TestT1891Canary(t *testing.T) {
	values, search := canaries(t)
	text := "Sono " + values[0] + " " + values[1] + ", " + values[2] + ", " + values[3] + ", " + values[4] + " " + values[5]
	c := start(t, startOptions{})
	var seen strings.Builder
	keep := func(status int, header http.Header, body []byte) { fmt.Fprintln(&seen, status, header, string(body)) }
	// The answers of valid requests hold positions only.
	for _, texts := range [][]string{{text}, {text, strings.Repeat(text+". ", 40)}} {
		status, header, body, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v1/analyze", requestOf(t, texts, nil), nil)
		if err != nil || status != 200 {
			t.Fatalf("a valid request: %d %v", status, err)
		}
		keep(status, header, body)
	}
	for _, b := range badRequests(text) {
		keep(c.send(t, b))
	}
	marker := values[5]
	good := requestOf(t, []string{text}, nil)
	for _, r := range []struct {
		method, address, path string
		headers               map[string]string
	}{
		{"GET", c.API, "/v1/" + marker, nil},
		{"GET", c.API, "/v1/info?name=" + url.QueryEscape(text), nil},
		{"POST", c.API, "/v1/analyze?q=" + marker, nil},
		{"POST", c.API, "/v1/analyze", map[string]string{"X-Pandokos-Request-Id": marker + " " + values[0]}},
		{"POST", c.API, "/v1/analyze", map[string]string{"X-Pandokos-Request-Id": strings.Repeat(marker, 20)}},
		{"POST", c.API, "/v1/analyze", map[string]string{"Content-Type": "application/" + marker}},
		{"POST", c.API, "/v1/analyze", map[string]string{"X-Other": text, "User-Agent": text}},
		{strings.ToUpper(marker), c.API, "/v1/analyze", nil},
		{"GET", c.Health, "/" + marker, nil},
	} {
		var body []byte
		if r.method == "POST" {
			body = good
		}
		status, header, out, err := call(http.DefaultClient, r.method, "http://"+r.address+r.path, body, r.headers)
		if err == nil {
			keep(status, header, out)
		}
	}
	// Without a version on the request line.
	fmt.Fprintln(&seen, string(c.raw(t, "GET /v1/info?q="+marker+"\r\n\r\n")), string(c.raw(t, "GET /"+marker+"\r\n\r\n")))
	// A request cut before its end.
	b := bad{name: "cut", method: "POST", path: "/v1/analyze", body: []byte(`{"texts":["` + text), noLength: true}
	keep(c.send(t, b))
	time.Sleep(time.Second)
	c.running(t)
	testutil.AssertAbsent(t, "the answers", seen.String(), search...)
	testutil.AssertAbsent(t, "the log of the container", c.log(t), search...)
	if diff := strings.TrimSpace(mustDocker(t, "diff", c.ID)); diff != "" {
		t.Errorf("the container changed files:\n%s", diff)
	}
	if m := strings.TrimSpace(mustDocker(t, "inspect", "-f", "{{len .Mounts}}", c.ID)); m != "0" {
		t.Errorf("%s mounts", m)
	}
}

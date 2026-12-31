//go:build recognizer2

package recognizer2_test

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// TestT2736QueueAndSlowPeers is T-2736: the surplus of callers is refused at once, a timeout stops a long text, health
// answers throughout, and a short message is answered before a long text.
func TestT2736QueueAndSlowPeers(t *testing.T) {
	long := repeated("La pratica resta aperta in attesa del documento richiesto. ", 15000)
	ask := func(text string, more fields) []byte {
		return marshal(t, request([]string{text}, measuredKinds, italian(more)))
	}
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
		body := ask(long, nil)
		var wg sync.WaitGroup
		var mu sync.Mutex
		counts := map[string]int{}
		for range 10 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				status, header, out, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v2/analyze", body, nil)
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
				if _, err := conn.Write([]byte("POST /v2/analyze HTTP/1.1\r\nContent-Type: application/json\r\nContent-Length: 1000\r\n\r\n")); err != nil {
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
		status, header, body, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v2/analyze", ask("Buongiorno", nil), nil)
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
		c.ask(t, []string{"Sono Maria Bianchi"}, measuredKinds, italian())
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
		for _, u := range []string{c.Health + "/healthz", c.API + "/v2/info"} {
			if status, _, body, err := call(http.DefaultClient, "GET", "http://"+u, nil, nil); err != nil || status != 200 {
				t.Errorf("%s with silent peers: %d %v %s", u, status, err, body)
			}
		}
	})

	t.Run("timeout_ms and a short message", func(t *testing.T) {
		c := start(t, startOptions{})
		status, _, body, err := call(http.DefaultClient, "POST", "http://"+c.API+"/v2/analyze", ask(long, fields{"timeout_ms": 1}), nil)
		if err != nil || status != 504 || !strings.Contains(string(body), `"timeout"`) {
			t.Errorf("timeout_ms 1: %d %v %s", status, err, body)
		}
		var longDone time.Time
		var longStatus int
		done := make(chan struct{})
		longBody := ask(long, nil)
		go func() {
			defer close(done)
			longStatus, _, _, _ = call(http.DefaultClient, "POST", "http://"+c.API+"/v2/analyze", longBody, nil)
			longDone = time.Now()
		}()
		time.Sleep(100 * time.Millisecond)
		c.ask(t, []string{"Sono Maria Bianchi"}, measuredKinds, italian())
		shortDone := time.Now()
		<-done
		if longStatus != 200 || !shortDone.Before(longDone) {
			t.Errorf("the long text: %d, done %s after the short message", longStatus, longDone.Sub(shortDone))
		}
	})
}

// TestT2743Limits is T-2743: a request at each limit is answered within the default time for prose, and one more
// character, text or candidate is refused.
func TestT2743Limits(t *testing.T) {
	c := start(t, startOptions{})
	l := c.info(t).Limits
	every := c.info(t).kindsOf("IT")
	const prose = "La signora Giulia Conti chiede notizie della pratica aperta a Ferrara in via Roma 5. "
	split := func(total, n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = repeated(prose, total/n)
		}
		return out
	}
	candidates := func(n int) (string, []candidate) {
		var out []candidate
		for i := range n {
			out = append(out, candidate{2 * i, 2*i + 1, "known"})
		}
		return strings.Repeat("a ", n), out
	}
	words, many := candidates(l.Candidates)
	more, tooMany := candidates(l.Candidates + 1)
	for _, x := range []struct {
		name      string
		at, over  []string
		atC, ovrC []candidate
	}{
		{"one text", split(l.Text, 1), []string{repeated(prose, l.Text+1)}, nil, nil},
		{"all the characters", split(l.Total, 4), append(split(l.Total, 4), "a"), nil, nil},
		{"all the texts", split(l.Total-l.Total%l.Texts, l.Texts), split(l.Total-l.Total%l.Texts, l.Texts+1), nil, nil},
		{"all the candidates", []string{words}, []string{more}, many, tooMany},
	} {
		t.Run(x.name, func(t *testing.T) {
			with := func(c []candidate) fields {
				if c == nil {
					return italian()
				}
				return italian(fields{"candidates": [][]candidate{c}})
			}
			began := time.Now()
			c.ask(t, x.at, every, with(x.atC))
			t.Logf("%d characters in %s", utf8.RuneCountInString(strings.Join(x.at, "")), time.Since(began).Round(time.Millisecond))
			if e := c.refused(t, 413, x.over, every, with(x.ovrC)); e.Code != "too_large" {
				t.Errorf("%+v", e)
			}
		})
	}
}

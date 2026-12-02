// Package traffic is the traffic generator of the upgrade suite and of the topology suite: closed-loop
// clients that call an instance, the record of how each call ended, and the correlation of each call with
// what the fake provider received. It was part of test/upgrade (sprint 12.3) and moved here by sprint 8.2
// so that more than one suite can use it.
package traffic

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pandokos/pandokos/test/fakeprovider"
)

// Kind of a call.
type Kind string

// The kinds of call.
const (
	Plain  Kind = "plain"
	Stream Kind = "stream"
)

// Class is how a call ended.
type Class string

// The ways a call ends. Only Complete, Quota and, in the window of the upgrade, NoAnswer and
// Draining are acceptable to the upgrade test; the others are what it looks for.
const (
	Complete    Class = "complete"     // a whole answer (a stream ends with its final marker)
	Quota       Class = "quota"        // refused by a limit rule (429)
	NoAnswer    Class = "no-answer"    // connection refused or closed before any byte of an answer
	Draining    Class = "draining"     // 503 while the instance drains
	Partial     Class = "partial"      // bytes of an answer, then the call broke or the body was cut
	ServerError Class = "server-error" // another 5xx
	Other       Class = "other"        // anything else (a 4xx that is not a quota refusal)
)

// Outcome is the record of one call.
type Outcome struct {
	ID        string      `json:"id"`
	Tenant    string      `json:"tenant"`
	Kind      Kind        `json:"kind"`
	Started   time.Time   `json:"started"`
	FirstByte time.Time   `json:"first_byte"` // zero when no byte came
	Ended     time.Time   `json:"ended"`
	Status    int         `json:"status"` // 0 when there was none
	Class     Class       `json:"class"`
	Error     string      `json:"error"` // the class of the transport error, never a value
	Header    http.Header `json:"-"`     // the headers of the answer (a refusal's quota headers)
	// CredentialSeen is the fingerprint of the credential the provider received for this call, filled
	// by Correlate from the provider's own record; empty when the call never reached it.
	CredentialSeen string `json:"credential_seen"`
}

// Fingerprint is the identifier of a credential that the test compares: the first 8 bytes of its
// SHA-256 in hexadecimal. The provider's record and the test's expectations use it, never the value.
func Fingerprint(credential string) string {
	sum := sha256.Sum256([]byte(credential))
	return hex.EncodeToString(sum[:8])
}

// Client is a tenant's caller: its name, and where and how it calls.
type Client struct {
	Tenant  string
	Key     string // the inference key; sent, never recorded
	Model   string // for plain calls
	Slow    string // the model of the streaming calls (a model that the test gates), "" for Model
	Clients int    // closed-loop clients, default 1
	// Think is the pause after each call, so that a quota is reached after seconds and not at once.
	Think time.Duration
}

// Traffic is a closed-loop generator: every client of every tenant sends a call, waits for its
// outcome, sends the next. The base URL is asked for at each call, so that a test can move the
// clients to the new instance's listener by updating one function.
type Traffic struct {
	BaseURL func() string
	HTTP    *http.Client

	mu       sync.Mutex
	outcomes []Outcome
	wg       sync.WaitGroup
	stop     chan struct{}
	seq      atomic.Int64
}

// NewTraffic returns a generator; base is the function that says where the inference listener is now.
func NewTraffic(base func() string) *Traffic {
	return &Traffic{BaseURL: base, HTTP: &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: false, MaxIdleConnsPerHost: 8}}, stop: make(chan struct{})}
}

// Start starts the clients. Each alternates plain and streaming calls.
func (tr *Traffic) Start(clients ...Client) {
	for _, c := range clients {
		n := c.Clients
		if n == 0 {
			n = 1
		}
		for range n {
			tr.wg.Add(1)
			go func() {
				defer tr.wg.Done()
				for i := 0; ; i++ {
					select {
					case <-tr.stop:
						return
					default:
					}
					kind := Plain
					if i%2 == 1 {
						kind = Stream
					}
					o := tr.call(c, kind)
					tr.mu.Lock()
					tr.outcomes = append(tr.outcomes, o)
					tr.mu.Unlock()
					pause := c.Think
					if o.Class == NoAnswer || o.Class == Draining {
						pause = max(pause, 20*time.Millisecond) // do not spin on a listener that is not there
					}
					if pause > 0 {
						select {
						case <-tr.stop:
							return
						case <-time.After(pause):
						}
					}
				}
			}()
		}
	}
}

// Stop ends the clients (a call in flight finishes) and returns every outcome in the order they ended.
func (tr *Traffic) Stop() []Outcome {
	close(tr.stop)
	tr.wg.Wait()
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return append([]Outcome(nil), tr.outcomes...)
}

// Outcomes returns a copy of what has ended so far.
func (tr *Traffic) Outcomes() []Outcome {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return append([]Outcome(nil), tr.outcomes...)
}

// callID is the identifier a call carries in its prompt, so that the provider's record can be matched.
func (tr *Traffic) callID(tenant string) string {
	return fmt.Sprintf("call-%s-%d", tenant, tr.seq.Add(1))
}

func (tr *Traffic) call(c Client, kind Kind) Outcome {
	o := Outcome{ID: tr.callID(c.Tenant), Tenant: c.Tenant, Kind: kind, Started: time.Now()}
	model := c.Model
	if kind == Stream && c.Slow != "" {
		model = c.Slow
	}
	body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":%q}]`, model, o.ID)
	if kind == Stream {
		body += `,"stream":true`
	}
	body += "}"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, tr.BaseURL()+"/openai/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		o.Class, o.Error, o.Ended = Other, "request", time.Now()
		return o
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := tr.HTTP.Do(req)
	if err != nil {
		o.Class, o.Error, o.Ended = NoAnswer, errorClass(err), time.Now()
		return o
	}
	defer resp.Body.Close()
	o.Status, o.Header = resp.StatusCode, resp.Header.Clone()
	br := bufio.NewReader(resp.Body)
	first, err := br.Peek(1)
	if len(first) > 0 {
		o.FirstByte = time.Now()
	}
	var read []byte
	if err == nil || len(first) > 0 {
		read, err = io.ReadAll(br)
	}
	o.Ended = time.Now()
	switch {
	case resp.StatusCode == http.StatusOK && err == nil && complete(kind, read):
		o.Class = Complete
	case resp.StatusCode == http.StatusOK:
		o.Class, o.Error = Partial, errorClass(err)
	case resp.StatusCode == http.StatusTooManyRequests:
		o.Class = Quota
	case resp.StatusCode == http.StatusServiceUnavailable:
		o.Class = Draining
	case resp.StatusCode >= 500:
		o.Class = ServerError
	default:
		o.Class = Other
	}
	return o
}

// complete is whether a body is a whole answer: a JSON document with choices, or a stream that ends
// with its final marker.
func complete(kind Kind, body []byte) bool {
	if kind == Stream {
		return bytes.Contains(body, []byte("data: [DONE]"))
	}
	var v struct {
		Choices []json.RawMessage `json:"choices"`
	}
	return json.Unmarshal(body, &v) == nil && len(v.Choices) > 0
}

// errorClass names a transport error without any of its text, which may quote an address.
func errorClass(err error) string {
	var ne interface{ Timeout() bool }
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case strings.Contains(err.Error(), "refused"):
		return "refused"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "cut"
	case errors.Is(err, io.EOF), strings.Contains(err.Error(), "reset"):
		return "closed"
	}
	return "transport"
}

// Correlate fills CredentialSeen of each outcome from what the provider recorded: the call's
// identifier is in the user message, the credential in the Authorization header.
func Correlate(outcomes []Outcome, up *fakeprovider.Server) []Outcome {
	seen := map[string]string{}
	for _, r := range up.Requests() {
		var m struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if json.Unmarshal(r.Body, &m) != nil || len(m.Messages) == 0 {
			continue
		}
		seen[m.Messages[0].Content] = Fingerprint(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}
	out := append([]Outcome(nil), outcomes...)
	for i := range out {
		out[i].CredentialSeen = seen[out[i].ID]
	}
	return out
}

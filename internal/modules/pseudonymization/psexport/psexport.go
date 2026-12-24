// Package psexport sends the text of protected calls to the destination their tenant set, over OTLP on HTTP
// (ADR 0106). It is given what the provider was sent and what it answered, with the tokens in place. Nothing of it
// is on the path of a call: a call hands over a copy and returns, a single worker sends, and a text that cannot
// be queued or sent is lost and counted. It shares nothing with the telemetry of the operator.
package psexport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// The bounds of the queue, in bytes of text.
const (
	maxQueueBytes  = 16 << 20
	maxTenantBytes = 2 << 20
)

const (
	defaultTimeout = 10 * time.Second // of one export, the read of the setting included
	restFailed     = 30 * time.Second // nothing is tried for a tenant whose export just failed
	restOff        = 30 * time.Second // no copy is made for a tenant whose export is off
	maxAnswerRead  = 64 << 10
)

// Why a text is lost: the words of the metric.
const (
	lostFull        = "full"
	lostDestination = "destination"
	lostSettings    = "settings"
	lostStopped     = "stopped"
)

// Settings says where the text of the protected calls of a tenant goes. No error of it holds a header.
type Settings interface {
	ExportSettings(ctx context.Context, t tenant.ID) (enabled bool, endpoint string, headers map[string]string, err error)
}

// Text is one text of a call.
type Text struct{ Role, Value string }

// Call is one protected call: the texts the provider was sent and those it wrote.
type Call struct {
	Tenant                     tenant.ID
	Operation, Provider, Model string
	TraceID                    [16]byte // of the caller; zero starts a trace
	ParentSpanID               [8]byte
	Start, End                 time.Time
	Request, Answer            []Text
	Cut                        bool // the answer was over its bound
}

// Options builds an Exporter. All but Timeout, Counted and Now are required.
type Options struct {
	Settings  Settings
	Transport http.RoundTripper // the way out, which checks the address at each connection
	Logger    *slog.Logger
	// Counted is told of calls: taken by their destination when lost is empty, else lost for that reason.
	Counted func(lost string, calls int)
	Timeout time.Duration
	Now     func() time.Time
}

type queued struct {
	call Call
	size int
}

// resting is a tenant for which nothing is tried until a time, and what its texts are lost as meanwhile.
type resting struct {
	until time.Time
	lost  string
}

// Exporter is one for a process.
type Exporter struct {
	settings Settings
	client   *http.Client
	logger   *slog.Logger
	counted  func(string, int)
	timeout  time.Duration
	now      func() time.Time

	wake   chan struct{}
	done   chan struct{}
	ctx    context.Context // of the worker; ended when the process cannot wait any more
	cancel context.CancelFunc

	mu      sync.Mutex
	queue   []queued
	bytes   int
	tenants map[tenant.ID]int       // bytes held for each
	off     map[tenant.ID]time.Time // until when no copy is wanted
	rest    map[tenant.ID]resting
	changes uint64 // of the settings, as told
	closed  bool
}

// New returns an Exporter whose worker runs until Close.
func New(o Options) *Exporter {
	if o.Timeout <= 0 {
		o.Timeout = defaultTimeout
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Counted == nil {
		o.Counted = func(string, int) {}
	}
	e := &Exporter{
		settings: o.Settings, logger: o.Logger, counted: o.Counted, timeout: o.Timeout, now: o.Now,
		client: &http.Client{Transport: o.Transport,
			// A redirect is an answer that is not a success: the text goes where the tenant said and nowhere else.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		wake: make(chan struct{}, 1), done: make(chan struct{}),
		tenants: map[tenant.ID]int{}, off: map[tenant.ID]time.Time{}, rest: map[tenant.ID]resting{},
	}
	e.ctx, e.cancel = context.WithCancel(context.Background())
	go e.run()
	return e
}

// Wants is false when the export of the tenant was last found off, or the process is stopping.
func (e *Exporter) Wants(t tenant.ID) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.closed && !e.now().Before(e.off[t])
}

// Export queues the copy of a call. It never blocks; a copy over a bound is lost.
func (e *Exporter) Export(c Call) {
	size := 512
	for _, texts := range [...][]Text{c.Request, c.Answer} {
		for _, t := range texts {
			size += 32 + len(t.Role) + len(t.Value)
		}
	}
	e.mu.Lock()
	lost := ""
	switch {
	case e.closed:
		lost = lostStopped
	case e.bytes+size > maxQueueBytes || e.tenants[c.Tenant]+size > maxTenantBytes:
		lost = lostFull
	default:
		e.queue = append(e.queue, queued{c, size})
		e.bytes += size
		e.tenants[c.Tenant] += size
	}
	e.mu.Unlock()
	if lost != "" {
		e.counted(lost, 1)
		return
	}
	e.signal()
}

// Invalidate takes the payload of a notification of the database: one of a tenant says that its settings, or the
// tenant, changed.
func (e *Exporter) Invalidate(payload string) {
	kind, id, _ := strings.Cut(payload, ":")
	if kind != "pseudonymization" && kind != "tenant" {
		return
	}
	t, err := tenant.ParseID(id)
	if err != nil {
		e.Flush()
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.changes++
	delete(e.off, t)
	delete(e.rest, t)
}

// Flush is told that changes of settings may have been missed.
func (e *Exporter) Flush() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.changes++
	clear(e.off)
	clear(e.rest)
}

// Close takes no more copies and lets the worker send what is queued until ctx ends; what is left then is lost.
func (e *Exporter) Close(ctx context.Context) {
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()
	e.signal()
	select {
	case <-e.done:
	case <-ctx.Done():
		e.cancel()
		<-e.done
	}
	e.cancel()
}

func (e *Exporter) signal() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *Exporter) run() {
	defer close(e.done)
	for {
		batch, size, closed := e.take()
		if len(batch) == 0 {
			if closed {
				return
			}
			select {
			case <-e.wake:
			case <-e.ctx.Done():
				e.mu.Lock()
				e.closed = true
				e.mu.Unlock()
			}
			continue
		}
		e.send(batch)
		e.release(batch[0].Tenant, size)
	}
}

// take removes from the queue every copy of the tenant of the oldest one. So the tenants take turns: all that
// wait when a tenant is taken are served before what it queues from then on.
func (e *Exporter) take() (batch []Call, size int, closed bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.queue) == 0 {
		return nil, 0, e.closed
	}
	id := e.queue[0].call.Tenant
	e.queue = slices.DeleteFunc(e.queue, func(q queued) bool {
		if q.call.Tenant != id {
			return false
		}
		batch, size = append(batch, q.call), size+q.size
		return true
	})
	return batch, size, e.closed
}

// release frees the room of copies that are gone.
func (e *Exporter) release(t tenant.ID, size int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.bytes -= size
	if e.tenants[t] -= size; e.tenants[t] <= 0 {
		delete(e.tenants, t)
	}
}

// send exports the calls of one tenant in one request.
func (e *Exporter) send(batch []Call) {
	id, n := batch[0].Tenant, len(batch)
	// Neither the value of a panic nor any error is logged here: they can hold a header, an address or what the
	// destination answered, which may repeat the text.
	defer func() {
		if recover() != nil {
			e.logger.Error("export of the text of calls panicked")
			e.counted(lostDestination, n)
		}
	}()
	if e.ctx.Err() != nil {
		e.counted(lostStopped, n)
		return
	}
	e.mu.Lock()
	rest, changes := e.rest[id], e.changes
	e.mu.Unlock()
	if e.now().Before(rest.until) {
		e.counted(rest.lost, n)
		return
	}
	ctx, cancel := context.WithTimeout(e.ctx, e.timeout)
	defer cancel()
	// Read for each request: an export turned off, or a destination changed, holds from here on.
	enabled, endpoint, headers, err := e.settings.ExportSettings(ctx, id)
	switch {
	case err != nil:
		e.fail(id, changes, lostSettings, n, "setting", 0)
		return
	case !enabled:
		e.mu.Lock()
		if e.changes == changes {
			e.off[id] = e.now().Add(restOff)
		}
		e.mu.Unlock()
		return
	}
	reason, status := e.post(ctx, endpoint, headers, batch)
	if reason == "" {
		e.counted("", n)
		return
	}
	e.fail(id, changes, lostDestination, n, reason, status)
}

// fail counts calls whose text is gone, says why without saying whose or where to, and lets their tenant rest so
// that it takes the worker from the others no more often than that. changes is what the settings were at when the
// try began: a setting changed since is tried at once.
func (e *Exporter) fail(id tenant.ID, changes uint64, lost string, calls int, reason string, status int) {
	if e.ctx.Err() != nil {
		e.counted(lostStopped, calls)
		return
	}
	e.mu.Lock()
	if e.changes == changes {
		e.rest[id] = resting{e.now().Add(restFailed), lost}
	}
	e.mu.Unlock()
	e.counted(lost, calls)
	e.logger.Warn("export of the text of calls failed", "reason", reason, "status", status)
}

// post sends the calls to endpoint. reason is empty when the destination took them.
func (e *Exporter) post(ctx context.Context, endpoint string, headers map[string]string, batch []Call) (reason string, status int) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return "address", 0
	}
	body, err := encode(batch)
	if err != nil {
		return "encoding", 0
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tracesURL(u).String(), bytes.NewReader(body))
	if err != nil {
		return "address", 0
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("User-Agent", "pandokos")
	resp, err := e.client.Do(req)
	if err != nil {
		var blocked interface{ BlockedReason() string }
		if errors.As(err, &blocked) {
			return "blocked_" + blocked.BlockedReason(), 0
		}
		return "unreachable", 0
	}
	// What it answers is read so that the connection serves again, and is never looked at.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswerRead))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "status", resp.StatusCode
	}
	return "", resp.StatusCode
}

// tracesURL is where traces go on the destination: the endpoint is a base address, as that of any OTLP exporter,
// and one that already names the path of traces is taken as it is.
func tracesURL(u *url.URL) *url.URL {
	if strings.HasSuffix(strings.TrimSuffix(u.Path, "/"), "/v1/traces") {
		return u
	}
	return u.JoinPath("v1/traces")
}

// encode writes each call as a span with an event for what was sent and one for what was answered.
func encode(batch []Call) ([]byte, error) {
	spans := make([]telemetry.TextSpan, len(batch))
	for i, c := range batch {
		span := telemetry.TextSpan{
			TraceID: c.TraceID, ParentSpanID: c.ParentSpanID, Name: c.Operation + " " + c.Model, Start: c.Start, End: c.End,
			Attributes: []telemetry.TextAttribute{{Key: "gen_ai.operation.name", Value: c.Operation},
				{Key: "gen_ai.provider.name", Value: c.Provider}, {Key: "gen_ai.request.model", Value: c.Model}},
		}
		if c.Cut {
			span.Attributes = append(span.Attributes, telemetry.TextAttribute{Key: "pandokos.export.truncated", Value: "true"})
		}
		for _, event := range [...]struct {
			name, key string
			at        time.Time
			texts     []Text
		}{{"pandokos.request", "gen_ai.input.messages", c.Start, c.Request},
			{"pandokos.response", "gen_ai.output.messages", c.End, c.Answer}} {
			if len(event.texts) == 0 {
				continue
			}
			value, err := messages(event.texts)
			if err != nil {
				return nil, err
			}
			span.Events = append(span.Events, telemetry.TextEvent{Name: event.name, Time: event.at,
				Attributes: []telemetry.TextAttribute{{Key: event.key, Value: value}}})
		}
		spans[i] = span
	}
	return telemetry.EncodeTextSpans(spans)
}

// messages writes texts in the shape of the messages of the GenAI conventions.
func messages(texts []Text) (string, error) {
	type part struct {
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	type message struct {
		Role  string `json:"role,omitempty"`
		Parts []part `json:"parts"`
	}
	out := make([]message, len(texts))
	for i, t := range texts {
		out[i] = message{Role: t.Role, Parts: []part{{"text", t.Value}}}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // a token stays as the provider saw it
	if err := enc.Encode(out); err != nil {
		return "", err
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n"))), nil
}

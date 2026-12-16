package outbox

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
)

type webhookState struct {
	cursor, skipped int64
	failures        int
	lastError       string
	next            time.Time
}

func (o *orgRig) state(t *testing.T) webhookState {
	t.Helper()
	var s webhookState
	err := o.d.Super(t).QueryRow(context.Background(), `SELECT cursor_seq, skipped_events, failures, last_error, next_attempt_at FROM pandokos.organization_event_webhook WHERE organization_id = $1::uuid`, o.org.String()).
		Scan(&s.cursor, &s.skipped, &s.failures, &s.lastError, &s.next)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type outcomes struct {
	mu sync.Mutex
	m  map[string]int
}

func (c *outcomes) hook() func(string) {
	return func(o string) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.m == nil {
			c.m = map[string]int{}
		}
		c.m[o]++
	}
}

func (c *outcomes) get(o string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[o]
}

// A worker whose context ends during the last attempt settles nothing and counts no skip: the lease expires and the
// next worker tries again.
func TestOrganizationCancelledAtTheLastAttempt(t *testing.T) {
	secretText := newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, secretText)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	recv.Status = func(int) int { cancel(); return 500 }
	o := newOrgRig(t, recv, secretText)
	o.relay.MaxAttempts = 1
	var c outcomes
	o.relay.OnEvent = c.hook()
	o.append(t, 1)
	if n, err := o.relay.Pass(ctx); n != 0 || err == nil {
		t.Errorf("pass: %d %v, want 0 and the context's error", n, err)
	}
	if s := o.state(t); s.cursor != 0 || s.skipped != 0 {
		t.Errorf("cursor %d skipped %d, want nothing settled", s.cursor, s.skipped)
	}
	if c.get("skipped") != 0 || strings.Contains(o.logs.String(), "organization event skipped") {
		t.Error("a skip is counted or logged for an event that was not settled")
	}
}

// A worker that settles on a lease that is not its own counts and logs nothing.
func TestOrganizationSettleOnALostLease(t *testing.T) {
	secretText := newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, secretText)
	o := newOrgRig(t, recv, secretText)
	recv.Status = func(int) int {
		if _, err := o.d.Super(t).Exec(context.Background(), `UPDATE pandokos.organization_event_webhook SET lease_token = gen_random_uuid() WHERE organization_id = $1::uuid`, o.org.String()); err != nil {
			t.Error(err)
		}
		return 500
	}
	o.relay.MaxAttempts = 1
	var c outcomes
	o.relay.OnEvent = c.hook()
	o.append(t, 1)
	if n, err := o.relay.Pass(context.Background()); n != 0 || err != nil {
		t.Errorf("pass: %d %v, want 0 and no error", n, err)
	}
	if s := o.state(t); s.cursor != 0 || s.skipped != 0 {
		t.Errorf("cursor %d skipped %d, want nothing settled", s.cursor, s.skipped)
	}
	if c.get("skipped") != 0 || strings.Contains(o.logs.String(), "organization event skipped") {
		t.Error("a skip is counted or logged on a lost lease")
	}
}

// T-1571: while a worker is sending, another worker finds the lease taken and delivers nothing.
func TestOrganizationLeaseIsRespected(t *testing.T) {
	secretText := newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, secretText)
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	recv.Status = func(int) int {
		once.Do(func() { close(entered); <-release })
		return 200
	}
	o := newOrgRig(t, recv, secretText)
	o.append(t, 1)
	done := make(chan int, 1)
	go func() {
		n, _ := o.relay.Pass(context.Background())
		done <- n
	}()
	<-entered
	if n, err := o.newRelay().Pass(context.Background()); n != 0 || err != nil {
		t.Errorf("second worker: %d %v, want 0", n, err)
	}
	if got := len(recv.Deliveries()); got != 1 {
		t.Errorf("%d requests while the first worker holds the lease, want 1", got)
	}
	close(release)
	if n := <-done; n != 1 {
		t.Errorf("first worker settled %d, want 1", n)
	}
	if got := len(recv.Deliveries()); got != 1 {
		t.Errorf("%d deliveries, want 1", got)
	}
}

// A secret that cannot be opened is a failure of the round: recorded with a back-off, without a delivery, and it does not
// count towards the skip of the event.
func TestOrganizationUnreadableSecret(t *testing.T) {
	secretText := newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, secretText)
	o := newOrgRig(t, recv, secretText)
	o.relay.MaxAttempts = 1
	var c outcomes
	o.relay.OnEvent = c.hook()
	superExec(t, o.d, `UPDATE pandokos.organization_event_webhook SET secret = decode(repeat('ab', 40), 'hex') WHERE organization_id = $1::uuid`, o.org.String())
	o.append(t, 1)
	before := time.Now()
	if n, err := o.relay.Pass(context.Background()); n != 0 || err != nil {
		t.Errorf("pass: %d %v, want 0 and no error", n, err)
	}
	s := o.state(t)
	if s.lastError != "secret" || s.cursor != 0 || s.skipped != 0 || !s.next.After(before.Add(time.Second)) {
		t.Errorf("state %+v, want last_error secret, nothing skipped and a back-off", s)
	}
	if len(recv.Deliveries()) != 0 || c.get("skipped") != 0 {
		t.Error("something was delivered or skipped")
	}
	if !strings.Contains(o.logs.String(), `"organization_id":"`+o.org.String()+`"`) || strings.Contains(o.logs.String(), secretText) {
		t.Errorf("logs: %s", o.logs.String())
	}
}

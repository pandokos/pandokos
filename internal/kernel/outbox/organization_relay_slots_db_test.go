package outbox

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
)

// addOrganization makes one more organization with a key and a webhook at url.
func (o *orgRig) addOrganization(t *testing.T, url string) organization.ID {
	t.Helper()
	org := dbtest.NewOrganization(t, o.d)
	err := o.admin.Platform(context.Background(), func(c context.Context, tx store.Tx) error {
		_, err := o.relay.Keys.CreateOrganizationKey(c, tx, org)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = o.admin.WithOrganization(context.Background(), org, func(c context.Context, tx store.Tx) error {
		sealed, version, err := o.relay.Keys.SealOrganizationSecret(c, tx, org, vault.PurposeEventWebhook, secret.New(newSecret(t)))
		if err != nil {
			return err
		}
		_, err = tx.Exec(c, `INSERT INTO pandokos.organization_event_webhook (organization_id, url, secret, secret_key_version) VALUES ($1::uuid, $2, $3, $4)`, org.String(), url, sealed, version)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return org
}

func (o *orgRig) appendTo(t *testing.T, org organization.ID) {
	t.Helper()
	superExec(t, o.d, `SELECT pandokos.organization_outbox_append($1::uuid, 'io.pandokos.organization.limit_exhausted.v1', NULL, 'ev', NULL, '', '{}'::jsonb)`, org.String())
}

// While the round of a slow webhook is open, the webhook of another organization gets what is recorded after it.
func TestOrganizationSlowWebhookHoldsItsSlotOnly(t *testing.T) {
	secretText := newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, secretText)
	entered, release := make(chan struct{}), make(chan struct{})
	var enter, leave sync.Once
	letGo := func() { leave.Do(func() { close(release) }) }
	t.Cleanup(letGo)
	recv.Status = func(int) int {
		enter.Do(func() { close(entered) })
		<-release
		return 200
	}
	o := newOrgRig(t, recv, secretText)
	o.append(t, 1)
	got := make(chan struct{}, 100)
	fast := newSink(t, func(delivery, int) int { got <- struct{}{}; return 204 })
	other := o.addOrganization(t, fast.url("/fast"))
	o.relay.Interval = 20 * time.Millisecond
	o.relay.Lease, o.relay.Deliver.Timeout = 10*time.Minute, 100*time.Second
	stop := startRun(t, o.relay.Run)
	wait(t, "the request to the slow webhook", entered, 1)
	for range 3 {
		o.appendTo(t, other)
		wait(t, "the event of the other organization", got, 1)
	}
	if s := o.state(t); s.cursor != 0 {
		t.Errorf("the slow webhook is at %d, want its round still open", s.cursor)
	}
	letGo()
	stop()
}

// A round of a slow webhook ends after its share; what it did not send comes with the next one, in order.
func TestOrganizationRoundHasAShare(t *testing.T) {
	secretText := newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, secretText)
	clock := &stepClock{t: time.Now()}
	recv.Status = func(int) int { clock.advance(6 * time.Second); return 200 }
	o := newOrgRig(t, recv, secretText)
	o.relay.Now, o.relay.Workers = clock.now, 2
	o.append(t, 5)
	for _, want := range []int{2, 2, 1} { // at 0 and 6 s; the third would start at 12 s
		if n, err := o.relay.Pass(context.Background()); err != nil || n != want {
			t.Fatalf("a pass settled %d events (%v), want %d", n, err, want)
		}
		superExec(t, o.d, `UPDATE pandokos.organization_event_webhook SET next_attempt_at = now() - interval '1 second'`)
	}
	if s := o.state(t); s.cursor != 5 || len(recv.Deliveries()) != 5 {
		t.Errorf("cursor %d after %d requests, want 5 and 5", s.cursor, len(recv.Deliveries()))
	}
}

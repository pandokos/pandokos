// The tests of the delivery of an organization's events (T-1571, T-1574, sprint 13.3). They use the OrganizationRelay of part C8
// and the sealing of part C7, and do not compile before them; part C8 removes the build tag.
package outbox

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

type orgRig struct {
	*rig
	org   organization.ID
	relay *OrganizationRelay
	admin *store.DB
}

// newOrgRig makes an organization with an active key, a webhook that points at the receiver and the relay that delivers to it.
// The secret is made when the test runs.
func newOrgRig(t *testing.T, recv *dbtest.OrganizationWebhookReceiver, secretText string) *orgRig {
	t.Helper()
	d := dbtest.NewMigrated(t)
	r := newRig(t, d)
	admin := d.Open(t, store.RoleAdmin)
	org := dbtest.NewOrganization(t, d)
	o := &orgRig{rig: r, org: org, admin: admin}
	err := admin.Platform(context.Background(), func(c context.Context, tx store.Tx) error {
		_, err := r.relay.Keyring.CreateOrganizationKey(c, tx, org)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = admin.WithOrganization(context.Background(), org, func(c context.Context, tx store.Tx) error {
		sealed, version, err := r.relay.Keyring.SealOrganizationSecret(c, tx, org, "event-webhook", secret.New(secretText))
		if err != nil {
			return err
		}
		_, err = tx.Exec(c, `INSERT INTO pandokos.organization_event_webhook (organization_id, url, secret, secret_key_version) VALUES ($1::uuid, $2, $3, $4)`, org.String(), recv.URL, sealed, version)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	o.relay = o.newRelay()
	return o
}

// newRelay makes a relay of its own on the same database: another worker.
// The receiver listens on 127.0.0.1, which the rig's deliverer (private host "localhost") would refuse: the relay's own
// deliverer lists the address.
func (o *orgRig) newRelay() *OrganizationRelay {
	deliv := *o.deliv
	deliv.PrivateHosts = []string{"localhost", "127.0.0.1"}
	return &OrganizationRelay{DB: o.rig.relay.DB, Keys: o.rig.relay.Keyring, Deliver: &deliv, Source: "urn:pandokos", MaxAttempts: 3, MaxBackoff: time.Second, Lease: time.Minute, Batch: 10, Log: o.rig.relay.Logger, Now: time.Now}
}

func (o *orgRig) append(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		superExec(t, o.d, `SELECT pandokos.organization_outbox_append($1::uuid, 'io.pandokos.organization.limit_exhausted.v1', NULL, $2, NULL, '', '{}'::jsonb)`, o.org.String(), "ev")
	}
}

func newSecret(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "whsec_" + base64.StdEncoding.EncodeToString(b)
}

// T-1571 is the delivery: the signature verifies, the envelope names the organization, the events come in order, a failure
// backs off and retries, the head event is skipped after the last attempt, a disabled webhook delivers nothing and two workers
// deliver an event once.
func TestOrganizationDelivery(t *testing.T) {
	secretText := newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, secretText)

	t.Run("signature, envelope and order", func(t *testing.T) {
		o := newOrgRig(t, recv, secretText)
		o.append(t, 3)
		if n, err := o.relay.Pass(context.Background()); err != nil || n != 3 {
			t.Fatalf("pass: %d %v, want 3", n, err)
		}
		got := recv.Deliveries()
		if len(got) != 3 {
			t.Fatalf("%d deliveries", len(got))
		}
		last := int64(0)
		for _, d := range got {
			if !d.Verified {
				t.Error("a delivery does not verify")
			}
			var env struct {
				Type           string `json:"type"`
				OrganizationID string `json:"organizationid"`
				Seq            int64  `json:"sequence,string"`
			}
			if err := json.Unmarshal(d.Body, &env); err != nil || env.OrganizationID != o.org.String() || env.Type != "io.pandokos.organization.limit_exhausted.v1" {
				t.Errorf("envelope %s: %v", d.Body, err)
			}
			if env.Seq != 0 && env.Seq <= last {
				t.Errorf("events out of order: %d after %d", env.Seq, last)
			}
			last = env.Seq
		}
	})

	t.Run("retry with back-off, then skip after the last attempt", func(t *testing.T) {
		failing := dbtest.NewOrganizationWebhookReceiver(t, secretText)
		failing.Status = func(int) int { return 500 }
		o := newOrgRig(t, failing, secretText)
		o.append(t, 1)
		for i := 0; i < 3; i++ {
			if _, err := o.relay.Pass(context.Background()); err != nil {
				t.Fatal(err)
			}
			superExec(t, o.d, `UPDATE pandokos.organization_event_webhook SET next_attempt_at = now() - interval '1 second' WHERE organization_id = $1::uuid`, o.org.String())
		}
		var skipped int64
		o.d.SuperQueryRow(t, `SELECT skipped_events FROM pandokos.organization_event_webhook WHERE organization_id = $1::uuid`, &skipped, o.org.String())
		if skipped != 1 {
			t.Errorf("skipped_events %d after three failures, want 1", skipped)
		}
	})

	t.Run("a disabled webhook delivers nothing", func(t *testing.T) {
		quiet := dbtest.NewOrganizationWebhookReceiver(t, secretText)
		o := newOrgRig(t, quiet, secretText)
		superExec(t, o.d, `UPDATE pandokos.organization_event_webhook SET enabled = false WHERE organization_id = $1::uuid`, o.org.String())
		o.append(t, 2)
		if n, err := o.relay.Pass(context.Background()); err != nil || n != 0 || len(quiet.Deliveries()) != 0 {
			t.Errorf("pass: %d %v, %d deliveries, want none", n, err, len(quiet.Deliveries()))
		}
	})

	t.Run("two workers deliver once", func(t *testing.T) {
		one := dbtest.NewOrganizationWebhookReceiver(t, secretText)
		o := newOrgRig(t, one, secretText)
		o.append(t, 5)
		var wg sync.WaitGroup
		for _, relay := range []*OrganizationRelay{o.relay, o.newRelay()} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = relay.Pass(context.Background())
			}()
		}
		wg.Wait()
		if got := len(one.Deliveries()); got != 5 {
			t.Errorf("%d deliveries of 5 events by two workers", got)
		}
	})
}

// T-1574 is the rotation of the organization's key: the secret is sealed again under the new version, the old version retires and
// the deliveries still verify.
func TestOrganizationWebhookFollowsTheKey(t *testing.T) {
	secretText := newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, secretText)
	o := newOrgRig(t, recv, secretText)
	err := o.admin.Platform(context.Background(), func(c context.Context, tx store.Tx) error {
		if _, err := tx.Exec(c, `UPDATE pandokos.organization_kek SET state = 'retiring' WHERE organization_id = $1::uuid AND version = 1`, o.org.String()); err != nil {
			return err
		}
		_, err := o.relay.Keys.CreateOrganizationKey(c, tx, o.org)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	o.d.CompleteUpgrade(t)                                                                                          // the pass of the organizations' keys runs after the upgrade is complete
	keyring, err := vault.NewKeyring(vault.KeyringOptions{DB: o.relay.DB, Provider: vaulttest.ProviderFor(t, o.d)}) // the rig's keyring has no database to ask whether it is
	if err != nil {
		t.Fatal(err)
	}
	rewrapper := &vault.Rewrapper{DB: o.relay.DB, Keyring: keyring, Logger: o.relay.Log}
	if err := rewrapper.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"organization webhook secret resealed", `"organization_id":"` + o.org.String() + `"`, `"version":2`} {
		if !strings.Contains(o.logs.String(), want) {
			t.Errorf("no %q in the logs of the reseal", want)
		}
	}
	var version int32
	var resealed *time.Time
	o.d.SuperQueryRow(t, `SELECT secret_key_version FROM pandokos.organization_event_webhook WHERE organization_id = $1::uuid`, &version, o.org.String())
	o.d.SuperQueryRow(t, `SELECT resealed_at FROM pandokos.organization_event_webhook WHERE organization_id = $1::uuid`, &resealed, o.org.String())
	if version != 2 || resealed == nil {
		t.Errorf("secret_key_version %d, resealed_at %v, want 2 and a time", version, resealed)
	}
	var state string
	o.d.SuperQueryRow(t, `SELECT state FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, &state, o.org.String())
	if state != "retired" {
		t.Errorf("the old version is %s, want retired", state)
	}
	o.append(t, 1)
	if _, err := o.relay.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := recv.WaitDeliveries(t, 1, 5*time.Second); len(got) != 1 || !got[0].Verified {
		t.Errorf("deliveries after the rotation: %+v", got)
	}
}

func superExec(t *testing.T, d *dbtest.Database, sql string, args ...any) {
	t.Helper()
	if _, err := d.Super(t).Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

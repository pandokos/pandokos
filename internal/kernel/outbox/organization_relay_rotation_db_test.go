package outbox

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/vaulttest"
)

// rotate replaces the secret of the webhook the way the administration does: the statement gives an expiry to the
// previous secret.
func (o *orgRig) rotate(t *testing.T, next string, previousFor string) {
	t.Helper()
	err := o.admin.WithOrganization(context.Background(), o.org, func(c context.Context, tx store.Tx) error {
		sealed, version, err := o.relay.Keys.SealOrganizationSecret(c, tx, o.org, vault.PurposeEventWebhook, secret.New(next))
		if err != nil {
			return err
		}
		_, err = tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET secret = $1, secret_key_version = $2, previous_secret_expires_at = now() + $3::interval`, sealed, version, previousFor)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// While a rotation lasts both secrets sign; once the previous secret has expired it signs no more, even though the
// database drops it only at the next reseal.
func TestOrganizationDeliveryDuringRotation(t *testing.T) {
	oldSecret, newSecretText := newSecret(t), newSecret(t)
	for _, tc := range []struct {
		name, previousFor string
		signatures        int
	}{{"within the previous secret's life", "1 hour", 2}, {"after it", "-1 second", 1}} {
		t.Run(tc.name, func(t *testing.T) {
			recv := dbtest.NewOrganizationWebhookReceiver(t, oldSecret, newSecretText)
			o := newOrgRig(t, recv, oldSecret)
			o.rotate(t, newSecretText, tc.previousFor)
			o.append(t, 1)
			if n, err := o.relay.Pass(context.Background()); err != nil || n != 1 {
				t.Fatalf("pass: %d %v", n, err)
			}
			got := recv.Deliveries()
			if len(got) != 1 || !got[0].Verified || got[0].Signatures() != tc.signatures {
				t.Errorf("deliveries %+v, want one that verifies with %d signatures", got, tc.signatures)
			}
			if logs := o.logs.String(); strings.Contains(logs, oldSecret) || strings.Contains(logs, newSecretText) {
				t.Error("a secret is in the logs")
			}
		})
	}
}

// A previous secret that expired is removed by the reseal and no longer keeps the old key version from retiring.
func TestOrganizationResealDropsAnExpiredPreviousSecret(t *testing.T) {
	oldSecret, newSecretText := newSecret(t), newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, newSecretText)
	o := newOrgRig(t, recv, oldSecret)
	o.rotate(t, newSecretText, "-1 second")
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
	o.d.CompleteUpgrade(t)
	keyring, err := vault.NewKeyring(vault.KeyringOptions{DB: o.relay.DB, Provider: vaulttest.ProviderFor(t, o.d)})
	if err != nil {
		t.Fatal(err)
	}
	if err := (&vault.Rewrapper{DB: o.relay.DB, Keyring: keyring}).Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	var previous int
	var state string
	o.d.SuperQueryRow(t, `SELECT count(*)::int FROM pandokos.organization_event_webhook WHERE previous_secret IS NOT NULL`, &previous)
	o.d.SuperQueryRow(t, `SELECT state FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, &state, o.org.String())
	if previous != 0 || state != "retired" {
		t.Errorf("previous secrets %d, old version %s, want 0 and retired", previous, state)
	}
}

// A failure is counted, an event skipped after the last attempt is counted and logged without its content, and the
// events after it are delivered in the same pass sequence.
func TestOrganizationSkipAfterTheLastAttempt(t *testing.T) {
	secretText := newSecret(t)
	recv := dbtest.NewOrganizationWebhookReceiver(t, secretText)
	recv.Status = func(n int) int {
		if n <= 3 {
			return 500
		}
		return 200
	}
	o := newOrgRig(t, recv, secretText)
	var mu sync.Mutex
	counts := map[string]int{}
	o.relay.OnEvent = func(outcome string) {
		mu.Lock()
		counts[outcome]++
		mu.Unlock()
	}
	o.append(t, 2)
	for i := 0; i < 4; i++ {
		if _, err := o.relay.Pass(context.Background()); err != nil {
			t.Fatal(err)
		}
		superExec(t, o.d, `UPDATE pandokos.organization_event_webhook SET next_attempt_at = now() - interval '1 second' WHERE organization_id = $1::uuid`, o.org.String())
	}
	var cursor, skipped, last int64
	var failures int
	err := o.d.Super(t).QueryRow(context.Background(), `SELECT cursor_seq, skipped_events, last_skipped_seq, failures FROM pandokos.organization_event_webhook WHERE organization_id = $1::uuid`, o.org.String()).Scan(&cursor, &skipped, &last, &failures)
	if err != nil {
		t.Fatal(err)
	}
	if cursor != 2 || skipped != 1 || last != 1 || failures != 0 {
		t.Errorf("cursor %d skipped %d last %d failures %d, want 2 1 1 0", cursor, skipped, last, failures)
	}
	mu.Lock()
	defer mu.Unlock()
	if counts["failed"] != 3 || counts["skipped"] != 1 || counts["delivered"] != 1 {
		t.Errorf("outcomes %v, want 3 failed, 1 skipped, 1 delivered", counts)
	}
	for _, want := range []string{"organization webhook delivery failed", `"organization_id":"` + o.org.String() + `"`, `"attempt":3`, `"status":500`, `"error":"status"`} {
		if !strings.Contains(o.logs.String(), want) {
			t.Errorf("no %q in the logs of the failed attempts", want)
		}
	}
	if !strings.Contains(o.logs.String(), "organization event skipped") {
		t.Error("no line for the skipped event")
	}
	if strings.Contains(o.logs.String(), secretText) {
		t.Error("the secret is in the logs")
	}
}

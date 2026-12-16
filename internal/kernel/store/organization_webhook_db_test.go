package store_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// sealedBytes is a value of the length of a sealed secret that no key produced; the tests of the database never open it.
func sealedBytes(n byte) []byte { return bytes.Repeat([]byte{n}, 40) }

func (e *orgEnv) webhook(org organization.ID, db *store.DB, fn func(c context.Context, tx store.Tx) error) error {
	e.t.Helper()
	return db.WithOrganization(ctx(e.t), org, fn)
}

func (e *orgEnv) putWebhook(org organization.ID, url string, secret []byte, version int) error {
	e.t.Helper()
	return e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
		_, err := tx.Exec(c, `INSERT INTO pandokos.organization_event_webhook (organization_id, url, secret, secret_key_version)
			VALUES ($1::uuid, $2, $3, $4)`, org.String(), url, secret, version)
		return err
	})
}

type hook struct {
	cursor                      int64
	previous                    []byte
	previousVersion             *int
	previousExpires, resealedAt *time.Time
	secretCreated               time.Time
	secret                      []byte
	secretVersion               int
	failures                    int
	url                         string
	enabled                     bool
}

func (e *orgEnv) hook(org organization.ID) hook {
	e.t.Helper()
	var h hook
	err := e.d.Super(e.t).QueryRow(ctx(e.t), `SELECT cursor_seq, previous_secret, previous_secret_key_version, previous_secret_expires_at, resealed_at, secret_created_at,
		secret, secret_key_version, failures, url, enabled FROM pandokos.organization_event_webhook WHERE organization_id = $1::uuid`, org.String()).
		Scan(&h.cursor, &h.previous, &h.previousVersion, &h.previousExpires, &h.resealedAt, &h.secretCreated, &h.secret, &h.secretVersion, &h.failures, &h.url, &h.enabled)
	if err != nil {
		e.t.Fatal(err)
	}
	return h
}

// T-1546 is the webhook of an organization: the column grants of the administration and of the worker; the guard (the
// cursor starts at the head, a rotation keeps the previous secret while it has an expiry, a reseal leaves the columns);
// isolation; organization_webhooks_due; organization_session_kek.
func TestOrganizationWebhookTable(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	d := e.d
	org, other := dbtest.NewOrganization(t, d), dbtest.NewOrganization(t, d)
	d.SeedOrganizationKEK(t, org)
	d.SeedOrganizationKEK(t, other)
	for i := 0; i < 3; i++ {
		mustExec(t, d, `SELECT pandokos.organization_outbox_append($1::uuid, 'io.pandokos.organization.limit_exhausted.v1', NULL, $2, NULL, '', '{}'::jsonb)`, org.String(), string(rune('a'+i)))
	}
	if err := e.inOrg(e.worker, org, func(c context.Context, tx store.Tx, q *queries.Queries) error {
		_, err := q.SequenceOrganizationEvents(c)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	const url = "https://hooks.example.test/events"
	first := sealedBytes(0x11)

	t.Run("the administration writes the configuration and starts at the head", func(t *testing.T) {
		if err := e.putWebhook(org, url, first, 1); err != nil {
			t.Fatal(err)
		}
		h := e.hook(org)
		if h.cursor != 3 || h.failures != 0 || !h.enabled || h.url != url {
			t.Errorf("the new webhook: %+v, want the cursor at the head (3)", h)
		}
		if err := e.putWebhook(org, url, first, 1); err == nil {
			t.Error("a second webhook for the organization")
		}
	})
	t.Run("column grants", func(t *testing.T) {
		for what, run := range map[string]func() error{
			"admin reads the secret": func() error {
				return e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
					var b []byte
					return tx.QueryRow(c, `SELECT secret FROM pandokos.organization_event_webhook`).Scan(&b)
				})
			},
			"admin reads the previous secret": func() error {
				return e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
					var b []byte
					return tx.QueryRow(c, `SELECT previous_secret FROM pandokos.organization_event_webhook`).Scan(&b)
				})
			},
			"admin writes the cursor": func() error {
				return e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
					_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET cursor_seq = 0`)
					return err
				})
			},
			"admin writes resealed_at": func() error {
				return e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
					_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET resealed_at = now()`)
					return err
				})
			},
			"worker writes the address": func() error {
				return e.webhook(org, e.worker, func(c context.Context, tx store.Tx) error {
					_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET url = 'https://elsewhere.example.test/'`)
					return err
				})
			},
			"worker writes enabled": func() error {
				return e.webhook(org, e.worker, func(c context.Context, tx store.Tx) error {
					_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET enabled = false`)
					return err
				})
			},
			"worker inserts": func() error {
				return e.webhook(other, e.worker, func(c context.Context, tx store.Tx) error {
					_, err := tx.Exec(c, `INSERT INTO pandokos.organization_event_webhook (organization_id, url, secret, secret_key_version) VALUES ($1::uuid, $2, $3, 1)`, other.String(), url, first)
					return err
				})
			},
			"worker deletes": func() error {
				return e.webhook(org, e.worker, func(c context.Context, tx store.Tx) error {
					_, err := tx.Exec(c, `DELETE FROM pandokos.organization_event_webhook`)
					return err
				})
			},
		} {
			wantDBError(t, what, run(), "42501", "")
		}
		err := e.webhook(org, e.worker, func(c context.Context, tx store.Tx) error {
			var b []byte
			if err := tx.QueryRow(c, `SELECT secret FROM pandokos.organization_event_webhook`).Scan(&b); err != nil {
				return err
			}
			if !bytes.Equal(b, first) {
				t.Error("the worker reads another secret")
			}
			_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET cursor_seq = 2, last_status = 200, last_success_at = now()`)
			return err
		})
		if err != nil {
			t.Errorf("the worker reads the secret and settles the delivery: %v", err)
		}
		if h := e.hook(org); h.cursor != 2 {
			t.Errorf("the cursor is %d after the worker moved it", h.cursor)
		}
	})
	t.Run("a rotation keeps the replaced secret for as long as the statement says", func(t *testing.T) {
		second := sealedBytes(0x22)
		err := e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET secret = $1, secret_key_version = 1, previous_secret_expires_at = now() + interval '1 day', updated_at = now()`, second)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		h := e.hook(org)
		if !bytes.Equal(h.secret, second) || !bytes.Equal(h.previous, first) || h.previousVersion == nil || *h.previousVersion != 1 || h.previousExpires == nil {
			t.Errorf("after the rotation: %+v", h)
		}
		third := sealedBytes(0x33)
		err = e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET secret = $1, secret_key_version = 1, previous_secret_expires_at = NULL, updated_at = now()`, third)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if h := e.hook(org); !bytes.Equal(h.secret, third) || h.previous != nil || h.previousVersion != nil || h.previousExpires != nil {
			t.Errorf("a replacement without an expiry keeps a previous secret: %+v", h)
		}
	})
	t.Run("a reseal by the worker leaves the other columns", func(t *testing.T) {
		mustExec(t, d, `UPDATE pandokos.organization_kek SET state = 'retiring' WHERE organization_id = $1::uuid AND version = 1`, org.String())
		d.SeedOrganizationKEK(t, org) // version 2 is active
		// Keep the previous secret to see that the reseal leaves it with its expiry.
		err := e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET secret = $1, secret_key_version = 1, previous_secret_expires_at = now() + interval '1 hour', updated_at = now()`, sealedBytes(0x44))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		before := e.hook(org)
		resealed, resealedPrevious := sealedBytes(0x55), sealedBytes(0x66)
		err = e.webhook(org, e.worker, func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET secret = $1, secret_key_version = 2, previous_secret = $2, previous_secret_key_version = 2, resealed_at = now()`,
				resealed, resealedPrevious)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		after := e.hook(org)
		if !bytes.Equal(after.secret, resealed) || after.secretVersion != 2 || !bytes.Equal(after.previous, resealedPrevious) || after.resealedAt == nil {
			t.Errorf("the reseal: %+v", after)
		}
		if !after.secretCreated.Equal(before.secretCreated) || after.previousExpires == nil || !after.previousExpires.Equal(*before.previousExpires) {
			t.Errorf("the reseal changed secret_created_at or previous_secret_expires_at: %+v then %+v", before, after)
		}
	})
	t.Run("isolation", func(t *testing.T) {
		count := func(org organization.ID, db *store.DB) int {
			var n int
			if err := e.webhook(org, db, func(c context.Context, tx store.Tx) error {
				return tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.organization_event_webhook`).Scan(&n)
			}); err != nil {
				t.Fatal(err)
			}
			return n
		}
		for _, db := range []*store.DB{e.admin, e.worker} {
			if n := count(other, db); n != 0 {
				t.Errorf("organization B reads %d webhooks of A as %s", n, db.Role())
			}
			err := e.webhook(other, db, func(c context.Context, tx store.Tx) error {
				tag, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET failures = 0`)
				if err == nil && tag.RowsAffected() != 0 {
					t.Errorf("organization B changed %d rows of A as %s", tag.RowsAffected(), db.Role())
				}
				return err
			})
			if err != nil && pgErr(err) == nil {
				t.Fatal(err)
			}
			err = db.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
				var n int
				if err := tx.QueryRow(c, `SELECT count(*)::int FROM pandokos.organization_event_webhook`).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("the platform scope reads %d webhooks as %s", n, db.Role())
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		err := e.webhook(other, e.admin, func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `INSERT INTO pandokos.organization_event_webhook (organization_id, url, secret, secret_key_version) VALUES ($1::uuid, $2, $3, 1)`, org.String(), url, first)
			return err
		})
		wantDBError(t, "a webhook for another organization", err, "42501", "")
	})
	t.Run("organization_webhooks_due", func(t *testing.T) {
		due := func() []string {
			var out []string
			if err := e.inPlatform(e.worker, func(c context.Context, tx store.Tx, q *queries.Queries) error {
				var err error
				out, err = q.ListOrganizationWebhooksDue(c, 10)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			return out
		}
		setup := func(sql string) {
			t.Helper()
			d.SuperExecReplica(t, "set the state of the webhook", sql, org.String())
		}
		setup(`UPDATE pandokos.organization_event_webhook SET cursor_seq = 2, next_attempt_at = now() - interval '1 minute', lease_token = NULL, lease_until = NULL, enabled = true WHERE organization_id = $1::uuid`)
		if got := due(); len(got) != 1 || got[0] != org.String() {
			t.Errorf("due with something to send: %v", got)
		}
		for what, sql := range map[string]string{
			"disabled":        `UPDATE pandokos.organization_event_webhook SET enabled = false WHERE organization_id = $1::uuid`,
			"leased":          `UPDATE pandokos.organization_event_webhook SET enabled = true, lease_token = gen_random_uuid(), lease_until = now() + interval '1 minute' WHERE organization_id = $1::uuid`,
			"waiting":         `UPDATE pandokos.organization_event_webhook SET lease_token = NULL, lease_until = NULL, next_attempt_at = now() + interval '1 hour' WHERE organization_id = $1::uuid`,
			"nothing to send": `UPDATE pandokos.organization_event_webhook SET next_attempt_at = now() - interval '1 minute', cursor_seq = 3 WHERE organization_id = $1::uuid`,
		} {
			setup(sql)
			if got := due(); len(got) != 0 {
				t.Errorf("%s: due %v, want none", what, got)
			}
		}
		setup(`UPDATE pandokos.organization_event_webhook SET lease_token = gen_random_uuid(), lease_until = now() - interval '1 minute', next_attempt_at = now() - interval '1 minute', cursor_seq = 1, enabled = true WHERE organization_id = $1::uuid`)
		if got := due(); len(got) != 1 {
			t.Errorf("an expired lease: due %v, want the organization", got)
		}
		for _, run := range []func(fn func(c context.Context, tx store.Tx) error) error{
			func(fn func(c context.Context, tx store.Tx) error) error { return e.admin.Platform(ctx(t), fn) },
			func(fn func(c context.Context, tx store.Tx) error) error {
				return e.worker.WithOrganization(ctx(t), org, fn)
			},
		} {
			err := run(func(c context.Context, tx store.Tx) error {
				_, err := tx.Exec(c, `SELECT pandokos.organization_webhooks_due(10)`)
				return err
			})
			wantDBError(t, "organization_webhooks_due outside the worker's platform scope", err, "42501", "")
		}
	})
	t.Run("organization_session_kek", func(t *testing.T) {
		versions := func(org organization.ID, version any) []int {
			var out []int
			err := e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
				rows, err := tx.Query(c, `SELECT version FROM pandokos.organization_session_kek($1::integer) ORDER BY 1`, version)
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
					var v int
					if err := rows.Scan(&v); err != nil {
						return err
					}
					out = append(out, v)
				}
				return rows.Err()
			})
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		if got := versions(org, nil); len(got) != 1 || got[0] != 2 {
			t.Errorf("the active version: %v, want 2", got)
		}
		if got := versions(org, 1); len(got) != 1 || got[0] != 1 {
			t.Errorf("version 1: %v", got)
		}
		if got := versions(other, 2); len(got) != 0 {
			t.Errorf("version 2 of another organization: %v, want none", got)
		}
		err := e.admin.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `SELECT * FROM pandokos.organization_session_kek(NULL)`)
			return err
		})
		wantDBError(t, "organization_session_kek in platform scope", err, "42501", "")
	})
}

// T-1547 is the end of the webhook with the organization: organization_kek_retire waits for the secrets a version seals;
// organization_erase removes the webhook, the log and the stream; the purge of the gateway's rows; and a tenant's erasure
// removes the ceilings that name it.
func TestOrganizationWebhookEndOfLife(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	d := e.d
	org := dbtest.NewOrganization(t, d)
	d.SeedOrganizationKEK(t, org)
	tn := e.createTenant(org, "eol")
	if err := e.putWebhook(org, "https://hooks.example.test/e", sealedBytes(0x11), 1); err != nil {
		t.Fatal(err)
	}
	retire := func() int {
		t.Helper()
		var n int
		err := e.inPlatform(e.worker, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			return tx.QueryRow(c, `SELECT pandokos.organization_kek_retire($1::uuid)`, org.String()).Scan(&n)
		})
		if err != nil {
			t.Fatalf("organization_kek_retire: %v", err)
		}
		return n
	}
	mustExec(t, d, `UPDATE pandokos.organization_kek SET state = 'retiring' WHERE organization_id = $1::uuid AND version = 1`, org.String())
	d.SeedOrganizationKEK(t, org) // version 2 is active

	t.Run("a version that still seals the webhook's secret is not retired", func(t *testing.T) {
		if n := retire(); n != 0 {
			t.Errorf("retired %d versions while the webhook is sealed under version 1", n)
		}
		var state string
		d.SuperQueryRow(t, `SELECT state FROM pandokos.organization_kek WHERE organization_id = $1::uuid AND version = 1`, &state, org.String())
		if state != "retiring" {
			t.Errorf("version 1 is %s", state)
		}
		err := e.webhook(org, e.worker, func(c context.Context, tx store.Tx) error {
			_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET secret = $1, secret_key_version = 2, resealed_at = now()`, sealedBytes(0x77))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if n := retire(); n != 1 {
			t.Errorf("retired %d versions after the reseal, want 1", n)
		}
	})
	t.Run("the previous secret holds its version as well", func(t *testing.T) {
		mustExec(t, d, `UPDATE pandokos.organization_kek SET state = 'retiring' WHERE organization_id = $1::uuid AND version = 2`, org.String())
		d.SeedOrganizationKEK(t, org) // version 3 is active
		d.SuperExecReplica(t, "the webhook keeps its previous secret", `UPDATE pandokos.organization_event_webhook SET secret_key_version = 3, previous_secret = $2,
			previous_secret_key_version = 2, previous_secret_expires_at = now() + interval '1 hour' WHERE organization_id = $1::uuid`, org.String(), sealedBytes(0x88))
		if n := retire(); n != 0 {
			t.Errorf("retired %d versions while the previous secret is sealed under version 2", n)
		}
		d.SuperExecReplica(t, "the previous secret expires", `UPDATE pandokos.organization_event_webhook SET previous_secret = NULL, previous_secret_key_version = NULL,
			previous_secret_expires_at = NULL WHERE organization_id = $1::uuid`, org.String())
		if n := retire(); n != 1 {
			t.Errorf("retired %d versions once the previous secret is gone, want 1", n)
		}
	})
	t.Run("the erasure of the organization removes the webhook, the log and the stream", func(t *testing.T) {
		if err := e.inOrg(e.worker, org, func(c context.Context, tx store.Tx, q *queries.Queries) error {
			_, err := q.SequenceOrganizationEvents(c)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		d.CompleteDeletion(t, tn)
		mustExec(t, d, `UPDATE pandokos.organization SET state = 'deleting' WHERE id = $1::uuid`, org.String())
		var out string
		err := e.inPlatform(e.worker, func(c context.Context, tx store.Tx, _ *queries.Queries) error {
			return tx.QueryRow(c, `SELECT pandokos.organization_erase($1::uuid)`, org.String()).Scan(&out)
		})
		if err != nil || out != "erased" {
			t.Fatalf("organization_erase: %q %v, want erased", out, err)
		}
		for _, tbl := range []string{"organization_event_webhook", "organization_outbox_event", "organization_outbox_stream"} {
			if n := d.Count(t, `SELECT count(*)::int FROM pandokos.`+tbl+` WHERE organization_id = $1::uuid`, org.String()); n != 0 {
				t.Errorf("%d rows of %s remain after the erasure", n, tbl)
			}
		}
	})
}

// T-1546b is the head of the log and the end of a previous secret: an event recorded before the webhook exists, and
// not yet numbered, is not owed to it; a reseal removes a previous secret whose expiry has passed.
func TestOrganizationWebhookHeadAndExpiry(t *testing.T) {
	t.Parallel()
	e := newOrgEnv(t)
	d := e.d
	org := dbtest.NewOrganization(t, d)
	d.SeedOrganizationKEK(t, org)
	mustExec(t, d, `SELECT pandokos.organization_outbox_append($1::uuid, 'io.pandokos.organization.limit_exhausted.v1', NULL, 'before', NULL, '', '{}'::jsonb)`, org.String())
	if err := e.putWebhook(org, "https://hooks.example.test/events", sealedBytes(0x11), 1); err != nil {
		t.Fatal(err)
	}
	if err := e.inOrg(e.worker, org, func(c context.Context, _ store.Tx, q *queries.Queries) error {
		_, err := q.SequenceOrganizationEvents(c)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var behind int
	d.SuperQueryRow(t, `SELECT count(*)::int FROM pandokos.organization_outbox_event e JOIN pandokos.organization_event_webhook w USING (organization_id)
		WHERE e.organization_id = $1::uuid AND e.seq > w.cursor_seq`, &behind, org.String())
	if behind != 0 {
		t.Errorf("%d events recorded before the webhook are due to it", behind)
	}

	// A previous secret that has expired goes at the next reseal.
	if err := e.webhook(org, e.admin, func(c context.Context, tx store.Tx) error {
		_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET secret = $1, previous_secret_expires_at = now() + interval '1 hour', updated_at = now()`, sealedBytes(0x22))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `UPDATE pandokos.organization_event_webhook SET previous_secret_expires_at = now() - interval '1 minute' WHERE organization_id = $1::uuid`, org.String())
	if h := e.hook(org); h.previous == nil {
		t.Fatal("the rotation kept no previous secret")
	}
	if err := e.webhook(org, e.worker, func(c context.Context, tx store.Tx) error {
		_, err := tx.Exec(c, `UPDATE pandokos.organization_event_webhook SET secret = $1, secret_key_version = 1, previous_secret = $2, previous_secret_key_version = 1, resealed_at = now()`,
			sealedBytes(0x33), sealedBytes(0x44))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if h := e.hook(org); h.previous != nil || h.previousVersion != nil || h.previousExpires != nil || !bytes.Equal(h.secret, sealedBytes(0x33)) {
		t.Errorf("the reseal after the expiry: %+v, want no previous secret", h)
	}
}

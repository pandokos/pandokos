package queries_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/test/dbtest"
)

// organizationEventStatements is the part of T-230 that sprint 13.3 adds: each of the sixteen statements of
// organization_events.sql is called, in the scope its comment names, and what it returns is compared with what the
// others wrote.
func organizationEventStatements(c context.Context, t *testing.T, d *dbtest.Database, admin *store.DB, called map[string]bool) {
	t.Helper()
	mark := func(name string) { called[name] = true }
	worker := d.Open(t, store.RoleWorker)
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	org := dbtest.NewOrganization(t, d)
	d.SeedOrganizationKEK(t, org)
	first := d.SeedOrganizationTenant(t, org, "events-first")
	secret := make([]byte, 40)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	token := "0192f0f0-7777-7000-8000-000000000001"

	must("the session of the organization (administration)", admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("PutOrganizationEventWebhook")
		created, err := q.PutOrganizationEventWebhook(c, queries.PutOrganizationEventWebhookParams{Url: "https://events.example.test/in", Enabled: true, Secret: secret, SecretKeyVersion: 1})
		if err != nil || !created {
			t.Errorf("PutOrganizationEventWebhook: %v %v, want created", created, err)
		}
		if created, err = q.PutOrganizationEventWebhook(c, queries.PutOrganizationEventWebhookParams{Url: "https://events.example.test/other", Enabled: true, Secret: secret, SecretKeyVersion: 1}); err != nil || created {
			t.Errorf("a second PutOrganizationEventWebhook: %v %v, want an update", created, err)
		}
		// a secret sealed under a version that is not the active one is not written: the rewrap may have retired it
		if _, err := q.PutOrganizationEventWebhook(c, queries.PutOrganizationEventWebhookParams{Url: "https://events.example.test/other", Enabled: true, Secret: secret, SecretKeyVersion: 2}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("PutOrganizationEventWebhook under a version that is not active: %v, want no rows", err)
		}
		mark("GetOrganizationEventWebhook")
		w, err := q.GetOrganizationEventWebhook(c)
		if err != nil || w.OrganizationID != org.String() || w.Url != "https://events.example.test/other" || !w.Enabled || w.CursorSeq != 1 || w.HeadSeq != 1 || w.SkippedEvents != 0 {
			t.Errorf("GetOrganizationEventWebhook: %+v %v", w, err)
		}
		mark("SequenceOrganizationEvents")
		last, err := q.SequenceOrganizationEvents(c)
		if err != nil || last != 1 {
			t.Errorf("SequenceOrganizationEvents: %d %v, want 1 (the tenant that joined)", last, err)
		}
		mark("ListOrganizationEvents")
		events, err := q.ListOrganizationEvents(c, queries.ListOrganizationEventsParams{After: 0, Max: 10})
		if err != nil || len(events) != 1 || events[0].Seq == nil || *events[0].Seq != 1 || events[0].Type != "io.pandokos.organization.tenant_created.v1" || events[0].Subject != first.String() {
			t.Errorf("ListOrganizationEvents: %+v %v", events, err)
		}
		if events, err = q.ListOrganizationEvents(c, queries.ListOrganizationEventsParams{After: 1, Max: 10}); err != nil || len(events) != 0 {
			t.Errorf("ListOrganizationEvents after the last: %+v %v", events, err)
		}
		mark("GetOrganizationSessionKEK")
		k, err := q.GetOrganizationSessionKEK(c, nil)
		if err != nil || k.OrganizationID != org.String() || k.Version != 1 || k.State != "active" || len(k.WrappedKey) == 0 {
			t.Errorf("GetOrganizationSessionKEK: %+v %v", k, err)
		}
		return nil
	}))

	must("the session of the organization (delivery)", worker.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("LeaseOrganizationEventWebhook")
		if n, err := q.LeaseOrganizationEventWebhook(c, queries.LeaseOrganizationEventWebhookParams{Token: token, LeaseSeconds: 60}); err != nil || n != 1 {
			t.Errorf("LeaseOrganizationEventWebhook: %d %v, want 1", n, err)
		}
		if n, err := q.LeaseOrganizationEventWebhook(c, queries.LeaseOrganizationEventWebhookParams{Token: token, LeaseSeconds: 60}); err != nil || n != 0 {
			t.Errorf("a second LeaseOrganizationEventWebhook: %d %v, want 0 (held)", n, err)
		}
		mark("GetOrganizationEventWebhookForDelivery")
		w, err := q.GetOrganizationEventWebhookForDelivery(c, token)
		if err != nil || !bytes.Equal(w.Secret, secret) || w.SecretKeyVersion != 1 || w.CursorSeq != 1 || w.PreviousSecret != nil {
			t.Errorf("GetOrganizationEventWebhookForDelivery: %+v %v", w, err)
		}
		mark("GetOrganizationEventWebhookSecrets")
		if sealed, err := q.GetOrganizationEventWebhookSecrets(c); err != nil || !bytes.Equal(sealed.Secret, secret) || sealed.SecretKeyVersion != 1 || !sealed.SecretCreatedAt.Equal(w.SecretCreatedAt) {
			t.Errorf("GetOrganizationEventWebhookSecrets: %+v %v", sealed, err)
		}
		mark("ResealOrganizationEventWebhook")
		if n, err := q.ResealOrganizationEventWebhook(c, queries.ResealOrganizationEventWebhookParams{Secret: secret, SecretKeyVersion: 1, SecretCreatedAt: w.SecretCreatedAt}); err != nil || n != 1 {
			t.Errorf("ResealOrganizationEventWebhook: %d %v, want 1", n, err)
		}
		if n, err := q.ResealOrganizationEventWebhook(c, queries.ResealOrganizationEventWebhookParams{Secret: secret, SecretKeyVersion: 1, SecretCreatedAt: w.SecretCreatedAt.Add(-time.Hour)}); err != nil || n != 0 {
			t.Errorf("ResealOrganizationEventWebhook of a secret rotated meanwhile: %d %v, want 0", n, err)
		}
		mark("SettleOrganizationEventWebhook")
		status, skipped := int32(200), int64(1)
		now := time.Now()
		if n, err := q.SettleOrganizationEventWebhook(c, queries.SettleOrganizationEventWebhookParams{CursorSeq: 1, NextAttemptAt: now, LastSuccessAt: &now, LastStatus: &status, Skipped: 0, Token: token}); err != nil || n != 1 {
			t.Errorf("SettleOrganizationEventWebhook: %d %v, want 1", n, err)
		}
		if n, err := q.SettleOrganizationEventWebhook(c, queries.SettleOrganizationEventWebhookParams{CursorSeq: 1, NextAttemptAt: now, Skipped: skipped, Token: token}); err != nil || n != 0 {
			t.Errorf("SettleOrganizationEventWebhook without the lease: %d %v, want 0", n, err)
		}
		return nil
	}))

	must("the answer of the administration after the settle", admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		w, err := q.GetOrganizationEventWebhook(c)
		if err != nil || w.CursorSeq != 1 || w.LastStatus == nil || *w.LastStatus != 200 || w.LastSuccessAt == nil || w.Failures != 0 {
			t.Errorf("GetOrganizationEventWebhook after the settle: %+v %v", w, err)
		}
		mark("RotateOrganizationEventWebhookSecret")
		if n, err := q.RotateOrganizationEventWebhookSecret(c, queries.RotateOrganizationEventWebhookSecretParams{Secret: append([]byte{0}, secret...), SecretKeyVersion: 1, PreviousSeconds: 60}); err != nil || n != 1 {
			t.Errorf("RotateOrganizationEventWebhookSecret: %d %v, want 1", n, err)
		}
		if n, err := q.RotateOrganizationEventWebhookSecret(c, queries.RotateOrganizationEventWebhookSecretParams{Secret: append([]byte{0}, secret...), SecretKeyVersion: 2, PreviousSeconds: 60}); err != nil || n != 0 {
			t.Errorf("RotateOrganizationEventWebhookSecret under a version that is not active: %d %v, want 0", n, err)
		}
		if w, err = q.GetOrganizationEventWebhook(c); err != nil || w.PreviousSecretExpiresAt == nil {
			t.Errorf("GetOrganizationEventWebhook after the rotation: %+v %v, want a previous secret with an expiry", w, err)
		}
		return nil
	}))

	d.SeedOrganizationTenant(t, org, "events-second")
	must("the platform scope (delivery)", worker.Platform(c, func(c context.Context, tx store.Tx) error {
		q := queries.New(tx)
		mark("ListOrganizationWebhooksDue")
		due, err := q.ListOrganizationWebhooksDue(c, 10)
		if err != nil || len(due) != 1 || due[0] != org.String() {
			t.Errorf("ListOrganizationWebhooksDue: %v %v, want the organization (an event after the cursor)", due, err)
		}
		mark("RetainOrganizationEvents")
		if n, err := q.RetainOrganizationEvents(c, time.Now().Add(-time.Hour)); err != nil || n != 0 {
			t.Errorf("RetainOrganizationEvents of the last hour: %d %v, want 0", n, err)
		}
		mark("OrganizationKnown")
		if ok, err := q.OrganizationKnown(c, org.String()); err != nil || !ok {
			t.Errorf("OrganizationKnown of an organization: %v %v", ok, err)
		}
		if ok, err := q.OrganizationKnown(c, "0192f0f0-7777-7000-8000-0000000000ff"); err != nil || ok {
			t.Errorf("OrganizationKnown of a tenant's identifier: %v %v", ok, err)
		}
		mark("UpgradeIsComplete")
		_, err = q.UpgradeIsComplete(c)
		return err
	}))

	must("the session of the tenant", admin.WithTenant(c, first, func(c context.Context, tx store.Tx) error {
		mark("GetTenantOrganization")
		o, err := queries.New(tx).GetTenantOrganization(c)
		if err != nil || o.ID != org.String() || o.Name == "" {
			t.Errorf("GetTenantOrganization: %+v %v", o, err)
		}
		return nil
	}))

	must("the session of the organization (the webhook goes)", admin.WithOrganization(c, org, func(c context.Context, tx store.Tx) error {
		mark("DeleteOrganizationEventWebhook")
		if n, err := queries.New(tx).DeleteOrganizationEventWebhook(c); err != nil || n != 1 {
			t.Errorf("DeleteOrganizationEventWebhook: %d %v, want 1", n, err)
		}
		return nil
	}))
}

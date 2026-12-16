package admin

import (
	"bytes"
	"context"
	"net/url"
	"slices"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/outbox"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The event webhook of an organization and the export of its events (sprint 13.3, section 5.9). The signing secret is
// sealed under the organization's key and shown once, by the response that makes it; no statement here reads a sealed
// column.

// webhookPurpose is what the secret of the webhook is sealed for.
const webhookPurpose = "event-webhook"

// webhookOut is the API form of the webhook. The sealed columns are not read by the statement, so nothing here could
// show one.
func webhookOut(r queries.GetOrganizationEventWebhookRow) adminapi.OrganizationEventWebhook {
	w := adminapi.OrganizationEventWebhook{
		URL: r.Url, Enabled: r.Enabled, SecretCreatedAt: r.SecretCreatedAt.UTC(), PreviousSecretExpiresAt: UTCPtr(r.PreviousSecretExpiresAt),
		CursorSeq: int(r.CursorSeq), Failures: int(r.Failures), FailingSince: UTCPtr(r.FailingSince), NextAttemptAt: r.NextAttemptAt.UTC(),
		LastSuccessAt: UTCPtr(r.LastSuccessAt), LastFailureAt: UTCPtr(r.LastFailureAt), LastError: r.LastError,
		SkippedEvents: int(r.SkippedEvents), CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
	if r.LastStatus != nil {
		w.LastStatus = int(*r.LastStatus)
	}
	if r.LastSkippedSeq != nil {
		w.LastSkippedSeq = int(*r.LastSkippedSeq)
	}
	return w
}

// webhookCreatedOut is webhookOut in the form of the response that makes a secret; revealed is the secret, or empty.
func webhookCreatedOut(r queries.GetOrganizationEventWebhookRow, revealed string) adminapi.OrganizationEventWebhookCreated {
	w := webhookOut(r)
	return adminapi.OrganizationEventWebhookCreated{
		URL: w.URL, Enabled: w.Enabled, SecretCreatedAt: w.SecretCreatedAt, PreviousSecretExpiresAt: w.PreviousSecretExpiresAt,
		CursorSeq: w.CursorSeq, Failures: w.Failures, FailingSince: w.FailingSince, NextAttemptAt: w.NextAttemptAt,
		LastSuccessAt: w.LastSuccessAt, LastFailureAt: w.LastFailureAt, LastError: w.LastError, LastStatus: w.LastStatus,
		SkippedEvents: w.SkippedEvents, LastSkippedSeq: w.LastSkippedSeq, CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
		Secret: revealed,
	}
}

// recordWebhook writes the row of a change in the organization's log: the host of the address and the state, never the
// address, which can hold a token, and never a secret.
func recordWebhook(ctx context.Context, tx store.Tx, org organization.ID, action string, r queries.GetOrganizationEventWebhookRow) error {
	return audit.RecordOrganization(ctx, tx, org, organizationEvent(ctx, "organization_event_webhook."+action, "organization_event_webhook", org.String(),
		map[string]any{"url_host": urlHost(r.Url), "enabled": r.Enabled}))
}

// checkWebhookURL is checkDestinationURL, and refuses a name of the local machine that the installation does not list as
// private: an organization's address is never a place of the installation itself.
func (s *server) checkWebhookURL(raw string) error {
	if err := s.checkDestinationURL(raw); err != nil {
		return err
	}
	host := strings.ToLower(urlHostname(raw))
	if (host == "localhost" || strings.HasSuffix(host, ".localhost")) && !slices.ContainsFunc(s.events.privateHosts, func(h string) bool { return strings.EqualFold(h, host) }) {
		return Invalid("url", "must not name the local machine")
	}
	return nil
}

// urlHostname is the host of an address without its port.
func urlHostname(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// sealWebhookSecret seals the new signing secret under the active key version of the organization of the transaction.
func (s *server) sealWebhookSecret(ctx context.Context, tx store.Tx, org organization.ID, key outbox.Key) ([]byte, int32, error) {
	return s.keys.SealOrganizationSecret(ctx, tx, org, webhookPurpose, key.Text())
}

// ensureOrganizationKey refuses until the upgrade is complete (organizations hold no key before) and gives the
// organization its first key when it has none, as the worker does for an organization that was adopted without one: the
// key is made in a platform transaction of its own, before the transaction that seals, because an organization session
// cannot write the key table.
func (s *server) ensureOrganizationKey(ctx context.Context, org organization.ID) error {
	complete, err := s.keys.UpgradeComplete(ctx)
	if err != nil {
		return err
	}
	if !complete {
		return errUpgradePending
	}
	return s.keys.EnsureOrganizationKey(ctx, org)
}

// GetOrganizationEventWebhook reads the webhook of the organization of the caller and the state of its delivery.
func (s *server) GetOrganizationEventWebhook(ctx context.Context, _ adminapi.GetOrganizationEventWebhookInput) (*adminapi.OrganizationEventWebhook, error) {
	var row queries.GetOrganizationEventWebhookRow
	err := s.db.WithOrganization(ctx, PrincipalOf(ctx).OrganizationID, func(ctx context.Context, tx store.Tx) error {
		var err error
		row, err = queries.New(tx).GetOrganizationEventWebhook(ctx)
		return err
	})
	if IsNoRowsErr(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := webhookOut(row)
	return &out, nil
}

// PutOrganizationEventWebhook creates the webhook, and answers with its signing secret once, or changes its address and
// its state; enabling it again clears the failure state.
func (s *server) PutOrganizationEventWebhook(ctx context.Context, in adminapi.PutOrganizationEventWebhookInput) (*adminapi.OrganizationEventWebhookCreated, error) {
	if err := s.checkWebhookURL(in.Body.URL); err != nil {
		return nil, err
	}
	org := PrincipalOf(ctx).OrganizationID
	if err := s.ensureOrganizationKey(ctx, org); err != nil {
		return nil, err
	}
	key, err := outbox.NewKey()
	if err != nil {
		return nil, err
	}
	var out adminapi.OrganizationEventWebhookCreated
	err = s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		// The write holds only if the version that sealed the secret is still the active one: a rewrap that retired it
		// meanwhile would leave the secret sealed under a key that is gone. Once more, then give up.
		var created bool
		for attempt := 0; ; attempt++ {
			sealed, version, err := s.sealWebhookSecret(ctx, tx, org, key)
			if err != nil {
				return err
			}
			created, err = q.PutOrganizationEventWebhook(ctx, queries.PutOrganizationEventWebhookParams{
				Url: in.Body.URL, Enabled: in.Body.Enabled, Secret: sealed, SecretKeyVersion: version,
			})
			if err == nil {
				break
			}
			if !IsNoRowsErr(err) || attempt > 0 {
				return err
			}
		}
		row, err := q.GetOrganizationEventWebhook(ctx)
		if err != nil {
			return err
		}
		revealed := ""
		if created {
			revealed = revealOnce(key.Text())
		}
		out = webhookCreatedOut(row, revealed)
		return recordWebhook(ctx, tx, org, "put", row)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteOrganizationEventWebhook removes the webhook; the events stay in the log and in the export.
func (s *server) DeleteOrganizationEventWebhook(ctx context.Context, _ adminapi.DeleteOrganizationEventWebhookInput) (*adminapi.OrganizationEventWebhook, error) {
	org := PrincipalOf(ctx).OrganizationID
	var out adminapi.OrganizationEventWebhook
	err := s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		row, err := q.GetOrganizationEventWebhook(ctx)
		if IsNoRowsErr(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if n, err := q.DeleteOrganizationEventWebhook(ctx); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		out = webhookOut(row)
		return recordWebhook(ctx, tx, org, "delete", row)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RotateOrganizationEventWebhookSecret replaces the signing secret. The replaced one keeps signing for
// previous_valid_for_seconds (24 hours by default, none for 0), so that a receiver can switch.
func (s *server) RotateOrganizationEventWebhookSecret(ctx context.Context, in adminapi.RotateOrganizationEventWebhookSecretInput) (*adminapi.OrganizationEventWebhookCreated, error) {
	seconds := defaultPreviousSecretSeconds
	if in.Body.PreviousValidForSeconds.Set {
		seconds = in.Body.PreviousValidForSeconds.Value
	}
	org := PrincipalOf(ctx).OrganizationID
	err := s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error { // before a key is made for it
		_, err := queries.New(tx).GetOrganizationEventWebhook(ctx)
		if IsNoRowsErr(err) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.ensureOrganizationKey(ctx, org); err != nil {
		return nil, err
	}
	key, err := outbox.NewKey()
	if err != nil {
		return nil, err
	}
	var out adminapi.OrganizationEventWebhookCreated
	err = s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		// 0 rows: the webhook was deleted meanwhile, or the version that sealed the secret is not the active one any
		// more (see PutOrganizationEventWebhook): once more, then give up.
		for attempt := 0; ; attempt++ {
			sealed, version, err := s.sealWebhookSecret(ctx, tx, org, key)
			if err != nil {
				return err
			}
			n, err := q.RotateOrganizationEventWebhookSecret(ctx, queries.RotateOrganizationEventWebhookSecretParams{
				Secret: sealed, SecretKeyVersion: version, PreviousSeconds: int32(seconds), //nolint:gosec // at most 604800 by the API document
			})
			if err != nil {
				return err
			}
			if n > 0 {
				break
			}
			if attempt > 0 {
				return ErrNotFound
			}
		}
		row, err := q.GetOrganizationEventWebhook(ctx)
		if err != nil {
			return err
		}
		out = webhookCreatedOut(row, revealOnce(key.Text()))
		return recordWebhook(ctx, tx, org, "rotate", row)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ExportOrganizationEvents streams the events of the organization of the caller with a sequence number above after,
// oldest first, one CloudEvents document per line, the events that the webhook skipped included. The events recorded
// so far are numbered first, so that a consumer that keeps the sequence of the last line misses none.
func (s *server) ExportOrganizationEvents(ctx context.Context, in adminapi.ExportOrganizationEventsInput) (*adminapi.Stream, error) {
	limit, err := eventExportLimit(in.Limit)
	if err != nil {
		return nil, err
	}
	if in.After < 0 {
		return nil, Invalid("after", "must be at least 0")
	}
	org := PrincipalOf(ctx).OrganizationID
	err = s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		if _, err := queries.New(tx).SequenceOrganizationEvents(ctx); err != nil {
			return err
		}
		return audit.RecordOrganization(ctx, tx, org, organizationEvent(ctx, "organization_event.export", "organization_event", org.String(),
			map[string]any{"after": in.After, "limit": limit}))
	})
	if err != nil {
		return nil, err
	}
	after, remaining := int64(in.After), limit
	page := func(ctx context.Context, buf *bytes.Buffer, _ bool) (bool, error) {
		size := min(ExportPage, remaining)
		var rows []queries.ListOrganizationEventsRow
		err := s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
			var err error
			rows, err = queries.New(tx).ListOrganizationEvents(ctx, queries.ListOrganizationEventsParams{After: after, Max: pageSize(size)})
			return err
		})
		if err != nil {
			return false, err
		}
		for _, r := range rows {
			buf.Write(outbox.Render(organizationEventOf(r), s.organizationEnvelope(org, r)))
			buf.WriteByte('\n')
		}
		if len(rows) > 0 {
			after = *rows[len(rows)-1].Seq
		}
		remaining -= len(rows)
		return len(rows) == size && remaining > 0, nil
	}
	name := "organization-events-" + FileStamp(s.now()) + ".ndjson"
	return s.Stream(exportEvent, "application/x-ndjson", name, RequestID(ctx), page), nil
}

// organizationEventOf is a row of the log as the renderer takes it.
func organizationEventOf(r queries.ListOrganizationEventsRow) outbox.Event {
	return outbox.OrganizationEvent(r)
}

// organizationEnvelope is the envelope of an event of an organization, the one the delivery renders too.
func (s *server) organizationEnvelope(org organization.ID, r queries.ListOrganizationEventsRow) outbox.Envelope {
	return outbox.OrganizationEnvelope(s.events.source, org, r)
}

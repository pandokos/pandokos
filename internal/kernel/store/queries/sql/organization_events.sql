-- The event log of an organization and its one webhook (sprint 13.3, ADR 0094). Statements marked (W) belong to the
-- delivery and the janitor, (A) to the administration; the scope each runs in is in its header. No statement here
-- writes organization_outbox_event or organization_outbox_stream: the database writes events, and the one function
-- that numbers them is organization_outbox_sequence.

-- (A, W) in the session of an organization: numbers the committed events and returns the last number. The delivery
-- and the export call it before they read, so that "seq > n" never misses an event.
-- name: SequenceOrganizationEvents :one
SELECT pandokos.organization_outbox_sequence()::bigint AS last_seq;

-- (A, W) after SequenceOrganizationEvents, never before; the session of an organization
-- name: ListOrganizationEvents :many
SELECT e.seq, e.id, e.type, e.subject, e.tenant_id, e.occurred_at, e.recorded_at, e.data
  FROM pandokos.organization_outbox_event e
 WHERE e.seq > sqlc.arg(after)::bigint
 ORDER BY e.seq
 LIMIT sqlc.arg(max)::integer;

-- (A) the session of an organization; no sealed column
-- name: GetOrganizationEventWebhook :one
SELECT w.organization_id, w.url, w.enabled, w.secret_created_at, w.previous_secret_expires_at, w.created_at, w.updated_at,
       w.cursor_seq, w.failures, w.failing_since, w.next_attempt_at, w.last_success_at, w.last_failure_at, w.last_error,
       w.last_status, w.skipped_events, w.last_skipped_seq,
       COALESCE((SELECT s.last_seq FROM pandokos.organization_outbox_stream s WHERE s.organization_id = w.organization_id), 0)::bigint AS head_seq
  FROM pandokos.organization_event_webhook w;

-- (W) the first statement of a round, after the lease: it reads the sealed secrets; the session of an organization
-- name: GetOrganizationEventWebhookForDelivery :one
SELECT w.url, w.enabled, w.secret, w.secret_key_version, w.previous_secret, w.previous_secret_key_version,
       w.previous_secret_expires_at, w.secret_created_at, w.cursor_seq, w.failures, w.next_attempt_at, w.last_error, w.last_status
  FROM pandokos.organization_event_webhook w
 WHERE w.lease_token = sqlc.arg(token)::uuid;

-- (W) the sealed secrets of the webhook of the organization of the session, for the reseal after a rotation of its key;
-- no lease: a disabled webhook is resealed too
-- name: GetOrganizationEventWebhookSecrets :one
SELECT w.secret, w.secret_key_version, w.previous_secret, w.previous_secret_key_version, w.previous_secret_expires_at,
       w.secret_created_at
  FROM pandokos.organization_event_webhook w;

-- (A) creates the webhook with the secret the caller sealed, or changes its address and its state; enabling it again
-- clears the failure state. created tells which: the secret is shown once, on creation only. No row: the version
-- that sealed the secret is not the active one any more (a rewrap may have retired it); the caller seals again.
-- name: PutOrganizationEventWebhook :one
INSERT INTO pandokos.organization_event_webhook AS w (organization_id, url, enabled, secret, secret_key_version)
SELECT pandokos.current_organization_id(), sqlc.arg(url)::text, sqlc.arg(enabled)::boolean, sqlc.arg(secret)::bytea,
       sqlc.arg(secret_key_version)::integer
 WHERE EXISTS (SELECT 1 FROM pandokos.organization_session_kek(NULL) k WHERE k.version = sqlc.arg(secret_key_version)::integer)
ON CONFLICT (organization_id) DO UPDATE
   SET url = EXCLUDED.url, enabled = EXCLUDED.enabled, updated_at = clock_timestamp(),
       failures = CASE WHEN EXCLUDED.enabled AND NOT w.enabled THEN 0 ELSE w.failures END,
       failing_since = CASE WHEN EXCLUDED.enabled AND NOT w.enabled THEN NULL ELSE w.failing_since END,
       next_attempt_at = CASE WHEN EXCLUDED.enabled AND NOT w.enabled THEN now() ELSE w.next_attempt_at END
RETURNING (w.created_at = w.updated_at)::boolean AS created;

-- (A) the trigger keeps the replaced secret when an expiry is given. 0 rows: no webhook, or the version that sealed the
-- secret is not the active one any more; the caller tells them apart.
-- name: RotateOrganizationEventWebhookSecret :execrows
UPDATE pandokos.organization_event_webhook
   SET secret = sqlc.arg(secret)::bytea, secret_key_version = sqlc.arg(secret_key_version)::integer, updated_at = now(),
       previous_secret_expires_at = CASE WHEN sqlc.arg(previous_seconds)::integer > 0
                                         THEN now() + make_interval(secs => sqlc.arg(previous_seconds)::integer) END
 WHERE organization_id = pandokos.current_organization_id()
   AND EXISTS (SELECT 1 FROM pandokos.organization_session_kek(NULL) k WHERE k.version = sqlc.arg(secret_key_version)::integer);

-- (A)
-- name: DeleteOrganizationEventWebhook :execrows
DELETE FROM pandokos.organization_event_webhook WHERE organization_id = pandokos.current_organization_id();

-- (W) 0 rows: nothing is due, or another worker holds the lease
-- name: LeaseOrganizationEventWebhook :execrows
UPDATE pandokos.organization_event_webhook
   SET lease_token = sqlc.arg(token)::uuid, lease_until = now() + make_interval(secs => sqlc.arg(lease_seconds)::integer)
 WHERE organization_id = pandokos.current_organization_id() AND enabled AND next_attempt_at <= now()
   AND (lease_until IS NULL OR lease_until < now());

-- (W) 0 rows: the lease is not ours any more. skipped is the number of events the cursor moved over without delivering
-- them, and skipped_seq the last of them.
-- name: SettleOrganizationEventWebhook :execrows
UPDATE pandokos.organization_event_webhook
   SET cursor_seq = GREATEST(cursor_seq, sqlc.arg(cursor_seq)::bigint),
       failures = sqlc.arg(failures)::integer,
       failing_since = CASE WHEN sqlc.arg(failures)::integer = 0 THEN NULL ELSE COALESCE(failing_since, now()) END,
       next_attempt_at = sqlc.arg(next_attempt_at)::timestamptz,
       last_success_at = COALESCE(sqlc.narg(last_success_at)::timestamptz, last_success_at),
       last_failure_at = COALESCE(sqlc.narg(last_failure_at)::timestamptz, last_failure_at),
       last_error = sqlc.arg(last_error)::text,
       last_status = sqlc.narg(last_status)::integer,
       skipped_events = skipped_events + sqlc.arg(skipped)::bigint,
       last_skipped_seq = COALESCE(sqlc.narg(skipped_seq)::bigint, last_skipped_seq),
       lease_token = NULL, lease_until = NULL
 WHERE organization_id = pandokos.current_organization_id() AND lease_token = sqlc.arg(token)::uuid;

-- (W) the sealed secrets under another key version; 0 rows: the secret was rotated meanwhile, the next pass looks again
-- name: ResealOrganizationEventWebhook :execrows
UPDATE pandokos.organization_event_webhook
   SET secret = sqlc.arg(secret)::bytea, secret_key_version = sqlc.arg(secret_key_version)::integer,
       previous_secret = sqlc.narg(previous_secret)::bytea, previous_secret_key_version = sqlc.narg(previous_secret_key_version)::integer,
       resealed_at = now()
 WHERE organization_id = pandokos.current_organization_id() AND secret_created_at = sqlc.arg(secret_created_at)::timestamptz;

-- (W, platform scope) identifiers only
-- name: ListOrganizationWebhooksDue :many
SELECT d::uuid AS organization_id FROM pandokos.organization_webhooks_due(sqlc.arg(max)::integer) d;

-- (A, W) the session of an organization: one version of its key, or the active one
-- name: GetOrganizationSessionKEK :one
SELECT r.organization_id::uuid AS organization_id, r.version::integer AS version, r.state::text AS state,
       r.kek_version::text AS kek_version, r.wrapped_key::bytea AS wrapped_key
  FROM pandokos.organization_session_kek(sqlc.narg(version)::integer) r;

-- (W, platform scope) removes the events recorded before the given time
-- name: RetainOrganizationEvents :one
SELECT pandokos.organization_outbox_retention(sqlc.arg(before)::timestamptz)::bigint AS removed;

-- the organization of the tenant of the session, as the tenant may know it: no row without an organization
-- name: GetTenantOrganization :one
SELECT r.id::uuid AS id, r.name::text AS name, r.display_name::text AS display_name, r.billing_currency::text AS billing_currency
  FROM pandokos.tenant_organization() r;

-- (W) whether an identifier is the one of an organization
-- name: OrganizationKnown :one
SELECT pandokos.organization_known(sqlc.arg(id)::uuid)::boolean AS known;

-- whether the operator declared the upgrade to the version of this binary complete
-- name: UpgradeIsComplete :one
SELECT pandokos.upgrade_is_complete()::boolean AS complete;

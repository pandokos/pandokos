-- Recovery after the loss of a key-encryption key (docs/operations/vault.md). Run as a
-- superuser, in the Pandokos database, with the lost version:
--   psql -v kek_version=local-0123456789abcdef -f recover-lost-kek.sql
-- It stops at the first error, changes nothing then, and psql exits with a status that is not zero.
-- Credentials sealed under data keys of that version can never be opened again: they are
-- revoked, the data keys and the version are removed, and tenants register credentials again.
-- Since v0.5 an organization key sits between the version and the data keys: an organization key
-- wrapped by the lost version is lost, and so is every data key it wraps (a data key in the organization
-- form is judged by the organization key it names, not by its own label). The script retires the
-- organization key version (the row stays, with no key; the worker makes a new version for the
-- organization), and treats those data keys like the data keys of the lost version. A data key that
-- carries the lost label while its organization key was already wrapped again by another version stays,
-- and takes that version's label.
-- An organization key that the organization's own transit key wraps (vault.kek.transit.organization_keys; the first
-- byte of the wrapped key is 0x05) does not depend on the lost version, whose name it carries as a label only. The
-- script keeps it, with the data keys and the secrets under it, and prints how many it kept. The version then stays as
-- retired, and the worker gives those rows the label of the new version. Only when the transit keys of the
-- organizations are lost too, as when the key service is lost with no snapshot, add
--   -v organization_keys_lost=yes
-- and every organization key that carries the version is treated as lost, whatever wraps it. This cannot be undone. When
-- only some of those keys are lost, run the script without it, start Pandokos and wait for a pass of the worker: what
-- can be opened takes the label of the new version. A run with it for the lost version then concerns the others only.
-- The signing secret of an event destination is sealed under the same data keys. A destination
-- whose current secret was sealed under a data key of that version is disabled (its URL, its types
-- and its cursor stay, so the events the log still holds are delivered when it is enabled again),
-- and a previous secret sealed under one is dropped; the owner of the destination runs
-- `pandokos event-destination rotate-secret`, gives the receiver the new secret and enables it.
-- The signing secret of an organization's webhook is sealed under the organization key itself: it is lost
-- with that key. The webhook is disabled (its URL and its cursor stay) and a previous secret is dropped; an
-- administrator of the organization runs `pandokos organization webhook rotate-secret`, gives the receiver the
-- new secret (sealed under the new organization key version) and enables the webhook again.
-- The client secret of an organization's sign-in provider is sealed under the organization key too. The provider
-- is disabled (its issuer, its client ID and its rules stay); an administrator of the organization registers it
-- again with the client secret (`pandokos organization signin-provider set`), which is then sealed under the new
-- organization key version, and its people sign in through it again.
-- What the connections of the credential broker hold is sealed under the tenant's data keys. The script removes the
-- stored credentials, the tokens, the started consents and the queued revocations sealed under a lost one; the
-- connections stay, with their settings, access lists and records of calls, and read no_credential or
-- consent_required. The tenant writes each credential again (`pandokos connection set-credential`) or a person
-- consents again (`pandokos connection consent`). The tokens have to go: a stored token that nothing can open and that
-- is not due would keep the calls failing after the credential was written again. A consent whose revocation was still
-- queued is ended at its provider by hand.
-- The client secret of an organization's OAuth application (organization_secret, the secrets that modules own for an
-- organization) is sealed under the organization key and is lost with it. The application is disabled (its addresses,
-- client ID and scopes stay); an administrator of the organization sets it again with the client secret
-- (`pandokos organization oauth-application set`), which is then sealed under the new organization key version. The
-- row of organization_secret stays until then: the application hangs on it. An application that was already disabled
-- needs its secret too before it is enabled.
-- The vault of pseudonymization is sealed under the tenant's data keys too, and nobody can enter its values again.
-- The script removes the entries sealed under a lost one, with the similar words that point at them and what holds
-- them in the declarations of people: a declared name that loses a word stops being a name and its other words stay
-- with the person. For a tenant whose fingerprints of erased names were made with a lost key it also deletes the
-- scopes that were erased whole, with their counters, because such a name can never be matched again: if it is used
-- again its numbers start from 1.
-- A policy of pseudonymization whose content was sealed under a lost data key is not deleted, which would leave its
-- accounts unprotected without a word: its content is removed and it is marked as lost, with its counts and its
-- bindings. Calls under it are refused until it is written again, which needs the permission to weaken.
-- The headers of a tenant's text export are sealed under its data key. Where that key is lost they are removed and
-- the export is turned off: the collector must not be sent text without them. The address stays; the tenant writes
-- the headers again and turns the export on. The destination that an organization gives its tenants has its headers
-- under the organization key: where that key is lost the destination and its record are removed, with or without
-- headers, and an administrator of the organization sets it again. Its tenants export nothing until then.
-- It ends by printing the number of credentials revoked, of destinations disabled, of previous
-- secrets dropped, of connection credentials, connection tokens, started consents and queued revocations removed, of
-- OAuth applications disabled, of organization webhooks disabled, of their previous secrets dropped, of organization
-- sign-in providers disabled, of organization key versions destroyed and kept, of data keys relabelled, of entries of
-- pseudonymization removed, of policies of pseudonymization that lost their content and of erased scopes of pseudonymization deleted, of text exports turned
-- off and of export destinations of organizations removed. Run for a version
-- that does not exist, or run again, it changes nothing. It needs the schema of its release: run `pandokos migrate`
-- first on an older backup.
-- After it, no version may be active, and the next start of `serve` activates the new key.
\set ON_ERROR_STOP on
\if :{?organization_keys_lost}
\else
  \set organization_keys_lost no
\endif
BEGIN;
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.lost_kek_report (what text PRIMARY KEY, n bigint NOT NULL);
DELETE FROM pg_temp.lost_kek_report;
-- The organization keys that cannot be opened any more: the lost version wraps them, or carries their label while the
-- organization's own transit key, which wraps them (first byte 0x05), is lost too.
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.lost_organization_key (organization_id uuid NOT NULL, version integer NOT NULL, PRIMARY KEY (organization_id, version));
DELETE FROM pg_temp.lost_organization_key;
INSERT INTO pg_temp.lost_organization_key
SELECT k.organization_id, k.version FROM pandokos.organization_kek k
 WHERE k.kek_version = :'kek_version'
   AND (:'organization_keys_lost'::boolean OR substring(k.wrapped_key FROM 1 FOR 1) <> '\x05'::bytea);
INSERT INTO pg_temp.lost_kek_report
SELECT 'organization keys kept, under a transit key of their own', count(*) FROM pandokos.organization_kek k
 WHERE k.kek_version = :'kek_version'
   AND NOT EXISTS (SELECT 1 FROM pg_temp.lost_organization_key o WHERE o.organization_id = k.organization_id AND o.version = k.version);
-- The data keys that cannot be opened any more. A data key in the installation form is lost when the lost
-- version wraps it. A data key in the organization form (its first bytes name an organization key version) is
-- lost when the organization key it names is lost, or has no key any more; its own label
-- only records the installation version that wrapped that organization key at the last move, and the re-wrap
-- pass changes the key and the label in separate transactions, so the label alone proves nothing.
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.lost_data_key (tenant_id uuid NOT NULL, version integer NOT NULL, PRIMARY KEY (tenant_id, version));
DELETE FROM pg_temp.lost_data_key;
INSERT INTO pg_temp.lost_data_key
SELECT d.tenant_id, d.version FROM pandokos.tenant_data_key d
  LEFT JOIN LATERAL (SELECT k.kek_version, x.version IS NOT NULL AS lost FROM pandokos.organization_tenant l
                       JOIN pandokos.organization_kek k ON k.organization_id = l.organization_id
                       LEFT JOIN pg_temp.lost_organization_key x ON x.organization_id = k.organization_id AND x.version = k.version
                      WHERE l.tenant_id = d.tenant_id AND k.version = pandokos.data_key_organization_version(d.wrapped_key)) o ON true
 WHERE CASE WHEN pandokos.data_key_organization_version(d.wrapped_key) IS NULL THEN d.kek_version = :'kek_version'
            ELSE coalesce(o.lost, false) OR (d.kek_version = :'kek_version' AND o.kek_version IS NULL)
       END;
WITH revoked AS (
    UPDATE pandokos.provider_credential c
       SET state = 'revoked', state_changed_by = 'platform', state_reason = 'key-encryption key lost'
     WHERE c.state <> 'revoked'
       AND EXISTS (SELECT 1 FROM pg_temp.lost_data_key d
                    WHERE d.tenant_id = c.tenant_id AND d.version = c.key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'credentials revoked', count(*) FROM revoked;
-- Destinations whose current secret was sealed under a data key of the lost version: disabled.
WITH disabled AS (
    UPDATE pandokos.event_destination e SET enabled = false
     WHERE e.enabled
       AND EXISTS (SELECT 1 FROM pg_temp.lost_data_key d
                    WHERE d.tenant_id = e.tenant_id AND d.version = e.secret_key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'destinations disabled', count(*) FROM disabled;
-- A previous secret sealed under such a data key: dropped (the trigger of the table clears the
-- secret when its expiry is null).
WITH dropped AS (
    UPDATE pandokos.event_destination e SET previous_secret_expires_at = NULL
     WHERE e.previous_secret_key_version IS NOT NULL
       AND EXISTS (SELECT 1 FROM pg_temp.lost_data_key d
                    WHERE d.tenant_id = e.tenant_id AND d.version = e.previous_secret_key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'previous secrets dropped', count(*) FROM dropped;
-- The connections of the credential broker: what is sealed under such a data key is removed, one row for each
-- connection in the first three; a grant that holds no token (a failure only) stays.
WITH removed AS (
    DELETE FROM pandokos.connection_credential c
     WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key d WHERE d.tenant_id = c.tenant_id AND d.version = c.key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'connection credentials removed', count(*) FROM removed;
WITH removed AS (
    DELETE FROM pandokos.connection_grant g
     WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key d WHERE d.tenant_id = g.tenant_id AND d.version = g.key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'connection tokens removed', count(*) FROM removed;
WITH removed AS (
    DELETE FROM pandokos.connection_consent s
     WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key d WHERE d.tenant_id = s.tenant_id AND d.version = s.key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'started consents removed', count(*) FROM removed;
WITH removed AS (
    DELETE FROM pandokos.connection_revocation r
     WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key d WHERE d.tenant_id = r.tenant_id AND d.version = r.key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'queued revocations removed', count(*) FROM removed;
-- The vault of pseudonymization. First the entries that cannot be opened and the words taken for one of them, then
-- what names them, then the entries; all before the data keys go.
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.lost_entry (tenant_id uuid NOT NULL, id uuid NOT NULL, PRIMARY KEY (tenant_id, id));
DELETE FROM pg_temp.lost_entry;
INSERT INTO pg_temp.lost_entry
SELECT e.tenant_id, e.id FROM pandokos.pseudonymization_entry e
 WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key d WHERE d.tenant_id = e.tenant_id AND d.version = e.key_version);
INSERT INTO pg_temp.lost_entry
SELECT e.tenant_id, e.id FROM pandokos.pseudonymization_entry e
  JOIN pg_temp.lost_entry l ON l.tenant_id = e.tenant_id AND l.id = e.alias_of
    ON CONFLICT DO NOTHING;
-- The declared names that lose a word, read before any row of them goes.
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.broken_name (tenant_id uuid NOT NULL, person_id uuid NOT NULL, form smallint NOT NULL);
DELETE FROM pg_temp.broken_name;
INSERT INTO pg_temp.broken_name
SELECT DISTINCT p.tenant_id, p.person_id, p.form FROM pandokos.pseudonymization_person_entry p
  JOIN pg_temp.lost_entry l ON l.tenant_id = p.tenant_id AND l.id = p.entry_id
 WHERE p.form > 0;
DELETE FROM pandokos.pseudonymization_person_entry p
 USING pg_temp.lost_entry l WHERE l.tenant_id = p.tenant_id AND l.id = p.entry_id;
-- Their other words become values of their person, at the next free positions: each word once, and not a word that
-- the person already holds as a value. What is then left of those names goes.
WITH words AS (
    SELECT DISTINCT ON (p.tenant_id, p.person_id, p.entry_id) p.tenant_id, p.person_id, p.form, p.position
      FROM pandokos.pseudonymization_person_entry p
      JOIN pg_temp.broken_name b ON b.tenant_id = p.tenant_id AND b.person_id = p.person_id AND b.form = p.form
     WHERE NOT EXISTS (SELECT 1 FROM pandokos.pseudonymization_person_entry v
                        WHERE v.tenant_id = p.tenant_id AND v.person_id = p.person_id AND v.form = 0 AND v.entry_id = p.entry_id)
     ORDER BY p.tenant_id, p.person_id, p.entry_id, p.form, p.position),
stays AS (
    SELECT w.tenant_id, w.person_id, w.form, w.position,
           coalesce((SELECT max(f.position) FROM pandokos.pseudonymization_person_entry f
                      WHERE f.tenant_id = w.tenant_id AND f.person_id = w.person_id AND f.form = 0), -1)
         + row_number() OVER (PARTITION BY w.tenant_id, w.person_id ORDER BY w.form, w.position) AS next
      FROM words w)
UPDATE pandokos.pseudonymization_person_entry p SET form = 0, position = s.next
  FROM stays s
 WHERE p.tenant_id = s.tenant_id AND p.person_id = s.person_id AND p.form = s.form AND p.position = s.position;
DELETE FROM pandokos.pseudonymization_person_entry p
 USING pg_temp.broken_name b WHERE b.tenant_id = p.tenant_id AND b.person_id = p.person_id AND b.form = p.form;
UPDATE pandokos.pseudonymization_scope s SET entries = s.entries - n.entries, version = s.version + 1
  FROM (SELECT e.tenant_id, e.scope_id, count(*)::integer AS entries FROM pandokos.pseudonymization_entry e
          JOIN pg_temp.lost_entry l ON l.tenant_id = e.tenant_id AND l.id = e.id
         GROUP BY e.tenant_id, e.scope_id) n
 WHERE s.tenant_id = n.tenant_id AND s.id = n.scope_id;
WITH removed AS (
    DELETE FROM pandokos.pseudonymization_entry e
     USING pg_temp.lost_entry l WHERE l.tenant_id = e.tenant_id AND l.id = e.id
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'pseudonymization entries removed', count(*) FROM removed;
-- The erased scopes, which have only a fingerprint of their name, of the tenants whose fingerprints were made with a
-- lost key.
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.lost_scope (tenant_id uuid NOT NULL, id uuid NOT NULL, PRIMARY KEY (tenant_id, id));
DELETE FROM pg_temp.lost_scope;
INSERT INTO pg_temp.lost_scope
SELECT s.tenant_id, s.id FROM pandokos.pseudonymization_scope s
  JOIN pandokos.pseudonymization_settings t ON t.tenant_id = s.tenant_id
 WHERE s.name IS NULL
   AND EXISTS (SELECT 1 FROM pg_temp.lost_data_key d WHERE d.tenant_id = t.tenant_id AND d.version = t.name_key_version);
DELETE FROM pandokos.pseudonymization_counter c
 USING pg_temp.lost_scope l WHERE l.tenant_id = c.tenant_id AND l.id = c.scope_id;
UPDATE pandokos.pseudonymization_settings t
   SET scopes = t.scopes - (SELECT count(*)::integer FROM pg_temp.lost_scope l WHERE l.tenant_id = t.tenant_id),
       name_key_version = NULL, updated_at = now()
 WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key d WHERE d.tenant_id = t.tenant_id AND d.version = t.name_key_version);
WITH removed AS (
    DELETE FROM pandokos.pseudonymization_scope s
     USING pg_temp.lost_scope l WHERE l.tenant_id = s.tenant_id AND l.id = s.id
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'erased scopes of pseudonymization deleted', count(*) FROM removed;
-- The policies of pseudonymization whose content was sealed under such a data key: marked, not deleted.
WITH marked AS (
    UPDATE pandokos.pseudonymization_policy p
       SET sealed = NULL, key_version = NULL, content_lost = true, version = p.version + 1, updated_at = now()
     WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key d WHERE d.tenant_id = p.tenant_id AND d.version = p.key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'pseudonymization policies without their content', count(*) FROM marked;
-- The text exports whose headers were sealed under such a data key: the headers go and the export is off.
WITH off AS (
    UPDATE pandokos.pseudonymization_settings s
       SET export_enabled = false, export_headers = NULL, export_headers_key_version = NULL, updated_at = now()
     WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key d
                    WHERE d.tenant_id = s.tenant_id AND d.version = s.export_headers_key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'pseudonymization exports turned off', count(*) FROM off;
-- The data keys in the organization form that carry the lost label but whose organization key is wrapped by
-- another version stay openable: they take the label of that version (the version row cannot be deleted while a
-- row names it). The guards of the table check a wrap in flight, not a label that moves to where the key already is.
SET LOCAL session_replication_role = replica;
WITH relabelled AS (
    UPDATE pandokos.tenant_data_key d SET kek_version = k.kek_version
      FROM pandokos.organization_tenant l, pandokos.organization_kek k
     WHERE d.kek_version = :'kek_version' AND l.tenant_id = d.tenant_id AND k.organization_id = l.organization_id
       AND k.version = pandokos.data_key_organization_version(d.wrapped_key)
       AND k.kek_version IS NOT NULL AND k.kek_version <> :'kek_version'
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'data keys relabelled', count(*) FROM relabelled;
SET LOCAL session_replication_role = origin;
DELETE FROM pandokos.tenant_data_key d WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key l WHERE l.tenant_id = d.tenant_id AND l.version = d.version);
-- The webhook of an organization whose secret is sealed under a lost organization key:
-- disabled; a previous secret sealed under such a key: dropped (the guard of the table clears it when its expiry
-- is null). This comes before the organization keys are retired, which is what makes them unreadable.
WITH disabled AS (
    UPDATE pandokos.organization_event_webhook w SET enabled = false
     WHERE w.enabled
       AND EXISTS (SELECT 1 FROM pg_temp.lost_organization_key k
                    WHERE k.organization_id = w.organization_id AND k.version = w.secret_key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'organization webhooks disabled', count(*) FROM disabled;
WITH dropped AS (
    UPDATE pandokos.organization_event_webhook w SET previous_secret_expires_at = NULL
     WHERE w.previous_secret_key_version IS NOT NULL
       AND EXISTS (SELECT 1 FROM pg_temp.lost_organization_key k
                    WHERE k.organization_id = w.organization_id AND k.version = w.previous_secret_key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'organization webhook previous secrets dropped', count(*) FROM dropped;
-- The sign-in provider of an organization whose client secret is sealed under a lost organization key:
-- disabled, so that no sign-in is started that could not be completed. Before the keys are retired.
WITH disabled AS (
    UPDATE pandokos.organization_signin_provider p SET enabled = false
     WHERE p.enabled
       AND EXISTS (SELECT 1 FROM pg_temp.lost_organization_key k
                    WHERE k.organization_id = p.organization_id AND k.version = p.client_secret_key_version)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'organization sign-in providers disabled', count(*) FROM disabled;
-- The OAuth applications of an organization whose client secret is sealed under a lost organization key:
-- disabled, so that no consent is started that could not be completed. Before the keys are retired.
WITH disabled AS (
    UPDATE pandokos.organization_oauth_application a SET enabled = false
     WHERE a.enabled
       AND EXISTS (SELECT 1 FROM pandokos.organization_secret s
                     JOIN pg_temp.lost_organization_key k ON k.organization_id = s.organization_id AND k.version = s.key_version
                    WHERE s.organization_id = a.organization_id AND s.id = a.id)
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'OAuth applications disabled', count(*) FROM disabled;
-- The export destinations of organizations whose record is sealed under a lost organization key:
-- the record is removed, and the destination with it. Before the keys are retired.
WITH removed AS (
    DELETE FROM pandokos.organization_secret s
     USING pg_temp.lost_organization_key k, pandokos.pseudonymization_organization_export e
     WHERE e.organization_id = s.organization_id AND e.id = s.id
       AND k.organization_id = s.organization_id AND k.version = s.key_version
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'pseudonymization export destinations of organizations removed', count(*) FROM removed;
-- The organization keys that are lost: retired (the guard of the table removes the wrapped key
-- and the label); the version is not deleted, the audit and the usage counts keep naming it.
WITH retired AS (
    UPDATE pandokos.organization_kek k SET state = 'retired'
      FROM pg_temp.lost_organization_key x WHERE x.organization_id = k.organization_id AND x.version = k.version
 RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'organization keys destroyed', count(*) FROM retired;
-- The version goes, unless a kept row carries its label: then it stays as retired, which no start asks the key for.
DELETE FROM pandokos.kek_version v WHERE v.id = :'kek_version'
   AND NOT EXISTS (SELECT 1 FROM pandokos.organization_kek k WHERE k.kek_version = v.id)
   AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_data_key d WHERE d.kek_version = v.id);
UPDATE pandokos.kek_version SET state = 'retired', retired_at = now() WHERE id = :'kek_version' AND state <> 'retired';
COMMIT;
SELECT what, n FROM pg_temp.lost_kek_report ORDER BY what;

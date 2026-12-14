-- Recovery after the loss of a key-encryption key (docs/operations/vault.md). Run as a
-- superuser, in the Pandokos database, with the lost version:
--   psql -v kek_version=local-0123456789abcdef -f recover-lost-kek.sql
-- Credentials sealed under data keys of that version can never be opened again: they are
-- revoked, the data keys and the version are removed, and tenants register credentials again.
-- Since v0.5 an organization key sits between the version and the data keys: an organization key
-- wrapped by the lost version is lost, and so is every data key it wraps. The script retires the
-- organization key version (the row stays, with no key; the worker makes a new version for the
-- organization), and treats the data keys of that key like the data keys of the lost version.
-- The signing secret of an event destination is sealed under the same data keys. A destination
-- whose current secret was sealed under a data key of that version is disabled (its URL, its types
-- and its cursor stay, so the events the log still holds are delivered when it is enabled again),
-- and a previous secret sealed under one is dropped; the owner of the destination runs
-- `pandokos event-destination rotate-secret`, gives the receiver the new secret and enables it.
-- It ends by printing the number of credentials revoked, of destinations disabled, of previous
-- secrets dropped and of organization key versions destroyed. Run for a version that does not exist, or run again, it changes nothing.
-- After it, no version may be active, and the next start of `serve` activates the new key.
BEGIN;
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.lost_kek_report (what text PRIMARY KEY, n bigint NOT NULL);
DELETE FROM pg_temp.lost_kek_report;
-- The data keys that cannot be opened any more: wrapped by the lost version, or by an organization key that
-- the lost version wraps (a data key in the organization form names that key version in its first bytes).
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.lost_data_key (tenant_id uuid NOT NULL, version integer NOT NULL, PRIMARY KEY (tenant_id, version));
DELETE FROM pg_temp.lost_data_key;
INSERT INTO pg_temp.lost_data_key
SELECT d.tenant_id, d.version FROM pandokos.tenant_data_key d
 WHERE d.kek_version = :'kek_version'
    OR EXISTS (SELECT 1 FROM pandokos.organization_tenant l
                 JOIN pandokos.organization_kek k ON k.organization_id = l.organization_id
                WHERE l.tenant_id = d.tenant_id
                  AND k.version = pandokos.data_key_organization_version(d.wrapped_key)
                  AND k.kek_version = :'kek_version');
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
DELETE FROM pandokos.tenant_data_key d WHERE EXISTS (SELECT 1 FROM pg_temp.lost_data_key l WHERE l.tenant_id = d.tenant_id AND l.version = d.version);
-- The organization keys that the lost version wraps: retired (the guard of the table removes the wrapped key
-- and the label); the version is not deleted, the audit and the usage counts keep naming it.
WITH retired AS (
    UPDATE pandokos.organization_kek SET state = 'retired' WHERE kek_version = :'kek_version' RETURNING 1)
INSERT INTO pg_temp.lost_kek_report SELECT 'organization keys destroyed', count(*) FROM retired;
DELETE FROM pandokos.kek_version WHERE id = :'kek_version';
COMMIT;
SELECT what, n FROM pg_temp.lost_kek_report ORDER BY what;

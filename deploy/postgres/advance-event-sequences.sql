-- After a restore, before `serve` starts (docs/operations/backup-and-restore.md, step 5.f). Run as a
-- superuser, in the Pandokos database:
--   psql -U postgres -d <database> -f advance-event-sequences.sql
-- A restored log of events is behind the log that was lost, so new events would take sequence numbers
-- that were already issued, and a system that pulls them with a cursor past the restored head would
-- miss them. The script adds a number to the last sequence of every stream: of each tenant, of each
-- organization and of the platform. Nothing has to be kept outside the database: the number is larger
-- than the events an installation records between a backup and its loss. It is 1,000,000,000 unless
-- another is given with `-v advance=<n>`, at least 1.
-- A tenant or an organization with no stream in the backup gets one that starts at that number: it may
-- have recorded its first events after the backup. A tenant that is being deleted or is deleted, and a
-- deleted organization, get none.
-- No cursor of a destination or of a webhook is moved: what they had not received is still delivered.
-- No event is changed, and the numbers of the audit logs are not those of the events: they stay.
-- It ends by printing how many streams it advanced and how many it made. A second run does no harm: it
-- adds the number again. It needs the schema of its release: run `pandokos migrate` first on an older
-- backup. A role that row-level security binds is refused: it would see only a part of the streams.
\set ON_ERROR_STOP on
\if :{?advance}
\else
  \set advance 1000000000
\endif
BEGIN;
SET LOCAL row_security = off;
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.advance_by (n bigint NOT NULL);
DELETE FROM pg_temp.advance_by;
INSERT INTO pg_temp.advance_by VALUES (:'advance'::bigint);
DO $$
BEGIN
    IF (SELECT n FROM pg_temp.advance_by) < 1 THEN
        RAISE EXCEPTION 'advance must be 1 or more';
    END IF;
END
$$;
CREATE TEMPORARY TABLE IF NOT EXISTS pg_temp.advance_report (what text PRIMARY KEY, n bigint NOT NULL);
DELETE FROM pg_temp.advance_report;
-- The streams that exist first, then the missing ones, so that a stream is advanced once.
WITH advanced AS (
    UPDATE pandokos.outbox_stream s SET last_seq = s.last_seq + a.n FROM pg_temp.advance_by a RETURNING 1)
INSERT INTO pg_temp.advance_report SELECT 'tenant streams advanced', count(*) FROM advanced;
WITH made AS (
    INSERT INTO pandokos.outbox_stream (tenant_id, last_seq)
    SELECT t.id, a.n FROM pandokos.tenant t, pg_temp.advance_by a
     WHERE NOT EXISTS (SELECT 1 FROM pandokos.outbox_stream s WHERE s.tenant_id = t.id)
       AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed c WHERE c.tenant_id = t.id)
 RETURNING 1)
INSERT INTO pg_temp.advance_report SELECT 'tenant streams made', count(*) FROM made;
WITH advanced AS (
    UPDATE pandokos.organization_outbox_stream s SET last_seq = s.last_seq + a.n FROM pg_temp.advance_by a RETURNING 1)
INSERT INTO pg_temp.advance_report SELECT 'organization streams advanced', count(*) FROM advanced;
WITH made AS (
    INSERT INTO pandokos.organization_outbox_stream (organization_id, last_seq)
    SELECT o.id, a.n FROM pandokos.organization o, pg_temp.advance_by a
     WHERE o.state <> 'deleted'
       AND NOT EXISTS (SELECT 1 FROM pandokos.organization_outbox_stream s WHERE s.organization_id = o.id)
 RETURNING 1)
INSERT INTO pg_temp.advance_report SELECT 'organization streams made', count(*) FROM made;
WITH advanced AS (
    UPDATE pandokos.platform_outbox_stream s SET last_seq = s.last_seq + a.n FROM pg_temp.advance_by a RETURNING 1)
INSERT INTO pg_temp.advance_report SELECT 'platform stream advanced', count(*) FROM advanced;
COMMIT;
SELECT what, n FROM pg_temp.advance_report ORDER BY what;

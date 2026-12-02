-- pandokos:compatible-from 18
-- Sprint 8.2, ADR 0082: each migration records the oldest schema version a binary may have been built for
-- and still run on a schema that includes it. NULL (every row before this one): only binaries that embed it.
ALTER TABLE pandokos.schema_migration
    ADD COLUMN compatible_from integer,
    ADD CONSTRAINT schema_migration_compatible_from_range
        CHECK (compatible_from IS NULL OR (compatible_from > 0 AND compatible_from <= version));
COMMENT ON COLUMN pandokos.schema_migration.compatible_from IS
    'Lowest schema version of a binary that may run on a schema including this migration; NULL: none older';

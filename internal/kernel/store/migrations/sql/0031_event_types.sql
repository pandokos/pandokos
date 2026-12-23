-- pandokos:compatible-from 27
-- The event types a destination may name are the declarations of the modules, which the administration
-- validates against: the closed list of migration 0017 would refuse the type of a later module, so it gives
-- way to the form of a type and the same bound. The names a binary of the previous release writes all pass.
-- The like check of the webhook of an organization lists the kernel's own types and stays.
ALTER TABLE pandokos.event_destination
    DROP CONSTRAINT event_destination_event_types_valid,
    ADD CONSTRAINT event_destination_event_types_valid CHECK (
        cardinality(event_types) <= 16 AND array_position(event_types, NULL) IS NULL
        AND array_position(event_types, '') IS NULL
        AND array_to_string(event_types, ' ') ~ '^(io\.pandokos\.[a-z][a-z_]*(\.[a-z][a-z_]*)+\.v[1-9][0-9]?( |$))*$');

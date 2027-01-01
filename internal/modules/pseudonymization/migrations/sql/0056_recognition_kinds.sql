-- pandokos:compatible-from 56
-- The kinds of personal data are those of the recognizer's contract, version 2, and a tenant has a language and a
-- country. The checks are widened and nothing is rewritten: the kinds, settings and labels of v0.7 stay valid until
-- the upgrade translates them. Not compatible with an earlier binary, which cannot read a value of a new kind.

ALTER TABLE pandokos.pseudonymization_settings
    ADD COLUMN language text
        CONSTRAINT pseudonymization_settings_language_format CHECK (language ~ '^[a-z]{2}$'),
    ADD COLUMN country text
        CONSTRAINT pseudonymization_settings_country_format CHECK (country ~ '^[A-Z]{2}$');
-- The administration holds its rights on this table column by column, so the new columns need both.
GRANT SELECT (language, country), UPDATE (language, country) ON pandokos.pseudonymization_settings TO pandokos_admin;

ALTER TABLE pandokos.pseudonymization_policy
    DROP CONSTRAINT pseudonymization_policy_kinds_valid,
    ADD CONSTRAINT pseudonymization_policy_kinds_valid CHECK (kinds <@ ARRAY[
        'person', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
        'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
        'coordinates', 'vehicle',
        'name', 'iban']::text[]);  -- the last two are of v0.7: stored, never written again

ALTER TABLE pandokos.pseudonymization_entry
    DROP CONSTRAINT pseudonymization_entry_kind_valid,
    ADD CONSTRAINT pseudonymization_entry_kind_valid CHECK (kind IN (
        'name', 'address', 'place', 'email', 'phone', 'card', 'bank_account', 'tax_code', 'vat',
        'identity_document', 'id_code', 'date', 'organization', 'account', 'secret', 'network_address', 'url',
        'coordinates', 'vehicle',
        'iban', 'text', 'other'));

ALTER TABLE pandokos.pseudonymization_counter
    DROP CONSTRAINT pseudonymization_counter_series_format,
    ADD CONSTRAINT pseudonymization_counter_series_format
        CHECK (series ~ '^([a-z_]{2,24}|other:[A-Z]{2,16})$');  -- identity_document has 17 letters

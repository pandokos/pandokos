-- pandokos:compatible-from 38
-- How the personal data of a call were treated, in the usage ledger. No column holds a text. The columns have no
-- default and allow NULL: no partition is rewritten, the records of before and those a binary of an earlier release
-- writes hold NULL.
ALTER TABLE pandokos.usage_record
    ADD COLUMN protection text,
    ADD COLUMN values_protected integer,
    ADD COLUMN tokens_restored integer,
    ADD COLUMN tokens_not_restored integer,
    ADD COLUMN restoration_audited boolean;

-- No CHECK holds the words of protection: a new one on this table would not roll from the release before. The
-- writer of the usage record is what holds them to the list.
GRANT INSERT (protection, values_protected, tokens_restored, tokens_not_restored, restoration_audited)
    ON pandokos.usage_record TO pandokos_gateway;

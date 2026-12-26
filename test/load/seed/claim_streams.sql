-- One event behind each destination of tenants $1 to $2: the head of their log is 1.
INSERT INTO pandokos.outbox_stream (tenant_id, last_seq)
SELECT md5('claim-' || g)::uuid, 1 FROM generate_series($1::bigint, $2::bigint) g

-- pandokos:compatible-from 27
-- 0038_connection_call_methods: the record of a brokered call admits PROPFIND and REPORT, by which a program reads a
-- CalDAV calendar (RFC 4918, RFC 3253, RFC 4791), beside the seven methods of 0030. The check only widens: every row
-- that exists and every row that an earlier binary writes passes it.

ALTER TABLE pandokos.connection_call
    DROP CONSTRAINT connection_call_method_valid,
    ADD CONSTRAINT connection_call_method_valid
        CHECK (method IN ('GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS', 'PROPFIND', 'REPORT'));

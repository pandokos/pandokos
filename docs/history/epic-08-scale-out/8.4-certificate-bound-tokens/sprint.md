---
id: SPRINT-8.4
title: Certificate-bound tokens
epic: EPIC-8
release: v0.4
status: done
design: draft 2026-12-05
---

# Sprint 8.4 — Certificate-bound tokens

- Epic: [8 — Scale-out and deployment](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Previous sprint: [8.3 — Cells and mutual TLS](../8.3-cells-and-mutual-tls/sprint.md)
- Scope: the maintainer's decisions of 2026-12-05 (the table below), which are binding: the certificate as a credential
  of sprint 8.3 is removed, and IAM-16 (RFC 8705 certificate-bound access tokens) is built for trusted issuers, with
  certificate authorities per issuer. The cells, the pin and the tenant move of 8.3 are not touched.
- Risk class: **high** (a credential path is removed from the inference listener and its tables are dropped; a new
  check on every token; a migration that cannot roll)
- Decisions implemented: [ADR 0005](../../../../docs/adr/0005-data-plane-authentication.md) point 3,
  [0045](../../../../docs/adr/0045-trusted-token-issuers.md) (the registrations gain two members),
  [0026](../../../../docs/adr/0026-schema-migrations.md) (migration `0019` stays as merged; `0020` undoes part of it),
  [0082](../../../../docs/adr/0082-rolling-minor-upgrades-the-mechanism.md) (`0020` declares its own version),
  [0055](../../../../docs/adr/0055-operational-telemetry-holds-no-tenant-data.md) (nothing of a certificate in telemetry).
- Decision records changed by this sprint: new **ADR 0087** (certificate-bound tokens and certificate authorities
  per issuer; **supersedes** ADR 0086, **refines** ADR 0005 point 3 and ADR 0045); ADR 0086 becomes `superseded`;
  history lines on 0005, 0019, 0045, 0047, 0055, 0066, 0069, 0083. Text in [plan.md](plan.md), part E.

The implementer follows [plan.md](plan.md); a gap in either document is raised as a question, not filled silently
([planning/README.md](../../../../planning/README.md)). The design was written on the tree of `c9551e4`
(`git rev-parse --short origin/main`, 2026-12-05; the branch head `3e4e60e` is a merge with the same tree); what
was verified by command is §12.

| Given by the maintainer (2026-12-05) | Designed in |
|---|---|
| 1. Remove the certificate as a credential completely; migration `0020`; ADR 0086 superseded | §5.1, §5.2, D-1, D-2, T-1349, T-R122 |
| 1. `client_ca_file` replaced by authorities per issuer; `client_max_lifetime`: the design decides | §5.3, §5.4, D-4, D-9 |
| 2. Tokens only; virtual keys are not bound | §5.5, D-1 |
| 3. IAM-16 in v1.0 scope with priority S; IAM-15 rewritten; SEC-02 and the exclusions follow | §3, plan E |
| 4. Two members per trusted issuer; the handshake only requests; the chain is verified against that issuer's authorities only; validity on every request; nothing of the certificate in telemetry; the ledger may say "bound" | §5.3 to §5.7, T-1343 to T-1348 |
| 5. Option A: 8.4 before v0.4.0 is cut | §11, plan E (roadmap, draft notes) |
| 6. Keycloak 26.8.2 end to end; Hydra and authentik without binding; no DPoP | §7, D-16, T-1363 to T-1365 |

## 1. Outcome

A client certificate is no longer a way to authenticate. The certificate scopes, the certificate mappings, their
ten operations, two CLI commands, six permissions, the literal `client-certificate`, the rule "an explicit
credential wins" and the installation-wide authority bundle are gone from the code, the API, the schema and the
documents, as if 8.3 had built only cells.

A token of a trusted issuer can be **bound to the client certificate of the connection** (RFC 8705): the issuer
puts the SHA-256 thumbprint of the workload's certificate in the claim `cnf.x5t#S256`, and Pandokos accepts the
token only on a TLS connection whose client proved possession of that certificate's key, and only when the
certificate chains to a certificate authority registered **on that issuer**. A stolen bound token is useless
without the private key. A registration may **require** binding, which refuses every unbound token of that issuer.
A token without the claim, of an issuer that does not require it, is accepted exactly as before.

An operator turns the feature on with one configuration key on the inference listener
(`listeners.inference.tls.request_client_certificate`) and writes the authorities and the flag on the issuer
through the API, the CLI or the declarative document. The guide gives a reference configuration with Keycloak and a
private authority, and says which identity providers can bind tokens today.

## 2. Scope

### In scope

| Item | Where |
|---|---|
| Removal of the certificate as a credential: code, API, CLI, permissions, documents, tests, chart value, guide | §5.1 |
| Migration `0020`: drops the two tables and five functions of `0019`, restores the two erasure functions, adds two columns to both issuer tables and one to the ledger | §5.2 |
| `require_certificate_binding` and `client_certificate_authorities` on token issuers and platform issuers: API, CLI, declarative document, tenant export, validation, audit | §5.3 |
| `listeners.inference.tls.request_client_certificate`; removal of `client_ca_file` and `client_max_lifetime` | §5.4 |
| The binding check of a token: `cnf.x5t#S256`, the thumbprint, validity, the chain against the issuer's authorities; five reasons | §5.5, §5.6 |
| Logs, metrics, audit, the ledger column `certificate_bound` | §5.7 |
| The chart: `tls.inference.requestClientCertificate` replaces `tls.inference.clientCA` | §5.8 |
| The IdP rig: Keycloak asks for client certificates and has two bound clients; tests for the three providers | §7 |
| Guide `certificate-bound-tokens.md` (new), `mutual-tls.md` removed; tokens, TLS, load balancer, Kubernetes, configuration, usage, audit, cells, move, export, declarative guides; references; requirements; security model; roadmap; draft notes; ADR 0087 | plan, part E |

### Not in scope

| Item | Where it belongs |
|---|---|
| Binding virtual keys to a certificate | not built (decision 2): a key is a bearer credential |
| DPoP (RFC 9449), HTTP message signatures | not built (decision 6; requirements, exclusions) |
| Token introspection, and therefore `cnf` in an introspection response (RFC 8705 §3.2) | not built: Pandokos validates signed JWTs against the issuer's key set and calls no introspection endpoint (tokens guide §11; verified, §12). Nothing to change |
| OAuth client authentication by certificate (`tls_client_auth`, RFC 8705 §2) at Pandokos | not applicable: Pandokos is a resource server; the method is between the workload and its identity provider (the guide configures it there) |
| A client certificate forwarded in a header by a proxy that ends TLS (RFC 9440, `X-Forwarded-Client-Cert`) | not built (8.3 D-22, kept as D-8): TLS must end at Pandokos for a token to be bound |
| Certificate revocation lists and OCSP | not built (8.3 D-23, kept as D-11) |
| Client certificates on the administration listener; bound tokens there | not built (D-10, O-1): a bound token is refused on the administration listener |
| A warning when an issuer's authority is about to expire | not built (O-5): the API shows `not_after` |
| Certificates issued by Pandokos; a default set of public authorities | never (decision 4) |
| Reload of the listener certificate without a restart | epic 10 (8.2 O-7), unchanged |
| The cells, the pin, the tenant move of 8.3 | unchanged, except that the move's inventory loses the two tables |

## 3. Requirements claimed

The texts are the ones this sprint writes into the [requirements](../../../../docs/requirements/README.md) (plan E1).

| ID | Requirement | Claimed as | Evidence |
|---|---|---|---|
| IAM-15 (rewritten) | "The inference listener can request a client certificate and verify it against the certificate authorities registered on a trusted issuer. A certificate is never a credential on its own: it binds tokens (IAM-16)" (S) | met | T-1338, T-1339, T-1342, T-1346, T-R122 |
| IAM-16 (was C, later) | "Access tokens of a trusted issuer can be bound to the client certificate (RFC 8705): a bound token is accepted only on a connection that proved possession of that certificate, and a registration can require binding" (S) | met for JWT access tokens; verified end to end with Keycloak | T-1340 to T-1348, T-1350 to T-1360, T-1363 to T-1365 |
| SEC-02 (touched) | "The replay exposure of each authentication mechanism is documented. Bearer credentials rely on TLS and short lifetimes; the sender-constrained option is the certificate-bound token (IAM-16)" | the security model says which mechanisms are bearer and which is sender-constrained | plan E, T-R120 |
| IAM-07, TEN-02 (touched) | the tenant comes from the credential | the certificate never selects a tenant or a principal | T-1343, T-1346 |
| OBS (ADR 0055; touched) | telemetry holds no tenant data | no thumbprint, subject, name or authority of a certificate in a log line, metric or span | T-1357 |
| OPS-13 (touched) | upgrade from the previous minor | `0020` applies after `0019`; the upgrade from v0.3.0 is stop, migrate, start as it already was | T-1349 |

Release: by the document's rule ("assigned to the release that first delivers them") IAM-15, IAM-16, OPS-06 and
OPS-07 move to R4 with option A (O-3).

## 4. Repository layout

```
internal/store/migrations/sql/0020_certificate_bound_tokens.sql
internal/authn/authorities.go     ParseAuthorities, the canonical bundle, the pool of a registration
internal/authn/binding.go         the confirmation claim; the binding check; verifyClientCertificate
internal/authn/tokens.go          registration gains the two members; token() ends with the binding check
internal/authn/authn.go           AuthenticateOn(ctx, presented, peer); the certificate path removed
internal/gateway/handler.go       the peer certificates of the connection go to the authenticator; verify() is the one of 8.2
internal/server/server.go         tls.RequestClientCert on the inference listener when the key is set
internal/config/                  request_client_certificate; client_ca_file and client_max_lifetime removed
internal/admin/issuer_fields.go   the two members in create, update, read; validation; audit detail
internal/cli/issuers.go           --require-certificate-binding, --client-ca-file, --no-client-ca
internal/declare/, internal/tenantexport/   the two members on issuers; the two certificate kinds removed
deploy/helm/pandokos/             tls.inference.requestClientCertificate; ci/bound-tokens.yaml replaces ci/mtls.yaml
test/idp/                         Keycloak requests client certificates; two bound clients; binding_test.go
docs/operations/certificate-bound-tokens.md   (new; mutual-tls.md removed)
docs/adr/0087-certificate-bound-tokens-and-authorities-per-issuer.md
```

Removed files: `internal/authn/certificate.go`, `certificate_identity.go`, `internal/admin/certificates.go`,
`internal/cli/certificates.go`, `internal/store/queries/sql/certificates.sql` (and its generated file),
`test/apitest/certificates.go`, `deploy/helm/pandokos/ci/mtls.yaml`, `docs/operations/mutual-tls.md`, and the test
files of §9 "Removed".

## 5. Architecture

### 5.1 What is removed

Everything below was added by sprint 8.3 for the certificate as a credential and exists in no release (the last
release is v0.3.0). It is deleted, not deprecated: no compatibility shim, no alias, no redirect.

| Area | Removed |
|---|---|
| Authentication | `authn.KindCertificate`, `AuthenticateCertificate`, `AcceptsCertificates`, `CertificateIdentity` and its normalisation of URI and DNS names, `CertificatePlaceholder`, the two caches (`certificate scope`, `certificate principal`), `Options.CertificateMaxLifetime`; the reasons `ambiguous_identity`, `identity_not_acceptable`, `no_identity`, `scope_unknown`, `identity_not_mapped`, `no_certificate` (`certificate_expired` is kept with a new meaning, §5.6; `lifetime_too_long` is the token's again, only) |
| Gateway | `CertificateAuthenticator`, `certificateAcceptor`, `verifiedLeaf`, the literal `client-certificate`, the precedence table of 8.3 §5.10: `verify` is again "the family's credential header, or `malformed`" |
| Listener | `ClientCAs` and `tls.VerifyClientCertIfGiven`; the keys `listeners.inference.tls.client_ca_file` and `client_max_lifetime`, the fields `ClientCAs`, `ClientCANotAfter`, `ClientCACount`, the expiry warning, the lines `client certificates accepted` and `client certificate authority expires soon`, the log field `authorities` |
| Schema | `certificate_scope`, `certificate_mapping`, `certificate_pattern_covers`, `certificate_scope_guard`, `certificate_mapping_guard`, `certificate_scope_lookup`, `record_certificate_auth_failure`; their rows in the two erasure functions (§5.2) |
| Administration API | the ten operations of 8.3 §5.12 (`listCertificateScopes` … `deleteCertificateMapping`, `listTenantCertificateScopes`), the schemas `CertificateScope*` and `CertificateMapping*`, the audit actions `certificate_scope.*` and `certificate_mapping.*`. `ProblemCode` keeps `cell_pinned` |
| Authorization | `certificate_scope:read|write|delete`, `certificate_mapping:read|write|delete`, their rows in the built-in roles and in `roles.golden` |
| CLI | `pandokos certificate-scope`, `pandokos certificate-mapping` |
| Documents | `certificate_scopes` (platform document) and `certificate_mappings` (tenant document); `certificate_scopes.ndjson` and `certificate_mappings.ndjson` of the tenant export (its `version` stays 1: v0.3.0 had neither) |
| Tenant move | the two tables in `tenantmove.Inventory` and in the guide's table |
| Telemetry | the value `certificate` of `pandokos.authn.kind` |
| Ledger | the convention "a certificate request is `service_account` with the mapping's ID in `key_id`" (8.3 D-25): no such request exists |
| Chart | `tls.inference.clientCA`, `ci/mtls.yaml` |
| Guides | `docs/operations/mutual-tls.md`; the certificate rows of the TLS, load-balancer, Kubernetes, tokens, keys, usage, audit, roles, tenant-export, declarative and database pages |
| Threat model | TM-73 is rewritten (no precedence rule is left to attack), TB-11, TM-71, TM-72 and TM-80 are rewritten for the binding (§6) |

Audit rows that a development database already holds with the resource types `certificate_scope` and
`certificate_mapping` stay: the audit log is append-only and `0020` does not touch it.

A repository test (T-R122) fails if any of these names comes back outside the frozen history (`docs/history`,
`planning/`, ADR 0086, migrations `0019` and `0020`).

### 5.2 Migration `0020_certificate_bound_tokens.sql`

Declared `-- pandokos:compatible-from 20`, its own version (D-2): it drops what an earlier migration created,
which lint rule L-24 allows only then. The cost is none for an installation: a binary built for schema 18 or 19
exists only as a development build, and v0.3.0 (schema 17) accepts no newer schema at all, so the upgrade from
v0.3.0 to v0.4.0 is stop, migrate, start with or without this migration (ADR 0082, consequences). From v0.4.0 on,
"one release back" is schema 20 and rolling is decided by the migrations after it.

The SQL below is complete. It was applied as `pandokos_owner` to a database at version 19 that held a scope and
exercised on PostgreSQL 16.16 (§12). The two function bodies are those of migration `0017`, byte for byte.

```sql
-- pandokos:compatible-from 20
-- 0020_certificate_bound_tokens: removes the certificate scopes and certificate mappings of migration 0019
-- (ADR 0087 supersedes ADR 0086: a client certificate is never a credential) and gives every registration of a
-- trusted issuer the two members of certificate-bound tokens (RFC 8705): whether a token must be bound, and the
-- certificate authorities its client certificates must chain to. The ledger records whether a token was bound.
-- Runs in one transaction as pandokos_owner. Every name is schema-qualified. Not additive (it drops what 0019
-- created): only binaries that embed it run on it. No released binary was built for schema 18 or 19.

-- 1. The erasure of a tenant without the two tables: the bodies of migration 0017.

CREATE OR REPLACE FUNCTION pandokos.tenant_residue() RETURNS jsonb
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t   uuid := pandokos.current_tenant_id();
    out jsonb := '{}';
    n   bigint;
    tab text;
BEGIN
    FOREACH tab IN ARRAY ARRAY['limit_rule', 'subject_mapping', 'trusted_issuer', 'issuer_directory', 'platform_issuer_tenant',
                               'virtual_key', 'virtual_key_directory', 'role_assignment', 'idempotency_key', 'support_action',
                               'membership_role', 'membership', 'membership_directory', 'app_user', 'service_account',
                               'tenant_role', 'outbox_dead_letter', 'event_destination', 'event_destination_directory',
                               'tenant_data_key', 'provider_credential', 'platform_limit_rule',
                               'model_tenant_grant', 'tenant_model_restriction', 'metadata_key_policy', 'tenant_price_rate',
                               'tenant_price_version', 'limit_event', 'usage_rollup', 'usage_rollup_state',
                               'outbox_event', 'outbox_stream'] LOOP
        EXECUTE pg_catalog.format('SELECT pg_catalog.count(*) FROM pandokos.%I x WHERE x.tenant_id = $1', tab) INTO n USING t;
        IF n > 0 THEN
            out := out || pg_catalog.jsonb_build_object(tab, n);
        END IF;
    END LOOP;
    RETURN out;
END
$$;

CREATE OR REPLACE FUNCTION pandokos.tenant_erasure_access() RETURNS jsonb
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
AS $$
DECLARE
    t   uuid := pandokos.current_tenant_id();
    out jsonb := '{}';
    n   bigint;
BEGIN
    DELETE FROM pandokos.limit_rule;                                        GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('limit_rule', n);
    DELETE FROM pandokos.subject_mapping;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('subject_mapping', n);
    DELETE FROM pandokos.trusted_issuer;                                    GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('trusted_issuer', n);
    DELETE FROM pandokos.issuer_directory d WHERE d.tenant_id = t;
    DELETE FROM pandokos.platform_issuer_tenant p WHERE p.tenant_id = t;    GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('platform_issuer_tenant', n);
    DELETE FROM pandokos.virtual_key;                                       GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('virtual_key', n);
    DELETE FROM pandokos.virtual_key_directory d WHERE d.tenant_id = t;
    DELETE FROM pandokos.role_assignment;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('role_assignment', n);
    DELETE FROM pandokos.idempotency_key k WHERE k.tenant_id = t;           GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('idempotency_key', n);
    DELETE FROM pandokos.support_action a WHERE a.tenant_id = t;            GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('support_action', n);
    DELETE FROM pandokos.membership_role;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('membership_role', n);
    DELETE FROM pandokos.membership;                                        GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('membership', n);
    DELETE FROM pandokos.membership_directory d WHERE d.tenant_id = t;
    DELETE FROM pandokos.user_session s USING pandokos.app_user u WHERE u.id = s.user_id AND u.tenant_id = t;
    DELETE FROM pandokos.local_account a USING pandokos.app_user u WHERE u.id = a.user_id AND u.tenant_id = t;
    DELETE FROM pandokos.user_identity i USING pandokos.app_user u WHERE u.id = i.user_id AND u.tenant_id = t;
    DELETE FROM pandokos.app_user u WHERE u.tenant_id = t;                  GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('app_user', n);
    DELETE FROM pandokos.service_account;                                   GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('service_account', n);
    DELETE FROM pandokos.tenant_role;                                       GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('tenant_role', n);
    DELETE FROM pandokos.outbox_dead_letter;
    DELETE FROM pandokos.event_destination;                                 GET DIAGNOSTICS n = ROW_COUNT; out := out || pg_catalog.jsonb_build_object('event_destination', n);
    DELETE FROM pandokos.event_destination_directory d WHERE d.tenant_id = t;
    RETURN out;
END
$$;

-- 2. The certificate tables and their functions go. Dropping a table drops its policies, triggers, indexes
--    and grants; the mappings go first (they point to the scopes).
DROP TABLE pandokos.certificate_mapping;
DROP TABLE pandokos.certificate_scope;
DROP FUNCTION pandokos.record_certificate_auth_failure(uuid, text, text, text);
DROP FUNCTION pandokos.certificate_scope_lookup(text, text);
DROP FUNCTION pandokos.certificate_mapping_guard();
DROP FUNCTION pandokos.certificate_scope_guard();
DROP FUNCTION pandokos.certificate_pattern_covers(text, text, text);

-- 3. Certificate-bound tokens on both kinds of registration. client_certificate_authorities is a bundle of
--    zero to eight PEM certificates in the form the administration API writes (64-character lines, one
--    line feed after each line, nothing between the blocks); what the certificates are is checked by the
--    API, the shape here. A registration that requires binding names at least one authority.
ALTER TABLE pandokos.trusted_issuer
    ADD COLUMN require_certificate_binding    boolean NOT NULL DEFAULT false,
    ADD COLUMN client_certificate_authorities text    NOT NULL DEFAULT '',
    ADD CONSTRAINT trusted_issuer_client_authorities_format CHECK (
        octet_length(client_certificate_authorities) <= 65536
        AND client_certificate_authorities ~ '^(-{5}BEGIN CERTIFICATE-{5}\n([A-Za-z0-9+/=]{1,64}\n)+-----END CERTIFICATE-----\n){0,8}$'),
    ADD CONSTRAINT trusted_issuer_binding_needs_authority CHECK (
        NOT require_certificate_binding OR client_certificate_authorities <> '');
GRANT INSERT (require_certificate_binding, client_certificate_authorities) ON pandokos.trusted_issuer TO pandokos_admin;
GRANT UPDATE (require_certificate_binding, client_certificate_authorities) ON pandokos.trusted_issuer TO pandokos_admin;

ALTER TABLE pandokos.platform_issuer
    ADD COLUMN require_certificate_binding    boolean NOT NULL DEFAULT false,
    ADD COLUMN client_certificate_authorities text    NOT NULL DEFAULT '',
    ADD CONSTRAINT platform_issuer_client_authorities_format CHECK (
        octet_length(client_certificate_authorities) <= 65536
        AND client_certificate_authorities ~ '^(-{5}BEGIN CERTIFICATE-{5}\n([A-Za-z0-9+/=]{1,64}\n)+-----END CERTIFICATE-----\n){0,8}$'),
    ADD CONSTRAINT platform_issuer_binding_needs_authority CHECK (
        NOT require_certificate_binding OR client_certificate_authorities <> '');
GRANT INSERT (require_certificate_binding, client_certificate_authorities) ON pandokos.platform_issuer TO pandokos_admin;
GRANT UPDATE (require_certificate_binding, client_certificate_authorities) ON pandokos.platform_issuer TO pandokos_admin;

-- 4. The ledger says whether the token of a request was bound to the client certificate of its connection:
--    true or false for principal_kind 'token', NULL for any other kind and for rows written before this
--    migration.
ALTER TABLE pandokos.usage_record
    ADD COLUMN certificate_bound boolean,
    ADD CONSTRAINT usage_record_certificate_bound_kind CHECK (certificate_bound IS NULL OR principal_kind = 'token');
GRANT INSERT (certificate_bound) ON pandokos.usage_record TO pandokos_gateway;
```

Notes for the implementer:

- No new table, policy, trigger or function: the existing policies of the two issuer tables cover the new
  columns, and their existing notification triggers (`notify_cache('scoped')` on `trusted_issuer`,
  `notify_issuers` on `platform_issuer`) already drop the registration cache of every gateway on any change.
- The gateway reads the columns through `GetTrustedIssuerForAuth` and `GetPlatformIssuerForAuth` (table-level
  `SELECT`, already granted). `issuer_directory` and `issuer_lookup` are unchanged.
- `usage_record` is partitioned; the column and the constraint reach every partition (verified: the parent and
  six partitions of the test database).
- Migration `0019` is not edited (ADR 0026). `upgrade_0019_db_test.go` still migrates to 19 and stays true.
- `repo.TestErasureOnlyInTheDatabase` (T-R77) is unchanged: `0020` names no erasure setting.

### 5.3 The two members of a registration

Both kinds of registration (`trusted_issuer`: tenant-bound, written by the tenant; `platform_issuer`:
platform-level, written by the platform) gain:

| Member | Type, default | Meaning |
|---|---|---|
| `require_certificate_binding` | boolean, `false` | `true`: a token of this registration without `cnf.x5t#S256` is refused |
| `client_certificate_authorities` | string, `""` | PEM bundle of zero to eight certificate authorities. A bound token's client certificate must chain to one of them. Normally one; two during the rotation of an authority |

No authority is ever implied: an empty bundle trusts nothing, and no system or public trust store is consulted.
An operator who wants a public authority adds its certificate explicitly. The authorities of one registration are
never used for a token of another (D-5).

**Who writes them.** The permissions that already write the registration: `token_issuer:write` (tenant) and
`platform_issuer:write` (platform). No new permission (D-13). A tenant's authorities bind only tokens of that
tenant's own registrations, so a tenant cannot affect another tenant with them.

**OpenAPI** (`api/openapi/admin.v1.yaml`). Two new schemas; six existing schemas gain members; nothing else
changes in the issuer operations.

```yaml
    ClientCertificateAuthorities:
      type: string
      maxLength: 65536
      description: >-
        PEM bundle of zero to eight certificate authorities. The client certificate of a certificate-bound token
        (RFC 8705) of this registration must chain to one of them; an empty bundle trusts none. Each block is one
        X.509 certificate of an authority; nothing but CERTIFICATE blocks is accepted. Returned in a canonical
        form.
    ClientCertificateAuthorityInfo:
      type: object
      additionalProperties: false
      required: [subject, sha256, not_before, not_after]
      properties:
        subject: {type: string, description: The subject of the authority, as a distinguished name.}
        sha256: {type: string, pattern: '^[0-9a-f]{64}$', description: SHA-256 of the certificate in DER, hexadecimal.}
        not_before: {type: string, format: date-time}
        not_after: {type: string, format: date-time}
```

| Schema | Gains |
|---|---|
| `TokenIssuer`, `PlatformIssuer` (required in both) | `require_certificate_binding: {type: boolean}`, `client_certificate_authorities: {$ref: ClientCertificateAuthorities}`, `client_certificate_authority_info: {type: array, maxItems: 8, items: {$ref: ClientCertificateAuthorityInfo}}` (read-only, same order as the bundle) |
| `TokenIssuerCreate`, `PlatformIssuerCreate` | `require_certificate_binding: {type: boolean, default: false}`, `client_certificate_authorities` (omitted means empty) |
| `TokenIssuerUpdate`, `PlatformIssuerUpdate` | both, optional; a sent bundle replaces the stored one (an empty string empties it) |
| `TenantPlatformIssuer` (required) | `require_certificate_binding: {type: boolean}` only: the authorities of a platform-level registration are the platform's and are not shown to a tenant (D-14) |

**Validation** (`internal/admin/issuer_fields.go`, with `authn.ParseAuthorities`). Every refusal is
`400 invalid_request` with the member in `errors[].field`; no new problem code. A message never repeats the value.

| Rule | Field | Message |
|---|---|---|
| The bundle is at most 65536 bytes and holds only PEM blocks of type `CERTIFICATE`, without headers, with nothing but white space between them | `client_certificate_authorities` | `must be a PEM bundle of certificates and nothing else` |
| At most eight certificates | same | `must hold at most 8 certificates` |
| Each block parses as one X.509 certificate | same | `certificate N does not parse` |
| Each is an authority: basic constraints valid with `CA`, and a key usage that is absent or includes certificate signing | same | `certificate N is not a certificate authority` |
| Each has an RSA key of at least 2048 bits, an ECDSA key on P-256, P-384 or P-521, or an Ed25519 key | same | `certificate N has a key that is not accepted` |
| None has expired (`NotAfter` after now); one not yet valid is accepted, for a prepared rotation | same | `certificate N has expired` |
| No two are the same certificate | same | `certificate N is a duplicate` |
| After the write, `require_certificate_binding` is `false` or the bundle is not empty (checked on the resulting row: setting the flag without an authority, and emptying the bundle while the flag is set, are both refused; both changes in one request are judged together) | `require_certificate_binding` | `needs at least one client certificate authority` |

`N` counts from 1. The stored and returned form is canonical: each certificate re-encoded from its DER
(`pem.EncodeToMemory`), in the order given. A request whose canonical form equals the stored one changes nothing
and writes no audit row, which keeps `apply` idempotent. The database checks the shape and the flag again
(§5.2); a check violation that reaches it is a `500`, not a contract.

`authn.ParseAuthorities(bundle string) ([]*x509.Certificate, error)` is the one parser, used by the
administration API to validate and by the gateway to build the pool; it returns a typed error (`Index`, `Rule`)
that the table above maps to messages. `authn.CanonicalAuthorities(certs) string` writes the stored form.

**Audit.** `token_issuer.create|update` and `platform_issuer.create|update` gain in their detail
`require_certificate_binding` (the new value) and `client_certificate_authorities` as the list of the SHA-256 of
the authorities (hexadecimal), never the PEM. An authority is public; its fingerprint identifies no caller.

**Effect of a change.** Like any other member of a registration: the notification drops the registration cache
of every gateway, and a gateway that missed it follows within `cache.principal_ttl`. Removing an authority or
setting the flag is therefore the control that ends access, within that bound.

**CLI** (`token-issuer` and `platform-issuer`, `create` and `update`):

| Flag | Meaning |
|---|---|
| `--client-ca-file FILE` (repeatable) | PEM file of one or more authorities; the files together replace the bundle |
| `--no-client-ca` (`update`) | empty the bundle; refused with `--client-ca-file` (exit 2) |
| `--require-certificate-binding` | set the flag |
| `--no-require-certificate-binding` (`update`) | clear it; refused with the flag above (exit 2) |

`get` and `list -o json` show the three members; the text output of `get` adds one line per authority: subject,
`sha256`, `not_after`. `token-issuer platform` (the tenant's view) shows the flag.

**Declarative documents** (ADR 0066). `token_issuers[]` (tenant document) and `platform_issuers[]` (platform
document) gain `require_certificate_binding` (`*bool`, omitted: not managed) and `client_certificate_authorities`
(`*string`, a YAML block scalar; omitted: not managed; `""`: empty). The plan compares canonical forms. The keys
`certificate_scopes` and `certificate_mappings` are unknown keys again and refuse the document.

**Tenant export** (ADR 0069). `token_issuers.ndjson` rows carry `require_certificate_binding` and
`client_certificate_authorities`; `platform_issuers.ndjson` rows (the tenant's view) carry
`require_certificate_binding`. The schema `tenant-export.v1.schema.json` gains them and loses the two certificate
members; `version` stays 1.

**Tenant move.** Both columns move with the tenant's `trusted_issuer` rows (`SELECT *`). A platform-level
registration is a dependency of a move: the comparison "equal row at the destination" covers the two new columns,
so registrations that differ in them refuse the import like any other difference (T-1310 gains the case).

### 5.4 The listener

| Key | Type, default | Scope | Meaning |
|---|---|---|---|
| `listeners.inference.tls.request_client_certificate` (`PANDOKOS_LISTENERS_INFERENCE_TLS_REQUEST_CLIENT_CERTIFICATE`) | boolean, `false` | installation (a request is decided by it) | The inference listener asks every caller for a client certificate during the TLS handshake and does not require one. Needs `cert_file` and `key_file` of the same listener. Not accepted on `listeners.admin` |

With the key set, the inference listener's TLS configuration has `ClientAuth: tls.RequestClientCert` and **no**
`ClientCAs` (D-4). What that means in Go's `crypto/tls`, verified with Go 1.26.0 for TLS 1.2 and 1.3 (§12):

- The server sends a certificate request with an empty list of acceptable authorities, so a client is free to
  send whatever certificate it is configured with; a client without one connects as before.
- The handshake verifies the client's signature over the handshake with the key of the certificate it sent
  (`CertificateVerify`): a certificate without its private key fails the handshake
  (`tls: invalid signature by the client certificate`). **This is the proof of possession**, and it is all the
  handshake proves.
- The chain is **not** verified: `ConnectionState.PeerCertificates` holds what the client sent (leaf first),
  `VerifiedChains` is empty, and a certificate of an unknown authority, without the client-authentication usage,
  or expired, completes the handshake. Nothing about the certificate may be trusted until §5.5 has verified it
  against an issuer's authorities.
- A resumed session (tickets, both versions) keeps `PeerCertificates`; the binding check works on a resumed
  connection as on a full handshake.

The chain cannot be verified at the handshake because the authorities depend on the token's issuer, which is
known only when a request is read. The administration and health listeners never ask for a certificate. Start
logs `client certificates requested` (info: `listener`) once, by a process with the gateway role, when the key is
set.

`listeners.inference.tls.client_ca_file` is removed: the authorities are data of each registration.
`listeners.inference.tls.client_max_lifetime` is removed too (D-9): it bounded a credential that no longer exists.
What a stolen certificate and key can do is now bounded by the token they must come with, whose lifetime
`tokens.max_lifetime` already bounds, and the lifetime of workload certificates is the policy of the authority
that issues them. Both keys are unknown keys again and refuse a configuration that names them.

**TLS must end at Pandokos** (8.3 D-22, kept as D-8). The gateway takes the certificate from the TLS connection it
terminated and from nowhere else; `Client-Cert`, `X-Forwarded-Client-Cert` and similar headers are ordinary
request headers, not read for authentication and not forwarded to a provider. Behind a proxy that ends TLS, an
unbound token works as before and a bound token is refused (`certificate_missing`). The supported fronts for
bound tokens are the ones 8.3 listed: nothing, a layer-4 balancer, or TLS passthrough.

### 5.5 The binding check

`gateway.Authenticator` becomes

```go
type Authenticator interface {
    // peer is ConnectionState.PeerCertificates of the TLS connection Pandokos ended for this request (leaf
    // first), unverified; nil without TLS or without a client certificate.
    Authenticate(ctx context.Context, presented string, peer []*x509.Certificate) (authz.Principal, error)
}
```

and `authn.Authenticator` gains `AuthenticateOn(ctx, presented string, peer []*x509.Certificate)`;
`Authenticate(ctx, presented)` is `AuthenticateOn(ctx, presented, nil)` and stays for the administration
listener. `cmd/pandokos/serve_gateway.go` adapts one to the other. The handler passes `r.TLS.PeerCertificates`
when `r.TLS != nil`, else `nil`, and does nothing else with it. A virtual key ignores `peer` (decision 2).
`authz.Principal` gains `CertificateBound bool`.

`registration` gains `RequireBinding bool` and `authorities *x509.CertPool` (nil for an empty bundle), built
with `ParseAuthorities` when the row is loaded and cached with the registration. A stored bundle that does not
parse is `authz.ErrUnavailable` (a `503`, and an error line): it cannot happen through the API.

**The confirmation claim** is read in `validate`, after the signature and the checks 7 to 10 of sprint 4.1 and
before the subject, from the verified payload (`confirmation(claims) (thumbprint [32]byte, bound bool, ok bool)`):

| `cnf` in the verified payload | Result |
|---|---|
| absent | not bound |
| a JSON object with a member `x5t#S256` that is a string of exactly 43 characters of unpadded base64url decoding strictly to 32 bytes | bound to that thumbprint; other members of `cnf` are ignored |
| a JSON object without `x5t#S256` (for example only `jkt`) | not bound by a certificate: treated as an unbound token (D-7, O-2) |
| anything else: not an object, a duplicate member, `x5t#S256` that is not such a string | refused, `malformed` (a bound-looking token never degrades to unbound) |

**The check** is step 15 of the token path, the last one, after the subject mapping and the service account
(D-6): `a.binding(reg, v, peer, now)`.

| # | Condition | Outcome |
|---|---|---|
| 15.1 | the token is not bound and the registration does not require binding | accepted, `CertificateBound: false` |
| 15.2 | the token is not bound and the registration requires binding | `certificate_binding_required` |
| 15.3 | the token is bound and `peer` is empty | `certificate_missing` |
| 15.4 | SHA-256 of `peer[0].Raw` differs from the thumbprint (`subtle.ConstantTimeCompare`) | `certificate_mismatch` |
| 15.5 | `now` is before `peer[0].NotBefore` or not before `peer[0].NotAfter` (no clock skew) | `certificate_expired` |
| 15.6 | the registration has no authority, or `verifyClientCertificate` fails | `certificate_untrusted` |
| | otherwise | accepted, `CertificateBound: true` |

A bound token is verified whether or not the registration requires binding: the flag only decides about unbound
tokens (decision 4). A bound token of a registration with no authority is refused at 15.6.

```go
// verifyClientCertificate reports whether leaf chains to one of roots at now, for client authentication.
// roots is the pool of one registration and is never nil: the caller refuses an empty bundle first, because a
// nil Roots would make crypto/x509 use the system's trust store.
func verifyClientCertificate(leaf *x509.Certificate, presented []*x509.Certificate, roots *x509.CertPool, now time.Time) error
```

It calls `leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: <presented, at most 8>, CurrentTime: now,
KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})`. Consequences, each tested (T-1342):

- Any certificate in the bundle is a trust anchor, self-signed or not: registering an intermediate authority
  trusts only what it issued.
- Intermediates come from the connection only (`peer[1:]`); more than eight make the chain untrusted. A workload
  whose certificate is issued by an intermediate sends its chain, or the operator registers the intermediate.
- A leaf with an extended key usage that does not include client authentication is refused; a leaf with no
  extended key usage extension is accepted (RFC 5280; cert-manager issues such certificates by default) (D-12).
- An expired or not yet valid authority or intermediate fails the chain: `certificate_untrusted`.
- Name constraints, path lengths and signatures are checked by `crypto/x509`. Nothing is checked about the
  names in the leaf: the certificate identifies nobody to Pandokos; the token's subject does.

The check runs on every request and is not cached (D-5): it is one hash and, typically, one or two signature
verifications, the order of the token's own signature check. Sprint 10.1 measures it.

**Why last.** Every failure of step 15 then carries the tenant, the registration and the verified subject, so
the tenant's audit log records an attempt to use a bound token without its certificate, for tenant-bound and
platform-level registrations alike. The earlier steps answer before it: an unmapped subject with a wrong
certificate is `subject_not_mapped`. The order changes nothing about what is accepted.

**The administration listener** (`tokens.admin_listener`) never has a client certificate: there a bound token is
`certificate_missing` and a token of a registration that requires binding is `certificate_binding_required`
or `certificate_missing` (D-10). A bound token is never accepted as a bearer token on any listener.

**The pin** of a silo cell (8.3) is applied as before, ahead of step 15.

### 5.6 Reasons, responses, audit

New values of the closed list `authn.Reasons` (and of `pandokos.authn.reason`):

| Reason | Meaning | What an operator does |
|---|---|---|
| `certificate_binding_required` | The registration requires binding and the token has no `cnf.x5t#S256` | Make the identity provider bind the client's tokens, or clear the flag |
| `certificate_missing` | The token is bound and the connection carries no client certificate: the listener key is off, TLS ended before Pandokos, the request came to the administration listener, or the client sent none | Set the key; pass TLS through; give the client its certificate |
| `certificate_mismatch` | The connection's certificate is not the one the token is bound to (a stolen token, or a certificate renewed after the token was issued) | Fetch a new token after renewing the certificate |
| `certificate_expired` | The connection's certificate is not valid now (kept name; in 8.3 it was a credential's reason) | Renew the certificate |
| `certificate_untrusted` | The certificate does not chain to an authority of the token's registration, for client authentication; or the registration has no authority | Register the authority (or the intermediate); send the chain |

Removed values: `ambiguous_identity`, `identity_not_acceptable`, `no_identity`, `scope_unknown`,
`identity_not_mapped`, `no_certificate`.

**The response** is the family's `401` with the body and headers of every other authentication failure: the
reason never reaches the caller, and a caller cannot tell a wrong certificate from a wrong token (T-1356).
No `WWW-Authenticate` parameter is added.

**The log line** is the existing `authentication failed` (warn: `listener`, `request_id`, `reason`,
`audited`).

**The audit row** is written by the existing `record_token_auth_failure` (action `auth.failure`, resource
`token_issuer`, detail: `reason`, `listener`, `issuer_scope`, `subject`); its reason pattern already accepts the
new words and the function is not changed. No thumbprint, no certificate subject and no authority is in the row.

### 5.7 Telemetry and the ledger

- **Nothing of a certificate in telemetry** (decision 4, ADR 0055): no log line, metric, span attribute or
  error text carries a thumbprint (in any encoding), a subject, a name, a serial number or an authority of a
  client certificate. Errors of `crypto/x509` are not logged: they quote names and times of the certificate. The
  authentication code logs the reason word only.
- **Metric.** `pandokos.authn.attempts` (M17) gains the attribute `pandokos.authn.binding` with the values
  `certificate` and `none`, present only on attempts with kind `token` and result `ok`. It lets an operator see
  the share of unbound tokens before setting the flag. `authn.Attempt` gains `Binding`. The value `certificate`
  of `pandokos.authn.kind` is removed. No new instrument.
- **Start line.** `client certificates requested` (info; `listener`: `inference`). The lines
  `client certificates accepted` and `client certificate authority expires soon` and the field `authorities` are
  removed from the log reference.
- **Ledger** (D-15). `usage_record.certificate_bound` (§5.2): `true` or `false` for a request authenticated by a
  token, `NULL` otherwise. `usage.Record` gains `CertificateBound *bool`; the gateway sets it from the principal
  when `principal_kind` is `token`. The usage record of the API (`UsageRecord`) gains
  the optional member `certificate_bound: {type: boolean}`, not in `required` and absent when the column is
  `NULL` (the specification's subset of OpenAPI has no null type); the tenant export's `usage_records.ndjson`
  carries the same member the same way. Rollups, reports and the `usage.recorded` event are not changed (O-4).
- **Spans.** No attribute is added.

### 5.8 The load balancer, the ingress and the chart

The table of 8.3 §5.13 holds with "client certificates" read as "bound tokens": they need the handshake to be
with the gateway. The health check uses the health listener, where no certificate is asked.

| Chart value | Effect |
|---|---|
| `tls.inference.requestClientCertificate` (boolean, default `false`) | Sets `listeners.inference.tls.request_client_certificate` in gateway pods (and `single`). The value schema refuses `true` without `tls.inference.secret`. The key joins the keys the chart manages (refused inside `config`) |
| `tls.inference.clientCA` | removed; the schema refuses it as an unknown value |

No volume and no Secret: the authorities are data. `ci/mtls.yaml` becomes `ci/bound-tokens.yaml`. The chart's
version is raised to 0.6.0 (`appVersion` unchanged; the release process sets it). No cluster test is added: the
value is one configuration key, held by the render test (T-1361), and the behaviour by process-level tests.

## 6. Isolation, permissions, security

No new table and no new route. The two new columns live in tables that already have forced row-level security,
isolation tests and cross-tenant negatives; `test/isolation` loses the two tables and two functions of 8.3 from
its `Spec` and gains the columns in the grants matrix (T-1352). The six certificate permissions are removed; the
issuer permissions are unchanged, and the parity test of built-in roles loses its certificate rows.

Threat model: TB-11, TM-71 to TM-73 and TM-80 are rewritten; TM-74 to TM-79 (cells and move) are unchanged;
TM-81 to TM-85 are new (security model, plan E3).

| ID | Threat | Mitigation | Proof |
|---|---|---|---|
| TB-11 | Entry point: a client certificate at the inference listener | Asked for only when the key is set; the handshake proves possession and nothing else; the certificate is unverified data until a bound token's registration verifies it; it never selects a tenant or a principal | T-1339, T-1346 |
| TM-71 | An authority registered by one tenant is used to satisfy another registration's binding | A chain is verified against the authorities of the token's registration only; pools are per registration and never merged | T-1343 |
| TM-72 | A caller forges a forwarded-certificate header | No header is read as a certificate, with or without a proxy, and none is forwarded to a provider | T-1346 |
| TM-73 | A certificate on the connection (a mesh, a stolen one) changes who a caller is | The certificate is never a credential: a request without a key or a token is refused whatever the connection carries; a key ignores it | T-1346 |
| TM-80 | A certificate outlives its workload, or a connection outlives the certificate | Validity is checked at every request; a certificate alone opens nothing, and the token it must come with is bounded by `tokens.max_lifetime` | T-1343 |
| TM-81 | A stolen bound token is replayed without the certificate, with another certificate, or on the administration listener | `certificate_missing`, `certificate_mismatch`; the thumbprint is in the signed payload; no listener accepts a bound token as bearer | T-1343, T-1345, T-1356 |
| TM-82 | Downgrade: an attacker obtains or replays an unbound token of an issuer whose workloads are meant to bind | `require_certificate_binding` refuses every unbound token of the registration; a malformed `cnf` is refused, not ignored | T-1340, T-1343 |
| TM-83 | A stolen client secret is used at the identity provider to obtain a token bound to the thief's own certificate (an identity provider binds to whatever certificate its own trust store accepts) | The certificate must also chain to the registration's authorities, which are the customer's private authority; the guide recommends `tls_client_auth` at the provider, which ties the client to its certificate | T-1363 (other authority), guide |
| TM-84 | An empty or broken trust configuration falls back to the system's authorities | A registration with no authority refuses every bound token before `crypto/x509` is called; the pool is never nil; no public authority is implied | T-1342 |
| TM-85 | A tenant or the platform weakens a registration (clears the flag, adds an authority) unnoticed | Both members are written under the issuer's write permission and audited with the authority fingerprints; the change is in the tenant's or the platform's audit log | T-1350 |

Canaries: the private keys of the test client certificates, and the thumbprints (base64url and hexadecimal), the
subjects and the SPIFFE names of the test certificates are scanned for in logs, metrics and spans (T-1356,
T-1357); the keys also in the audit log, the usage records and the outputs of the CLI.

Parsers of network input: `confirmation` and `ParseAuthorities` get fuzz targets (T-1341, T-1367), listed in the
Makefile and in the parser table of the security model.

## 7. Test infrastructure and CI

- **`test/testcert`** keeps `IssueClient`, `Bundle` and `ClientFiles` (8.3) and gains
  `CA.IssueIntermediate() *CA` and `Thumbprint(certPEM []byte) string` (the `x5t#S256` value). Keys are generated
  per test; none is in the repository.
- **Signed test tokens.** The token tests of `internal/authn` and `test/e2e` already mint tokens with a local
  key set; their helper gains a `cnf` option.
- **The IdP rig** (`test/idp`, tag `idp`, CI job `idp`). Verified on 2026-12-05 with the rig's Keycloak image
  (`quay.io/keycloak/keycloak:26.8.2`, the digest already pinned in `compose.yaml`; §12):
  - `up.sh` writes two client authorities and four client certificates into `local/idp/clients/` with a new
    small command `test/testcert/cmd/testclient` (authority `one`: `bound-a`, `bound-b`, `workload-x509`; authority
    `two`: `bound-x`; each with the client-authentication usage and its name as the common name), and `client-cas.pem` (both authorities) for Keycloak. File modes as for the server key.
  - `compose.yaml`, service `keycloak`: two more arguments, `--https-client-auth=request` and
    `--https-trust-store-file=/clients/client-cas.pem`, and the volume `../../local/idp/clients:/clients:ro`.
    Keycloak then asks for a certificate, accepts callers without one, and fails the handshake of a certificate
    its trust store does not know.
  - `keycloak-realm.json.tmpl`: two clients besides the existing ones, both with the audience mapper of
    `workload-a`.
    `workload-bound`: `"clientAuthenticatorType": "client-secret"`, `"secret": "@SECRET_BOUND@"`,
    `"attributes": {"tls.client.certificate.bound.access.tokens": "true"}`.
    `workload-x509`: `"clientAuthenticatorType": "client-x509"`, `"attributes":
    {"tls.client.certificate.bound.access.tokens": "true", "x509.subjectdn": "CN=workload-x509",
    "x509.casubjectdn": "<subject of authority one>", "x509.allow.regex.pattern.comparison": "false"}`.
  - `local/idp/env` gains the paths of the client files and `PANDOKOS_TEST_IDP_KEYCLOAK_SECRET_BOUND`.
  - Hydra and authentik are not changed: neither advertises
    `tls_client_certificate_bound_access_tokens` (T-1365 holds it).
  - The test's Pandokos process serves the inference listener over TLS with the key set; the tests of the rig
    that exist keep using plain HTTP on their own process.
- **Topology** (`test/topology`): `World.Start` gains the inference TLS files and the key, for T-1359.
- **SDK** (`test/sdk`, nested module; Python and TypeScript suites): one test per family and language with the
  SDK's own HTTP client option carrying the client certificate and a bound token as the API key (T-1360).
- **CI** (`ci.yml`; the release workflows are not touched): no new job. The `idp` job runs the new tests through
  `make test-idp`; the fuzz targets join the short fuzz step.
- **Not runnable where the implementer works:** the cluster suite and the image; neither gains a test here.

## 8. Decisions

| # | Decision | Reason | ADR |
|---|---|---|---|
| D-1 | A client certificate is never a credential: the scopes, mappings, the literal and the precedence rule of 8.3 are removed without a trace in the product; only tokens are bound, never keys | Maintainer's decisions 1 and 2: the certificate path put a PKI in the place of the credential system | 0087 (supersedes 0086) |
| D-2 | Migration `0020` drops the certificate tables and declares `compatible-from 20` | L-24 allows a drop only at the migration's own version; no released binary was built for schema 18 or 19, and v0.3.0 cannot roll onto any newer schema, so no upgrade path loses anything (§5.2) | 0087 |
| D-3 | The authorities are a PEM bundle in a column of each registration, zero to eight certificates, with a read-only description beside it in the API | Decision 4: authorities belong to the issuer; a bundle is the form every authority is distributed in; a column needs no new table, policy or trigger | 0087 |
| D-4 | The listener requests a certificate (`tls.RequestClientCert`) with no authority list, behind `listeners.inference.tls.request_client_certificate`, default off | The authorities are not known before the token is read; off by default so that no installation's handshake changes unasked | 0087 |
| D-5 | The chain is verified on every request, against the authorities of the token's registration only, and never cached | Decision 4 ("no mixing across issuers", "validity on every request"); the cost is that of one more signature check | 0087 |
| D-6 | The binding check is the last step of the token path | Every binding failure is then audited in the tenant's log with the registration and the subject, in both kinds of registration | 0087 |
| D-7 | `cnf.x5t#S256` is enforced whenever present; a malformed `cnf` is refused; a `cnf` without `x5t#S256` is an unbound token | Decision 4; a bound-looking token must not degrade; other confirmation methods are not implemented and were accepted as bearer until now (O-2) | 0087 |
| D-8 | The certificate comes from the TLS connection Pandokos ended; no header is read as one | 8.3 D-22 stands: a header is safe only if the gateway can prove who set it | 0087 |
| D-9 | `client_max_lifetime` is removed with `client_ca_file` | It bounded a credential that is gone; the token's lifetime bounds what a stolen pair can do, and certificate lifetimes are the authority's policy (§5.4) | 0087 |
| D-10 | The administration listener asks for no certificate; a bound token is refused there | A bound token must never be accepted as bearer; client certificates on the administration listener are a separate feature nobody asked for (O-1) | 0087 |
| D-11 | No revocation list and no OCSP | 8.3 D-23 stands; the controls are the token's lifetime, the registration's authorities, the subject mapping and the service account | 0087 |
| D-12 | A leaf is verified for client authentication with the semantics of `crypto/x509`: an extended key usage, when present, must include it | RFC 5280; a stricter rule would refuse the default certificates of common private authorities | 0087 |
| D-13 | No new permission: the issuer's write permission writes both members; the six certificate permissions go | The members are part of the registration; a second permission would split one decision | 0087 |
| D-14 | A tenant sees the flag of a platform-level registration that lists it, not its authorities | The tenant must know that its tokens need binding; the authorities are the platform's configuration | 0087 |
| D-15 | The ledger gains one nullable boolean, `usage_record.certificate_bound`, shown by the usage record API and the tenant export | Decision 4 allows "bound yes or no"; a column is the smallest place that answers "which requests were sender-constrained"; a new principal kind would split reports | 0087 |
| D-16 | Binding is supported and tested end to end with Keycloak; Hydra and authentik stay supported without binding | Decision 6; their discovery documents do not advertise the capability (T-1365) | 0087 |
| D-17 | Nothing of a client certificate in telemetry; the audit log holds the reason and the subject of the token, and authority fingerprints only on administrative changes | Decision 4, ADR 0055 | 0087 |
| D-18 | Introspection is not built, so `cnf` in an introspection response does not arise | Pandokos validates JWTs only (sprint 4.1) | — |
| D-19 | The chart carries one boolean; no cluster test is added | Authorities are data; the key is held by a render test and the behaviour at process level | — |

## 9. Tests

Levels: **U** unit; **D** needs the test database; **M** several processes (`test/topology`); **C** two cells
(`test/cells`); **S** the SDK suites; **H** chart render; **I** the IdP rig (tag `idp`, CI job `idp`; runs here);
**R** repository test. IDs continue from T-1337 and T-R121.

### New tests

| ID | Test | Level | Asserts | Requirement |
|---|---|---|---|---|
| T-1338 | `config.TestRequestClientCertificateKey` | U | Default `false`; needs the listener's certificate and key; refused on `listeners.admin`; scope `installation`; in the settings fingerprint; `client_ca_file` and `client_max_lifetime` are unknown keys | IAM-15 |
| T-1339 | `server.TestClientCertificateRequested` | U | Key set, TLS 1.2 and 1.3: no certificate connects; a certificate of any authority, expired or without client usage connects with `PeerCertificates` set and `VerifiedChains` empty; a certificate without its key fails the handshake; a resumed session keeps the leaf; no authority names in the request. Key unset: the client's certificate callback is never called. The administration and health listeners never ask | IAM-15 |
| T-1340 | `authn.TestConfirmationClaim` | U | The table of §5.5: absent; valid; 42 and 44 characters; padding; standard base64 alphabet; not a string; `cnf` not an object; duplicate member; only `jkt` (unbound); `jkt` and `x5t#S256` (bound) | IAM-16 |
| T-1341 | `authn.FuzzConfirmationClaim` | U (fuzz) | Never a panic; bound implies a 32-byte thumbprint that encodes back to the member | IAM-16 |
| T-1342 | `authn.TestVerifyClientCertificate` | U | Right authority; other authority; an intermediate sent with the leaf and the root registered; the intermediate registered and the root not; a missing intermediate; nine intermediates; server-only usage refused; no usage extension accepted; expired authority; expired intermediate; an empty bundle refuses without calling `crypto/x509` (TM-84); two authorities during a rotation | IAM-15 |
| T-1343 | `authn.TestTokenBinding` | D | The table of §5.5 step 15, for a tenant-bound and a platform-level registration: each outcome with its reason; `CertificateBound`; a bound token with a matching certificate of another registration's authority is `certificate_untrusted` (TM-71); expiry at request time on a kept connection; each failure is in the tenant's audit log with the registration and the subject and without thumbprint; an unmapped subject with a wrong certificate is `subject_not_mapped`; a key with any certificate authenticates as without | IAM-16 |
| T-1344 | `authn.TestBindingFollowsTheRegistration` | D | Flag set, authority removed, authority replaced: effective at once after the notification, and within the cache lifetime without it; a stored bundle that does not parse is unavailable, not accepted | IAM-16 |
| T-1345 | `authn.TestBoundTokenWithoutConnection` | D | `Authenticate` (the administration listener's path, role admin): a bound token is `certificate_missing`; an unbound token of a requiring registration is `certificate_binding_required`; an unbound token of another registration passes | IAM-16 |
| T-1346 | `gateway.TestPeerCertificates` | U | The handler passes the connection's peer certificates and nil without TLS; a request with no credential header is `malformed` with or without a certificate; the string `client-certificate` is an ordinary malformed credential; `Client-Cert`, `Client-Cert-Chain`, `X-Forwarded-Client-Cert`, `X-SSL-Client-Cert` are not read and not sent to the provider, in every family | IAM-15 |
| T-1347 | `gateway.TestLedgerRecordsBinding` | U | The usage record of a bound token has `certificate_bound` true, of an unbound token false, of a key none; M17 carries `pandokos.authn.binding` for accepted tokens only | IAM-16 |
| T-1348 | `ledger.TestCertificateBoundColumn` | D | The row is written and read with the three values; the constraint refuses a value on a `service_account` row; the usage record API and the usage export show the member | IAM-16 |
| T-1349 | `migrations.TestUpgrade0020` | D | On a database at 19 with a scope, a mapping, issuers and usage: after `0020` the two tables and five functions are gone, the three columns and four constraints exist, the grants of §5.2 and no others changed, `compatible_from` is 20, the data and privileges of every other table are unchanged, both erasure functions run and name no certificate table, issuers have the defaults; from 17 the chain 18, 19, 20 applies; a second run changes nothing; the lint (L-24) accepts the file | OPS-13 |
| T-1350 | `admin.TestIssuerCertificateBinding` | D | Both kinds of registration: create, update, get, list with the three members; every row of the validation table with its field and message; the canonical form and an idempotent second write without audit row; the flag without authority refused in create, in update, and when the bundle is emptied; both in one request accepted; audit detail with fingerprints and no PEM; idempotency keys; the reader roles read, only the write permission writes | IAM-16 |
| T-1351 | `admin.TestTenantViewOfPlatformIssuer` | D | `listTenantPlatformIssuers` shows the flag and never the authorities | IAM-16 |
| T-1352 | `isolation.TestIssuerBindingColumns` | D | The `Spec` without the certificate tables and functions; column grants of the two members (admin writes, gateway reads, worker neither); tenant A cannot read or change the members of B's registration (API and SQL); the platform's registration is not writable in a tenant's session | TEN-02 |
| T-1353 | `main.TestIssuerBindingFlags` | D | The four flags on both commands against a running instance; exclusive pairs exit 2; several files; `get` text and JSON; `certificate-scope` and `certificate-mapping` are unknown commands | IAM-16 |
| T-1354 | `declare.TestIssuerBindingMembers` | D | Plan and apply of both members in both documents; idempotent with a non-canonical bundle; omitted means not managed; `certificate_scopes` and `certificate_mappings` refuse the document | IAM-16 |
| T-1355 | `tenantexport.TestIssuerBindingMembers` | D | The members in `token_issuers.ndjson`, the flag in `platform_issuers.ndjson`, `certificate_bound` in `usage_records.ndjson`; the schema; no certificate member; version 1 | IAM-16 |
| T-1356 | `e2e.TestCertificateBoundToken` | D | The real binary with the key set: chat and stream in both families over HTTP/1.1 and HTTP/2 with a bound token and its certificate; the usage record says bound; the four refusals (no certificate, another certificate of the same authority, a certificate of another authority, an unbound token under the flag) are `401` with a body equal to that of a wrong token; a kept connection serves two tokens; canary on the client key | IAM-16 |
| T-1357 | `e2e.TestNoCertificateDataInTelemetry` | D | After accepted and refused bound requests: no log line, metric or span holds a thumbprint (base64url or hexadecimal), a subject, a SPIFFE name or a serial of a client certificate, or an authority fingerprint | IAM-16 |
| T-1358 | `e2e.TestBoundTokenWithTheKeyOff` | D | Key unset: keys and unbound tokens work; a bound token is `401` with `certificate_missing` in the log; no start line | IAM-15 |
| T-1359 | `topology.TestBindingChangeAcrossProcesses` | M | The flag set, or the authority removed, through the administration process: every gateway refuses within the bound | IAM-16 |
| T-1360 | `sdk.TestCertificateBoundToken` (Go, Python, TypeScript) | S | OpenAI and Anthropic SDKs with a bound token as the key and the certificate on the SDK's HTTP client: a chat completes; the same token without the certificate is the SDK's authentication error | IAM-16 |
| T-1361 | `chart.TestRequestClientCertificate` | H | The value sets the key in gateway and `single` pods only; `true` without `tls.inference.secret` is refused; the key inside `config` is refused; `tls.inference.clientCA` is refused; `ci/bound-tokens.yaml` renders | IAM-15 |
| T-1362 | `telemetry.TestBindingInTheReference` | U | The five reasons and `pandokos.authn.binding` are in the metric reference; `certificate` is not a kind; M76 and M77 stay | IAM-16 |
| T-1363 | `idp.TestKeycloakCertificateBoundToken` | I | `workload-bound` with `bound-a`: the token carries `cnf.x5t#S256` equal to the certificate's thumbprint and a chat through Pandokos succeeds, with the registration's authority `one` and the flag set. The same token with `bound-b` (same authority): refused. A token obtained with `bound-x` (authority `two`) and presented with `bound-x`: refused. The token without a certificate: refused. `workload-x509` (`tls_client_auth`): accepted with its certificate. Each refusal `401`, with its reason in the log and the audit row | IAM-16 |
| T-1364 | `idp.TestUnboundIssuersAndTheFlag` | I | Tokens of Hydra, of authentik and of Keycloak's `workload-a` are accepted as before on the listener with the key set; with the flag set on their registration (and an authority) each is refused, `certificate_binding_required`; cleared, accepted again | IAM-16 |
| T-1365 | `idp.TestBindingInDiscovery` | I | Keycloak's discovery document has `tls_client_certificate_bound_access_tokens: true` and `tls_client_auth` among the token endpoint methods; Hydra's and authentik's have neither. A change fails the test and with it the guide's table | IAM-16 |
| T-1366 | `authn.TestParseAuthorities` | U | Every rule of the validation table with its typed error; the canonical form is stable; CRLF, leading text, a private key block, a header, trailing data | IAM-16 |
| T-1367 | `authn.FuzzParseAuthorities` | U (fuzz) | Never a panic; what parses has a canonical form that parses to the same certificates and satisfies the column's constraint | IAM-16 |
| T-1368 | `lifecycle.TestErasureAfter0020` | D | A deleted tenant leaves no registration; the residue check names no certificate table and counts a left-over registration | TEN-02 |
| T-R122 | `repo.TestNoCertificateCredential` | R | Outside `docs/history`, `planning/`, ADR 0086, the two migrations and the release notes, no file holds `certificate_scope`, `certificate_mapping`, `certificate-scope`, `certificate-mapping`, `CertificateScope`, `CertificateMapping`, `client-certificate`, `client_ca_file`, `clientCA`, `client_max_lifetime`, `KindCertificate`, `AuthenticateCertificate`; `docs/operations/mutual-tls.md` does not exist and nothing links to it | IAM-15 |
| T-R123 | `repo.TestBoundTokensGuide` | R | The guide names the key, the two members, the CLI flags and exactly the reasons of §5.6 that the code has; its table of identity providers names the versions pinned in `test/idp/compose.yaml`; the files it names exist | IAM-16 |
| T-R124 | `repo.TestRequirementsAndRoadmapAgree` | R | IAM-15 and IAM-16 have the texts of §3 and priority S; the exclusions row and SEC-02 name IAM-16; the roadmap has 8.3 and 8.4 under v0.4.0 and no "certificate-bound tokens" after 1.0 | SEC-02 |

### Removed tests of sprint 8.3 (the files are deleted)

| 8.3 ID | File | Replaced by |
|---|---|---|
| T-1315 | `internal/config/client_ca_test.go` | T-1338 |
| T-1316, T-1317 | `internal/authn/certificate_test.go`, `certificate_fuzz_test.go` (and the fuzz target in the Makefile) | T-1340 to T-1342, T-1366, T-1367 |
| T-1319 | `test/isolation/certificates_test.go` | T-1352 |
| T-1320 | `internal/store/certificate_scope_db_test.go`, `internal/store/queries/certificates_db_test.go` | — (the tables are gone; T-1349) |
| T-1321 | `internal/authn/certificate_db_test.go`, `certificate_helpers_db_test.go`, `internal/resolver/failures_certificate_db_test.go` | T-1343 to T-1345 |
| T-1322 | `internal/gateway/credential_selection_test.go`, `credential_explicit_test.go` | T-1346 |
| T-1323 | `internal/server/client_cert_test.go` | T-1339 |
| T-1324, T-1333 | `test/e2e/mtls_test.go` | T-1356 to T-1358 |
| T-1325 | `test/sdk/client_certificate_test.go`, `test/sdk/python/test_client_certificate.py`, `test/sdk/ts/client_certificate.test.mjs` | T-1360 |
| T-1326, T-1327 | `internal/admin/certificate_scopes_db_test.go`, `certificate_mappings_db_test.go`, `certificate_audit_db_test.go` | T-1350, T-1351 |
| T-1328 | `cmd/pandokos/certificates_db_test.go`, `internal/cli/certificates_test.go` | T-1353 |
| T-1329 | `internal/declare/certificates_test.go` | T-1354 |
| T-1330 | `internal/tenantexport/certificates_test.go` | T-1355 |
| T-1331 | `internal/lifecycle/certificate_db_test.go` | T-1368 |
| T-1332 | `test/topology/certificate_revocation_test.go` | T-1359 |
| T-1335 | `test/chart/client_ca_test.go` | T-1361 |

### Changed tests

- **T-1288** (`authn/pin_db_test.go`) and **T-1293** (`test/cells/silo_test.go`): the certificate case is removed;
  key and token cases stay. **T-1334** (`telemetry`): the `certificate` kind is removed (T-1362 holds the rest).
- **T-1318** (`upgrade_0019_db_test.go`): unchanged; it migrates to 19.
- **T-1296, T-R118** (`tenantmove` inventory and the move guide's table): two tables fewer. **T-1310**: a
  platform-level registration that differs in a new column refuses the import.
- **T-R120** (`repo.TestThreatModelRows`): TB-11 and TM-71 to TM-85.
- **T-R114** (`repo.TestRollingRule`): passes with `K` 20 for `0020`, no change expected.
- `test/isolation`: `spec.go`, `lint_test.go`, `erasure_test.go`, `platform_test.go`, `tenant_open_test.go`,
  `api_test.go` lose the two tables and the two functions; `cell_other_tenants` stays.
- `test/dbtest/lifecycle.go` (the populated tenant) and `test/apitest/calls.go`: no certificate rows or paths.
- `internal/admin`: `admin_db_test.go`, `closed_tenant_db_test.go`, `escalation_db_test.go`,
  `grant_classification_test.go`; `internal/adminapi/adminapi_test.go`; `internal/authz` tests and
  `testdata/roles.golden`: ten operations and six permissions fewer.
- `internal/gateway` (`gateway_test.go`, `pipeline_test.go`, `observation_test.go`) and every fake
  authenticator: the three-argument `Authenticate`.
- `internal/config/config_test.go`, `internal/telemetry` (`expect_test.go`, `request_test.go`),
  `internal/declare` and `internal/tenantexport` tests (kinds), the OpenAPI drift test, the route-permission
  inventory, the configuration, log, metric and permission references, the authentication reason inventory.
- `test/e2e/e2e_test.go` and the other tests that expect `schema is at version 19`: 20 (and one more line of
  `migrate` output).
- `test/chart`: `TestChartFiles` and `ciFiles` (`bound-tokens.yaml` for `mtls.yaml`).
- `test/idp/idp_test.go`: `TestMain` reads the new settings; the existing tests are unchanged.
- `test/upgrade`: `make next-binary` and `NEXT=incompatible make next-binary` are regenerated after `0020`.

### Requirement coverage

| Requirement | Tests |
|---|---|
| IAM-15 | T-1338, T-1339, T-1342, T-1346, T-1358, T-1361, T-R122 |
| IAM-16 | T-1340, T-1341, T-1343 to T-1345, T-1347, T-1348, T-1350, T-1351, T-1353 to T-1357, T-1359, T-1360, T-1362 to T-1367, T-R123 |
| Touched: TEN-02, OPS-13, SEC-02 | T-1352, T-1368; T-1349; T-R120, T-R124 |

## 10. Definition of done for this sprint

- [ ] IAM-15 and IAM-16 are met as rewritten and each test of §9 exists and passes; the removed tests are
      deleted and the changed ones changed as listed.
- [ ] T-R122 passes: nothing of the certificate as a credential is left outside the frozen history.
- [ ] Migration `0020` is the SQL of §5.2, declares `compatible-from 20`, passes L-24 and the schema lint;
      `migrations.sum`, the sqlc output and both next-schema builds are regenerated.
- [ ] No new route; the issuer routes keep their permissions and cross-tenant negative tests, and the new
      members have theirs (T-1352).
- [ ] No log line, metric or span carries anything of a client certificate (T-1357); the canary tests pass with
      the client private keys in the set.
- [ ] The IdP tests pass here and in CI: Keycloak binds end to end; Hydra and authentik are accepted unbound and
      refused under the flag.
- [ ] ADR 0087 is written and 0086 is `superseded`; the history lines of the header are made.
- [ ] `docs/operations/certificate-bound-tokens.md` exists and `mutual-tls.md` is gone; the tokens, TLS,
      load-balancer, Kubernetes, configuration, usage, audit, roles, export, declarative, database, cells and
      move pages; the configuration, log, metric, permission, CLI and API references; the security model
      (TB-11, TM-71 to TM-85, SEC-02); the requirements; the roadmap; the epic; the draft notes of v0.4.0.
- [ ] The OpenAPI specification is current; the chart is 0.6.0 and `make chart-lint` passes.
- [ ] `make lint`, `make vuln`, `make test` and `make test-idp` pass here; the `compose`, `kind`, transit and
      SDK suites pass in CI, and the pull request says which ran only there.
- [ ] Release workflows untouched; no pin, digest or version added that was not verified by its command.

## 11. Consequences for later sprints

- **Release v0.4.0** contains all of epic 8, sprints 8.3 and 8.4 included (option A). Its notes say: cells and
  the tenant move; certificate-bound tokens need TLS to end at Pandokos and are verified with Keycloak; the
  upgrade from v0.3.0 is stop, migrate, start (migrations `0018` to `0020`). The four sentences 8.3 parked for
  v1.0 are reconsidered in plan E6: two are deleted, two move into the notes.
- **After v0.4.0** `test/upgrade/PREVIOUS` moves to it and "one release back" is schema 20.
- **10.1 (performance)**: measures the cost of the binding check per request and of the certificate request on
  the handshake; a cache of verified chains is the option if it shows.
- **10.2 (assessment)**: the binding check, the authority parser and the claim parser are review subjects; the
  two fuzz targets join the long runs.
- **Later, not planned**: client certificates and bound tokens on the administration listener (O-1); a forwarded
  certificate from an authenticated proxy; a warning before an authority expires (O-5); binding for an identity
  provider that gains the capability needs no code, only a row in the guide and a rig case.

## 12. Risks and open points

### What was verified while designing

| Fact | How |
|---|---|
| The design's base | `git rev-parse --short origin/main` → `c9551e4`; `git diff c9551e4 HEAD` empty. Highest IDs by `grep`: T-1337, T-R121, TM-80, TB-11, M77, L-24, ADR 0086, migration 0019 |
| No released binary uses schema 18 or 19 | `git tag` → last `v0.3.0`; `git ls-tree v0.3.0 internal/store/migrations/sql/` ends at `0017`; `test/upgrade/PREVIOUS` pins v0.3.0 |
| L-24 and the rolling rule accept `K` equal to the version | ADR 0082 points 1 and 5; `test/repo/rolling_rule_test.go` |
| Migration `0020` (§5.2, whole file) applies as `pandokos_owner` on schema 19 holding a certificate scope | PostgreSQL 16.16 (the test image), through `dbtest` |
| After it no relation or function with `certificate` in its name is left; `tenant_residue()` runs in a tenant's session | the same database |
| The flag without an authority, and emptying the bundle under the flag, violate `…_binding_needs_authority`; nine certificates, text between blocks, a private key block, a missing final line feed and CRLF violate `…_client_authorities_format`; one and eight certificates pass; a platform registration likewise | the same |
| The new column grants are exactly those of §5.2; `usage_record.certificate_bound` is nullable and present on the parent and every partition | `information_schema.column_privileges`, `information_schema.columns` |
| The two function bodies of §5.2 equal those of `0017` and differ from `0019` only in the certificate lines | `diff` of the three files |
| `tls.RequestClientCert` without `ClientCAs`: no certificate connects; a certificate of any authority, with server usage only, or expired completes the handshake with `PeerCertificates` set and `VerifiedChains` empty | Go 1.26.0, TLS 1.2 and 1.3, a scratch test |
| A certificate presented with another key fails the handshake (`tls: invalid signature by the client certificate`) | the same |
| A resumed session keeps `PeerCertificates` (`DidResume` true, same thumbprint) | the same, both versions |
| `Verify` with the registration's pool, the client usage and the current time accepts the right authority and refuses another authority, server-only usage and an expired leaf; an empty non-nil pool refuses | the same |
| Pandokos has no token introspection | `grep -ri introspect`: only the tokens guide ("what is not there") and the 4.1 design |
| Keycloak 26.8.2 (`quay.io/keycloak/keycloak@sha256:7e66a96e…38b3`, the rig's pin) starts with `--https-client-auth=request --https-trust-store-file=<PEM of two authorities>` and still serves callers without a certificate | a standalone container with the rig's other arguments |
| Its discovery document has `tls_client_certificate_bound_access_tokens: true` and `tls_client_auth` | `curl` of `.well-known/openid-configuration` |
| A client with `client-secret` and the attribute `tls.client.certificate.bound.access.tokens` gets, with a client certificate, a token whose `cnf.x5t#S256` equals `base64url(SHA-256(DER))` of that certificate (computed with `openssl`), lifetime 300 s; without a certificate the token endpoint answers `invalid_request` | the same container, `client_credentials` |
| The same client with a certificate of the second authority in the trust store gets a token bound to that certificate (TM-83; the "other authority" case of T-1363) | the same |
| A client with `client-x509`, `x509.subjectdn`, `x509.casubjectdn` and `x509.allow.regex.pattern.comparison: false` gets a bound token with the matching certificate and `invalid_client` with another certificate of the same authority | the same |
| A certificate of an authority outside Keycloak's trust store fails Keycloak's handshake | `curl` with a self-signed certificate |
| Hydra v26.2.0 and authentik 2026.8.7 do not advertise the capability | given by the maintainer from the rig (2026-12-05); not repeated here; T-1365 holds it |

### Not verified

- No Go of this design was compiled. The exact shape of `issuerPatch.diff` for the two members, of the fake
  authenticators and of the sqlc output is the implementer's (plan A).
- The full rig with the changed `up.sh`, `compose.yaml` and realm template: only Keycloak was run, standalone,
  with a hand-written realm. Check: `make idp-up && make test-idp` in part D.
- That authentik's and Hydra's discovery documents lack the two members: taken from the maintainer's check.
  Check: T-1365.
- The Python and TypeScript SDKs' HTTP client options for a client certificate: 8.3's tests used them with the
  literal key and are the starting point. Check: T-1360 in CI.
- The migration on PostgreSQL 17 to 19: only 16.16 was used. Check: the nightly matrix.
- That the schema lint accepts `0020` as written (L-12 column grants). Check:
  `go test ./test/isolation/... ./internal/store/migrations/...` after step C1.
- The chart render and the cluster suite (neither runs here). Check: `make chart-lint` where the tools are, and
  CI.
- How `tenantmove` compares a platform-level registration at the destination (whole row or named columns).
  Check: read `internal/tenantmove/import.go` in step C6 before changing T-1310.

### Risks

- **R-1 (high impact): something of the certificate credential survives the removal** and still authenticates.
  Mitigation: removal is steps C1 to C6, before any new code; T-R122 greps the tree; T-1346 asserts that a request
  without a credential is refused whatever the connection carries; the tables are gone, so a forgotten query
  fails loudly.
- **R-2: TLS ends before Pandokos** in most Kubernetes installations (an L7 ingress), and then no token can be
  bound. Nothing in the product can change that; the guide says it first, and `certificate_missing` names it.
- **R-3: the identity provider binds to any certificate its trust store accepts** (verified with Keycloak and a
  client secret). The registration's authorities are the control at Pandokos (TM-83); the guide's reference uses
  `tls_client_auth` and a trust store with the private authority only.
- **R-4: certificate renewal breaks tokens in flight.** A token bound to the old certificate is
  `certificate_mismatch` after the workload switches. Short token lifetimes (Keycloak: 300 s) make the window
  small; the guide says to fetch a token after each renewal.
- **R-5: asking every client for a certificate disturbs a client.** The key is off by default; a client
  without a certificate answers the request with none (verified with Go's client and `curl`). Browsers may
  prompt, and the inference listener is not for browsers.
- **R-6: an authority expires unnoticed** and every bound token of the registration is refused. The API shows
  `not_after` and the guide says to watch it; a warning is O-5.
- **R-7: the cost of a chain verification per request.** Expected to be small next to the provider call;
  measured in 10.1; a cache is the fallback.
- **R-8: size of the removal** (about a hundred files touched). Mitigation: the plan removes by layer with the
  suite green after each step, and the new path is five steps on top.
- **R-9: a development database loses its scopes and mappings** when `0020` runs. Intended; nothing released
  holds such rows.

### Open points (none blocks parts A and B)

| # | Question | Recommendation |
|---|---|---|
| O-1 | Bound tokens on the administration listener (`tokens.admin_listener`): refuse them (D-10), or add `listeners.admin.tls.request_client_certificate`? | Refuse, for v1.0. Automation that administers with tokens uses a registration that does not require binding. The second option is small later (the check is the same function) but adds a handshake change to the listener people's browsers use |
| O-2 | A token whose `cnf` has no `x5t#S256` (for example a DPoP-bound token, `jkt`): treat as unbound (D-7), or refuse as "bound by a method not supported"? | Unbound, as today: refusing would change the behaviour of v0.3.0 for tokens that work now, and DPoP is an exclusion. `require_certificate_binding` refuses them where it matters |
| O-3 | The release column of IAM-15, IAM-16, OPS-06 and OPS-07 in the requirements, now that v0.4.0 delivers them: R4, or left at R5? | R4, by the document's own rule; the R4 and R5 summary rows and acceptance paragraphs move the two sentences with them |
| O-4 | `certificate_bound` also in the `usage.recorded` event and as a dimension of reports? | Not now: the event's payload is built by a function of `0017` and its schema is versioned; add it when a consumer asks |
| O-5 | A warning before an authority of a registration expires (a job that writes an audit event or a platform event; a metric would carry tenant data) | Not in this sprint; `not_after` is in the API and the guide tells the operator to watch it |

### Maintainer decisions on the open points (2026-12-05)

| Point | Decision |
|---|---|
| O-1 | Bound tokens are refused on the administration listener for v1.0; no certificate request there |
| O-2 | A `cnf` without `x5t#S256` counts as unbound; `require_certificate_binding` refuses it where it matters |
| O-3 | IAM-15, IAM-16, OPS-06 and OPS-07 move to R4 (delivered by v0.4.0) |
| O-4 | `certificate_bound` stays out of `usage.recorded` and the reports for now |
| O-5 | No expiry warning job in this sprint; `not_after` is in the API and the guide tells the operator to watch it |

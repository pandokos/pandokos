# Pandokos — Product Requirements

- Version: 0.4 (2026-12-10)
- Status: baseline for design and planning
- Supersedes: the preliminary statement of work (SOW 0.1). Section 9 lists what changed and why.

This document says **what Pandokos must guarantee**. How it does so is described in the
[architecture](../architecture/overview.md) and justified in the [decision records](../adr/).
When the work is planned, each sprint names the requirement IDs it delivers
([planning](../../planning/README.md)).

## 1. Product in one paragraph

Pandokos is a self-hostable, multi-tenant LLM proxy. It sits between calling applications and
model providers and is the single place where callers are authenticated, the tenant of a request
is established, the provider credential is chosen and injected, limits are enforced, and usage is
measured. Tenants bring their own provider keys (BYOK). From v0.5 every tenant belongs to an **organization**, the
customer of the platform that creates and administers its tenants. Success is not measured by the number of providers or features, but by whether the
product is **a secure, verifiable, multi-tenant boundary between callers and LLM infrastructure**.

## 2. Principles

These are constraints on every requirement and every design decision.

1. **Multi-tenant by default.** Isolation is a property of the product, not an option. A
   single-tenant installation is the same product with one organization and one tenant.
2. **Defence in depth.** Authentication, application authorization, database row-level security
   and secret encryption each hold on their own.
3. **The tenant is never taken on trust.** It derives from a verified credential or a server-side
   association, never from a header or parameter the caller controls.
4. **Not an identity provider.** Pandokos federates with external IdPs. Its own credentials are
   virtual keys for technical identities and minimal local accounts for signing in to its
   administration API.
   It never authenticates people on behalf of other systems.
5. **Secrets are write-only.** A provider credential can be written, replaced and revoked, never
   read back.
6. **Least privilege**, including for the platform administrator and for the product's own
   processes and database roles.
7. **Auditable.** Sensitive operations and model calls leave verifiable evidence.
8. **No content.** Prompts and completions are not stored, logged or exported. There is no
   switch that turns this on.
9. **Control plane and data plane are separate** concerns, with separate network exposure.
10. **Operable anywhere.** A single container with PostgreSQL is a complete installation.
    Kubernetes is supported, never required.
11. **Every call is measured and priced.** The price is an estimate; the provider's invoice is
    the authority.
12. **Transparent proxy.** Provider APIs are forwarded as they are. Pandokos does not translate
    between providers, retry, fall back or balance load on the caller's behalf.

### Non-goals

Pandokos is not, and must not grow into: an identity provider; an agent, workflow or conversation
framework; a prompt manager or prompt store; a semantic cache; a content moderation or guardrail
engine; a router that picks models, falls back or load-balances; a translator between provider
APIs; a billing, invoicing or payment system; a model host; a general-purpose API gateway.

## 3. Glossary and actors

| Term | Meaning |
|---|---|
| Platform | One installation of Pandokos, run by an operator |
| Organization | A customer of the platform. It owns tenants, users, service accounts, token issuers, ceilings on its tenants, an audit log and a key-encryption key. It administers and never calls a model |
| Tenant | An isolated workspace of an organization: the unit of isolation of data, secrets, limits and usage, and the only place where models are called |
| Platform admin | Privileged identity of the platform; belongs to no organization and no tenant |
| User | A person, authenticated by an external IdP or by a local account. A user belongs to one level (platform, organization or tenant) and holds roles there |
| Local account | A username and password kept by Pandokos for one user, valid only for signing in to the administration API |
| Session | What a person obtains by signing in. It is accepted only by the administration API |
| Service account | A non-human identity owned by the platform, by one organization or by one tenant. A service account of an organization or of the platform only administers |
| Virtual key | A credential issued by Pandokos to a service account. It is not a provider key |
| Trusted issuer | An external token issuer (IdP, workload identity) whose signed tokens Pandokos accepts. Registered by an organization, or by the platform for its own programs |
| Sign-in identity provider | The OpenID Connect provider a person is sent to in order to sign in. Not a trusted issuer, which serves programs |
| Provider | An external supplier of model APIs |
| API family | A wire protocol shared by one or more providers (for example the OpenAI API) |
| Provider credential | The secret Pandokos uses to authenticate to a provider |
| BYOK | The tenant supplies the provider credential and pays the provider directly |
| Control plane | Administration and configuration |
| Data plane | Receiving, authorizing, forwarding and measuring inference requests |
| Vault | The function that stores and uses encrypted secrets |
| Cell | A group of data-plane instances with their database. Pool cells are shared by many organizations; a silo cell serves one organization (until v0.4, one tenant) |

Actors: platform admin, platform auditor; organization admin, organization auditor, organization billing; tenant owner, tenant admin,
credential manager, usage viewer, auditor, developer; service accounts; and the external systems:
provider, identity provider, event receiver (for example a billing system), telemetry collector.

## 4. Releases

Requirements are assigned to the release that first delivers them.

| Release | Theme | What a user can do at the end |
|---|---|---|
| **R1 — v0.1** | Core BYOK | Run one container with PostgreSQL, create tenants and virtual keys, store BYOK credentials, call OpenAI and Anthropic through stock SDKs with streaming, and read a usage record with cost for every call |
| **R2 — v0.2** | Governance | Enforce rate limits and budgets, sign in to the administration API with a local account or an external IdP, manage roles, read reports, delete a tenant cleanly |
| **R3 — v0.3** | Ready to operate | Deliver usage events to an external system, keep the key-encryption key in an external service, rely on a reviewed threat model, a tested restore and a stated upgrade policy |
| **R4 — v0.4** | Scale-out | Run several replicas, deploy on Kubernetes, dedicate a cell to a tenant, bind tokens to client certificates |
| **R5 — v0.5** | Organizations | Let a customer administer its own tenants: the platform creates an organization with its first administrator, and the organization creates its tenants, registers its token issuers, sets ceilings, reads usage totals and audits its own work; an organization has a key-encryption key of its own and lives in one cell |
| **R6 — v1.0** | Hardening | Rely on an independent security assessment and measured performance, organization level included |

**Unscheduled.** More providers (Gemini and Azure OpenAI as tier 2 of CAT-02, tenant-supplied endpoints in CAT-03,
model aliases CAT-07 and the unified endpoint GW-15) were taken out of the plan to 1.0 on 2026-12-10 by the
maintainer, with no target date; their *Rel* column reads "unscheduled".

Priority: **M** must, **S** should, **C** could. The *Source* column traces each requirement to
SOW 0.1; *new* marks requirements added in this revision.

## 5. Requirements

### 5.1 Tenancy and isolation

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| TEN-01 | Every tenant-owned resource carries its tenant. Platform-global data is stored separately and governed by explicit policies | M | R1 | MT-01, MT-13 |
| TEN-02 | The tenant of a request derives only from the verified credential or a server-side association. A tenant identifier supplied by the caller neither establishes nor overrides it | M | R1 | MT-03, AUTHZ-03 |
| TEN-03 | A missing or unverifiable tenant context rejects the request. There is no default or global fallback | M | R1 | MT-02, MT-05 |
| TEN-04 | Tenant data is protected by row-level security in the database, in addition to application checks. A missing application filter must not be enough to expose another tenant's rows | M | R1 | MT-08, MT-10, MT-11, DB-05 |
| TEN-05 | Runtime database roles own no tables and cannot bypass row-level security. Schema changes use separate credentials | M | R1 | MT-09, DB-06 |
| TEN-06 | Isolation holds uniformly for APIs, vault, audit, usage, limit counters, caches, exports and background jobs. A job carries the tenant and the identity that originated it; there is no unscoped system identity | M | R1 | MT-04, MT-12, DB-10, DB-11 |
| TEN-07 | An automated suite proves isolation with negative tests for every tenant-scoped table and API route. The build fails when a tenant-scoped table has no policy or no tests | M | R1 | MT-06, MT-14 |
| TEN-08 | Responses never reveal whether a resource of another tenant exists, through status codes, errors, identifiers or metadata | M | R1 | API-16 |
| TEN-09 | A tenant has a lifecycle: provisioning, active, suspended, deleting, deleted. Its organization can create, suspend and reactivate it; from R5 the platform admin keeps suspension and deletion as emergency controls (ORG-05, ORG-09) | M | R1 | TEN-01, TEN-02, TEN-04, TEN-08 |
| TEN-10 | Suspension blocks inference and tenant administration within a documented maximum time, and preserves data | M | R1 | TEN-03 |
| TEN-11 | Deletion is a staged process: suspension, revocation of access credentials, cryptographic erasure of secrets, removal of tenant data according to the retention policy, and a verifiable completion record. It never touches global data or other tenants | M | R2 | TEN-05, TEN-06, TEN-09, DB-08, DB-12 |
| TEN-12 | A tenant's data can be exported in a documented format before deletion | S | R2 | TEN-07 |

### 5.2 Identity and authentication

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| IAM-01 | Pandokos is not an identity provider for other systems: it issues no tokens for third-party applications and offers no self-registration, no account recovery by email and no MFA of its own. Installations that need those use an external IdP | M | R1 | §6.1 |
| IAM-02 | A tenant can create service accounts with an identifier, status, roles and validity dates. From R5 the platform and each organization have service accounts of their own (ORG-10, ORG-11) | M | R1; extended R5 | AUTH-S-01 |
| IAM-03 | Pandokos issues virtual keys for service accounts. A key is shown once, stored only as a hash, identified by a non-secret key ID, and carries a recognizable prefix and checksum so secret scanners can detect it | M | R1 | AUTH-S-05, AUTH-S-10, new |
| IAM-04 | A virtual key always belongs to exactly one service account, and so to exactly one tenant, and can be restricted by scope, model allow-list, expiry and limits | M | R1 | AUTH-S-05, AUTH-S-06 |
| IAM-05 | A service account can hold several active keys, so rotation needs no downtime. Each key can be revoked on its own; revocation takes effect within a documented bound | M | R1 | AUTH-S-08, AUTH-S-09 |
| IAM-06 | Pandokos accepts signed access tokens (JWT) from registered trusted issuers and validates signature, issuer, audience, expiry and required claims | M | R1 | AUTH-S-02, AUTH-H-03, SEC-DP-02 |
| IAM-07 | A trusted issuer is registered by an organization, for its service accounts and those of its tenants, or by the platform, for platform programs only. A tenant registers none and a token carries no tenant claim: its subject mapping selects the account and so the tenant (ORG-12, ORG-13). There is no implicit wildcard | M | R1; reworked R5 | AUTH-S-07 |
| IAM-08 | Token subjects map to service accounts or users by explicit rules; an identity is mapped onto at most one service account in the organization (ORG-13). An unmapped subject is rejected | M | R1; extended R5 | AUTH-H-04 |
| IAM-09 | People sign in to the administration API through an external OpenID Connect provider (from R5, the one registered by their organization, ORG-17), with the authorization code flow and PKCE, or with a local account (IAM-18). Both lead to the same kind of user record, roles and session | M | R2 | AUTH-H-01, AUTH-H-02 |
| IAM-10 | A federated identity links to a local user record with memberships in one or more tenants of its level's organization (ORG-15). The active tenant of a request is explicit and validated against the memberships | M | R2; reworked R5 | AUTH-H-04, AUTH-H-05 |
| IAM-11 | A user can be disabled locally whatever the IdP says. Their sessions end within a documented bound | M | R2 | AUTH-H-06, AUTH-H-10 |
| IAM-12 | Groups or roles asserted by the IdP can be mapped to Pandokos roles by explicit, optional rules | S | R2 | AUTH-H-07 |
| IAM-13 | An installation without an IdP is fully usable: automation and the CLI use admin-scoped virtual keys, people use local accounts | M | R1 (keys), R2 (accounts) | AUTH-H-08 |
| IAM-14 | The first platform admin is created by an explicit initialization command: an expiring admin key and, from R2, a local account whose generated password must be changed at first sign-in. There are no default credentials. Pandokos warns while the bootstrap key is still active | M | R1 | SEC-CP-03, SEC-CP-04 |
| IAM-15 | The inference listener can request a client certificate and verify it against the certificate authorities registered on a trusted issuer. A certificate is never a credential on its own: it binds tokens (IAM-16) | S | R4 | AUTH-S-04 |
| IAM-16 | Access tokens of a trusted issuer can be bound to the client certificate (RFC 8705): a bound token is accepted only on a connection that proved possession of that certificate, and a registration can require binding | S | R4 | AUTH-S-03 |
| IAM-17 | Sensitive administrative operations can require a minimum authentication strength or freshness asserted by the IdP | C | R6 | AUTH-H-09 |
| IAM-18 | Pandokos keeps local accounts, a username and a password, so that people can sign in without an IdP. Accounts are created by an administrator. The mechanism is on by default and can be switched off when an IdP is configured | M | R2 | AUTH-H-08 |
| IAM-19 | Passwords are stored only as a memory-hard salted hash. A minimum length applies. A generated or reset password must be changed at the next sign-in. A password is reset by an administrator or from the host CLI; there is no self-registration and no recovery by email | M | R2 | new |
| IAM-20 | Failed sign-ins are throttled per account and per source and are audited. The response does not reveal whether the username exists | M | R2 | AUD-01, new |
| IAM-21 | Signing in creates a server-side session carried by a cookie that scripts cannot read. Sessions have an idle and an absolute lifetime, can be revoked, end on sign-out, password change and disabling of the user, and are protected against cross-site request forgery. Local and IdP sign-in produce the same session | M | R2 | AUTH-H-10, new |
| IAM-22 | Only people sign in interactively, and a session is accepted only by the administration API. A session or a password never authenticates an inference request, and a service account cannot sign in interactively | M | R2 | new |

### 5.3 Authorization

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| AZ-01 | Every request is authorized after it is authenticated, on the inference API, the administration API and background jobs. The default is deny | M | R1 | AUTHZ-01, AUTHZ-04, AUTHZ-07 |
| AZ-02 | Permissions are `resource:action` pairs defined and documented by the product. A decision considers identity, tenant, permission, target resource and tenant state. Read, write, delete, rotate and use are distinct | M | R1 | AUTHZ-02, AUTHZ-05, AUTHZ-06 |
| AZ-03 | Pandokos ships immutable built-in tenant roles: owner, admin, credential manager, usage viewer, auditor, developer, inference, read-only (the organization roles are in ORG-08) | M | R1 (admin, inference), R2 (all) | RBAC-05, RBAC-06 |
| AZ-04 | A tenant can define custom roles from the permission catalogue. Nobody can grant a permission they do not hold, at any level | S | R2 | RBAC-02, RBAC-03, new |
| AZ-05 | A role that is still assigned cannot be deleted; roles can be deactivated | S | R2 | RBAC-07 |
| AZ-06 | Platform roles are separate from tenant roles and imply no tenant membership: platform admin, platform auditor, and from R5 any role a platform service account holds. No platform role reads the usage or the costs of a tenant; totals per organization are read with a permission of their own (ORG-22) | M | R1 (admin), R2 (others) | SYS-01, SYS-13 |
| AZ-07 | The platform admin manages the organization lifecycle (from R5; the tenant lifecycle before), the provider and model catalogue and the platform's ceilings (on organizations from R5) | M | R1; reworked R5 | SYS-02, SYS-04 to SYS-07 |
| AZ-08 | No platform role can read, export or replace a tenant's secret. A platform admin can see credential metadata and can disable or revoke a tenant credential, with a reason, on the audit record | M | R1 | SYS-08, SYS-09, SYS-10 |
| AZ-09 | A platform admin acting inside a tenant (its users, roles or keys) performs an explicit support action that requires a reason, is audited in the tenant's log and can be disabled by configuration | S | R2 | SYS-03, SYS-11, SYS-12 |
| AZ-10 | Managing credentials, managing identities and viewing costs can be granted separately | M | R2 | §7.2 |
| AZ-11 | The administration API tells a signed-in user who they are, which tenants they belong to and which permissions they hold in each, so that a client can offer only what is allowed. Hiding a function in a client is never the control: the API checks every request | M | R2 | new |

### 5.4 Vault and provider credentials

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| VLT-01 | A tenant can register several labelled credentials per provider. Exactly one is the default for each provider; a virtual key can be pinned to a specific credential. Pandokos never chooses between credentials on its own | M | R1 | VAULT-01, new |
| VLT-03 | A credential can be created, validated, replaced, disabled, revoked and deleted without recreating the tenant or its permissions | M | R1 | VAULT-03, VAULT-07 |
| VLT-04 | No API returns a secret after it is written. Only metadata is readable: provider, label, fingerprint, status, owner, timestamps of creation, validation and rotation, expiry if known | M | R1 | VAULT-05, VAULT-10 |
| VLT-05 | A credential can be checked against the provider when it is written, without being logged | S | R1 | VAULT-06 |
| VLT-06 | A secret is decrypted only by the data plane, only after the request is authenticated and authorized, and only for the time needed to call the provider plus a bounded cache lifetime | M | R1 | VAULT-04, SEC-DP-04 |
| VLT-07 | A credential cannot be used for another tenant: it is bound to its tenant cryptographically and by row-level security | M | R1 | VAULT-11 |
| VLT-08 | Disabling or revoking a credential takes effect within a documented maximum time | M | R1 | VAULT-08 |
| VLT-09 | Secrets are encrypted at rest with authenticated encryption under a per-tenant data key, itself wrapped by a key-encryption key that is never stored in the database (from R5, by the key of the tenant's organization, itself wrapped by the installation's key, ORG-25) | M | R1; reworked R5 | VAULT-14, VAULT-15, VAULT-16, VAULT-19 |
| VLT-10 | The key-encryption key can be rotated by re-wrapping data keys, with no action by tenants. Key versions are recorded | M | R2 | VAULT-17, VAULT-18 |
| VLT-11 | Deleting a tenant destroys its data key, so residual ciphertext can no longer be decrypted: in the database at once, and in backups once the key-encryption key version that wrapped the data key is retired | M | R2 | VAULT-09 |
| VLT-12 | The key-encryption key comes from a pluggable provider: a local key file by default, an external KMS or transit service optionally (external: the transit engine of OpenBao and HashiCorp Vault, sprint 12.1; cloud key services remain issue #75) | M (local) / S (external) | R1 / R3 | VAULT-20 |
| VLT-13 | Database backups contain only ciphertext and wrapped keys. The key-encryption key is backed up separately, and the procedure is documented | M | R1 | VAULT-21 |
| VLT-14 | Secrets never appear in logs, traces, metrics, error messages, events or diagnostics. Automated tests plant canary secrets and search every output for them | M | R1 | VAULT-13, SEC-SC-07 |
| VLT-15 | Each use of a credential is attributable to a request, tenant and caller | M | R1 | VAULT-12 |
| VLT-16 | The security limits of the vault and the recovery procedure for lost or compromised keys are documented, distinguishing recoverable secrets from those the owner must re-enter | M | R1 (draft), R3 (tested); tested (sprint 12.3) | VAULT-22, VAULT-23 |

### 5.5 Provider and model catalogue

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| CAT-01 | The platform admin maintains a catalogue of providers. Provider, API family, endpoint, model and credential are distinct concepts. A provider can be enabled or disabled | M | R1 | PROV-01, PROV-03, PROV-04, PROV-06 |
| CAT-02 | Provider support is tiered. Tier 1: OpenAI, Anthropic, and any endpoint that speaks the OpenAI API (which covers xAI, Mistral, DeepSeek, Groq, Together, Fireworks, Perplexity and self-hosted servers). Tier 2: Google Gemini, Azure OpenAI. Tier 3: Amazon Bedrock, Vertex AI, Cohere | M (tier 1) / S (tier 2) / C (tier 3) | R1 / unscheduled / later | PROV-02 |
| CAT-03 | Endpoints, including regional and private ones, are registered by the platform admin. A tenant can supply its own endpoint only for providers whose catalogue entry declares an allowed host pattern | M / S | R1 / unscheduled | PROV-05, PROV-07, PROXY-06 |
| CAT-04 | The model catalogue records, when known: public name, upstream identifier, provider, API family, capabilities, status, context window and limits | M | R1 | MODEL-01, MODEL-02 |
| CAT-05 | The platform admin makes a model available to all organizations or to selected ones (to all tenants or selected ones before R5). An organization grants it on to its tenants (ORG-18). A tenant admin can restrict it further for the tenant or for individual keys | M | R1; reworked R5 | MODEL-03, MODEL-04, SYS-05 |
| CAT-06 | A request for a model that is not allowed is rejected before it is forwarded, whatever identifier the caller uses | M | R1 | MODEL-05 |
| CAT-07 | A logical alias can point to a concrete model version | S | unscheduled | MODEL-06 |
| CAT-08 | Prices are versioned in time, with a currency. The cost of a request uses the price in force when it was made. When no price is known the usage is recorded with an unknown cost | M | R1 | MODEL-07, §11.3 |
| CAT-09 | The price list can be loaded and refreshed from an open dataset and overridden by the operator. Every change creates a new version and an audit record | S | R1 | new |
| CAT-10 | The catalogue can be exported and imported declaratively | S | R2 | NFR-MAINT-02 |
| CAT-11 | A tenant can hold price lists of its own, one per currency, for the models it can use. Its active currency selects the list: where that list prices a model it takes precedence over the catalogue price in that currency. Only the tenant reads and writes its lists | S | R2 | new (issue #48) |

### 5.6 Gateway (inference data plane)

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| GW-01 | Provider-native endpoints are forwarded as they are, preserving the semantics of request and response | M | R1 | PROXY-01, PROXY-09, API-02 |
| GW-02 | Stock provider SDKs work by changing only the base URL and the API key. The Pandokos credential is accepted in the authentication header native to each API family | M | R1 | new |
| GW-03 | Streaming responses are forwarded event by event, without buffering the whole response | M | R1 | PROXY-02, PROXY-03 |
| GW-04 | When the caller disconnects the upstream request is cancelled. Timeouts are configurable. Nothing stays reserved or locked afterwards | M | R1 | API-04, NFR-AV-04 |
| GW-05 | Requests go only to destinations in the catalogue. The caller cannot influence host or URL, redirects are not followed, and a provider credential is sent only to the host it is registered for | M | R1 | PROXY-05, PROXY-06, PROXY-07 |
| GW-06 | Outbound connections to private, loopback and link-local addresses are refused unless the endpoint is explicitly marked private, and the check is made on the address actually dialled | M | R1 | SEC-DP-07, new |
| GW-07 | Request headers are forwarded from an allow-list. Inbound credentials and hop-by-hop headers are removed. HTTP parsing is strict | M | R1 | PROXY-07, SEC-DP-07 |
| GW-08 | The provider credential is injected by the proxy and never reaches the caller, including through errors and echoed headers | M | R1 | PROXY-08 |
| GW-09 | Each API family exposes an allow-list of endpoints that Pandokos can meter. Other paths are rejected with a clear error | M | R1 | new |
| GW-10 | Provider errors are returned unchanged, except for sensitive headers. Errors raised by Pandokos use the error shape of the API family being called, plus a stable machine-readable code in a response header | M | R1 | PROXY-04, API-05, RATE-12 |
| GW-11 | Pandokos does not retry, fall back, or balance across providers, models or credentials | M | R1 | §4.2 |
| GW-12 | Every request gets a request ID, returned to the caller. W3C Trace Context from the caller is honoured | M | R1 | API-06, PROXY-11 |
| GW-13 | The caller can attach a bounded set of metadata to a request for attribution. Metadata is recorded with the usage, never used in a security decision and never forwarded to the provider | S | R1 | API-07, USAGE-06 |
| GW-14 | Usage is extracted from streaming and non-streaming responses. Any change to a request needed for this is documented and invisible to the caller | M | R1 | PROXY-12 |
| GW-15 | A unified OpenAI-compatible endpoint routes by model to any provider that itself offers an OpenAI-compatible API. Pandokos performs no semantic translation | S | unscheduled | API-03, PROXY-10 |
| GW-16 | Request size, header size, duration and per-tenant concurrency are limited | M | R1 (size, duration), R2 (concurrency) | SEC-DP-06, RATE-14 |
| GW-17 | Performance targets are stated, measured and published: latency added by the proxy, concurrent streams per instance, memory. Initial targets, to be validated: added latency p50 ≤ 5 ms and p99 ≤ 20 ms; 5,000 concurrent streams per instance | S | R6 | NFR-PERF-01 to 03 |

### 5.7 Limits, quotas and budgets

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| LIM-01 | Rate limits in requests per minute and tokens per minute | M | R2 | RATE-01, RATE-02 |
| LIM-02 | Cumulative quotas of requests and tokens per day or month, in a configurable time zone (UTC by default) | S | R2 | RATE-03 |
| LIM-03 | Monetary budgets per period | M | R2 | RATE-04 |
| LIM-04 | Limits apply at platform, tenant and virtual-key level, optionally per provider or model. A lower level can only restrict. From R5 a level between them is added: the platform caps each organization as a whole, the organization caps each of its tenants (ORG-19) | M | R2; extended R5 | RATE-05, RATE-11 |
| LIM-05 | Hard limits block. Soft thresholds raise an event | M / S | R2 | RATE-06 |
| LIM-06 | Limits are checked before forwarding and settled with the actual usage afterwards | M | R2 | RATE-07, RATE-08 |
| LIM-07 | Concurrent requests cannot overshoot a budget without bound: capacity is reserved from an estimate before forwarding and settled afterwards. The maximum overshoot is documented | M | R2 | RATE-09 |
| LIM-08 | The treatment of failed, cancelled, refused and usage-less requests is defined and documented | M | R2 | RATE-10 |
| LIM-09 | A limit rejection returns HTTP 429 with a stable code, `Retry-After` and remaining-allowance headers, and is distinguishable from a provider's own 429 | M | R2 | RATE-12, new |
| LIM-10 | Limits stay consistent when several instances serve the same tenant | M | R4; tested (sprint 8.1) | RATE-15 |
| LIM-11 | Behaviour when the counter store is unavailable is configurable; the default is to refuse | M | R2; extended to the shared store (sprint 8.1) | NFR-PERF-05 |
| LIM-12 | The documentation states which limits are strict and which are best effort, and how reservations, resets and missing prices are handled | M | R2 | §11.3 |
| LIM-13 | Threshold and exhaustion events can be delivered to external systems (EVT-03, EVT-04) | S | R3 | RATE-13 |

### 5.8 Usage ledger

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| USE-01 | Every authenticated inference request produces exactly one usage record, whether it succeeded, failed, was cancelled, was refused for a limit or was never forwarded | M | R1 | USAGE-01, USAGE-05, BILL-04 |
| USE-02 | The ledger holds no prompt, completion or media content | M | R1 | USAGE-02, NFR-PRIV-02 |
| USE-03 | A record holds: record ID, request ID, trace ID, tenant, caller, virtual key or token subject, credential ID, provider, model, endpoint, streaming flag, timestamps and duration, outcome, token counts by category (input, output, cached, provider-specific), other billed units, estimated cost, currency, price version and caller metadata | M | R1 | USAGE-03, USAGE-04, §10.3 |
| USE-04 | Values reported by the provider and values estimated by Pandokos are stored separately | M | R1 | §10.3, BILL-05 |
| USE-05 | The ledger is append-only: no record is changed after it is written | M | R1 | USAGE-08 |
| USE-06 | Aggregated reports are available to the tenant, by period, provider, model and caller. From R5 the organization reads totals per tenant and the platform totals per organization (ORG-21, ORG-22) | M | R2 | USAGE-07 |
| USE-07 | Tenant roles read their tenant's usage in detail. Platform roles read no usage of a tenant: they see operational indicators of the installation, with no tenant and no cost. Each level reads only the totals of the level directly below it, never the detail of the levels further down (ORG-21, ORG-22) | M | R2; amended R5 | USAGE-09 |
| USE-08 | Retention is configurable and usage can be exported in an open format | S | R2 | NFR-PRIV-03, BILLING-06 |
| USE-09 | Only the tenant's own credential is used for its requests. Costs are estimates and informational: the provider's invoice is the authority | M | R1 | BILL-02 to 06 |

### 5.9 Audit

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| AUD-01 | Pandokos audits authentication failures and every creation, change, disabling, revocation and deletion of tenants, identities, keys, roles, catalogue entries, credentials and limits | M | R1 | AUD-01, AUD-02, RBAC-08 |
| AUD-02 | An audit record holds: actor and actor type (user, service account, platform), tenant or platform scope, action, resource, time, outcome, request ID, the reason when one is required, and a redacted description of what changed | M | R1 | AUD-03, AUD-04, AUD-05, SYS-12 |
| AUD-03 | The audit record is written atomically with the change it describes | M | R1 | DB-09, new |
| AUD-04 | Audit records cannot be changed or deleted by runtime identities, and tampering is detectable | M / S | R1 / R2 | AUD-06 |
| AUD-05 | Tenant roles read their tenant's audit log. Organization roles read the organization's (ORG-23). Platform auditors read platform events | M | R2 | AUD-08 |
| AUD-06 | Audit retention is configurable, and the log can be exported or forwarded to an external system | S | R2 | AUD-07 |
| AUD-07 | Audit log, usage ledger and telemetry are three separate records with shared correlation IDs. Telemetry is never the source of accounting | M | R1 | §12.3 |

### 5.10 Events for external systems

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| EVT-01 | Usage is published as events for external systems, one per usage record, with no content | M | R3 | BILLING-01, BILL-15 |
| EVT-02 | An event has a stable unique ID usable as idempotency key, the tenant and its external reference, quantities, estimated cost, currency, price version and the originating request | M | R3 | BILLING-02, BILLING-10 |
| EVT-03 | Delivery is asynchronous and at least once, with retries, a dead-letter state and replay. No event is lost when Pandokos or the destination fails, and a failing destination never delays inference | M | R3 | BILLING-03 to 05, DB-09 |
| EVT-04 | Destinations are generic: a signed webhook and a file export, both in a documented open format | M | R3 | BILLING-06 |

**Delivered (sprint 6.4).** EVT-01 to EVT-04 and LIM-13 are met by [ADR 0070](../adr/0070-the-outbox-as-a-log-relay-by-destination-and-retention.md)
to [ADR 0072](../adr/0072-event-types-the-envelope-the-external-reference-and-platform-events.md); the
[events guide](../operations/events.md) describes them. **A bound on EVT-03:** "no event is lost" holds within
`events.retention` (168 hours by default). An event is removed after that time even if a destination never
received it (counted in `expired_events` and `pandokos.events.expired`), and the events of a tenant that
is being deleted and were not delivered when the deletion began are removed with it; the usage ledger and its
export remain the record. The requirement keeps its text.

### 5.11 Observability

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| OBS-01 | Pandokos is instrumented with OpenTelemetry and exports traces and metrics over OTLP. Logs are structured and written to standard output | M | R1 (traces), R2 (metrics) | OTEL-01, OTEL-02 |
| OBS-02 | Each provider call produces one span, attached to the caller's trace through W3C Trace Context. Trace headers are never used for authentication or authorization | M | R1 | OTEL-03 to 05 |
| OBS-03 | Metrics follow the OpenTelemetry GenAI semantic conventions; spans carry only the attributes the conventions mark Required, and nothing of a tenant's usage (ADR 0055). The adopted version is pinned and documented, and changes are announced in release notes | M | R2 | OTEL-06, OTEL-12 |
| OBS-04 | Telemetry holds no content and no secrets | M | R1 | OTEL-07 |
| OBS-05 | Endpoint, protocol, headers, sampling and resource attributes are configurable. A failing collector never blocks or slows inference | M | R1 | OTEL-08, OTEL-09, NFR-AV-03 |
| OBS-06 | Metrics cover requests, errors, time to first byte, total latency, tokens, estimated cost and limit rejections, by provider, model and outcome | M | R2 | OTEL-10 |
| OBS-07 | Tenant, caller and request identifiers are never metric labels, and no setting adds them. A tenant dimension of operational telemetry, without the tenant's identity in clear, is designed in issue #52 (ADR 0055) | M | R2 | OTEL-11 |
| OBS-08 | Liveness and readiness endpoints reflect the state of critical dependencies | M | R1 | NFR-MAINT-04 |

### 5.12 Administration API

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| API-01 | The administration API listens separately from the inference API and can be bound to a private network | M | R1 | API-08, SEC-CP-01, SEC-CP-05 |
| API-02 | The administration API is versioned, and its OpenAPI specification is the source of truth, published with every release | M | R1 | API-13, NFR-MAINT-01 |
| API-03 | Everything is achievable through the API. A CLI wraps the API; nothing else is required | M | R1 | API-09, API-10 |
| API-04 | Collections support pagination, filtering and sorting. Errors share one documented format | M | R1 | API-11 |
| API-05 | Create operations accept an idempotency key | S | R2 | API-12 |
| API-06 | A tenant can be administered by an external system through a tenant-scoped service account that holds no platform privilege | M | R1 | API-14, API-15 |
| API-07 | An integrator can ask whether a tenant is currently able to call a given provider and model (credential present and valid, model allowed, tenant active, budget available) | S | R1 | new |
| API-08 | The sign-in and session endpoints are part of the documented administration API, so that an interface for people can be built on it, served on the same origin, with no private or privileged path | M | R2 | §22 |

### 5.13 Security

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| SEC-01 | Every listener can serve TLS natively or run behind a terminating proxy. Certificates of upstream providers are always verified | M | R1 | SEC-DP-01 |
| SEC-02 | The replay exposure of each authentication mechanism is documented. Bearer credentials rely on TLS and short lifetimes; the sender-constrained option is IAM-16 | M | R1 | SEC-DP-03 |
| SEC-03 | Error messages reveal no secrets, internal configuration or data of other tenants | M | R1 | SEC-DP-08 |
| SEC-04 | Defaults are secure. At start-up Pandokos validates its configuration and refuses or warns about weak settings | M | R1 | SEC-SC-08 |
| SEC-05 | A threat model is maintained with the architecture and states the trust boundaries, including what an infrastructure operator with access to hosts, database, backups and keys can do | M | R1 (initial), R3 (reviewed) | SEC-SC-01, §7.4 |
| SEC-06 | The build produces a minimal, non-root image, with pinned dependencies, vulnerability scanning, an SBOM, and signed artefacts with verifiable provenance | M | R1 | SEC-SC-02 to 05 |
| SEC-07 | A vulnerability disclosure policy and a response process exist | M | R1 | SEC-SC-06 |
| SEC-08 | High-impact administrative operations require a reason | S | R2 | SEC-CP-02 |
| SEC-09 | An independent security review takes place before 1.0 | S | R6 | §22 |

**Delivered (sprint 12.2).** SEC-05 is met as "reviewed" for R3: the [security model](../architecture/security-model.md)
names code and proof for every boundary, statement and threat, a repository test holds it, and the first
[review record](../architecture/threat-model-review-2026-11.md) states what the review found and what it did not
cover ([ADR 0074](../adr/0074-threat-model-review-and-continuous-fuzzing.md)). The record was written by the
authors of the code: SEC-09 (the independent review) stays with R6. SEC-06 gains the checks of the release
by digest and the nightly scans of the same ADR.

### 5.14 Deployment and operations

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| OPS-01 | Pandokos ships as one multi-architecture container image that runs without an orchestrator. PostgreSQL is the only mandatory dependency | M | R1 | DEP-03, NFR-MAINT-03 |
| OPS-02 | A supported Docker Compose setup runs a single instance with PostgreSQL | M | R1 | DEP-01 |
| OPS-03 | A supported Docker Compose setup runs several replicas behind a load balancer | S | R4; tested (sprint 8.1) | DEP-01 |
| OPS-04 | A supported Kubernetes deployment covers configuration, secrets, probes and rolling updates | S | R4; tested (sprint 8.2) | DEP-02 |
| OPS-05 | Gateway, administration and background work can run in one process or separately. The API contract does not depend on the topology | M | R1 (one process), R4 (separate); tested (sprint 8.2) | DEP-05 |
| OPS-06 | Isolation tiers: *pool* (shared cell, the default), *silo* (a cell that serves exactly one tenant, from R5 exactly one organization, and refuses any other), *bridge* (a platform with both). The API contract is the same in every tier | S | R4 (tenant), R5 (organization) | §5.3 |
| OPS-07 | Moving a tenant (from R5, an organization with all its tenants) between pool and silo is a documented operator procedure | C | R4 (tenant), R5 (organization) | §5.3 |
| OPS-08 | Static settings come from a file and environment variables; secrets are referenced as files. Dynamic settings live in the database and are managed through the API | M | R1 | NFR-MAINT-02 |
| OPS-09 | Schema migrations are versioned and run by an explicit command. An instance refuses to start against a schema it does not match | M | R1 | DB-03, NFR-MAINT-05 |
| OPS-10 | Backup and restore, including keys, are documented, and a restore is tested | M | R2 (documented), R3 (tested); tested (sprint 12.3) | NFR-AV-05 |
| OPS-11 | Behaviour on failure of each dependency is defined. If authorization or the credential cannot be verified the request is not forwarded | M | R2 | NFR-PERF-05, NFR-AV-01, NFR-AV-02 |
| OPS-12 | On shutdown, in-flight streams are drained up to a configurable deadline | M | R1 | new |
| OPS-13 | Releases follow semantic versioning with upgrade notes, and upgrading from the previous minor version is supported (the policy: [upgrade guide](../operations/upgrade.md); the path is tested on every pull request) | S | R3 | NFR-MAINT-05 |
| OPS-14 | Several instances scale horizontally with consistent authentication, limits, usage and revocation | M | R4; tested (sprint 8.1) | NFR-PERF-04 |

### 5.15 Privacy

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| PRV-01 | Personal data is minimal: a user record holds the IdP subject and the display attributes the IdP supplies | M | R2 | NFR-PRIV-01 |
| PRV-02 | The documentation states what data is sent to providers, telemetry collectors and event destinations | M | R1 | NFR-PRIV-05 |
| PRV-03 | Caller metadata is bounded in number and size, and a tenant can restrict the accepted keys | S | R2 | NFR-PRIV-04 |

### 5.16 Organizations

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| ORG-01 | An organization is the party the platform has an agreement with: it has an ID, a unique name, a display name, a state (active, suspended, deleting), a maximum number of tenants and a billing currency. It owns tenants, users, service accounts, token issuers, ceilings on its tenants, an audit log and an event stream. The topology is platform, organization, tenant | M | R5 | M-2, §3 |
| ORG-02 | Every tenant belongs to exactly one organization. There is no shared default organization and no tenant without one | M | R5 | M-2 |
| ORG-03 | On upgrade every existing tenant gets an organization of its own, with the tenant's name and display name. Its data key, model grants, platform ceilings, issuers, platform keys, cell pin and users are converted with no change of behaviour, or listed for the operator where they cannot be converted. The migration is additive first and follows the upgrade policy (OPS-13) | M | R5 | M-2, §11 |
| ORG-04 | A tenant never changes organization: it is created in one and stays there until it is deleted | M | R5 | M-15 |
| ORG-05 | The platform creates organizations, each with its first administrator (a person or a service account with a key). Only an organization creates, renames, suspends, reactivates and deletes its tenants, up to its maximum. The platform has no permission to create a tenant | M | R5 | M-3, M-19 |
| ORG-06 | Isolation has a third scope. An organization session reads and writes the organization's own tables and nothing of any tenant. An organization principal administers a tenant only through routes that open that tenant's session after the database confirmed that the tenant belongs to the organization; a tenant of another organization answers as a tenant that does not exist. What an organization reads across its tenants comes from functions that return aggregates or metadata only. Every organization-scoped table has a policy and isolation tests, and every route a cross-organization negative test | M | R5 | §3, TEN-04, TEN-07, TEN-08 |
| ORG-07 | The organization scope has permissions of its own, `organization_*`, never the platform's reused: reading the organization; tenants (read, write, suspend, delete); service accounts; keys; credential metadata (read, revoke); support actions; issuers; subject mappings; ceilings; users; grants; usage; audit; events. Every route declares its permission | M | R5 | M-6, §5 |
| ORG-08 | Built-in organization roles are `organization-admin` (every permission of the scope), `organization-auditor` (every read) and `organization-billing` (usage, ceilings, read of grants). The rule against escalation applies at every level: whoever assigns a role holds every permission of it | M | R5 | §5, AZ-04 |
| ORG-09 | An organization administers its tenants and never beyond what the platform granted it: it reads credential metadata and disables or revokes a tenant credential with a reason, and opens, reads and closes support actions in its tenants, audited in the tenant. The platform keeps suspension, deletion, credential and support controls on any tenant as emergency controls; a tenant suspended by the platform is not reactivated by its organization. An organization never calls a model | M | R5 | §4, AZ-08, AZ-09 |
| ORG-10 | Service accounts exist at the platform, organization and tenant level. A key and a token mapped to the same service account can do exactly the same things: permissions belong to the account, not to the credential. A service account of an organization only administers: it never calls a model and never acts as a service account of a tenant | M | R5 | M-10, M-11 |
| ORG-11 | Platform service accounts and their keys can hold any platform role, not only the administrator's, so that a monitoring program holds the auditor role and nothing more. The platform issuer is kept for the platform's own programs only: its tokens map to platform service accounts, with platform subject mappings of their own. Existing platform keys become a platform service account holding the administrator role | M | R5 | M-14, §6.2 |
| ORG-12 | Token issuers are registered by the organization and are available to every tenant of the organization. A tenant registers none. The organization decides which identity providers are trusted; the tenant's administrators create the tenant's service accounts and map identities of the organization's issuers onto them. The pair (issuer, audience) is unique in the installation | M | R5 | M-12 |
| ORG-13 | One identity, one account: an identity of an issuer is mapped onto at most one service account in the whole organization, an organization account or an account of one tenant. A token carries no tenant claim; the mapping selects the account and so the tenant. A claim naming a tenant on a platform issuer is ignored, then removed | M | R5 | M-13, §6.3 |
| ORG-14 | Binding a token to a client certificate (IAM-16) is available on platform and organization issuers and stays optional. The documentation states the risk of a bearer token on a platform or organization account, recommends binding for sensitive production environments and names the providers that support it. The administration listener requests a client certificate for platform and organization programs that use binding | S | R5 | M-14, §6.3 |
| ORG-15 | Users belong to one level: the platform (administrators only), an organization or a tenant. No user is shared between organizations: a person who works for two has two accounts. A platform user is a member of no tenant and enters a tenant only through a support action, audited in the tenant. A tenant administrator keeps managing the people of one tenant. A platform-managed user with memberships in tenants of several organizations is split on upgrade, one organization user each, with the same credentials | M | R5 | M-7, O-4, O-7 |
| ORG-16 | Sign-in names the organization, which tells Pandokos which local accounts to check and which provider to send the browser to; without one the person signs in as the platform. A username is unique within an organization. Passwords, throttling and sessions are the same at every level (IAM-19 to IAM-22) | M | R5 | §6.1 |
| ORG-17 | An organization registers a sign-in identity provider of its own, as data, for its users, with group rules for the organization role and for roles in its tenants. A sign-in provider is a different object from a token issuer. Without one, organization users are local accounts only | S | R5 | O-3, ADR 0058 |
| ORG-18 | Model grants cascade: the platform grants a model to an organization, the organization grants it to its tenants, and nothing beyond what it received | M | R5 | M-8, CAT-05 |
| ORG-19 | Ceilings are hierarchical. The platform caps each organization as a whole, the total of its tenants; the organization caps each of its tenants; the tenant sets its own rules. A child never exceeds its parent and the sum of the children's ceilings may exceed the parent's. A request is admitted only if every level admits it, reserves and settles at every level, and a refusal names the level. The organization's total is counted in a counter per organization, consistent within a cell. On upgrade no ceiling changes meaning | M | R5 | §7, LIM-04 |
| ORG-20 | An organization has a billing currency. A cost ceiling or a cost total of an organization counts the tenants whose active currency is that one; tenants in another currency are reported separately and never converted | M | R5 | O-5 |
| ORG-21 | An organization reads the totals of its own tenants: per tenant, provider, model, currency and period, requests, token sums and cost, with a report and an export. It never reads single usage records, principals, keys, caller metadata, the tenant's own limit events or the tenant's price lists. A tenant reads which organization it belongs to and that the organization reads its totals | M | R5 | M-4, M-18, ADR 0054 |
| ORG-22 | The platform reads the totals of each organization, per provider, model, currency and period, with a report and an export, and never anything per tenant. Each level reads the totals of the level directly below it, never the detail of the levels further down. Operational telemetry still carries no cost or token count per tenant or organization (OBS-07) | M | R5 | M-18 |
| ORG-23 | An organization has an audit log of its own, with its own hash chain, head, verification, export and retention. It records what organization principals do at the organization level; what they do inside a tenant is in the tenant's log, and what the platform does to an organization is in both logs | M | R5 | §9, AUD-04, AUD-06 |
| ORG-24 | An organization has an event stream through the outbox to a signed webhook of its own: tenant created, suspended or deleted; an organization ceiling reached or exhausted; the platform's ceiling on the organization reached or exhausted | S | R5 | §9, EVT-03, EVT-04 |
| ORG-25 | Each organization has a key-encryption key of its own, held by the platform, created with the organization and wrapping the data keys of its tenants; it is wrapped by the installation's key-encryption key or, with the transit provider, a key of its own in the transit service. No key opens the data keys of two organizations. Deleting an organization destroys its key. The key rotates per organization, with the re-wrap of its tenants' data keys, next to the rotation of the installation key. A key held by the customer in its own key service is not in scope before 1.0 | M | R5 | M-16, §9, VLT-09 to VLT-11 |
| ORG-26 | An organization lives in exactly one cell and its tenants follow it. A silo cell is pinned to an organization and refuses any other; a pool cell holds many organizations. A cell belongs to whole organizations and a tenant never leaves its organization's cell: a tenant that needs a cell of its own is created in an organization of its own | S | R5 | §10, OPS-06 |
| ORG-27 | The move between cells moves an organization with all its tenants and its key-encryption key, in one operation, with suspended source, digests, audit chains carried verbatim and release behind a receipt | C | R5 | M-17, OPS-07 |
| ORG-28 | What the model deprecates keeps working for one minor with a warning and is refused from v1.0.0: the pin of a cell to a tenant, read as the organization of that tenant; a platform issuer whose identities map into tenants of different organizations; an identity mapped in several tenants | S | R5 (warning), R6 (removal) | O-1, O-2, §6.4 |

**Decisions.** The source column names the decisions of the [organizations design](../../planning/proposals/organizations-high-level-design.md)
(M-n for the maintainer's decisions of section 2, O-n for the open points of section 13); the decision records are written by the
sprints of epic 13. The usage totals amend [ADR 0054](../adr/0054-usage-data-is-the-tenants.md) by a new record.

## 6. Use cases

| ID | Use case | Release | Main requirements |
|---|---|---|---|
| UC-01 | A platform admin creates a tenant (from R5: an organization administrator creates a tenant of its organization) | R1 | TEN-09, AZ-07, AUD-01, ORG-05 |
| UC-02 | A tenant admin creates a service account and a virtual key | R1 | IAM-02 to 05 |
| UC-03 | A tenant registers a BYOK credential | R1 | VLT-01 to 05 |
| UC-04 | A service calls a model with BYOK, streaming | R1 | GW-01 to 14, VLT-06, USE-01 |
| UC-05 | A workload calls with a token from a trusted issuer; its subject is mapped to a service account of the tenant (before R5 the token could carry the tenant) | R1 | IAM-06 to 08, TEN-02, ORG-12, ORG-13 |
| UC-06 | A tenant rotates a provider credential or a virtual key without downtime | R1 | VLT-03, IAM-05 |
| UC-07 | A caller of tenant A tries to reach a resource of tenant B | R1 | TEN-02 to 08 |
| UC-08 | A user signs in through the IdP and administers a tenant over the API with the operations their role allows | R2 | IAM-09 to 12, AZ-03, AZ-11 |
| UC-09 | A request exceeds a rate limit or a budget | R2 | LIM-01 to 09 |
| UC-10 | A platform admin inspects the credential metadata of a tenant | R1 | AZ-08, VLT-04 |
| UC-11 | A tenant is deleted (from R5 by its organization, or by the platform as an emergency control) | R2 | TEN-11, VLT-11, ORG-09 |
| UC-13 | Usage is delivered to an external system, for example a billing system | R3 | EVT-01 to 04 |
| UC-14 | An operator dedicates a cell to a tenant | R4 | OPS-06, OPS-07 |
| UC-15 | With no IdP, a platform admin signs in with a local account, creates a tenant and a local account for its administrator (from R5: an organization and its first administrator, who creates the tenant) | R2 | IAM-18 to 22, ORG-05, ORG-16 |
| UC-16 | A user with a limited role (for example usage viewer) signs in and is told exactly the permissions of that role | R2 | AZ-11 |
| UC-17 | A platform admin creates an organization with its first administrator and sets its ceilings | R5 | ORG-01, ORG-05, ORG-19 |
| UC-18 | An organization registers a token issuer, creates a tenant and maps a program of the issuer onto a service account of the tenant | R5 | ORG-05, ORG-12, ORG-13 |
| UC-19 | An organization reads the totals of its tenants and the platform reads the totals of the organization | R5 | ORG-21, ORG-22 |
| UC-20 | An operator pins a cell to an organization and moves the organization between cells | R5 | ORG-26, ORG-27 |

## 7. Acceptance per release

**R1 — v0.1.** (1) `docker compose up` gives a working installation with a persistent database.
(2) Two tenants coexist; a negative test suite shows neither can read, change or delete the
other's data through the API, and that the runtime database roles cannot do so with plain SQL.
(3) A virtual key and a token from a trusted issuer both authenticate a call, with the tenant
derived from the credential. (4) A BYOK credential is stored encrypted and never returned.
(5) The official OpenAI and Anthropic SDKs call through Pandokos, streaming and non-streaming,
with only base URL and key changed. (6) Each call produces one usage record with tokens and
estimated cost. (7) Administrative changes are audited. (8) A span per provider call reaches an
OTLP collector. (9) Revocation times of keys and credentials are documented and tested. (10) The
image is minimal, scanned, signed and ships an SBOM. (11) The threat model states the limits of
protection against whoever controls host, database and keys.

**R2 — v0.2.** Rate limits and budgets hold under concurrent load within the documented bound; a
person signs in to the administration API with a local account and, where one is configured,
through an external OIDC provider; the API tells each user the permissions of their roles and
refuses everything else whatever the client sends; roles gate every administrative route; reports
answer who spent what; a tenant is exported, then deleted with cryptographic erasure and a
completion record; the key-encryption key is rotated without tenant action; backup and restore are
documented.

**R3 — v0.3.** Every call yields a usage event that reaches a webhook exactly once from the
receiver's point of view, including across restarts and receiver outages; with an external
key-encryption key provider no such key exists on the Pandokos hosts; the threat model has been
reviewed against the code; a restore drill succeeds; the upgrade policy is in force and the
upgrade from v0.2 is tested.

**R4 — v0.4.** Three replicas enforce one tenant's limits consistently; the Helm chart installs a
working system; a silo cell refuses every tenant but its own; a certificate-bound token is refused
without its certificate.

**R5 — v0.5.** Upgrading an installation gives every tenant an organization of its own and changes
no behaviour: keys, tokens, ceilings, grants and the data keys of the tenants (re-wrapped under the
key of their organization) work as before. The platform creates an organization with its first
administrator and cannot create a tenant; the organization creates its tenants up to its maximum. A
negative suite shows that an organization principal cannot read, change or delete anything of
another organization or of a tenant outside its own, and that the organization scope reads no
tenant table. A service account of an organization administers and is refused on the inference
API. A token of an organization issuer is accepted once its identity is mapped, with no tenant
claim, and an identity mapped twice in one organization is refused. A person signs in naming the
organization, with a local account or the provider the organization registered. A ceiling of the
platform on an organization holds on the total of its tenants and the refusal names the level.
The organization reads usage totals per tenant, the platform per organization and never per
tenant. The organization has its own audit log and events. The key of an organization rotates and,
when the organization is deleted, is destroyed. A cell pinned to an organization refuses another,
and an organization moves between cells with its tenants. The documentation states what is
deprecated and when it is removed.

**R6 — v1.0.** Published performance figures meet the targets or the targets are revised, and the
load tests and the failure injection cover the organization level; the independent security
assessment covers the organization scope and has no open high-severity finding; what R5 deprecated
is removed.

## 8. Reference integration scenario

The first intended integrator is a multi-tenant agentic SaaS platform whose agent service calls
models on behalf of many customer organizations, each paying with its own provider key. The
requirements above must let that platform:

- remove every customer secret from its agent service, so the agent needs no key store and no
  direct route to the internet (VLT-*, GW-05);
- create one tenant for each customer, as the customer organization of the integrator it is, with
  its own ceilings and usage totals (ORG-05, ORG-19, ORG-21);
- authenticate the agent with tokens from its own identity provider, registered as an issuer of its
  organization and mapped onto the service accounts of each tenant it acts for, so the same contract
  holds whether one shared agent serves all tenants or each tenant has its own agent (IAM-06,
  IAM-07, ORG-12, ORG-13, OPS-06);
- keep using provider-native client libraries, pointed at Pandokos (GW-01, GW-02);
- attribute each call to its own business concepts, such as a conversation turn and a purpose,
  through metadata and trace context (GW-12, GW-13, OBS-02);
- learn whether a tenant can use AI at this moment (API-07);
- write keys and limits and read usage from its back end through a tenant-scoped API (API-06);
- propagate the deletion of a customer, including its keys (TEN-11, VLT-11);
- enforce a spend cap in one place (LIM-03, LIM-07).

## 9. What changed from SOW 0.1

SOW 0.1 listed 267 requirements in a flat list with no priorities. This revision has 162, each with a priority and a release, and 15 use cases: it merges
duplicates, assigns every requirement a priority and a release, and aligns the scope with what
products of this class deliver.

**Merged.** The tenant-context rule appeared under tenancy, authorization and data-plane security;
row-level security under tenancy and persistence; the no-content rule under usage, telemetry and
privacy; SSRF protections under proxy and security. Each is now stated once.

**Removed or replaced.**

| SOW 0.1 | Now | Why |
|---|---|---|
| Optional local authentication for users (AUTH-H-08) | Kept and made precise: minimal local accounts, valid for the administration API only (IAM-18 to IAM-22), with no self-registration, recovery by email or MFA | Without an IdP people still need a way to sign in. The stated limits keep the feature short of an identity provider |
| DPoP, HTTP message signatures, token exchange inside the proxy (§6.4) | Not implemented. Token exchange happens at the IdP and Pandokos validates the resulting token | Sender-constrained tokens are covered by certificate-bound tokens (IAM-16); the others add protocol surface with no caller that needs them |
| SCIM provisioning | Out of scope | Users are provisioned on first mapped sign-in or through the API |
| Rate limits per role (§11.1) | Removed | Limits attach to tenant, key, provider and model; roles are an authorization concept |
| Telemetry failure may block inference (NFR-AV-03) | Removed: it never blocks (OBS-05) | Telemetry is not an accounting source, so nothing is lost that justifies an outage |
| Automatic provisioning and autoscaling of silos (§5.4) | Out of scope. A silo is a pinned cell deployed by the operator (OPS-06); automatic scaling is the orchestrator's job, configured by the operator | It requires an orchestrator-specific controller; the product must not require Kubernetes |
| A key-encryption key of the organization held by the customer in its own key service, a price list of the organization, provider credentials of the organization, a control plane above cells (an organization across cells), silos of single tenants inside an organization, a tenant issuer delegated by the organization | Not before 1.0 (after 1.0, not planned in detail) | The three-level key hierarchy (ORG-25) and the one-cell rule (ORG-26) leave room for the first and the fourth; the others need a demand that does not exist yet |
| Pricing plans, discounts and a vendor billing adapter in the core (BILL-13, BILLING-07) | Out of scope. Pandokos meters every call and publishes usage events (EVT-01 to EVT-04) | Anything more is a billing system |
| Opt-in storage of content (implied by "by default" in USAGE-02, OTEL-07) | No such option (principle 8) | An archive of conversations changes the product's risk class |
| Step-up authentication as a general requirement (AUTH-H-09) | Could-have, limited to checking IdP claims (IAM-17) | Step-up is performed by the IdP |

**Added.** Compatibility with stock SDKs through native authentication headers (GW-02); an
allow-list of metered endpoints (GW-09); errors in the shape of the called API (GW-10); an
explicit rule against silent fallback between credentials (VLT-01); limit headers (LIM-09); an
anti-escalation rule for role grants (AZ-04); detectable key format (IAM-03); canary-secret tests
(VLT-14); egress address checks (GW-06); atomic audit (AUD-03); a tenant capability check for
integrators (API-07); graceful draining (OPS-12); refreshing prices from an open dataset (CAT-09); price lists of a tenant's own and its active currency (CAT-11). Sessions for people (IAM-21, IAM-22) and an
answer to "what may this user do" (AZ-11), so that an interface can be built on the API.

**Organizations.** A tenant was equated with a customer organization. Version 0.4 of this document adds the
level above it (ORG-01 to ORG-28), reworks the identity requirements that assumed two levels (IAM-02, IAM-04, IAM-07,
IAM-08, IAM-10), the limits, the usage and audit readers (LIM-04, USE-06, USE-07, AUD-05), the vault (VLT-09) and
the cells (OPS-06, OPS-07), and moves more providers out of the plan to 1.0 (CAT-02 tier 2, CAT-03, CAT-07, GW-15:
unscheduled). Hardening becomes R6.

**Rescoped.** The fifteen named providers became three tiers by API family (CAT-02): supporting
the OpenAI wire protocol covers most of the list with one adapter. The unified OpenAI-compatible
endpoint stays, but only as routing to providers that already speak that protocol (GW-15).
Pool, silo and bridge became deployment tiers built on cells (OPS-06). Platform usage viewing was dropped: usage, limit events and price lists are the tenant's (USE-06, USE-07, AZ-06, [ADR 0054](../adr/0054-usage-data-is-the-tenants.md)); from R5 the organization reads the totals of its tenants and the platform the totals of each organization, never the detail (ORG-21, ORG-22).

## 10. Standards

OpenID Connect Core 1.0; OAuth 2.0 (RFC 6749, 6750), security best current practice (RFC 9700),
PKCE (RFC 7636), JWT access tokens (RFC 9068), mutual TLS client authentication and certificate-bound access tokens (RFC 8705); SPIFFE for workload
identity; problem details for HTTP APIs (RFC 9457); CloudEvents 1.0; OpenTelemetry, OTLP, W3C
Trace Context and the OpenTelemetry GenAI semantic conventions; OWASP ASVS and API Security Top
10; NIST SSDF; SLSA; SBOM in SPDX or CycloneDX.

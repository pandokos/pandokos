# Pandokos — Product Requirements

- Version: 0.5 (2026-12-10)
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
customer of the platform that creates and administers its tenants, and the LLM proxy is the first module,
`llm-gateway`, on a security **kernel** that tenancy, identity, authorization, keys, audit and the egress guard
belong to. Two more modules use the same kernel: from v0.6 a **credential broker** (`credential-broker`) injects
the tenant's credentials into calls to external APIs, and from v0.7 **pseudonymization** (`pseudonymization`)
replaces the personal data the tenant chooses with tokens before a request leaves and restores it in the answer.
Success is not measured by the number of providers or features, but by whether the
product is **a secure, verifiable, multi-tenant boundary between callers and LLM infrastructure**, and,
with the new modules, the other services outside the tenant's perimeter.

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
5. **Secrets are write-only.** A provider credential, or from R6 the credential of a connection, can be
   written, replaced and revoked, never read back.
6. **Least privilege**, including for the platform administrator and for the product's own
   processes and database roles.
7. **Auditable.** Sensitive operations and model calls leave verifiable evidence.
8. **No content.** Prompts and completions are not stored, logged or exported. There is no
   switch that turns this on. From R7 the one exception is the personal values that pseudonymization
   replaces with tokens: they are kept encrypted in its token vault, so that they can be restored, and
   never logged or sent to operational telemetry (PSN-04, PSN-09). A tenant can also have the text of its
   protected calls exported, with tokens, to a trace viewer of its own (PSN-18): off by default.
9. **Control plane and data plane are separate** concerns, with separate network exposure.
10. **Operable anywhere.** A single container with PostgreSQL is a complete installation.
    Kubernetes is supported, never required.
11. **Every call is measured and priced.** The price is an estimate; the provider's invoice is
    the authority.
12. **Transparent proxy.** Provider APIs are forwarded as they are. Pandokos does not translate
    between providers, retry, fall back or balance load on the caller's behalf. From R7 the only change
    to the content of a request is the pseudonymization the tenant has enabled, undone in the answer
    (PSN-06).

### Non-goals

Pandokos is not, and must not grow into: an identity provider; an agent, workflow or conversation
framework; a prompt manager or prompt store; a semantic cache; a content moderation or guardrail
engine (pseudonymization replaces the personal data that the tenant's rules recognise and judges nothing
else); a router that picks models, falls back or load-balances; a translator between provider
APIs; a billing, invoicing or payment system; a model host; a general-purpose API gateway (the credential
broker injects a credential into calls to the connections a tenant defines, and nothing more).

## 3. Glossary and actors

| Term | Meaning |
|---|---|
| Platform | One installation of Pandokos, run by an operator |
| Organization | A customer of the platform. It owns tenants, users, service accounts, token issuers, ceilings on its tenants, an audit log and a key-encryption key. It administers and never calls a model |
| Organization key | A key `pdk_o…` that authenticates an organization principal to the administration API. Since sprint 13.2 it is a key of an organization service account, which holds the roles |
| Organization scope | The third scope of isolation, between the platform's and the tenant's: a session that reads and writes the organization's own tables and no table of any tenant. A tenant is reached from it only after the database confirmed that it belongs to the organization |
| Organization key-encryption key | A key per organization and version, generated by Pandokos, wrapped by the installation's key-encryption key and wrapping the data keys of the organization's tenants. Held by the platform, rotated and erased per organization |
| Level (of a limit) | Who set a ceiling: `platform` (on an organization as a whole), `organization` (on one of its tenants) or `tenant`. A refusal and an event say which |
| Ceiling | A limit that a level above sets on the level below: the platform's on an organization, an organization's on a tenant. A child never exceeds its parent |
| Owner of a counter | The identifier a counter in the counter store is keyed by: a tenant's, or, for the platform's ceiling on an organization, the organization's |
| Totals | Sums of requests, tokens and cost per period, provider, model and currency that an organization reads of its tenants and the platform of its organizations, from the hourly rollups; never a record, a principal or a key |
| Adoption | The gift of an organization of its own to a tenant that has none (created by a v0.4 instance during a rolling upgrade, or imported by a move) |
| Upgrade completion | The operator's declaration, `pandokos upgrade complete`, that no instance of the previous release runs any more; from it on data keys are wrapped by organization keys, and the previous binary must not be started again |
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
| Kernel | The part of Pandokos that every module needs and that is about security and tenancy: organizations and tenants, identity and authentication, authorization, keys and encryption, the audit log, events, the egress guard, and the export, deletion and move of a tenant's data (from R5) |
| Module | The code of one product built on the kernel. It uses the kernel's services, owns its own tables and never reimplements security. Modules are compiled into the one binary; their names are in kebab case, their Go packages one lower-case word |
| `llm-gateway` | The module of the gateway between the tenant's applications and the model providers: providers, catalogue, prices, provider credentials, usage, limits, reports (Go package `llmgateway`) |
| `credential-broker` | The module that calls external APIs on behalf of a tenant's programs with credentials that Pandokos injects (Go package `credentialbroker`, from R6) |
| `pseudonymization` | The module that replaces personal data with tokens and restores it (Go package `pseudonymization`, from R7) |
| Key domain | One separate use of a tenant's keys, named by the module and the purpose, for example (`credential-broker`, connection credentials). Each domain has its own subkey and its own associated-data label: data encrypted in one domain cannot be decrypted in another |
| Credential injection | The caller sends its request without the secret and Pandokos adds the secret to the outgoing request; the secret never reaches the caller |
| Connection | An external API defined by a tenant for the credential broker: its base address, how the credential is presented and the credential itself |
| Pseudonymization | Replacing personal data with tokens so that it can no longer be attributed to a person without additional information kept separately and protected (GDPR, article 4(5)). Pseudonymized data is still personal data; it is not anonymization |
| Token (pseudonymization) | The substitute of one personal value, for example `<EMAIL_1>`. Not an access token |
| Scope (pseudonymization) | The person or matter inside a tenant, named by the caller, that a set of tokens belongs to. Erasing it erases its tokens |
| Recognizer | The statistical component that finds names of people and addresses in free text; it runs in a second container, optional and without state |
| Token vault | The table of the `pseudonymization` module that links each token to the personal value it replaces, so that the value can be restored. It belongs to a scope |
| Blind index | A keyed fingerprint of a value, stored next to its encrypted copy, so that the value can be searched for without being stored in clear |

Actors: platform admin, platform auditor; organization admin, organization auditor, organization billing; tenant owner, tenant admin,
credential manager, usage viewer, auditor, developer; service accounts; and the external systems:
provider, identity provider, event receiver (for example a billing system), telemetry collector, and from R6
the external API a connection points to.

## 4. Releases

Requirements are assigned to the release that first delivers them.

| Release | Theme | What a user can do at the end |
|---|---|---|
| **R1 — v0.1** | Core BYOK | Run one container with PostgreSQL, create tenants and virtual keys, store BYOK credentials, call OpenAI and Anthropic through stock SDKs with streaming, and read a usage record with cost for every call |
| **R2 — v0.2** | Governance | Enforce rate limits and budgets, sign in to the administration API with a local account or an external IdP, manage roles, read reports, delete a tenant cleanly |
| **R3 — v0.3** | Ready to operate | Deliver usage events to an external system, keep the key-encryption key in an external service, rely on a reviewed threat model, a tested restore and a stated upgrade policy |
| **R4 — v0.4** | Scale-out | Run several replicas, deploy on Kubernetes, dedicate a cell to a tenant, bind tokens to client certificates |
| **R5 — v0.5** | Kernel and organizations | Let a customer administer its own tenants: the platform creates an organization with its first administrator, and the organization creates its tenants, registers its token issuers, sets ceilings, reads usage totals and audits its own work; an organization has a key-encryption key of its own and lives in one cell. Inside, the code is a security kernel with the gateway as its first module, `llm-gateway`, with no change for installations |
| **R6 — v0.6** | Credential broker | Let a tenant's programs call external APIs through Pandokos without holding their credentials: the tenant defines connections, Pandokos injects the credential and sends the call only to the connection's address |
| **R7 — v0.7** | Pseudonymization | Keep the personal data a tenant chooses from leaving in clear: replaced with tokens before a model call and restored in the answer, streaming included, or protected and restored directly through an API; a person's entries erased on request |
| **R8 — v1.0** | Hardening | Rely on a security assessment and measured performance, organization level and the three modules included. The assessment is by an automated reviewer that wrote none of the code, not by an independent party |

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
| IAM-17 | Sensitive administrative operations can require a minimum authentication strength or freshness asserted by the IdP | C | after 1.0 | AUTH-H-09 |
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
| AZ-03 | Pandokos ships immutable built-in tenant roles: owner, admin, credential manager, auditor, developer, read-only, and the roles each module declares (usage viewer and inference for the LLM gateway, connection user for the credential broker) (the organization roles are in ORG-08) | M | R1 (admin, inference), R2 (all), R6 (connection user) | RBAC-05, RBAC-06 |
| AZ-04 | A tenant can define custom roles from the permission catalogue. Nobody can grant a permission they do not hold, at any level | S | R2 | RBAC-02, RBAC-03, new |
| AZ-05 | A role that is still assigned cannot be deleted; roles can be deactivated | S | R2 | RBAC-07 |
| AZ-06 | Platform roles are separate from tenant roles and imply no tenant membership: platform admin, platform auditor, and from R5 any role a platform service account holds. No platform role reads the usage or the costs of a tenant; totals per organization are read with a permission of their own (ORG-22) | M | R1 (admin), R2 (others) | SYS-01, SYS-13 |
| AZ-07 | The platform admin manages the organization lifecycle (from R5; the tenant lifecycle before), the provider and model catalogue and the platform's ceilings (on organizations from R5) | M | R1; reworked R5 | SYS-02, SYS-04 to SYS-07 |
| AZ-08 | No platform role can read, export or replace a tenant's secret. A platform admin can see credential metadata and can disable or revoke a tenant credential, with a reason, on the audit record. A change of the catalogue sends no stored credential to an address its tenant did not enter it for | M | R1 | SYS-08, SYS-09, SYS-10 |
| AZ-09 | A platform admin acting inside a tenant (its users, roles or keys) performs an explicit support action that requires a reason, is audited in the tenant's log and can be disabled by configuration | S | R2 | SYS-03, SYS-11, SYS-12 |
| AZ-10 | Managing credentials, managing identities and viewing costs can be granted separately | M | R2 | §7.2 |
| AZ-11 | The administration API tells a signed-in user who they are, which tenants they belong to and which permissions they hold in each, so that a client can offer only what is allowed. Hiding a function in a client is never the control: the API checks every request | M | R2 | new |

### 5.4 Vault and provider credentials

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| VLT-01 | A tenant can register several labelled credentials per provider. Exactly one is the default for each provider; a virtual key can be pinned to a specific credential. Pandokos never chooses between credentials on its own | M | R1 | VAULT-01, new |
| VLT-03 | A credential can be created, validated, replaced, disabled, revoked and deleted without recreating the tenant or its permissions | M | R1 | VAULT-03, VAULT-07 |
| VLT-04 | No API returns a secret after it is written. Only metadata is readable: provider, label, fingerprint, status, owner, the provider address it is for, timestamps of creation, validation and rotation, expiry if known | M | R1 | VAULT-05, VAULT-10 |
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
| GW-05 | Requests go only to destinations in the catalogue. The caller cannot influence host or URL, redirects are not followed, and a provider credential is sent only to the address (base URL, private or not) its tenant entered it for | M | R1 | PROXY-05, PROXY-06, PROXY-07 |
| GW-06 | Outbound connections to private and loopback addresses are refused unless the endpoint is explicitly marked private; link-local and the other forbidden addresses are refused for every endpoint. The check is made on the address actually dialled | M | R1 | SEC-DP-07, new |
| GW-07 | Request headers are forwarded from an allow-list. Inbound credentials and hop-by-hop headers are removed. HTTP parsing is strict | M | R1 | PROXY-07, SEC-DP-07 |
| GW-08 | The provider credential is injected by the proxy and never reaches the caller, including through errors, echoed headers and the body of an answer: a header that holds it is dropped, and each occurrence in a body is replaced with as many asterisks. Not recognised: the credential in another encoding, in a compressed answer, or divided between two events of a stream | M | R1 | PROXY-08 |
| GW-09 | Each API family exposes an allow-list of endpoints that Pandokos can meter. Other paths are rejected with a clear error | M | R1 | new |
| GW-10 | Provider errors are returned unchanged, except for sensitive headers. Errors raised by Pandokos use the error shape of the API family being called, plus a stable machine-readable code in a response header | M | R1 | PROXY-04, API-05, RATE-12 |
| GW-11 | Pandokos does not retry, fall back, or balance across providers, models or credentials | M | R1 | §4.2 |
| GW-12 | Every request gets a request ID, returned to the caller. W3C Trace Context from the caller is honoured | M | R1 | API-06, PROXY-11 |
| GW-13 | The caller can attach a bounded set of metadata to a request for attribution. Metadata is recorded with the usage, never used in a security decision and never forwarded to the provider | S | R1 | API-07, USAGE-06 |
| GW-14 | Usage is extracted from streaming and non-streaming responses. Any change to a request needed for this is documented and invisible to the caller | M | R1 | PROXY-12 |
| GW-15 | A unified OpenAI-compatible endpoint routes by model to any provider that itself offers an OpenAI-compatible API. Pandokos performs no semantic translation | S | unscheduled | API-03, PROXY-10 |
| GW-16 | Request size, header size, duration and per-tenant concurrency are limited | M | R1 (size, duration), R2 (concurrency) | SEC-DP-06, RATE-14 |
| GW-17 | Performance targets are stated, measured and published: latency added by the proxy, concurrent streams per instance, memory. On an instance with 2 CPUs, without the time of the provider: at 500 calls a second a call waits p50 ≤ 5 ms and p99 ≤ 20 ms, and p99 ≤ 50 ms with nine limits in the shared store; 5,000 concurrent streams of 5 events a second each, none lost, the delay of an event p99 ≤ 20 ms. The [figures](../operations/performance.md) name their machine | S | R8 | NFR-PERF-01 to 03 |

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
| OBS-04 | Operational telemetry holds no content and no secrets. The text of protected calls has a channel of its own (PSN-18) | M | R1 | OTEL-07 |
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
| SEC-09 | A security assessment takes place before 1.0, by a reviewer that wrote none of the code. *Amended on 2026-12-25: the row asked for an independent review. No person and no firm outside the project was available; the assessment was made by an automated reviewer that wrote none of the code, and 1.0 states the limitation. An independent assessment stays wanted.* | S | R8 | §22 |

**Delivered (sprint 12.2).** SEC-05 is met as "reviewed" for R3: the [security model](../architecture/security-model.md)
names code and proof for every boundary, statement and threat, a repository test holds it, and the first
[review record](../architecture/threat-model-review-2026-11.md) states what the review found and what it did not
cover ([ADR 0074](../adr/0074-threat-model-review-and-continuous-fuzzing.md)). The record was written by the
authors of the code: SEC-09 (the independent review) stays with R8 (v1.0). SEC-06 gains the checks of the release
by digest and the nightly scans of the same ADR.

**Delivered (sprint 10.2).** SEC-09 is met as amended, in part: an automated reviewer that wrote none of the code assessed
fifteen of sixteen areas, and the [record](../architecture/threat-model-review-2026-12e.md#limitation) states the limitation, the
findings and what was not assessed. Area A1, identity and sessions, was not completed; no result is claimed for it. SEC-05 is
met again for the three modules: each row of the security model has a status in the same record.

### 5.14 Deployment and operations

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| OPS-01 | Pandokos ships as one multi-architecture container image that runs without an orchestrator. PostgreSQL is the only mandatory dependency | M | R1 | DEP-03, NFR-MAINT-03 |
| OPS-02 | A supported Docker Compose setup runs a single instance with PostgreSQL | M | R1 | DEP-01 |
| OPS-03 | A supported Docker Compose setup runs several replicas behind a load balancer | S | R4; tested (sprint 8.1) | DEP-01 |
| OPS-04 | A supported Kubernetes deployment covers configuration, secrets, probes and rolling updates. From v1.0 the chart is published, signed, in the registry of the images | S | R4; tested (sprint 8.2) | DEP-02 |
| OPS-05 | Gateway, administration and background work can run in one process or separately. The API contract does not depend on the topology | M | R1 (one process), R4 (separate); tested (sprint 8.2) | DEP-05 |
| OPS-06 | Isolation tiers: *pool* (shared cell, the default), *silo* (a cell that serves exactly one tenant, from R5 exactly one organization, and refuses any other), *bridge* (a platform with both). The API contract is the same in every tier. Delivered in sprint 13.4: the pin names an organization, the bridge reference routes by organization ([ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md)) | S | R4 (tenant), R5 (organization) | §5.3 |
| OPS-07 | Moving a tenant (from R5, an organization with all its tenants) between pool and silo is a documented operator procedure. Delivered in sprint 13.4: `pandokos organization-move` and its guide; `tenant-move` is removed ([ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md)) | C | R4 (tenant), R5 (organization) | §5.3 |
| OPS-08 | Static settings come from a file and environment variables; secrets are referenced as files. Dynamic settings live in the database and are managed through the API | M | R1 | NFR-MAINT-02 |
| OPS-09 | Schema migrations are versioned and run by an explicit command. An instance refuses to start against a schema it does not match | M | R1 | DB-03, NFR-MAINT-05 |
| OPS-10 | Backup and restore, including keys, are documented, and a restore is tested | M | R2 (documented), R3 (tested); tested (sprint 12.3) | NFR-AV-05 |
| OPS-11 | Behaviour on failure of each dependency is defined. If authorization or the credential cannot be verified the request is not forwarded | M | R2 | NFR-PERF-05, NFR-AV-01, NFR-AV-02 |
| OPS-12 | On shutdown, in-flight streams are drained up to a configurable deadline | M | R1 | new |
| OPS-13 | Releases follow semantic versioning with upgrade notes, and upgrading from the previous minor version is supported (the policy: [upgrade guide](../operations/upgrade.md); the path is tested on every pull request). In force from v1.0 with [what 1.x keeps stable](../reference/stability.md); the step from v0.7 to v1.0 does not roll and has [its checklist](../operations/upgrade.md#the-upgrade-to-v100-step-by-step) | S | R3 | NFR-MAINT-05 |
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
| ORG-01 | An organization is the party the platform has an agreement with: it has an ID, a unique name, a display name, a state (active, suspended, deleting, deleted), a maximum number of tenants and a billing currency. The state `deleted` is terminal: it keeps the row for the audit log and frees the name (sprint 13.1). It owns tenants, users, service accounts, token issuers, ceilings on its tenants, an audit log and an event stream. The topology is platform, organization, tenant | M | R5 | M-2, §3 |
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
| ORG-17 | An organization registers a sign-in identity provider of its own, as data, for its users, with group rules for the organization role and for roles in its tenants. A sign-in provider is a different object from a token issuer. Without one, organization users are local accounts only. Delivered in sprint 13.4 ([ADR 0096](../adr/0096-the-sign-in-provider-of-an-organization.md)); moved there from sprint 13.2 (maintainer, 2026-12-14) | S | R5 | O-3, ADR 0058 |
| ORG-18 | Model grants cascade: the platform grants a model to an organization, the organization grants it to its tenants, and nothing beyond what it received. Delivered in sprint 13.3 ([ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md)); a model of availability `all` cannot be withheld | M | R5 | M-8, CAT-05 |
| ORG-19 | Ceilings are hierarchical. The platform caps each organization as a whole, the total of its tenants; the organization caps each of its tenants; the tenant sets its own rules. A child never exceeds its parent and the sum of the children's ceilings may exceed the parent's. A request is admitted only if every level admits it, reserves and settles at every level, and a refusal names the level. The organization's total is counted in a counter per organization, consistent within a cell. On upgrade no ceiling changes meaning. Delivered in sprint 13.3 ([ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md)): a refusal names the level in the `X-Pandokos-Limit-Level` header (and in the operator's log and M10), and a refusal of the platform's level carries no limit or remaining; per-minute and concurrency ceilings of the platform may count twice while v0.4.1 and v0.5 run together | M | R5 | §7, LIM-04 |
| ORG-20 | An organization has a billing currency. A cost ceiling or a cost total of an organization counts the tenants whose active currency is that one; tenants in another currency are reported separately and never converted. Delivered in sprint 13.3: a cost ceiling is accepted only in the billing currency and counts the tenants whose active currency it is | M | R5 | O-5 |
| ORG-21 | An organization reads the totals of its own tenants: per tenant, provider, model, currency and period, requests, token sums and cost, with a report and an export. It never reads single usage records, principals, keys, caller metadata, the tenant's own limit events or the tenant's price lists. A tenant reads which organization it belongs to and that the organization reads its totals. Delivered in sprint 13.3 ([ADR 0093](../adr/0093-usage-totals-by-level.md)); the price lists a tenant owns are unchanged and stay the tenant's | M | R5 | M-4, M-18, ADR 0054 |
| ORG-22 | The platform reads the totals of each organization, per provider, model, currency and period, with a report and an export, and never anything per tenant. Each level reads the totals of the level directly below it, never the detail of the levels further down. Operational telemetry still carries no cost or token count per tenant or organization (OBS-07). Delivered in sprint 13.3 ([ADR 0093](../adr/0093-usage-totals-by-level.md)) | M | R5 | M-18 |
| ORG-23 | An organization has an audit log of its own, with its own hash chain, head, verification, export and retention. It records what organization principals do at the organization level; what they do inside a tenant is in the tenant's log, and what the platform does to an organization is in both logs | M | R5 | §9, AUD-04, AUD-06 |
| ORG-24 | An organization has an event stream through the outbox to a signed webhook of its own: tenant created, suspended or deleted; an organization ceiling reached or exhausted; the platform's ceiling on the organization reached or exhausted. Delivered in sprint 13.3 ([ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)): one webhook, skip after the last attempt, recovery by export | S | R5 | §9, EVT-03, EVT-04 |
| ORG-25 | Each organization has a key-encryption key of its own, held by the platform, created with the organization and wrapping the data keys of its tenants; it is wrapped by the installation's key-encryption key or, with the transit provider, a key of its own in the transit service. No key opens the data keys of two organizations. Deleting an organization destroys its key. The key rotates per organization, with the re-wrap of its tenants' data keys, next to the rotation of the installation key. A key held by the customer in its own key service is not in scope before 1.0. Delivered in sprint 13.1 without the transit clause: the organization key is wrapped by the installation's key, local or transit; the transit clause is delivered in sprint 13.4: with `vault.kek.transit.organization_keys.enabled` each organization has a key of its own in the transit service, destroyed with the organization ([ADR 0090](../adr/0090-a-key-encryption-key-per-organization.md), [ADR 0097](../adr/0097-a-transit-key-per-organization.md)) | M | R5 | M-16, §9, VLT-09 to VLT-11 |
| ORG-26 | An organization lives in exactly one cell and its tenants follow it. A silo cell is pinned to an organization and refuses any other; a pool cell holds many organizations. A cell belongs to whole organizations and a tenant never leaves its organization's cell: a tenant that needs a cell of its own is created in an organization of its own. Delivered in sprint 13.4 ([ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md)) | S | R5 | §10, OPS-06 |
| ORG-27 | The move between cells moves an organization with all its tenants and its key-encryption key, in one operation, with suspended source, digests, audit chains carried verbatim and release behind a receipt. Delivered in sprint 13.4 ([ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md)) | C | R5 | M-17, OPS-07 |
| ORG-28 | What the model deprecates keeps working with a warning until v1.0.0 and is refused from v1.0.0: the pin of a cell to a tenant, read as the organization of that tenant; a platform issuer whose identities map into tenants of different organizations; an identity mapped in several tenants | S | R5 (warning), R8 (removal) | O-1, O-2, §6.4 |

**Decisions.** The source column names the decisions of the [organizations design](../../planning/proposals/organizations-high-level-design.md)
(M-n for the maintainer's decisions of section 2, O-n for the open points of section 13); the decision records are written by the
sprints of epic 13. The usage totals amend [ADR 0054](../adr/0054-usage-data-is-the-tenants.md) by a new record.

### 5.17 Kernel and modules

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| KRN-01 | The code is divided into a kernel, modules and a runtime shell. The kernel holds what every module needs: tenancy at three levels, identity and authentication, authorization, keys and encryption, the audit log, events, the egress guard and the export, deletion and move of a tenant's data. Each module is one product (`llm-gateway`, `credential-broker`, `pseudonymization`) and reimplements none of these. Kernel and modules are compiled into one binary with one database; nothing is loaded at run time | M | R5 | K-1, K-2, §5.1, §5.2 |
| KRN-02 | A module has a name in kebab case, used wherever a person or a tool sees it (configuration keys, Helm values, audit records, metric labels, key-domain labels, permission names, documentation), and a Go package of one lower-case word (`llmgateway`, `credentialbroker`, `pseudonymization`) | M | R5 | K-3, P-4, P-7, §5.3 |
| KRN-03 | A module imports the kernel's public packages and its own, never another module and never a kernel package marked internal; the kernel never imports a module. A repository test and the linter check the rule on every build; the violations found when the rule is introduced are listed as known exceptions, and none is left at the end of R5 | M | R5 | K-4, §5.4 |
| KRN-04 | Every table has exactly one owner, the kernel or one module, written in an ownership map that a test checks. Only the owner writes a table or changes its structure; other code asks the owner through its interface or reacts to its events. The organization tables belong to the kernel; the tables of each module to the module | M | R5 | K-5, §5.5 |
| KRN-05 | A module that needs another never imports it and never reads its tables: it declares a port in its own code, the composition root connects the port to the other module, and the dependency is optional, with an implementation that does nothing when the other module is absent or not configured. Notifications that need no answer are events | M | R5 | K-6, K-11, P-6, §5.6 |
| KRN-06 | A module is plugged in through one contract: its name, permissions, roles, migrations, tables, event types, routes and jobs, and how a tenant's data is exported, deleted and moved. The administration routes, the declarative export and apply, the tenant export, the deletion and the move between cells walk the list of modules, so that adding a module changes none of them. The contract is internal and is not covered by the compatibility promise of 1.0 | M | R5 | K-10, P-2, §8, §10 |
| KRN-07 | Each separate use of a tenant's keys is a key domain, named by the module and the purpose, with its own subkey derived from the tenant's data key and its own label in the associated data: a value encrypted in one domain cannot be decrypted in another, even in the same tenant. Destroying the tenant's data key erases every domain of every module. The provider credentials of `llm-gateway` keep today's labels, with no re-encryption | M | R5 | K-8, P-3, §7.2 |
| KRN-08 | The kernel holds the keys and modules hold their data. A module asks the kernel to encrypt, decrypt or compute a keyed fingerprint in one of its key domains, and never receives a key (mode A only); the kernel offers a sealed-value library with a bounded cache for the secrets modules keep in their own tables. Only the kernel uses the encryption libraries | M | R5 | K-9, P-8, §5.3, §7.3 |
| KRN-09 | Migrations 0001 to 0020 stay as the shared history. From the boundary onwards each owner has its own migrations; the kernel's are applied first, then each module's in the order of the composition root. An instance still refuses to start against a schema it does not match (OPS-09) | M | R5 | K-5, §5.5 |
| KRN-10 | The boundary changes nothing that installations see: no API, configuration key, Helm value, stored data format or migration history. Upgrading from v0.4 is an ordinary minor upgrade (OPS-13) | M | R5 | §11.2, §11.7 |
| KRN-11 | While modules run in the same process, a module has no identity of its own towards the kernel: its name is a label in key domains, audit records and permission names, not a credential. A module run in a separate process gets a workload identity, after 1.0 | M | R5 | K-7, §6 |

### 5.18 Credential broker

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| BRK-01 | A tenant defines connections to external APIs: a name unique in the tenant, the base address of the API and the presentation scheme of the credential (an API-key header, a bearer token, a user and password). The credentials are the tenant's; credentials of the organization or the platform are not in scope before 1.0 | M | R6 | §9.1, P-1 |
| BRK-02 | The credential of a connection is written, replaced and revoked, never read back (principle 5). It is kept in the module's table, encrypted in the key domain (`credential-broker`, connection credentials), bound to its tenant, record and key version | M | R6 | §9.1, K-8, P-3, P-8 |
| BRK-03 | A program calls through a connection with its own key or token and names the connection; the tenant derives from the credential (TEN-02). The call is refused unless its account holds the permission to use that connection. A connection of another tenant answers as one that does not exist (TEN-08). Service accounts of an organization or of the platform make no brokered call; they oversee the connections of the tenants below them: metadata, disabling and revoking, with a reason | M | R6 | §9.1, AZ-01, ORG-10 |
| BRK-04 | The credential is opened only after the call is authenticated and authorized, for the time of the call plus a bounded cache lifetime, and injected into the outgoing request according to the connection's scheme. Inbound credentials are removed. The credential never reaches the caller, including through errors and echoed headers | M | R6 | §9.1, GW-08, VLT-06 |
| BRK-05 | A brokered call goes only to the connection's address, through the egress guard: the caller cannot change host or base path, redirects are not followed, private and loopback addresses are refused unless the connection is explicitly marked private, and link-local and the other forbidden addresses are always refused, checked on the address actually dialled | M | R6 | §9.1, GW-05, GW-06 |
| BRK-06 | What the external API answers is returned unchanged except for sensitive headers. Errors raised by Pandokos have a documented shape and a stable code. Timeouts are configurable and the caller's disconnect cancels the call | M | R6 | §11.3 |
| BRK-07 | Every change to a connection or its credential is audited (AUD-01), and every brokered call is attributable to request, tenant, caller and connection. Metrics of brokered calls carry no secret and no tenant identifier as a label (OBS-07). Canary tests search every output for the credential (VLT-14) | M | R6 | §11.3, VLT-15 |
| BRK-08 | Connections are managed through the administration API, with permissions declared by the module, and are a declarative kind without their secrets (CAT-10) | M | R6 | §11.3, K-10 |
| BRK-09 | A tenant's connections are part of its export (without secrets), its deletion (the credentials erased with the tenant's data key) and the move of its organization between cells. The records of its calls are in the export and are removed after a configured time | M | R6 | §11.3, TEN-11, TEN-12, ORG-27 |

| BRK-10 | A connection can hold a credential that expires and that Pandokos renews (OAuth 2.0: the grant in which a person of the tenant consents once, through an application that the tenant's organization registers, and the grant with the tenant's own client credentials). What renewal needs (the refresh token, the client secret) is kept under BRK-02 and never read back. Renewal is serialized per connection across replicas, and a refresh token the provider replaces is stored before the old one is discarded. A connection whose renewal fails has a state the tenant admin can read, its calls are refused with a stable code, and an event tells the tenant. Revoking a consent destroys it in Pandokos and tells the provider where the application says how. The provider's token and revocation addresses are reached through the egress guard (BRK-05); the authorization address is opened by the person's browser. Added on 2026-12-21, reworded on 2026-12-23 | M | R6 | maintainer, 2026-12-21 |

**Scope.** The base function of the broker is credential injection with credentials owned by the tenant, their renewal
included (BRK-10). Counters and limits per connection and credentials supplied by the organization or the platform are
later extensions, each a separate decision. `llm-gateway` does not use the broker for its provider keys.

### 5.19 Pseudonymization

Sources `S-n` are the decisions of the accepted
[pseudonymization proposal](../../planning/proposals/pseudonymization-high-level-design.md).

| ID | Requirement | Pri | Rel | Source |
|---|---|---|---|---|
| PSN-01 | The `pseudonymization` module replaces the personal data a tenant chooses to protect with tokens and lets authorized code restore it. Pseudonymized data is still personal data (GDPR, article 4(5)); the module does not anonymize, and the documentation says so | M | R7 | §1.3, §9.2 |
| PSN-02 | The policies belong to the tenant: which kinds of personal data are protected, patterns and term lists of its own, an allow list of values never replaced, and what to do with content that cannot be read. The kinds are the nineteen of the recognizer's contract. A policy lists its kinds, also when the list is empty; a kind that the installation cannot find is refused when the policy is written, and the calls of a stored policy that cannot be applied are refused. A tenant has at most one default policy; a service account can be bound to another or exempted, and models can be exempted. Without a policy a model call is not changed and not refused, and the direct API replaces only the values its scope already knows. A policy written by a release before 1.0 is not read: the upgrade stops until it is removed. The caller cannot weaken a policy; weakening or removing protection needs a permission of its own. Policies are managed through the administration API and are a declarative kind, with audit. Amended on 2027-01-01 | M | R7 | S-2, §9.2, §11.4 |
| PSN-03 | Personal data is found in free text by the recognizer (PSN-12), every kind of it. Pandokos finds by itself only what a scope already knows (PSN-14) and what the tenant's own patterns and term lists describe; the program holds no list, rule or format that finds personal data. Amended on 2026-12-21 and 2027-01-01 | M | R7 | §1.3, §9.2 |
| PSN-04 | The link between tokens and values is kept in a token vault owned by the module, under row-level security, and belongs to a scope that the caller names. Inside a scope the same value gets the same token in every call; each word of a name has its own. Tokens are numbered by kind (people, first names and surnames share one counter), unique in the scope, never reused and not computed from the value. A value is stored encrypted in the module's key domain, bound to tenant, token and key version, and a keyed index keeps it from being stored twice; it is compared in memory, and nothing by which it could be compared is stored in clear. Without a scope, tokens live for one call and nothing is stored. The label of a token follows the language of the call, for each of the nineteen kinds in five languages; a token written in any of the languages is read and restored; a token written by a release before 1.0 is not (added on 2027-01-01). Amended on 2027-01-01 | M | R7 | S-4, S-5, amends K-12 and P-9 |
| PSN-05 | A direct API protects texts and restores tokens within a scope, even much later. Restoring needs a permission of its own, gives back only values of that scope, leaves tokens it does not know untouched and lists them; on request it refuses instead of restoring in part. A caller can check tokens without seeing values, declare known people and end the declaration, and retire a scope into another. A scope restores values normalized or exactly as written, and can link a typing error to the known word it resembles, off by default | M | R7 | S-5, S-10, S-12 |
| PSN-06 | `llm-gateway` uses the module through a port of its own: the request of a protected service account is pseudonymized before it leaves and the answer restored when it comes back, for every provider family, with one vault query per request, and none without a scope. Without the module the calls of accounts that have a policy are refused; for the others the gateway works as before. Restoring an answer is part of the call the caller was allowed to make | M | R7 | K-11, P-6, S-1, S-3, S-8 |
| PSN-07 | Streaming answers are restored event by event (GW-03): only the characters that may be the start of a token are held back until the next event. Arguments of tools are restored too. The gateway restores only the tokens issued for the call; a token altered by the model or never issued is left untouched and reported to the caller. Spaces next to the brackets of a token are accepted | M | R7 | S-5, S-9 |
| PSN-08 | A person is erased by erasing a scope, or one declared person in it; a single value can be erased too. Their tokens can no longer be restored. Entries unused for a period the tenant admin sets are deleted by the worker. Deleting a tenant destroys its data key and with it every value, backups included (VLT-11) | M | R7 | S-4, S-12, §9.3 |
| PSN-09 | No personal value appears in logs, traces, metrics, events, error messages or audit records; a restoration is audited with the token, never the value. Usage counts the protected values per tenant. Canary tests plant personal values and search every output for them | M | R7 | §9.2, §9.3, VLT-14 |
| PSN-10 | A tenant's policies, their bindings and its token vault are part of its deletion and of the move of its organization between cells. Its export carries the policies, without their content, and the bindings; the values of the vault are in it only on request, with a permission of its own. The content of a policy leaves with the declarative export (PSN-02). Amended on 2026-12-24, as built | M | R7 | §11.4, TEN-11, TEN-12, ORG-27 |
| PSN-11 | The documentation states the limits plainly: detection is not perfect, and data the policy does not recognise, or the application does not mark, reaches the provider; without a recognizer nothing new is found, also no e-mail address and no card number; a kind that a policy does not list is not looked for, so a date of birth stays in clear unless `date` is listed, and `date` is a declared kind; some parts of a request cannot be changed, and what only the statistical model finds there refuses nothing; with a scope the provider sees the same token for the same person in every call of that scope, without one it sees no stable token; pseudonymization lowers the risk and does not guarantee the absence of personal data; a name declared as one text is not found word by word, and without a recognizer a single word of it stays in clear; with a recognizer a declared name that is also an ordinary word can be judged not a name and stay in clear; similar words need a recognizer and a language with lists of names; release 1.0 reads no pseudonymization data of 0.x, and a text protected by 0.x that was not restored before the upgrade stays protected. Amended on 2027-01-01 | M | R7 | S-4, S-13, S-14, PRV-02 |
| PSN-12 | Personal data is found in free text by a statistical recognizer, for the kinds, languages and countries its catalogue lists; a policy can protect each of them (PSN-02). The recognizer runs in a separate container and is optional: without it only known values and the tenant's own rules are replaced. A kind is *measured* for a language and a country when at least 90 values in 100 are replaced and at most 3 harmless words in 100 are marked, on texts written by the project; the other kinds are *declared*, with no figure. The recognizer stays within 1,000 MB and answers a chat message of 85 characters within 100 ms at the 95th percentile, on 2 vCPU of a machine the release names; the time for 1,500 characters is published beside it, for prose and for text full of codes, with no bar. The release states the figures by kind, language and country. Neither a text nor a found value appears in any output of the recognizer (PSN-09). Added on 2026-12-21, amended on 2026-12-23, 2026-12-24 and 2027-01-01 | M | R7 | maintainer, S-7, S-11, section 5.1 of the proposal |
| PSN-13 | A call of a protected service account that needs protection and cannot have it is refused with a stable error code, and nothing is forwarded. No setting continues in clear | M | R7 | S-3 |
| PSN-14 | Values already known to a scope, or declared by the caller, are found without the recognizer, with one comparison for every kind: capitals and accents do not count, a value is found as whole words, and in a value that holds a digit spaces and punctuation do not count. E-mail addresses, addresses and values of `others` are compared with their signs. A known word of a name, also a whole name declared as one text, is judged by the recognizer when the installation has one, and replaced everywhere when it has none. A value stored by a release before 1.0 is not one of them. Amended on 2027-01-01 | M | R7 | S-6 |
| PSN-15 | In a call of a protected service account, content that cannot be analysed (images, audio, files, text kept at the provider) is refused unless the policy allows it | M | R7 | S-8 |
| PSN-16 | A valid JSON document stays valid after protection and after restoration | M | R7 | S-13 |
| PSN-17 | The policy says whether the whole request is pseudonymized or only the parts the application marks. What is not marked passes unchanged and unchecked: what to protect is the responsibility of the caller | M | R7 | S-14 |
| PSN-18 | The text of a call can be exported over OTLP, with tokens, as the model saw it: only for protected accounts, only when enabled, with audit, to a destination of the tenant or its organization, never to operational telemetry. A failing destination never blocks or slows the call | M | R7 | S-15 |

**Delivered (sprint 17.4).** The upgrade from 0.7 stops, changing nothing of the data, on a policy or a stored value of
0.x (PSN-02, PSN-04, PSN-11; migration `0057`), and a vault of 0.7 is in the upgrade test. The
measured kinds of PSN-12 hold on the image that CI built. Not delivered by it: the time of PSN-12 on the reference server,
which the [release page](../releases/v1.0.0.md#recognition) gives as not measured.

**Decisions.** The source column of sections 5.17 to 5.19 names the decisions of the
[kernel and modules design](../../planning/proposals/kernel-and-modules-high-level-design.md) (K-n for the decisions of
sections 5 to 9, P-n for the maintainer's answers of section 12) and its sections (§n); the decision records are
written by the sprints of epics 14, 15 and 16.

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
| UC-14 | An operator dedicates a cell to a tenant (from R5, to its organization: sprint 13.4) | R4 | OPS-06, OPS-07 |
| UC-15 | With no IdP, a platform admin signs in with a local account, creates a tenant and a local account for its administrator (from R5: an organization and its first administrator, who creates the tenant) | R2 | IAM-18 to 22, ORG-05, ORG-16 |
| UC-16 | A user with a limited role (for example usage viewer) signs in and is told exactly the permissions of that role | R2 | AZ-11 |
| UC-17 | A platform admin creates an organization with its first administrator and sets its ceilings | R5 | ORG-01, ORG-05, ORG-19 |
| UC-18 | An organization registers a token issuer, creates a tenant and maps a program of the issuer onto a service account of the tenant | R5 | ORG-05, ORG-12, ORG-13 |
| UC-19 | An organization reads the totals of its tenants and the platform reads the totals of the organization | R5 | ORG-21, ORG-22 |
| UC-20 | An operator pins a cell to an organization and moves the organization between cells (delivered in sprint 13.4) | R5 | ORG-26, ORG-27 |
| UC-21 | A tenant admin defines a connection to an external API and stores its credential | R6 | BRK-01, BRK-02, BRK-08 |
| UC-22 | A program of the tenant calls the external API through the connection without holding its credential; a call to another address, or by an account without the permission, is refused | R6 | BRK-03 to BRK-07 |
| UC-23 | A tenant admin sets pseudonymization rules; a service calls a model, streaming, and the personal data is replaced with tokens before the request leaves and restored in the answer | R7 | PSN-02, PSN-03, PSN-06, PSN-07, PSN-13, PSN-17 |
| UC-24 | A program protects personal values through the direct API and, later, a program holding the restore permission restores them | R7 | PSN-04, PSN-05 |
| UC-25 | A person asks to be erased: the tenant deletes that person's entries from the token vault and their tokens can no longer be restored | R7 | PSN-08 |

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
deprecated and when it is removed. Inside, the import test passes with no known exception, every table
has one owner, and the kernel's mechanisms (administration routes, declarative export, tenant export,
deletion, move) serve `llm-gateway` through the module contract; the stored provider credentials of
v0.4 decrypt as before.

**R6 — v0.6.** A tenant admin defines a connection and stores its credential, which no API returns. A
program of the tenant calls the external API through the connection with its own key or token, and the
call reaches the API with the credential injected; the program never sees it, including in errors. A
program without the permission, a connection of another tenant and an address other than the
connection's are refused. The credential is in no log, metric, trace or audit record. A tenant's
connections are exported without secrets, erased with the tenant and moved with its organization.
A connection to an API that issues expiring tokens keeps working across the expiry of its token
without the program or an admin doing anything; when the consent is revoked, its calls are refused
with the documented code and the tenant is told.

**R7 — v0.7.** With the tenant's policy, the personal values it recognises reach the provider as tokens,
the same value with the same token in every call of the same scope, and the answer comes back with the
original values, streaming included and with tokens split across events, through the official SDKs. A
service account without a policy sees no change; for a protected one, a call whose protection cannot be given is refused and nothing
is forwarded. With markers, only what the application marked is replaced. The direct API protects and restores, and restoring without the
permission is refused. A person's entries are erased on request and their tokens are no longer
restored. No personal value is in any log, metric, trace, event or audit record. Names of people
and addresses written in free text are replaced too, in the supported languages, with the measured
rates of the release and within its hardware budget; for names the target of 95% stands and 90% or
more, at the lower end of the 95% confidence interval, is accepted (PSN-12, decided on 2026-12-24). The text of a call is exported only for a protected account, with tokens, and only
when enabled. The documentation states what detection does not catch.

**R8 — v1.0.** Published performance figures meet the targets or the targets are revised, and the
load tests and the failure injection cover the organization level and the three modules; the
security assessment, made by an automated reviewer that wrote none of the code, covers the organization scope,
`credential-broker` and `pseudonymization`, and has no open finding of critical, high or medium severity but the three limits
that the maintainer accepted on 2026-12-26 (F-57, F-59 and F-60); the restore drill and the upgrade test
include the data of the two new modules; what R5 deprecated is removed.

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
| Step-up authentication as a general requirement (AUTH-H-09) | Could-have, after 1.0, limited to checking IdP claims (IAM-17) | Step-up is performed by the IdP |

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
unscheduled). Hardening moves after organizations.

**Kernel and modules.** The gateway was the whole product. Version 0.5 of this document makes it the first module,
`llm-gateway`, on a security kernel (KRN-01 to KRN-11, R5 with the organizations), and adds two modules on the same
kernel: the credential broker (BRK-01 to BRK-09, R6) and pseudonymization (PSN-01 to PSN-11, R7), with use cases
UC-21 to UC-25. On 2026-12-21 the maintainer added BRK-10 (credentials that renew themselves) to R6 and PSN-12
(statistical detection of names and addresses) to R7, and amended PSN-03: both had been left for after 1.0, and the
first integrator needs them. On 2026-12-23, with the acceptance of the
[pseudonymization proposal](../../planning/proposals/pseudonymization-high-level-design.md), PSN-02 and PSN-04 to PSN-12 were
amended and PSN-13 to PSN-18 added. Principles 5, 8 and 12 and the non-goals state the two exceptions the new modules bring. Hardening
becomes R8; IAM-17, GW-17, SEC-09 and the removal of ORG-28 move with it. On 2026-12-24, at the close of epic 16, the
maintainer amended PSN-12 and the criteria of R7: names were measured at a lower end of 93.2%, under the target of
95%, and are accepted at 90% or more; and PSN-10, to the form in which the export was built. On 2026-12-26 GW-17 got the
loads at which its targets are judged, which it had not named, and a p99 of 50 ms instead of 20 for nine limits in the
shared store, where 33 was measured ([ADR 0109](../adr/0109-load-targets-and-what-was-changed-for-them.md)). On the same day the
maintainer moved IAM-17 after 1.0. On 2026-12-25 SEC-09 and R8 were amended: the assessment before 1.0 is made by an
automated reviewer that wrote none of the code, not by an independent party. On 2026-12-26 the maintainer accepted three
limits above low as an exception to the criteria of R8. On 2027-01-01, with the design of the
[recognition boundary](../../planning/proposals/recognition-design.md), the maintainer amended PSN-12: figures by kind, language
and country instead of one target for names and addresses, 1,000 MB instead of 600, and no bar for the time of 1,500 characters.
PSN-02, PSN-03 and PSN-11 were amended with it, and PSN-04 got the labels by language: the recognizer finds every kind, and the
program finds only what it was told.
On the same day PSN-04, PSN-11 and PSN-14 were amended for one comparison of known values for every kind, declared
names that are looked for whole, and similar words judged by the recognizer; addresses are compared with their signs
([ADR 0115](../adr/0115-what-the-module-does-alone-and-who-decides-on-a-known-word.md)).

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

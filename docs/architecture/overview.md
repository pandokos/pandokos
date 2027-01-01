# Architecture overview

- Status: high-level design, 2026-11-11
- Scope: the whole product up to 1.0, with more detail for the first release
- Companions: [data model](data-model.md), [security model](security-model.md),
  [requirements](../requirements/README.md), [decision records](../adr/)

This document describes the shape of the system and the reasons behind it. Each choice that had a
real alternative is recorded in an ADR, linked where it is discussed.

## 1. What drives the design

Four properties of the problem decide most of the architecture.

**The workload waits; it does not compute.** A model response takes seconds, during which the
proxy copies bytes. The work Pandokos adds to a request (verify a credential, pick a key, check a
counter, parse usage) takes microseconds to a few milliseconds. The data plane therefore has to
hold many long-lived streaming connections cheaply, and must not touch the database on the hot
path once its caches are warm.

**The component holds every tenant's provider keys.** That makes the size of the trusted code
base and of its dependency tree a first-order concern, more than raw speed.

**Isolation must survive a bug.** One forgotten filter in one query must not leak data. The
database has to enforce the tenant boundary on its own.

**A single container must be a complete product.** Anything beyond PostgreSQL is optional and
appears only when the deployment needs it.

## 2. System context

```mermaid
flowchart LR
    subgraph callers[Callers]
        app[Applications and agents<br/>provider SDKs]
        ops[Back ends, automation, CLI]
        ppl[People<br/>a browser client]
    end
    subgraph pandokos[Pandokos]
        gw[Gateway<br/>data plane]
        adm[Admin API<br/>control plane]
        wrk[Worker<br/>background jobs]
    end
    idp[Identity provider<br/>OIDC, JWKS]
    prov[Model providers]
    ext[External APIs of connections<br/>and their token endpoints]
    pg[(PostgreSQL)]
    vk[(Valkey<br/>counter store, with several instances)]
    kms[KEK provider<br/>file or transit key service]
    otel[OTLP collector]
    evt[Event receiver<br/>for example billing]

    app -->|native provider API| gw
    ops -->|REST, keys| adm
    ppl -->|REST, session cookie| adm
    gw -->|native provider API| prov
    gw -->|brokered calls, token requests| ext
    gw --- pg
    adm --- pg
    wrk --- pg
    gw -.-> vk
    gw -.-> kms
    adm -.-> kms
    gw -.->|JWKS| idp
    adm -.->|JWKS| idp
    gw -.-> otel
    wrk -->|events| evt
```

The topology has three levels: the **platform** (one installation), **organizations** (a group of tenants with its own
administrators, audit log and key-encryption key, that creates and administers its tenants) and **tenants** (the unit of
isolation, where models are called). Isolation has a scope for each ([ADR 0089](../adr/0089-organizations-the-third-scope-of-isolation-and-authorization.md)):
the platform and an organization administer and never read a tenant's data, and an organization never calls a model. A tenant's
organization is a row of a link table, adopted for tenants that predate organizations. Every credential belongs to a
service account and every person to one level: the platform and each organization have service accounts with keys
(`pdk_o…` for an organization) and tokens, an organization registers the token issuers its tenants map identities of (one
identity maps onto one account in the organization, so a token names no tenant), an organization has users that sign in by
naming it, and it opens support actions in its tenants ([ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)). The key hierarchy gained a level: installation key, organization key,
data key ([ADR 0090](../adr/0090-a-key-encryption-key-per-organization.md)). The administration API has routes under
`/v1/organizations/{organization}` for an organization's tenants, keys and audit log; the platform no longer creates tenants.
Models are granted in cascade, from the platform to an organization and from it to its tenants; the platform sets ceilings on
each organization as a whole and the organization on each tenant, counted per organization in the counter store
([ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md)), and each level reads the usage totals of
the level below ([ADR 0093](../adr/0093-usage-totals-by-level.md)). An organization has an event log with a signed webhook
([ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)), may register its own OpenID Connect sign-in
provider ([ADR 0096](../adr/0096-the-sign-in-provider-of-an-organization.md)) and, with the transit provider, a key of its own
in the key service ([ADR 0097](../adr/0097-a-transit-key-per-organization.md)); it lives in one cell and moves between cells
with all its tenants (section 8; [organizations guide](../operations/organizations.md)).

## 3. One binary, three roles

Pandokos is a single Go program ([ADR 0002](../adr/0002-implementation-language-go.md)) that can
run any combination of three roles ([ADR 0003](../adr/0003-single-binary-with-roles.md)):

| Role | Plane | Does | Listens |
|---|---|---|---|
| `gateway` | data | Authenticates callers, authorizes, enforces limits, injects the provider credential, forwards, extracts usage. When the credential broker's calls are on, it also serves them: injects the connection's credential, renews tokens, receives the return of a consent | inference port |
| `admin` | control | Administration API for tenants, identities, roles, catalogue, credentials, connections, limits, reports. Handles sign-in and sessions | admin port |
| `worker` | background | Event delivery (the relay claims destinations and signs webhook requests through the egress guard; the janitor applies the retention of events), retention (also of the records a deleted tenant keeps), the staged deletion of tenants, price refresh, key re-wrapping and retirement of replaced key versions, counter reconciliation, the cleaning of what consents and revocations left behind and the retention of the records of brokered calls | none |

Two more commands exist: `migrate` (schema changes, with owner credentials) and `init` (first
platform admin credential).

`pandokos serve` runs all three roles in one process: this is the single-container installation.
`pandokos serve --role gateway` and so on run them apart when a deployment wants to scale the
data plane on its own, keep the admin API off the public network, or give each role its own
database credentials. The roles share code but not privileges: each uses its own database role
(see the [data model](data-model.md#database-roles)), so the gateway cannot change the catalogue
and the admin API cannot append usage.

In a cluster the roles are separate processes by default: [the Helm chart](../operations/kubernetes.md) runs the
gateway, the administration role and the worker as three Deployments, each with the pools, secrets and listeners of
its role only (the gateway reads no ledger and holds no grant on people or the audit log; the worker has no listener
except a health listener; the administration role is not a member of the counter store). A gateway without the
worker role asks a worker, through a list in the counter store, to load the period counters from the ledger
([ADR 0081](../adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md)).
What separation does not give is a key the administration role cannot use: every role holds the key-encryption key.

The two planes never share a listener. The inference port is meant for callers; the admin port is
meant for a private network.

### A second container, optional

Personal data in free text is found by a statistical model and rules written as data, so the module `pseudonymization`
has a second image, the [recognizer](../operations/recognizer.md): a process with no database, key or tenant that answers a small
[HTTP contract](../reference/recognizer-contract.md) on loopback, on a private container network or over mutual TLS
([ADR 0113](../adr/0113-the-recognizer-finds-and-pandokos-replaces.md),
[0115](../adr/0115-what-the-module-does-alone-and-who-decides-on-a-known-word.md)). Pandokos itself finds only what it
was told. The recognizer is off by default and no part of readiness; when configured, the direct API and protected model calls send it texts. The
single container stays a complete product.

## 4. Components

```mermaid
flowchart TB
    subgraph gateway
        direction TB
        authn[authn<br/>virtual keys, JWT, mTLS]
        authz[authz<br/>permissions, model access]
        limits[limits<br/>reserve and settle]
        resolve[resolver<br/>provider, endpoint, credential]
        fwd[forwarder<br/>streaming reverse proxy]
        families[API families<br/>openai, anthropic; gemini later]
        meter[usage<br/>record, outcome, cost]
    end
    subgraph shared[shared packages]
        vault[vault<br/>envelope encryption]
        catalog[catalogue cache]
        ledger[ledger<br/>writer, partitions]
        audit[audit writer]
        telemetry[telemetry<br/>traces, metrics, log handler]
        store[store<br/>pgx, RLS sessions]
    end
    authn --> authz --> limits --> resolve --> fwd --> meter
    fwd --- families
    meter --- families
    resolve --- vault
    resolve --- catalog
    meter --> ledger
    limits --- ledger
```

- **authn** turns a credential into a *principal*: tenant, identity, roles, scopes, constraints.
  Two mechanisms produce the same principal: virtual keys and tokens from trusted issuers, and a token can be
  bound to the client certificate of its connection ([ADR 0005](../adr/0005-data-plane-authentication.md),
  [ADR 0087](../adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md)). The
  **administration plane** has four authenticators: platform and virtual keys, tokens of trusted
  issuers when `tokens.admin_listener` is on (service accounts only), and, for people, the session
  cookie (`internal/kernel/session`, `internal/kernel/account`, `internal/kernel/oidc`; the principal of a session is built
  for each request from the permission and the tenant of the path,
  [ADR 0056](../adr/0056-users-memberships-and-sessions-as-principals.md)). The gateway uses none of
  the people's packages.
- **authz** evaluates `resource:action` permissions in process
  ([ADR 0007](../adr/0007-authorization-rbac.md)). The catalogue and the sixteen built-in roles are code, declared by the kernel and by each module for its own;
  a tenant's custom roles are data. A principal carries the names of its roles and the permissions that
  come from data (the active custom roles of the tenant, or a support action), and one function,
  `Effective`, decides what it holds. The gateway reads the permissions of custom roles in the statement
  that already reads a key's roles and holds them in its principal cache, which `tenant_role` flushes by
  notification; nothing else of roles is on the gateway. Giving a permission is checked by one rule,
  `CanGrant`: nobody gives what they do not hold
  ([ADR 0060](../adr/0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md)). The platform
  acts inside a tenant only through a support action
  ([ADR 0061](../adr/0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)).
- **limits** reserves capacity before forwarding and settles after: requests, tokens and cost per
  minute, day and month, and requests in flight, with rules scoped to a provider or model
  ([ADR 0012](../adr/0012-limits-and-budget-reservation.md), [ADR 0050](../adr/0050-quotas-and-budgets-periods-attribution-currencies.md),
  [ADR 0051](../adr/0051-period-counters-and-the-ledger.md)). The counters of a day or month are
  rebuilt from the usage ledger: the ledger is their source, a reconciliation that runs with the
  worker's database role reads it at first use of a tenant, folds it in every few minutes and rebases
  hourly, and a failure to read it is governed by `limits.on_store_failure`.
  Periods follow each tenant's time zone, and cost is measured in the tenant's active currency with
  its own price list or the catalogue's ([ADR 0053](../adr/0053-tenant-price-lists-and-active-currency.md));
  usage, limit events and price lists are the tenant's alone ([ADR 0054](../adr/0054-usage-data-is-the-tenants.md)).
- **resolver** (`internal/modules/llmgateway/resolver`) maps the request to a provider endpoint and a credential, both
  taken from the catalogue, never from the request, and records authentication failures
  ([ADR 0037](../adr/0037-request-pipeline-and-resolution.md)).
- **forwarder** is a streaming reverse proxy with a fixed set of destinations.
- **egress guard** (`internal/kernel/egress`) makes every outbound connection of the server: transports
  for public and private endpoints, and one bounded by the networks the operator listed for the private connections of
  the credential broker, that classify the address actually dialled, never follow redirects,
  verify certificates and use the configured proxy only
  ([ADR 0038](../adr/0038-egress-guard-upstream-tls-and-proxy.md)).
- **API families** hold everything that is specific to a wire protocol: which paths are
  supported, where the model name is, how the credential is sent, how usage is read from a
  response or a stream, and what an error looks like
  ([ADR 0009](../adr/0009-native-passthrough-by-api-family.md),
  [ADR 0010](../adr/0010-usage-extraction.md)). As built: `openai` and `anthropic` ([ADR 0041](../adr/0041-anthropic-api-family.md)); a provider that speaks the `openai` wire is configuration ([ADR 0042](../adr/0042-openai-compatible-providers-and-stream-usage-option.md)). The administration API reads usage for the first time: the usage record list and the capability check ([ADR 0043](../adr/0043-tenant-capability-check-and-usage-list.md)).
- **vault** encrypts and decrypts provider credentials, and for each module the values of its own key domain
  ([ADR 0008](../adr/0008-vault-envelope-encryption.md)).
- **usage** (`internal/modules/llmgateway/usage`) is the record of one request, the identifier of a record and the
  parsing of caller metadata; it holds no content ([ADR 0039](../adr/0039-usage-record-admission-and-ledger-writer.md)).
- **ledger** (`internal/modules/llmgateway/ledger`) admits requests by buffer slots, batches records per tenant into the
  database and keeps the monthly partitions; **audit** appends audit records
  ([ADR 0013](../adr/0013-ledger-and-audit.md)). The gateway knows the ledger only through the
  `Recorder` interface; `cmd/pandokos` wires it.
- **telemetry** (`internal/telemetry`) builds the trace provider and the meter provider with the
  OpenTelemetry SDK and the OTLP/HTTP exporters, writes the Prometheus text format served at
  `GET /metrics` on the administration listener, and builds the redacting log handler that every logger
  of the product uses. The gateway reports one observation per request through a port that has no tenant
  field and uses only the API packages of OpenTelemetry; the other components expose snapshots that
  `cmd/pandokos/metrics.go` reads at each collection ([ADR 0040](../adr/0040-traces.md),
  [ADR 0062](../adr/0062-metrics-instruments-attributes-cardinality-and-scrape.md),
  [ADR 0063](../adr/0063-the-log-redaction-and-the-log-reference.md)).

- **the credential broker** (`internal/modules/credentialbroker`) is the second entry of the data plane, under
  `/-/connections/` on the inference listener: it authenticates the program with the same authenticator, checks
  `connection:use` and the connection's access list, records the call, injects the tenant's credential and sends the
  request to the connection's address only ([ADR 0099](../adr/0099-the-brokered-call.md),
  [ADR 0100](../adr/0100-credentials-that-renew-themselves.md), [connections guide](../operations/connections.md)).

- **pseudonymization** (`internal/modules/pseudonymization`) keeps the vault of tokens and personal values, the
  policies and the detection, and serves the direct API on the administration listener. For an account with a policy
  the gateway, through a port of its own (`Pseudonymizer`), replaces values in the request and restores the answer
  ([ADR 0103](../adr/0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md) to
  [0106](../adr/0106-the-text-of-protected-calls-over-otlp.md), [guide](../operations/pseudonymization.md)). The
  worker deletes unused values where the tenant set a retention.

## 5. The life of a request

This section follows a model call. For an account with a pseudonymization policy the request is also rewritten before
it is forwarded and the answer restored ([protected model calls](../operations/protected-calls.md)). A brokered call takes a path of its own
([connections guide, section 10](../operations/connections.md#10-calling-through-a-connection)).

```mermaid
sequenceDiagram
    autonumber
    participant C as Caller (SDK)
    participant G as Gateway
    participant K as Counters
    participant P as Provider
    participant D as PostgreSQL
    C->>G: POST /anthropic/v1/messages (x-api-key: pdk_…)
    G->>G: Authenticate, build principal (cache)
    G->>G: Admit: take a ledger slot
    G->>G: Parse model and stream flag, authorize model
    G->>K: Reserve requests, tokens, budget
    G->>G: Resolve endpoint and credential, decrypt (cache)
    G->>P: Forward with provider credential
    P-->>G: Response or event stream
    G-->>C: Forward bytes as they arrive
    G->>G: Read usage from the response
    G->>K: Settle reservation with actual usage
    G-)D: Append usage record (batched, after the response)
```

1. **Route.** The first path segment names a provider in the catalogue: `/openai/v1/…`,
   `/anthropic/v1/…`, `/my-vllm/v1/…`. An SDK is configured with that prefix as its base URL.
   The rest of the path must be on the allow-list of the provider's API family.
2. **Authenticate.** The credential is read from the header the API family uses natively
   (`Authorization: Bearer` for OpenAI, `x-api-key` for Anthropic), so stock SDKs work unchanged.
   A value with the `pdk_` prefix is a virtual key; any other value of the shape of a JWT is a token
   of a trusted issuer, in whichever header the family reads, and is verified offline against the keys
   of the registration that its issuer and audience select ([tokens guide](../operations/tokens.md)).
   Both end as the principal of a service account. The lookup result is cached in memory for a short
   time. Tokens are accepted on the inference listener, and on the administration listener only when
   `tokens.admin_listener` is on (service accounts only); the administration API otherwise takes
   virtual keys, platform keys and, for people, a session ([sign-in guide](../operations/sign-in.md)).
3. **Admit and attribute.** Right after authentication the request takes a slot of the ledger buffer
   (step 3a, `Admit`); without a free slot it is refused with `unavailable` and has no record. Then
   caller metadata and trace context are read and the server span is started (step 3b). Nothing of
   this runs for an unauthenticated request. From here on exactly one usage record is written,
   whatever happens.
4. **Authorize.** Both `model:invoke` and `credential:use` are decided from the principal before
   the body is read. Then the body is read up to a size limit and only the fields Pandokos needs are
   parsed: model, stream flag and the output-token limit. The model must be
   available to the tenant and allowed by the key.
5. **Reserve.** An estimate of the request's tokens (and cost) is reserved against every applicable
   limit, in one atomic step, after the counters of the periods it falls in are known. If any limit
   would be exceeded the request ends here with a 429 (`rate_limited` or `quota_exceeded`) in the
   API family's error shape, or with 409 `no_price` when a budget cannot measure it ([limits guide](../operations/limits.md), [ADR 0048](../adr/0048-reserve-and-settle.md)).
6. **Resolve.** Endpoint and credential come from the catalogue and the vault. In the code the
   order is: model check, reserve (step 5), then the credential; a request refused by a limit has
   opened no credential. The credential is decrypted, or taken from a short-lived in-memory cache.
7. **Forward.** Inbound credentials are stripped, the provider credential is injected, the
   request goes to the catalogue host and nowhere else. The response is copied to the caller as
   it arrives; a copy feeds the usage reader without delaying the stream, and a failure of the reader never changes what the caller receives ([gateway guide](../operations/gateway.md)).
8. **Finish** (settle). Whichever way the request ends, the outcome, the usage and its sources
   (provider figures, or a marked estimate when the provider answered 2xx without readable usage)
   and the cost are decided once; the record is handed to the ledger writer, which never blocks the
   caller. From v0.3 the usage event is written in the same transaction as the record.
9. **Trace.** The server span covers the request and a child span the provider call; both are
   children of the caller's trace when it sent one, and end at step 8.

A client that disconnects cancels the upstream request; the reservation is settled with whatever
usage was observed.

**Latency budget.** With warm caches, steps 2 to 6 involve no network round trip in a
single-instance installation (`limits.store.kind: memory`) and one round trip to Valkey in a multi-instance one, which is what the reserve of a request with limits costs; no PostgreSQL access is added. The ledger
write happens after the response has been delivered.

## 6. Data stores

| Store | Required | Holds | Notes |
|---|---|---|---|
| PostgreSQL 16 to 19 | always | Everything durable: tenants, identities, roles, catalogue, encrypted credentials, connections and the records of their calls, limits, usage ledger, audit log, outbox | System of record. Row-level security on every tenant table ([ADR 0004](../adr/0004-postgresql-and-rls.md)); the supported majors: [ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md) |
| Valkey 8 to 9 | with more than one instance (`limits.store.kind: valkey`) | The counters of limits: rate windows, concurrency slots, period counters, reservations in flight, the list of live instances. Identifiers and numbers only | Never the source of truth: it can lose everything and the period counters are rebuilt from the ledger ([ADR 0012](../adr/0012-limits-and-budget-reservation.md), [ADR 0078](../adr/0078-the-shared-counter-store.md), [replicas guide](../operations/replicas.md)) |
| KEK provider | always | The key-encryption key | A local key file by default; an OpenBao or HashiCorp Vault transit key optionally ([external key guide](../operations/external-key.md)); cloud key services: issue #75 |
| Process memory | — | Caches of principals, catalogue, data keys, decrypted credentials | Bounded lifetime; see below |

There is no message broker. Events for external systems leave through a transactional outbox in
PostgreSQL: an append-only log written by the database, relayed by destination with a cursor
([ADR 0014](../adr/0014-events-outbox.md), [ADR 0070](../adr/0070-the-outbox-as-a-log-relay-by-destination-and-retention.md)).

## 7. Caches and revocation

The hot path reads from memory. What bounds the staleness of each cache is what bounds the time a
revocation takes, so these numbers are part of the product's contract (IAM-05, VLT-08, TEN-10).

| Cache | Default lifetime | Invalidation |
|---|---|---|
| Principal for a virtual key (gateway only; lifetime `cache.principal_ttl`; the admin API does not cache) | 30 s (5 s for unknown keys) | PostgreSQL `NOTIFY` on change, lifetime as upper bound |
| Registration of a trusted issuer, and the principal of a token (gateway only; lifetime `cache.principal_ttl`; 5 s for "unknown" and "not mapped") | 30 s | `organization:<id>` for the issuers of an organization and the identities mapped onto its accounts; `tenant:<id>` for those mapped onto a tenant's; `issuers` for the platform's. The first two also drop every "unknown" and "not mapped". As for keys, a read that an invalidation overtook is not kept |
| Keys of a trusted issuer (JWKS) | refreshed every 15 min (`tokens.jwks.refresh_interval`); used for at most 6 h after the last successful fetch (`tokens.jwks.max_stale`); the issuer's cache headers are not read | Refetch on unknown key ID, at most once per source per 10 s; not by notifications. The administration role keeps a cache of its own, for the configured identity provider and, with `tokens.admin_listener`, for registered issuers |
| Catalogue (providers, endpoints, models, prices) and each tenant's model access | 30 s (`cache.catalog_ttl`, at most 5 m) | `NOTIFY` (`catalog`, `catalog:<tenant>`) |
| Limit rules of a tenant (gateway only) | 30 s (`cache.limits_ttl`, 1 s to 5 m) | `NOTIFY` (`limits:<tenant>`, `tenant:<tenant>`; `limits` for what holds for every organization) |
| Unwrapped tenant data key | 5 min | `NOTIFY` on tenant deletion or key rotation |
| Decrypted provider credential | 60 s | `NOTIFY` on credential change |
| Connection, its access list and its opened secret or token (gateway only) | `cache.credential_ttl`, 1 s to 60 s | `NOTIFY` (`vault:<tenant>`) on a change of the connection, its credential or its access |
| Session of a signed-in user | **none**: the session and its user are read from the database at every request of the administration listener, as is the membership of a tenant operation | not needed: sign-out, password change, disabling and revocation delete the row, and the next request fails |

**Documented bound: a revocation of a key or a credential takes effect within 60 seconds on every instance**, and in
practice within a second when notifications are flowing. The bound is tested.

When the connection that carries the notifications is lost, the caches are **not** emptied: the
gateway keeps serving from them while the database is stopped, and empties them when the listener
connects again, since notifications may have been missed. The bound stays the cache lifetimes above
(`cache.principal_ttl` and `cache.credential_ttl`, at most 60 s; `cache.catalog_ttl`).

## 8. Deployment topologies

```mermaid
flowchart LR
    subgraph single[Single instance]
        a[pandokos serve] --- adb[(PostgreSQL)]
    end
    subgraph pool[Pool, scaled out]
        lb[Load balancer] --> g1[gateway]
        lb --> g2[gateway]
        lb --> g3[gateway]
        ad[admin] ~~~ wk[worker]
        g1 --- pdb[(PostgreSQL)]
        g2 --- pdb
        g3 --- pdb
        ad --- pdb
        wk --- pdb
        g1 -.- pvk[(Valkey)]
        g2 -.- pvk
        g3 -.- pvk
        wk -.- pvk
    end
```

| Topology | Compose | Kubernetes | Adds |
|---|---|---|---|
| Single instance | yes | yes | nothing |
| Pool with replicas | yes ([reference](../operations/compose.md#three-replicas-behind-a-load-balancer)) | yes ([Helm chart](../operations/kubernetes.md)), identical replicas or one Deployment per role | Valkey, a load balancer ([guide](../operations/load-balancer.md), [ADR 0079](../adr/0079-replicas-behind-a-load-balancer.md)) |
| Silo cell for one organization | yes, static | yes | a second installation pinned to the organization |
| Bridge (pool and silo cells) | yes, static | yes | routing by host name at the edge, by organization |

In the pool with replicas of sprint 8.1 the instances are identical and each runs every role; the diagram shows the roles
split, as the chart's default topology runs them (sprint 8.2, [replicas guide](../operations/replicas.md#11-roles)): the load balancer sends to any of them, the counters are in the shared store, and the
worker's jobs are safe with several instances ([failure reference](../reference/failure-behaviour.md#6a-the-jobs-of-the-worker-with-several-instances)).

A **cell** is a complete installation: gateway instances, database, key-encryption key
([ADR 0016](../adr/0016-cells-pool-silo-bridge.md), [ADR 0084](../adr/0084-the-pin-of-a-silo-cell-and-the-bridge.md)).
A silo cell is configured with the ID of the one organization it may serve (`tenancy.pinned_organization`), with all its tenants,
and refuses everything else in four places: the store that opens every tenant and organization transaction, authentication, the
administration decision and `createOrganization` and `createOrganizationTenant`; a database that holds another organization or
tenant stops it from starting and turns a running cell not ready. In a bridge platform an edge proxy sends the host names of
each organization to its cell and decides by host name only ([cells guide](../operations/cells.md)). An organization moves between
cells with an operator's tool that copies its rows and its tenants' verbatim, re-wraps the organization's keys from one
key-encryption key to the other and proves the copy before the source is released
([ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md), [move guide](../operations/organization-move.md)).
A cell scales by more gateways, by a bigger database and counter store, and by more cells ([scaling a cell](../operations/cells.md#8-scaling-a-cell)).
Pandokos does not create or scale cells; the operator's tooling does.

**Authentication in a cell.** The inference listener accepts, behind the same principal, a virtual key or a token of a
trusted issuer. When `listeners.inference.tls.request_client_certificate` is set it also asks for a client
certificate, which is never a credential: it is checked only for a token bound to it, against the authorities of
that token's issuer, and no header is read as a certificate (the administration listener does the same with
`listeners.admin.tls.request_client_certificate`, for the bound tokens of platform and organization accounts) ([certificate-bound tokens
guide](../operations/certificate-bound-tokens.md),
[ADR 0087](../adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md)).

## 9. Failure behaviour

The rule: when Pandokos cannot verify that a request is allowed, or cannot open the credential, it does
not forward it. The table below is the summary; the [failure reference](../reference/failure-behaviour.md)
defines the behaviour per dependency and per part of Pandokos, with the log line, the instrument and the
test that hold each row.

| Dependency down | Inference | Administration |
|---|---|---|
| PostgreSQL | Continues from caches until they expire, then refuses; the caches are not emptied when the notification connection is lost, so the bound is their lifetimes. Usage records wait in a bounded memory buffer whose slots are taken at admission: when it is full, `/readyz` fails and new authenticated requests are refused with 503, and those are the only ones without a record | Unavailable |
| Valkey (the counter store) | Refuses requests that have limits by default, and the instance is not ready. Configurable to continue with per-instance counters, every admission marked unverified; a request no rule applies to is served | Unaffected |
| The usage ledger, when a counter of a day or month has to be loaded | Refuses with 503 by default, or admits without the limits that could not be verified (`limits.on_store_failure`); a counter already loaded keeps counting | Unaffected |
| KEK provider | Continues while data keys are cached, then refuses (`503` with `Retry-After: 5`). A key service is asked once per call with a deadline of 2 s, and after repeated failures is refused for 5 s at a time; a restart waits for it, listening on nothing, and readiness does not depend on it once started | Credential writes fail; the rest is unaffected |
| Identity provider | Tokens verify while the keys are cached, up to 6 h after the last fetch; then a call with a token is answered 503, never 401. Virtual keys unaffected | Sign-in through the IdP is unavailable. Open sessions, local accounts and keys are unaffected |
| OTLP collector | Unaffected; spans are dropped when the export queue is full | Unaffected |
| Event destination | Unaffected; events wait in the log, in order, and are delivered when it answers again (a destination that fails ten times on one event parks it as a dead letter; beyond `events.retention` an undelivered event is removed and counted) | Unaffected |
| Provider | The provider's error is returned unchanged | Credential validation fails |
| External API of a connection, or its token endpoint | The API's own answer is returned unchanged apart from sensitive headers; a failure to reach it, or to renew a token, is an error of Pandokos, for that connection only | Unaffected |

## 10. Technology choices

| Concern | Choice | Decision |
|---|---|---|
| Language | Go, current stable release | [0002](../adr/0002-implementation-language-go.md) |
| HTTP server and proxy | Standard library `net/http` and `httputil.ReverseProxy` | [0002](../adr/0002-implementation-language-go.md), [0018](../adr/0018-supply-chain.md) |
| Database | PostgreSQL 16+, `pgx` driver, SQL in files compiled with `sqlc`, migrations embedded in the binary | [0004](../adr/0004-postgresql-and-rls.md) |
| Counters | In process for one instance, with the periods rebuilt from the ledger; Valkey for several (`limits.store.kind`) | [0012](../adr/0012-limits-and-budget-reservation.md), [0050](../adr/0050-quotas-and-budgets-periods-attribution-currencies.md), [0051](../adr/0051-period-counters-and-the-ledger.md) |
| Cryptography | Go standard library: AES-256-GCM, HKDF, SHA-256 | [0008](../adr/0008-vault-envelope-encryption.md) |
| Tokens | OIDC discovery and JWKS fetched through the egress guard; compact JWS and JWK by `go-jose` v4, claims checked by Pandokos | [0005](../adr/0005-data-plane-authentication.md), [0045](../adr/0045-trusted-token-issuers.md), [0046](../adr/0046-issuer-key-retrieval-and-caching.md) |
| People sign-in | External OIDC or local accounts (Argon2id), server-side sessions | [0006](../adr/0006-human-authentication-external-oidc.md), [0022](../adr/0022-local-accounts-and-sessions.md) |
| Admin API | OpenAPI 3.1 written first; server interfaces, validation and client generated by an in-repository generator (`internal/apigen`) | [0017](../adr/0017-admin-api-spec-first.md) |
| Telemetry | OpenTelemetry Go SDK (traces and metrics, GenAI conventions 1.41.0), OTLP, Prometheus text written by the product, `log/slog` with a redacting handler | [0015](../adr/0015-observability.md), [0062](../adr/0062-metrics-instruments-attributes-cardinality-and-scrape.md), [0063](../adr/0063-the-log-redaction-and-the-log-reference.md) |
| Prices | Open price dataset, imported and versioned, with overrides; a tenant's own price lists per currency | [0011](../adr/0011-pricing-source.md), [0053](../adr/0053-tenant-price-lists-and-active-currency.md) |
| Events | Transactional outbox, CloudEvents over signed webhooks | [0014](../adr/0014-events-outbox.md), [0070](../adr/0070-the-outbox-as-a-log-relay-by-destination-and-retention.md), [0071](../adr/0071-webhook-destinations-signature-secrets-and-egress.md), [0072](../adr/0072-event-types-the-envelope-the-external-reference-and-platform-events.md) |
| Packaging | Static binary in a distroless non-root image; signed, with SBOM and provenance | [0018](../adr/0018-supply-chain.md) |
| Configuration | One YAML file plus environment variables; dynamic state in the database | [0019](../adr/0019-configuration.md) |
| Errors | The called API family's own error shape; RFC 9457 on the admin API; a documented shape marked `X-Pandokos-Error` for a brokered call | [0020](../adr/0020-error-contract.md) |

## 11. Repository layout

```
cmd/pandokos/            entry point and subcommands; the composition root
internal/
  kernel/                the security kernel (ADR 0088)
    tenant/  account/  session/  password/  oidc/      tenants; local accounts, sessions, passwords, interactive sign-in
    authn/  authz/  jwks/                               key format, token validation, authenticator; permissions, roles, decision; issuer keys
    vault/                                              key providers and versions, key domains, envelope encryption, sealer and unsealer
    internal/kernel/module                              the module contract: what a module declares, the registrar, the checks, the merged migrations
    audit/  auditchain/  outbox/  idem/                 the audit log and its chain; events and destinations; idempotency keys
    egress/  secret/                                    outbound connections and their address checks; a string type that cannot be printed
    lifecycle/  tenantexport/  move/  declare/          deletion, export and move of a tenant's data; declarative export and apply
    admin/  adminapi/                                   administration API handlers; generated types, router and client
    store/                                              database access: pools per role, tenant transactions, migrator, migrations, queries
  kernel/internal/certbundle/                           marked internal: usable by the kernel only
  modules/
    llmgateway/          the module llm-gateway
      gateway/  resolver/                               request pipeline of the data plane; its catalogue, credential and audit adapters
      family/                                           one package per API family: openai, anthropic
      catalog/  pricing/                                providers, endpoints, models, price importer; exact decimals and price versions
      credentials/                                      provider credentials: the opener with its cache, the validator
      limits/  limitsadapter/                           rules, their cache, counters in memory or in the shared store; the adapter to it
      usage/  ledger/  reports/                         the usage record; its writer; rollups and reports
      internal/modules/llmgateway/perm                  its permissions
      internal/modules/llmgateway/events                its event types and their schemas
      internal/modules/llmgateway/gwadmin               its administration handlers
      internal/modules/llmgateway/gwdeclare             its sections of the declarative documents
      internal/modules/llmgateway/gwmove                its part of the move between cells
      internal/modules/llmgateway/queries               the statements on its tables
      internal/modules/llmgateway/migrations            its migrations (from 0021)
    credentialbroker/    the module credential-broker: connections and their sealed credentials
      connection/                                       the rules of a connection: schemes, base address, secrets, status
      call/                                             the brokered call, the renewal of tokens and the return of a consent
      internal/modules/credentialbroker/cbadmin         its administration handlers
      internal/modules/credentialbroker/cbdeclare       its section of the declarative documents
      internal/modules/credentialbroker/perm            its permissions and its role
      internal/modules/credentialbroker/queries         the statements on its tables
      internal/modules/credentialbroker/oauth           the token requests of renewing connections and of consents
      internal/modules/credentialbroker/application     the rules of an organization's OAuth application
      internal/modules/credentialbroker/events          its event types and their schemas
      internal/modules/credentialbroker/migrations      its migrations (0028, 0030, 0032, 0034, 0035, 0037, 0038)
  composition/           the list of the modules of the binary (runtime shell)
  server/  config/  cli/  telemetry/  health/           the runtime shell: listeners and wiring, settings, CLI, traces, metrics and logs
  requestid/  buildinfo/  valkey/  apigen/  permdoc/    request ID; version set at link time; counter store client; the generators
api/openapi/             administration API specification (admin.v1.yaml)
sqlc.yaml                configuration of the SQL generator; queries in the queries/sql directory of the kernel's store and of each module
deploy/compose/  deploy/helm/  deploy/postgres/   (postgres: the SQL that creates the privilege roles)
docs/                    requirements, architecture, ADRs
planning/                roadmap, epics, sprints
test/                    isolation suite, SDK compatibility suite, fixtures
  fakeprovider/  e2e/    fake upstream used by every level; tests of the built binary
  test/probe             a module that exists in tests only, to prove the contract
  db/  dbtest/           PostgreSQL and PgBouncer for tests; one database per test
  isolation/             schema lint and SQL-level isolation tests
  repo/  container/      repository conformance tests; tests against a built image
  sdk/                   nested Go module: official provider SDK suites
docs/operations/         configuration reference, running and verifying the container image
```

**Kernel, modules and runtime shell.** The packages fall into three areas. The *kernel* holds tenancy, identity,
authorization, keys, the audit log, events, the egress guard and the lifecycle of a tenant's data. A *module* is a
vertical: `llm-gateway`, `credential-broker` and `pseudonymization` today, others later. The *runtime shell* starts the binary, reads configuration, serves, and
assembles the rest; `cmd/pandokos` is its composition root. The kernel is `internal/kernel/`, a module
`internal/modules/<package>/`, the shell the rest of `internal/` and `cmd/pandokos`; a kernel package under
`internal/kernel/internal/` is for the kernel only. Every package and every
table has one owner in [`ownership.yaml`](ownership.yaml), checked against the tree and the migrations. The import rule:
the kernel never imports a module, and a module never imports another module or a kernel package marked internal; the
shell is no way around it. No import breaks it and no package is mixed: the lists of exceptions and of mixed packages
in the same file are empty, and an entry needs an amendment of the record.

**The contract.** A module is a value of `internal/kernel/module`: it declares its name, permissions, built-in roles, event types,
tables, migrations, sections of the declarative documents, kinds of the tenant export, the parts of the move between
cells and of the administration API, and how its data is erased, and it registers what it needs from the kernel.
`internal/composition` is the one place that lists the modules. The tenant's data is exported, deleted and moved
by the list, so a new module changes none of these mechanisms. Keys stay in the kernel: a module seals, opens and
fingerprints in its own key domain and never holds a key. Statements and migrations are per owner (migrations from
0021, one sequence). The contract is internal. See
[ADR 0088](../adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), decisions 8 to 13.

Everything under `internal/` is private: the only public contracts are the HTTP APIs, the
configuration file and the event format.

## 12. Interactive sign-in

People administer Pandokos through the administration API: with the CLI, or with an interface
built on the API and served on the same origin as the administration listener. Pandokos ships no
such interface; the sign-in and session endpoints are part of the documented API so that one can
be built without any private path (API-08).

```mermaid
sequenceDiagram
    autonumber
    participant B as Browser client
    participant A as Admin API
    participant I as Identity provider
    B->>A: Sign in (username and password)
    Note over B,I: or: redirect to the IdP, code flow with PKCE, back to the Admin API
    A-->>B: Session cookie (not readable by scripts)
    B->>A: GET /v1/me
    A-->>B: Identity, memberships, permissions per tenant, platform permissions
    B->>A: API calls with the cookie
    A->>A: Authorize every call
```

**Sign-in.** People are the only ones who sign in. They use a local account or an external
identity provider ([ADR 0006](../adr/0006-human-authentication-external-oidc.md),
[ADR 0022](../adr/0022-local-accounts-and-sessions.md)); either way the result is the same
server-side session, carried by a cookie. A session is accepted only by the administration API.
The gateway does not know what a session is, so signing in can never be used to call a model.
Service accounts and virtual keys cannot sign in. A person belongs to the platform, to an organization or to a tenant; a
person of an organization signs in by naming it, with a local account or through the organization's own provider, whose group
rules give the organization role and roles in its tenants
([ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md),
[ADR 0096](../adr/0096-the-sign-in-provider-of-an-organization.md)). Disabling a user, ending a session and changing a
password take effect at the next request: there is no session cache (IAM-11). The guide for operators
and client authors is [signing people in](../operations/sign-in.md).

**What a user may do.** `GET /v1/me` tells a signed-in user who they are and which permissions
they hold, platform-wide and in each tenant, as the same `resource:action` strings the API
operations require. A client can use the answer to offer only what is allowed. This is a
convenience, not the control: the API authorizes each call on its own, so a modified client gains
nothing. The permissions listed for a tenant come from the same function that decides the request, so the
list and the decision cannot differ ([roles guide](../operations/roles.md#5-what-v1me-returns-and-how-a-client-uses-it)).

## 13. Open questions

These do not block the first release and are tracked for the sprint that needs the answer.

1. **Sealing credentials on write.** Encrypting to a per-tenant public key would let the admin
   role write secrets it cannot decrypt, so only the gateway could ever read them. It is a
   hardening worth considering once the symmetric design is in place.
2. **Batch and file endpoints.** Asynchronous provider APIs report usage out of band and need
   their own metering design.

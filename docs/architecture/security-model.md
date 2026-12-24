# Security model

- Status: reviewed against the code on 2026-12-23 (release v0.6.0): [review record](threat-model-review-2026-12c.md). Reviewed at every release and independently before 1.0 (SEC-05, SEC-09).
- Decisions: [ADR 0005](../adr/0005-data-plane-authentication.md),
  [ADR 0008](../adr/0008-vault-envelope-encryption.md),
  [ADR 0018](../adr/0018-supply-chain.md),
  [ADR 0056](../adr/0056-users-memberships-and-sessions-as-principals.md) to
  [ADR 0059](../adr/0059-idempotency-keys.md),
  [ADR 0074](../adr/0074-threat-model-review-and-continuous-fuzzing.md),
  [ADR 0084](../adr/0084-the-pin-of-a-silo-cell-and-the-bridge.md),
  [ADR 0085](../adr/0085-moving-a-tenant-between-cells.md),
  [ADR 0087](../adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md),
  [ADR 0098](../adr/0098-connections-of-the-credential-broker.md) to
  [ADR 0101](../adr/0101-records-export-and-oversight-of-connections.md),
  [ADR 0102](../adr/0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md)
- Identifiers: every boundary (`TB-n`), statement outside the list (`TS-n`) and threat (`TM-nn`)
  has a permanent identifier. Each row names the code that implements its control and the tests
  that fail when the control is removed; the repository test `TestThreatModelTraceability` keeps
  both lists true. A threat or a control added to the model comes with its code path and its
  test. A review is a dated record that the status line links.

## What is protected

| Asset | Why it matters |
|---|---|
| Provider credentials of tenants | They are spendable money and access to the tenant's provider account. They cannot be recreated by the platform |
| Credentials of connections, and the client secrets and tokens that renew them | They act as the tenant at an external service |
| Tenant separation | One tenant must not see or affect another's configuration, usage or spend |
| Usage ledger and audit log | They are the evidence for what was spent and for investigations |
| A tenant's usage records, limit events and price lists | They describe what a tenant consumes and what it pays. Through the product only the tenant reads them: row-level security on their tables, tenant-scoped permissions that no platform role holds, no platform operation or definer function that returns them, and a request log and traces that hold no tenant data: no tenant or caller identifier, model, usage, cost or limit rule ([ADR 0054](../adr/0054-usage-data-is-the-tenants.md), [ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)). The platform sees operational indicators of the installation, with no tenant and no cost. The metrics are aggregates per installation, model and currency with no tenant, caller, key or request attribute; the one identifier is the provider credential ID on the counter of the provider's 429 answers, which leads to a tenant only through the audited `tenant_credential:read`; and where a single tenant uses a model or a currency, the total for it is that tenant's, a residual the operator accepts ([ADR 0062](../adr/0062-metrics-instruments-attributes-cardinality-and-scrape.md)) |
| Webhook destinations and their signing secrets | A destination is a way out for a tenant's usage data, and its secret lets a sender be believed. A secret that leaks lets a third party forge events to the tenant's receiver; a destination that is redirected sends a tenant's events elsewhere |
| Personal values of the pseudonymization vault, and the texts sent to protect or restore | They are personal data of the tenant's own people |
| Content in transit | Prompts and completions pass through memory and must leave no trace, but for what a tenant turns on: the values that pseudonymization keeps sealed in its vault, and the export of the text of protected calls |
| Availability and spend | A caller must not exhaust the service or a budget that is not theirs |

## Trust boundaries

```mermaid
flowchart LR
    caller[Caller] -- 1 --> gw[Gateway]
    admin_user[Administrator] -- 2 --> adm[Admin API]
    gw -- 3 --> db[(Database)]
    adm -- 3 --> db
    gw -- 4 --> kek[KEK provider]
    gw -- 5 --> provider[Provider]
    gw -- 8 --> otel[OTLP collector]
    gw -- 9 --> counters[(Counter store)]
    platform[Kubelet and scraper] -- 10 --> health[Health listener]
    workload[Workload with a certificate] -- 11 --> gw
    edge[Bridge edge] -- 12 --> gw
    source[Source cell] -- 13 --> bundle[(Move bundle)]
    bundle -- 13 --> db
    gw -- 14 --> external[External service of a connection]
    gw -.-> recognizer[Recognizer of personal data]
    adm -.-> recognizer
    browser[Browser of who consents] -- 15 --> gw
    idp[Identity provider] -- 6 --> gw
    infra[Infrastructure operator] -. 7 .-> gw
    infra -. 7 .-> db
    infra -. 7 .-> kek
```

1. **Caller to gateway.** Untrusted. Everything the caller sends is input: path, headers, body,
   metadata, trace context. Only a verified credential establishes identity and tenant. A silo cell
   ([cells guide](../operations/cells.md)) adds a second statement that no credential changes: it opens
   transactions for one organization and its tenants only, and refuses any other at four places (the store, authentication, the
   administration decision and `createOrganization` and `createOrganizationTenant`).
2. **Administrator to admin API.** People hold a session, obtained through the identity
   provider or a local account: a server-side session in a cookie that scripts cannot read, read from
   the database at every request, accepted on this listener only ([sign-in guide](../operations/sign-in.md),
   [ADR 0056](../adr/0056-users-memberships-and-sessions-as-principals.md),
   [ADR 0057](../adr/0057-local-accounts-and-sessions-formats-and-numbers.md)). Automation uses
   administrator keys; tokens of trusted issuers are accepted here too when the operator sets
   `tokens.admin_listener`, as service accounts only. A request carries one credential, chosen in a fixed
   order (a public sign-in operation reads none; an `Authorization` header is a key or a token and a cookie
   beside it is ignored; otherwise the cookie). A state-changing request with a session needs a custom
   header and an `Origin` equal to the expected origin, and a listener known to be in clear text outside
   loopback refuses to sign anyone in until the operator names the HTTPS origin in front of it
   (`auth.public_origin`). Every operation is authorized. A client that runs in the user's browser is
   untrusted: what it hides is not a control. The admin port is not meant for the public internet.
   The optional scrape endpoint `GET /metrics` (`telemetry.metrics.prometheus`) is on this listener, outside
   the API document, and is never anonymous: it needs a platform key (or a platform-level issuer's
   token) whose role holds the platform permission `metrics:read`, held by `platform-admin` and
   `platform-auditor`; tenant principals and sessions are refused. Platform keys carry no scopes, so a scraper's
   `platform-auditor` key can also read tenants, users, platform keys, issuers and support actions and is
   protected as an auditor credential ([telemetry guide](../operations/telemetry.md#10-the-scrape-endpoint)).
3. **Process to database.** Each role connects with its own least-privileged database role. The
   database enforces tenant isolation independently of the application.
4. **Process to KEK provider.** Whoever holds the key-encryption key and the database can decrypt
   every credential. The two are stored and backed up apart. With a key service this boundary is a network
   one: Pandokos holds a token or an AppRole in files, not the key, and sends the service 32-byte values to wrap
   and unwrap with a digest of the associated data, over `https` with the certificate verified, through a
   transport of its own and no proxy. Whoever holds the token and the database can unwrap every data key
   **while the token lives**, and the service sees no tenant, credential or caller
   A key that was created `exportable` in the service, which any token allowed to export can read in clear
   and which cannot be made otherwise afterwards, is refused at start unless the operator sets
   `vault.kek.transit.allow_exportable_key`
   ([external key guide](../operations/external-key.md), [ADR 0073](../adr/0073-the-transit-key-provider.md),
   [ADR 0074](../adr/0074-threat-model-review-and-continuous-fuzzing.md)).
5. **Gateway to provider.** Outbound only, to hosts in the catalogue, with certificate
   verification.
6. **Identity provider.** Trusted to assert identities, and, for platform-level issuers, tenants.
   A compromised identity provider can impersonate what it is trusted to assert, which is why
   issuers are scoped (IAM-07). A tenant-bound issuer is trusted for one tenant only. A platform-level
   issuer is trusted for the tenants of its explicit list, by the claim value listed for each, and for
   nothing else; only a platform administrator edits the list, and every edit is audited. A token is
   verified offline with keys that the gateway fetches from an address an administrator registered:
   `https` only, through the egress guard, public addresses unless the operator lists the host in
   `tokens.private_hosts`, with size, time and rate limits, and nothing of the answer returned or
   logged. The two things a registration cannot protect are named here. First, a shared issuer is
   separated between tenants by the audience alone: the pair (issuer, audience) is unique in the
   installation, so a tenant cannot register a pair another tenant uses, but if the workloads of
   tenant A present an audience that A has not registered or no longer registers, another tenant can
   register that pair and its mapping would then receive those calls (the residual case of the
   [tokens guide](../operations/tokens.md), section 5; the guide requires an audience naming the
   installation and the tenant). Second, a token cannot be revoked before it expires. Changing what a
   tenant's issuer trusts (issuer, audience, key set, algorithms, subject or required claims) or enabling
   it again is a grant: the caller must hold what the mapped service accounts can do (`403
   escalation_refused` otherwise, [ADR 0060](../adr/0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md)).
   A platform-level issuer is not guarded this way: a platform administrator can repoint one that
   tenants map subjects to and act as those service accounts. This is an accepted residual exposure,
   since the platform runs the installation and already holds its database and keys
   ([ADR 0061](../adr/0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)); every
   change is in the platform's audit log. Accepted by the maintainer on 2026-11-23.

   **The identity provider for people** is a second use of this boundary. The operator configures one
   provider (`auth.oidc.*`); Pandokos is its confidential client with PKCE, state and nonce, and trusts it
   to assert who a person is and, through explicit group rules in the configuration, which role the person
   holds. A compromised provider can sign in as any person it knows, and the rules give each group no more
   than the operator wrote: `platform-admin` and `tenant-admin` only, in tenants that exist. The
   administration role fetches the provider's documents through the egress guard, of the one configured
   issuer only; the ID token is validated, its subject read and every provider token dropped at once
   ([ADR 0058](../adr/0058-openid-connect-relying-party.md)).
7. **Infrastructure operator.** See the next section.
8. **Gateway to trace and metrics collector.** Outbound only, to the one URL the operator configured, through
   the same guard as provider calls (certificates verified, no proxy, no redirect, forbidden
   addresses refused). It receives spans that carry only the attributes the OpenTelemetry conventions make Required, never a tenant identifier or content,
   a header value or caller metadata, and the metrics of the [metrics reference](../reference/metrics.md), which
   name no tenant, caller, key, request or trace ([telemetry guide](../operations/telemetry.md),
   [ADR 0040](../adr/0040-traces.md), [ADR 0062](../adr/0062-metrics-instruments-attributes-cardinality-and-scrape.md)); what each destination receives is listed in
   [data flows](../reference/data-flows.md).
9. **Instance to counter store.** With `limits.store.kind: valkey` every instance reaches one Valkey that holds the
   counters of limits ([replicas guide](../operations/replicas.md), [ADR 0078](../adr/0078-the-shared-counter-store.md)). The
   store is a component **inside the installation's trust boundary**, like PostgreSQL: it holds identifiers and
   amounts (tenant, service account, key, provider and model identifiers, a metric, a currency code, counts, token
   counts, costs and times; a reservation record holds the request ID), never a name, a model name, content, a
   credential or key material. Whoever can write to it can lift or exhaust a tenant's limits; whoever can read it
   sees which tenants are active and how much they spend. The controls: TLS with the chain and the name verified by
   default (`disable` to an address that is not loopback is a warning, as for the database), authentication required
   (`serve` refuses `kind: valkey` without a password file), an ACL user limited to
   the key prefix and to the commands of the scripts, `maxmemory-policy noeviction`, a network that the load balancer
   and the outside do not reach, constant script text with every value passed as an argument, and a lifetime on
   every key but the two indexes of the installation (reservations by expiry, tenants by period), whose entries the
   scripts remove. PostgreSQL and the ledger stay the truth: what the store loses is rebuilt (period counters) or starts
   empty (rate windows and slots, stated).
10. **Platform to health listener.** A process started by a platform (a kubelet, a scraper) can open a third listener,
    `listeners.health.address`, in plain HTTP. `GET /healthz` and `GET /readyz` answer without a credential and say
    only whether the process is alive and ready; `GET /metrics` answers only with the bearer token of
    `listeners.health.metrics_token_file` and is 404 without one. The token is the scraper's credential that finding
    F-20 of the [threat model review](threat-model-review-2026-11.md) asked for: it opens metrics and nothing else. It
    travels in clear, so the listener is bound to a private address and, in the chart, reachable only by the peers
    `networkPolicy.metricsFrom` names ([ADR 0081](../adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md),
    [Kubernetes guide](../operations/kubernetes.md#6-probes-the-health-listener-and-the-scrape-token)).
11. **Workload to the inference listener, with a client certificate.** With
    `listeners.inference.tls.request_client_certificate` the inference listener asks callers for a client certificate
    and requires none: the handshake proves that the caller holds the private key and nothing else, and what the
    certificate says is unverified data. It is never a credential and never selects a tenant or a principal. It is
    read only for a token bound to a certificate (RFC 8705, `cnf.x5t#S256`), as the last step of the token's check:
    the connection's certificate must hash to the thumbprint in the token, be valid now, and chain, for client
    authentication, to the authorities of **that token's own registration** and of no other; a bound token of a
    registration with no authority is refused, and a registration can refuse every unbound token. The certificate is
    taken from the TLS connection the gateway terminated: **no header is read as a certificate**, so a proxy that
    ends TLS cannot carry one ([certificate-bound tokens guide](../operations/certificate-bound-tokens.md),
    [ADR 0087](../adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md)). Residuals: there is
    no revocation list (the token's lifetime, the subject mapping, the service account and the registration's
    authorities are the instant controls); an identity provider binds a token to whatever certificate its own trust
    store accepts (TM-83); nothing of the certificate is logged, so a refusal says its reason and not whose
    certificate it was.
12. **Edge to cell (a bridge).** A platform with silo cells puts an edge in front of them that sends each request to
    the cell of its tenant by host name and by nothing else: it reads no credential and no header that the caller sets
    to choose a cell ([cells guide](../operations/cells.md), [ADR 0084](../adr/0084-the-pin-of-a-silo-cell-and-the-bridge.md)).
    The edge is inside the platform's trust boundary, like a load balancer: one that ends TLS sees every key, token
    and content that passes through it, and the hop from it to a cell carries them again, so that hop needs TLS or a
    network that only the edge and the cells reach. A wrong route fails closed: a cell that does not hold the
    tenant answers `401` and says nothing of where the credential belongs, and a silo refuses any other tenant at
    four places (boundary 1). A certificate-bound token needs TLS to end at the cell, through the edge's
    passthrough by server name. The reference re-encrypts to the cells and verifies their certificates with
    the cells' authority, and its passthrough reaches a port of the cell's own (finding F-31 of the
    [December review](threat-model-review-2026-12.md), fixed). Residual: whoever runs the edge reads what it ends.
13. **Cell to cell (an organization's move bundle).** A move carries an organization's rows and its tenants' from one cell to another in a directory
    the operator holds between `export` and `import` ([move guide](../operations/organization-move.md),
    [ADR 0085](../adr/0085-moving-a-tenant-between-cells.md)). The bundle holds no clear secret, and its manifest names
    every file by its SHA-256, which every command checks before anything else. The manifest is held by the operator:
    `rewrap` and `import` require its digest, as the command before printed it, and refuse another before a key or the
    database is opened, and the bytes they use are checked again as they are read (findings F-30, F-39 and F-42, fixed).
    `import` commits what the bundle says, platform rows the cell lacks (a provider, an endpoint, a model, a
    platform-level issuer) and the addresses that connections send their credentials to included, so the digest is what
    stands between who can write the bundle and the destination. Residual: the digest protects as far as the operator
    carries it apart from the bundle, and the hosts where the commands run are trusted.

14. **Gateway to an address that a tenant chose.** A connection of the credential broker names an external service, and
    a connection with client credentials a token address too. A tenant writes both, so neither is trusted: the egress
    guard judges the address dialled, and the credential goes nowhere it was not stored for
    ([connections](#connections-of-the-credential-broker), [ADR 0099](../adr/0099-the-brokered-call.md)).
15. **Browser and authorization server to the return of a consent.** `GET /-/oauth/callback` on the inference listener
    answers a browser that carries no Pandokos credential. The state it brings is the only thing that says which tenant
    and which connection it is about ([ADR 0100](../adr/0100-credentials-that-renew-themselves.md)).

**Process to the recognizer of personal data** (the dashed lines; its row, with a number, is added with the
next review record, when it has been reviewed). With `pseudonymization.recognizer.address` the gateway and the
administration process reach a second container that receives texts and returns where names and addresses are
([recognizer guide](../operations/recognizer.md), [ADR
0102](../adr/0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md)). Its
answer is input, checked whole. It holds no database, key or tenant and writes nothing, and it authenticates
nobody on loopback and on the container network: whoever reaches the port can have a text analysed and learns
nothing it did not send. The texts sent to it are those of the direct API of pseudonymization and of protected model
calls, in clear
([below](#the-vault-of-pseudonymization)). It needs no outbound connection; in a pod it
shares Pandokos's network, where the switched-off telemetry of its inference library is what stops it calling
out.

| ID | Boundary | Controls | Code | Proof |
|---|---|---|---|---|
| TB-1 | Caller to gateway | Everything the caller sends is input until a credential verifies: the pipeline authenticates before it reads anything else of the request | `internal/modules/llmgateway/gateway/handler.go`, `internal/kernel/authn/authn.go` | `gateway.TestUnauthenticated`, `gateway.TestPipelineOrder`, `gateway.TestNothingBeforeAuthentication` |
| TB-2 | Administrator to admin API | One credential per request, sessions on this listener only, CSRF checks before the body, a plain-text refusal on a listener in clear text, every operation authorized, `/metrics` never anonymous. Residual: the scraper's `platform-auditor` key reads more than metrics on this listener (accepted, deferred to sprint 10.2); on the health listener (TB-10) the scraper holds a token that opens `/metrics` only | `internal/kernel/admin/admin.go`, `internal/kernel/admin/origin.go`, `internal/server/server.go` | `admin.TestEveryOperationNeedsACredential`, `admin.TestCredentialPrecedence`, `admin.TestCSRF`, `admin.TestSignInTransport`, `admin.TestTokensOnAdminListener`, `e2e.TestScrapeEndpoint` |
| TB-3 | Process to database | One least-privileged role per plane; forced row-level security that binds the owner too | `internal/kernel/store`, `internal/kernel/store/migrations` | `isolation.TestRuntimeRolesCannotEscape`, `isolation.TestOwnerIsSubjectToPolicies`, `e2e.TestServeRefusesPrivilegedUser`, `store.TestCheckRefusesWrongUser`, `store.TestTenantContextDoesNotLeak` |
| TB-4 | Process to key provider (network form) | (a) the token's reach is bounded by the policy file shipped in `deploy/transit` and by short tokens; (b) `ca_file` is exclusive; (c) `http` only to a loopback address, checked on the address dialled; (d) only a digest of the associated data leaves; (e) the binding of associated data is proved at start; (f) a key created `exportable` is refused unless `vault.kek.transit.allow_exportable_key` is true. Residual: whoever holds the token and the database unwraps every data key while the token lives (accepted) | `internal/kernel/egress/guard.go`, `internal/kernel/vault/transit.go`, `internal/kernel/vault/check.go` | `transit.TestConformance`, `e2e.TestTransitTokenLifetime`, `egress.TestKeyServiceTransport`, `vault.TestTransitAssociatedData`, `vault.TestCheckAssociatedDataBound`, `vault.TestTransitExportable` |
| TB-5 | Gateway to provider | Destination from the catalogue, certificates always verified, no redirect, no proxy read from the environment | `internal/kernel/egress/guard.go`, `internal/modules/llmgateway/gateway/proxy.go` | `egress.TestTLS`, `gateway.TestRouteByProvider`, `gateway.TestRedirectNotFollowed`, `e2e.TestUpstreamCAAndProxy`, `repo.TestOutboundHTTPInOnePlace` |
| TB-6 | Identity provider (workloads and people) | Issuers scoped; keys fetched through the guard; a tenant issuer's change is a grant; the people's provider is one configured issuer and its tokens are dropped. Residuals: a shared issuer is separated by audience alone; a token cannot be revoked; a platform administrator can repoint a platform-level issuer (accepted 2026-11-23) | `internal/kernel/authn/tokens.go`, `internal/kernel/jwks/fetch.go`, `internal/kernel/oidc/flow.go` | `authn.TestTokenPrincipalTenantBound`, `isolation.TestPlatformIssuerVisibility`, `admin.TestNoEscalationCredentials`, `admin.TestIssuerAudit`, `oidc.TestTokensAreDropped`, `oidc.TestMetadata` |
| TB-7 | Infrastructure operator | Not a control but the statement of what is not protected. What reduces it: a bounded lifetime of plaintext and a key held outside the database. Residual: out of scope (issue #33) | `internal/modules/llmgateway/credentials/opener.go`, `internal/kernel/vault/unsealer.go`, `internal/kernel/vault/unwrapcache.go` | `credentials.TestOpenerCache`, `vault.TestUnwrapCache`, `e2e.TestBackupBeforeDeletionYieldsNothing` |
| TB-8 | Gateway to trace and metrics collector | One operator URL, through the guard; closed attribute lists | `internal/telemetry/traces.go`, `internal/telemetry/metrics.go` | `telemetry.TestExport`, `telemetry.TestCollectorNeverBlocks`, `telemetry.TestAttributesAreClosed`, `e2e.TestMetricsHoldNoTenantData`, `e2e.TestNoContentAnywhere` |
| TB-9 | Instance to counter store | TLS verified (chain against `ca_file`, name against the address dialled) and a password required; `disable` to an address that is not loopback is a warning; an ACL limited to the key prefix and the commands of the scripts; scripts are constant, values travel as arguments; `noeviction`; the store on a network of its own; identifiers and numbers only | `internal/valkey/valkey.go`, `internal/modules/llmgateway/limits/shared.go`, `deploy/compose/replicas/valkey/valkey.conf` | `limits.TestSharedACL`, `limits.TestSharedCanary`, `main.TestValkeyTLS`, `repo.TestLuaScripts`, `repo.TestStoreLayering`, `repo.TestReplicasCompose` |
| TB-10 | Platform to health listener | A third listener, plain HTTP, for the kubelet and a scraper: `/healthz` and `/readyz` answer without a credential and carry no data; `/metrics` answers only with the bearer token of `listeners.health.metrics_token_file` (compared in constant time, 404 without a token file, 401 otherwise), a credential that opens nothing else. It is off unless its address is set, binds where the operator says, and the chart's network policy lets only the scraper reach it; the wait for headers, their size and the idle time of a connection are bounded. Residual: the token travels in clear inside the cluster, on a network the policy limits | `internal/server/health.go`, `internal/config/load.go` | `server.TestHealthListener`, `server.TestHealthMetricsToken`, `server.TestHealthListenerLimits`, `config.TestHealthListenerKeys`, `topology.TestSplitCanary` |
| TB-11 | Workload to inference listener (client certificate) | Asked for only when the key is set; the handshake proves possession of the key and nothing else; the certificate is unverified data until the registration of a bound token verifies it; it never selects a tenant or a principal, and is read from the connection Pandokos terminated, never from a header. Residual: no revocation list | `internal/server/server.go`, `internal/kernel/authn/binding.go`, `internal/modules/llmgateway/gateway/handler.go` | `server.TestClientCertificateRequested`, `gateway.TestPeerCertificates`, `authn.TestTokenBinding` |
| TB-12 | Edge to cell (a bridge) | The edge routes by host name only and reads no credential and no header the caller sets; a wrong route fails closed (`401` at a cell that does not hold the tenant, the pin at a silo); the reference holds no certificate, key or password; a bound token passes through by server name, and no header is read as a certificate. The reference re-encrypts to the cells with their certificates verified (F-31, fixed). Residual: whoever runs an edge that ends TLS reads what it ends | `deploy/compose/bridge/haproxy.cfg`, `internal/kernel/store/cells.go` | `compose.TestBridgeEdgeConfig`, `repo.TestBridgeReference`, `cells.TestSiloRejectsAnotherTenantsCredential`, `gateway.TestPeerCertificates` |
| TB-13 | Cell to cell (an organization's move bundle) | No clear secret in the bundle; every file named by its SHA-256 in the manifest and checked by every command before anything else; an import refused before anything is written for an existing organization or tenant, a cell pinned to another organization, a different ledger; `rewrap` and `import` refuse a manifest that does not have the digest the operator was given, before a key or a database is opened, and a file replaced while they run (F-30, F-39 and F-42, fixed); `release` deletes only when every record file equals the source's rows. Residual: the operator carries the digest apart from the bundle, on hosts that are trusted | `internal/kernel/move/bundle.go`, `internal/kernel/move/import.go`, `internal/kernel/move/release.go` | `move.TestBundleFileDigests`, `move.TestManifestDigestGiven`, `move.TestFileReplacedDuringImport`, `move.TestOrganizationImportPreflight`, `move.TestOrganizationReleaseGuards`, `cells.TestMoveCanary` |
| TB-14 | Gateway to an address that a tenant chose (a brokered call, a token request) | The address is checked in form at the write and by the egress guard at the connection: a public class through the operator's proxy if there is one, a private one only inside `credential-broker.private_networks` and never through the proxy; certificates verified; no redirect followed; the caller's Pandokos credential never forwarded; the stored credential never sent to an address it was not stored for. Residuals: behind a proxy the address reached is the proxy's to refuse; the external service receives the credential and may put it in a body; the places of an instance are shared by tenant, not by organization (F-43, fixed) | `internal/modules/credentialbroker/call/handler.go`, `internal/kernel/egress/guard.go`, `internal/modules/credentialbroker/oauth/oauth.go` | `call.TestClasses`, `call.TestProxy`, `call.TestRedirects`, `call.TestTokenAddresses`, `call.TestInboundCredentials`, `egress.TestWithin` |
| TB-15 | Browser and authorization server to the return of a consent | The one entry of the data plane without a Pandokos credential: `GET` only, the form checked before the database is read, a single-use state of 256 random bits stored as a hash, PKCE, sixteen returns at a time, nothing of the request answered or logged. Residual: the authorization address is a capability, and whoever opens it decides the account; the caller binds the browser (ADR 0100) | `internal/modules/credentialbroker/call/callback.go`, `internal/modules/credentialbroker/oauth/authorize.go` | `call.TestCallbackForm`, `call.TestCallbackUnknownState`, `call.TestConsentReturn`, `call.TestConsentBinding`, `call.TestConsentCap` |

**The capability check** (`getCapability`, [ADR 0043](../adr/0043-tenant-capability-check-and-usage-list.md))
runs in the administration plane and reads only catalogue state and credential metadata
(`provider_credential_metadata`); it never opens a credential, holds no vault or key material and
audits nothing.

**The two functions that cross the tenant boundary** (sprint 5.3, [database guide](../operations/database.md),
section 16) are the only places where a database role acts across tenants for limit rules, and neither
reads a rule across tenants. `delete_platform_issuer_limit_rules`, executable by the admin role, is what the
platform session needs to delete a platform-level issuer: it refuses a session outside the platform scope,
works tenant by tenant as that tenant's session, can delete nothing but rules of mappings of the issuer
it is given, and writes the audit row of each in the tenant's log. `record_unlimited_traffic`, executable
by the gateway role, which has no privilege on either audit log, writes one fixed kind of row
(`limit.unlimited_traffic`) for the tenant of its session, with every argument checked. A tenant's
session may also update its own tenant row (policy `tenant_self_update`), and a trigger leaves it the time
zone and nothing else. Limit rules reference their subject, provider and model with foreign keys that
ignore row-level security, so the deletion of a provider or a model is refused for a rule of any tenant
without the deleting session seeing it, and without a function that reads rules across tenants.

**The Compose reference** ([guide](../operations/compose.md)) makes these trust choices: both listeners
use TLS from a self-signed certificate that `setup.sh` generates; ports are published on the host's
loopback only; PostgreSQL is on a network with no route out and is not published, and the server
verifies its certificate (`verify-full`); the Pandokos containers are read-only, drop all capabilities
and cannot gain privileges; secrets are files, never environment values. The secret files are
readable by every user of the host that can enter the `secrets` directory (the directory is mode 0700,
the files 0444, because the containers run as other users), so the vault reports the key-file
permission warning, which is expected there. The reference is for a first trial, not for production.

| ID | Statement | Controls | Code | Proof |
|---|---|---|---|---|
| TS-1 | The capability check opens no credential and audits nothing | It reads catalogue state and credential metadata only | `internal/modules/llmgateway/gwadmin/capability.go` | `gwadmin.TestCapability`, `gwadmin.TestCapabilityIsolation`, `e2e.TestCapabilityAgreesWithGateway` |
| TS-2 | The two functions that cross the tenant boundary read no rule across tenants | Definer functions that work tenant by tenant, with every argument checked; foreign keys that refuse a deletion without a function that reads rules | `internal/kernel/store/migrations` | `isolation.TestDeletePlatformIssuerLimitRules`, `isolation.TestRecordUnlimitedTraffic`, `isolation.TestRuleForeignKeys` |
| TS-3 | The trust choices of the Compose reference | Loopback ports, an isolated database network with a verified certificate, read-only containers, secrets as files. Residual: the Pandokos image follows a moving minor tag (accepted, F-18) | `deploy/compose/compose.yaml` | `repo.TestComposeReference`, `compose.TestQuickStart` |

## What Pandokos does not protect against

A person or process that controls the host, the container runtime, the database, the backups and
the key-encryption key can read tenant credentials: by decrypting them, or by reading the memory
of a running gateway. The rule that platform administrators cannot read tenant secrets is an
application and database control. It removes the capability from the product's interfaces and
makes misuse visible; it is not cryptographic separation from the organization that runs the
installation.

**Confidentiality of a tenant's data against whoever administers the database, the hosts or the backups is
out of scope (issue #33).** The owner role, a superuser, a backup or a host reads every table, the
usage records, limit events and price lists of a tenant among them. Row-level security separates
tenants from each other and from the platform roles of the product, not from the operator of the
installation. This sprint narrows what the product itself exposes; it does not encrypt usage data.

**Separate processes do not remove the key from the administration role.** With `serve --role` a gateway holds one
database credential, with the gateway role's grants, and cannot read usage, the audit log or people; an administration
process cannot append usage or call the key lookup; a worker has no listener; and each is a pod with its own network
policy. What stays: every role holds the key-encryption key, because sealing a credential unwraps the tenant's data
key, so "the administration plane cannot decrypt" is not a property of the deployment, and the gateway and the worker
share the counter store's credential ([ADR 0081](../adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md)).
Only a different envelope would change that.

A tenant that needs separation from the operator's infrastructure needs its own cell, with its
own key-encryption key held where it decides.

Pandokos reduces this exposure by keeping plaintext in memory for a bounded time, by not storing
the key-encryption key with the data, by supporting a transit key service (OpenBao or HashiCorp Vault) so the key never reaches a
disk the operator's database administrators can read, and by auditing every administrative act.
With a key service, an operator of the hosts and the database who does not hold the service's token (or its
AppRole files) opens nothing: a copy of the disks, the backups and the database is ciphertext. The one who
holds the token and the database can unwrap every data key for as long as the token lives, and the one who
runs the service holds the key itself; a token that is short-lived and renewed, a policy that cannot export the
key and a key that is not exportable, which Pandokos requires by default, and the service's own audit log are what narrows that.

## Threats and controls

| ID | Threat | Controls | Code | Proof |
|---|---|---|---|---|
| TM-01 | A caller claims another tenant | The tenant derives only from the credential (TEN-02). Tenant headers and parameters are ignored | `internal/kernel/authn/authn.go` | `authn.TestTenantComesFromTheKey`, `isolation.TestCallerCannotNameTheTenant` |
| TM-02 | A bug omits a tenant filter | Forced row-level security under non-owner roles (TEN-04, TEN-05). The isolation suite (TEN-07) | `internal/kernel/store/migrations`, `internal/kernel/store` | `isolation.TestSchemaLint`, `isolation.TestCrossTenantNegative`, `isolation.TestOwnerIsSubjectToPolicies` |
| TM-03 | A stolen virtual key | Keys are scoped, can expire, carry limits, are revocable within a bound, and have a detectable format so scanners find leaks (IAM-03 to 05) | `internal/kernel/authn` | `authn.TestAuthenticate`, `authn.TestRevocationBoundWithoutNotifications`, `authn.TestRevocationByNotification`, `authn.TestParseRejects`, `repo.TestSecretScanning` |
| TM-04 | A stolen bearer token | The token is accepted only if it verifies against the registration's keys with an allowed asymmetric algorithm, its exact issuer and audience, a lifetime of at most `tokens.max_lifetime` (24 h by default) and a mapped subject; `exp` is required and the signature is checked on every request. It can be replayed until `exp`, and one token cannot be revoked: delete the mapping. A token bound to the client certificate (IAM-16, RFC 8705) is the sender-constrained path: it is accepted only on a connection that proves possession of the certificate it names, so a copy of it is worth nothing without the private key; an unbound token is a bearer token, and a registration can require binding | `internal/kernel/authn/token.go` | `authn.TestTokenClaims`, `authn.TestSignatureOnEveryRequest`, `e2e.TestTokenRevocation` |
| TM-05 | A tenant registers the issuer another tenant uses | The pair (issuer, audience) is unique in the installation; a token selects its registration by that pair, so another tenant's registration with another audience never receives it. The tenant is never chosen among candidates: a token that matches two registrations is refused. The guide requires an audience that names the installation and the tenant whenever an issuer is shared, and to stop workloads before deleting a registration; the residual case is in boundary 6 | `internal/kernel/authn/tokens.go` | `authn.TestIssuerSelection`, `store.TestIssuerSchema`, `isolation.TestIssuerTables` |
| TM-06 | A token of another relying party, or a forged algorithm or key (`none`, HMAC keyed with the public key, `jwk`, `jku`, a `kid` of another source) | The audience is mandatory and compared exactly; the algorithm is on an allow-list of ten asymmetric algorithms before any key is looked up, and the library is given exactly that one; keys come only from the registration's source, and a key is used only if its type and size fit the algorithm | `internal/kernel/authn/token.go`, `internal/kernel/jwks/keys.go` | `authn.TestTokenAlgorithmAttacks`, `jwks.TestKeySelection`, `repo.TestJOSEImports` |
| TM-07 | A tenant administrator makes the gateway fetch an internal address through `issuer` or `jwks_uri` | `https` only through the egress guard; internal addresses unreachable unless the operator lists the host; a fixed method, no redirect, 5 s, 64 KiB and 256 KiB limits, at most one fetch per source per 10 s; nothing of the answer observable except whether tokens verify | `internal/kernel/jwks/fetch.go` | `e2e.TestTokenSSRF`, `jwks.TestLimits`, `jwks.TestTransportClass`, `jwks.TestRefreshAndRefetch` |
| TM-08 | Forged tokens flood the log, the audit log or the identity provider | Failures before the registration is known are logged only; audited failures are bounded (one row per registration, reason and subject in ten minutes, 60 a minute per instance); one fetch per source per 10 s | `internal/modules/llmgateway/resolver` | `gateway.TestTokenFailureAudit`, `resolver.TestTokenFailureAuditor`, `jwks.TestRefreshAndRefetch` |
| TM-09 | Password guessing against local accounts | Ten failures lock an account for 15 minutes and fifty lock a source (a delay from the third failure), by digests of what was typed, so an unknown username behaves exactly like a real one; one hash computation always runs and the four refusals (unknown, wrong password, disabled, expired generated password) are one byte-identical `401`; failures and locks are audited, without the typed username (IAM-20). Argon2id with stored parameters, 16-byte salt, 64 MiB, at most four computations at once (IAM-19). No default credentials; a generated password is 120 bits, expires in 72 hours and must be changed (IAM-14). Local accounts can be switched off (IAM-18). Accepted: a known username can be locked out for the lock duration (the host commands and the identity provider are the way round) | `internal/kernel/account`, `internal/kernel/password` | `account.TestThrottle`, `account.TestSourceThrottle`, `account.TestSignInUniform`, `password.TestConcurrency`, `e2e.TestLockExit`, `e2e.TestNoDefaultCredentials` |
| TM-10 | A stolen or forged session | Random 256-bit tokens `pds_...` stored as SHA-256 only; cookie `__Host-` with `Secure; HttpOnly; SameSite=Strict`, no `Domain`; idle (30 minutes) and absolute (12 hours) lifetimes; at most ten sessions per user; a new token at sign-in and at password change; sign-out, revocation and the end of a session on disabling a user (IAM-21). The session and its user are read at every request, so the bound of IAM-11 is the request in flight | `internal/kernel/session/session.go` | `session.TestStoreStoresOnlyTheHash`, `session.TestCookie`, `session.TestMaxPerUser`, `admin.TestSessionLifetimes`, `admin.TestDisableEndsSessions` |
| TM-11 | Cross-site request forgery against a signed-in user | `SameSite=Strict`, plus on every sign-in and every state-changing session request the header `X-Pandokos-Csrf: 1`, an `Origin` equal to the expected origin and `Sec-Fetch-Site: same-origin` when present, before the body is read; the API sends no CORS header (IAM-21). The two OpenID Connect endpoints are navigations, protected by state and a binding cookie | `internal/kernel/admin/origin.go`, `internal/kernel/admin/admin.go` | `admin.TestCSRF`, `admin.TestExpectedOrigin`, `admin.TestSecurityHeaders`, `browser.TestCrossSite` |
| TM-12 | A sign-in forged with another person's code, or a replayed callback | State, nonce and PKCE verifier derived from a seed that only the starting browser holds (`SameSite=Lax` cookie); a one-use state row valid for ten minutes; `iss`, `aud`, `nonce`, `azp` and signature checked; a fixed redirect destination (IAM-09) | `internal/kernel/oidc/flow.go`, `internal/kernel/oidc/idtoken.go` | `oidc.TestCallbackState`, `oidc.TestIDToken`, `oidc.TestCompleteQuery`, `e2e.TestOidcExit` |
| TM-13 | Group rules give a role by mistake | Exact match on the group; rules are configuration reviewed by the operator; only two roles can be given; each grant is audited with `source: idp` and removed at the next sign-in that the groups no longer justify; manual rows are never touched | `internal/kernel/oidc/groups.go` | `oidc.TestRules`, `oidc.TestGroups`, `admin.TestGroupReconciliation` |
| TM-14 | A tenant administrator takes over a person who is powerful elsewhere | The managing rule: a user that a tenant manages is a member of that tenant only and holds no platform role (two triggers); a platform-managed member can be added but not reset, disabled, unlocked or signed out by a tenant administrator (`409 invalid_state`); federated users are always platform-managed | `internal/kernel/store/migrations` | `store.TestManagingRule`, `admin.TestMembers` |
| TM-15 | A retry creates a second resource, or leaks the first one's secret | Idempotency keys on every create: scoped by tenant, principal and key; a request hash with a random salt; the creation and its memory are one atomic fact through the audit helper; the stored response never holds a one-time member ([ADR 0059](../adr/0059-idempotency-keys.md)) | `internal/kernel/idem/idem.go` | `idem.TestClaim`, `admin.TestIdempotencyEveryCreate`, `admin.TestIdempotencyStoresNoSecret` |
| TM-16 | A tenant points a webhook at an internal address (SSRF), or uses the test request to probe | Requests leave from the worker only, through the egress guard ([ADR 0038](../adr/0038-egress-guard-upstream-tls-and-proxy.md)): `https`, public addresses checked on the address dialled for every attempt, no redirect followed, one deadline, a response body discarded; only the outcome and the status code come back. A private or `http` destination needs a host the operator lists in `events.webhook.private_hosts`. The test request is recorded by the administration and sent by the worker | `internal/kernel/outbox/deliver.go` | `outbox.TestValidateURL`, `outbox.TestDeliver`, `repo.TestOutboxEgress`, `admin.TestEventDestinationOperations` |
| TM-17 | A webhook signing secret leaks | The server generates it (32 random bytes, shown once), a caller cannot choose a weak one, and it is sealed under the tenant's data key with its own associated data (a credential's ciphertext does not open as a secret, nor one destination's as another's); the worker opens it for one round and clears it; it is a `secret.Secret` end to end and the shape `whsec_` is redacted from logs; it appears in no audit row, error, export or response but the two that show it once; rotation keeps the previous one valid for a bounded time (24 h by default, 7 days at most); destroying the tenant's data key destroys it. A secret leak is a forged event, never a read of the tenant's data | `internal/kernel/vault/named.go`, `internal/kernel/outbox/sign.go`, `internal/telemetry/redact.go` | `vault.TestSealNamed`, `admin.TestEventSecretCanary`, `outbox.TestRelaySecretRotation`, `telemetry.TestSigningSecretShape`, `repo.TestSecretShapesAreScanned` |
| TM-18 | A tenant's events are redirected, read or forged by a role | The worker holds no `UPDATE` on `url`, `event_types`, `enabled` or a secret; the admin role cannot read a sealed secret and cannot update delivery history; no runtime role writes an event (the database does), and the gateway role cannot read one. A receiver verifies the signature and the five-minute timestamp, and deduplicates by event ID ([events guide](../operations/events.md#5-the-request-and-how-to-verify-it)) | `internal/kernel/store/migrations` | `isolation.TestEventDestinationGuards`, `isolation.TestOutboxTables`, `outbox.TestSign` |
| TM-19 | A URL with a token in its path is read by other administrators | Documented: the URL is configuration, readable by every holder of `event_destination:read`, and the signature, not the URL, authenticates a delivery; the audit log keeps the host only | `internal/kernel/admin` | `admin.TestEventDestinationAPI` |
| TM-20 | Script injection in a browser client | The session cookie cannot be read by scripts, and the session token is in no response body and in no place a script reads (IAM-21). A secret that an operation shows once (a key, a password, a signing secret) is in that response and is the client's to drop. The rest is the client's own duty: Pandokos serves no pages | `internal/kernel/session/session.go` | `session.TestCookie`, `admin.TestSignInEndpoint` |
| TM-21 | A signed-in user reaches functions beyond their role | The API authorizes every call. What `/v1/me` reports comes from the same permissions and is tested against them (AZ-11) | `internal/kernel/authz`, `internal/kernel/admin` | `admin.TestRoleMatrix`, `admin.TestMeMatrix`, `isolation.TestRoutesArePublicOrPermitted` |
| TM-22 | A session is used to call models | Sessions are accepted only on the administration listener; no code of the gateway reads a cookie and its database role has no privilege on any table of people or sessions, in any session (IAM-22) | `internal/modules/llmgateway/gateway`, `internal/kernel/store/migrations` | `e2e.TestSessionNotOnInference`, `repo.TestGatewayReadsNoCookie`, `isolation.TestPeopleTablesAreAdminOnly`, `server.TestListenersAreSeparate` |
| TM-23 | The database or a backup is copied | Credentials are ciphertext under per-tenant keys wrapped by a key that is not in the database (VLT-09, VLT-13). Virtual keys are stored as hashes | `internal/kernel/vault/envelope.go` | `vault.TestSealOpen`, `e2e.TestVault`, `isolation.TestVaultColumnPrivileges`, `isolation.TestKeyTables` |
| TM-24 | The token of the key service leaks | With the database it unwraps every data key while it lives, and by itself it opens nothing. The policy grants encrypt, decrypt, the HMAC for identifiers, a description of the key and the token's own lookup and renewal, and nothing that rotates, exports, trims or deletes; an AppRole gives short tokens; secrets are files and are never logged or put in an error (canary tests search every output and the requests the service received). The response is to revoke it, give new credentials, rotate the key, let the worker re-wrap and trim the old versions ([external key guide](../operations/external-key.md#11-loss-and-compromise)) | `deploy/transit/pandokos-policy.hcl`, `internal/kernel/vault/transit_auth.go` | `transit.TestConformance`, `vault.TestTransitAppRoleAuth`, `e2e.TestTransitTokenLifetime`, `vault.TestTransitCanary`, `e2e.TestTransitCanary`, `repo.TestTransitDocuments` |
| TM-25 | A key version is destroyed too early | Raising `min_decryption_version` or trimming a version the database still needs: `serve` refuses to start and names the version, and while running the tenants under it get `503`; raising is reversible until a trim. Pandokos never does either; the guide's order is rotate, restart, wait for `key rotation complete` and no pending erasure, back up, then raise and trim ([external key guide](../operations/external-key.md#8-erasure-in-backups)). A version trimmed too early is the lost-key case | `internal/kernel/vault/check.go` | `e2e.TestTransitStartRefusals`, `e2e.TestTransitRotation`, `vault.TestCheckSeveralProviders` |
| TM-26 | The key-encryption key leaks | Rotation by re-wrapping (VLT-10): a new key file becomes the active version at start, the worker re-wraps every data key and retires the old version, and the old file is destroyed ([vault guide](../operations/vault.md#6a-rotating-the-key)). The leak alone exposes nothing without the database; a backup taken before the rotation stays readable with the leaked key until the backups expire or are destroyed | `internal/kernel/vault/rewrap.go`, `internal/kernel/vault/activate.go` | `e2e.TestKEKRotationEndToEnd`, `vault.TestRewrap`, `vault.TestRewrapAcrossProviders` |
| TM-27 | A tenant leaves | A staged deletion run by the worker: the tenant is suspended during a grace period, then closed to new rows, its access removed, its data key and credentials destroyed, its configuration removed, its ledger and audit log kept with every identifier of a person or workload replaced by a pseudonym, and a completion record written in the platform's log that `pandokos tenant deletion verify` checks. Nothing global and nothing of another tenant is touched, and the platform reads no usage ([deletion guide](../operations/tenant-deletion.md), [ADR 0067](../adr/0067-tenant-deletion-stages-closed-tenants-and-kept-records.md)) | `internal/kernel/lifecycle` | `e2e.TestDeletionEndToEnd`, `isolation.TestTenantErasureSteps`, `isolation.TestErasurePseudonymizesLedger` |
| TM-28 | A ciphertext is copied onto another tenant's row | The tenant and credential IDs are bound into the ciphertext as associated data, so decryption fails (VLT-07) | `internal/kernel/vault/envelope.go` | `vault.TestSealOpen`, `vault.TestSealNamed` |
| TM-29 | An attacker with the database guesses a credential from its fingerprint or hint | The fingerprint is a keyed hash under a key derived from the tenant's data key, which needs the key-encryption key; fingerprints differ between tenants. The hint is four characters and absent for short secrets | `internal/kernel/vault/envelope.go` | `vault.TestFingerprintAndHint` |
| TM-30 | A platform administrator abuses the role | No read path for secrets, usage, limit events or prices in API or database grants (AZ-08, ADR 0054). The platform holds no tenant permission. It acts inside a tenant only under a **support action**: a reason, a closed set of eleven permissions that read no usage, price or secret, at most 24 h (1 h by default), one transaction for the row and both audit events, visible to the tenant and ended by its owner, and switched by `support.enabled` (AZ-09, [ADR 0061](../adr/0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)). **The residual path:** under an action the platform grants with the tenant's authority, so an administrator can make an identity in the tenant (a key, a member) and act as it; there is no other path (`resetUserPassword` refuses a platform user that holds permissions in a tenant, whose recovery is the host command `pandokos user reset-password`) but the known gap below, a membership or role gained while a platform-issued password is pending, each step names the action in the tenant's log, and `support.enabled: false` removes the path together with the recovery | `internal/kernel/authz`, `internal/kernel/admin` | `isolation.TestPlatformSeesNoTenantUsage`, `isolation.TestPlatformKeyHasNoTenantPermission`, `admin.TestSupportNeverReadsUsage`, `admin.TestSupportAudit`, `repo.TestPlatformReadsNoTenantUsage` |
| TM-31 | A principal hands out more than it holds | One function, `CanGrant`, over a closed table of operations that confer power: defining roles, giving and taking roles, issuing keys, mapping subjects, resetting passwords; removal is covered, containment is free; `escalation_refused` ([ADR 0060](../adr/0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md)) | `internal/kernel/authz/grant.go` | `authz.TestCanGrant`, `admin.TestGrantSurfaceIsClosed`, `admin.TestNoEscalationRoles`, `admin.TestNoEscalationAssignments` |
| TM-32 | A custom role smuggles a platform permission | Refused at write; dropped when the permissions of a principal are computed | `internal/kernel/authz` | `authz.TestEffectiveGranted`, `authz.FuzzEffective`, `admin.TestRoles` |
| TM-33 | A deactivated or deleted role keeps working on the inference listener | `tenant_role` notifies the gateways' cache on every change; the cache's own bound (ADR 0030) | `internal/kernel/authn` | `admin.TestRoleChangeBound`, `authn.TestCustomRolePrincipal` |
| TM-34 | An administrator removes the owners and takes their place | Removal needs the role's permissions, and so do password resets and key issuing for an owner's account | `internal/kernel/admin` | `admin.TestSeparationOfDuties`, `admin.TestNoEscalationAssignments` |
| TM-35 | A support action outlives its need | Expiry by constraint; closed by the platform; ended by the tenant; honoured only while the actor still holds the permission and the switch is on | `internal/kernel/store/migrations`, `internal/kernel/admin` | `admin.TestSupportPrincipal`, `admin.TestTenantSeesAndEndsSupport`, `isolation.TestSupportActionVisibility` |
| TM-36 | The answer for "no membership" reveals which tenants exist | Without an open action the answers are those of sprint 4.2, byte for byte | `internal/kernel/admin` | `admin.TestSupportPrincipal`, `isolation.TestCrossTenantIndistinguishable` |
| TM-37 | What `GET /v1/me` says differs from what is enforced | One function builds the principal for both; hiding a control in a client is never the control | `internal/kernel/admin` | `admin.TestMeMatchesTheHook` |
| TM-38 | A future built-in role takes the name of a tenant's custom role | Built-in names and the prefixes `platform-` and `pandokos-` are refused for custom roles | `internal/kernel/store/migrations` | `repo.TestBuiltinNamesInMigration`, `admin.TestRoles` |
| TM-39 | The proxy is used to reach internal services (SSRF) | Destinations come from the catalogue only: scheme, host, port and path of the outbound request are catalogue values. Redirects are not followed. The address actually dialled is classified in the dialer's control hook, after name resolution, for every connection attempt; forbidden addresses (unspecified, multicast, reserved, and the instance and pod credential services: the shared link-local metadata address of the large clouds, the ECS task endpoint, the EKS Pod Identity agent and the IPv6 metadata address of Amazon Web Services, the IPv6 metadata server of Google Compute Engine, the metadata address of Alibaba Cloud and the IPv6 metadata service of OpenStack) are refused for every endpoint. Behind `upstream.proxy.url` the connection checked is the one to the proxy and target names are resolved by the proxy, which is then the control point (GW-05, GW-06, [ADR 0038](../adr/0038-egress-guard-upstream-tls-and-proxy.md)) | `internal/kernel/egress/guard.go`, `internal/kernel/egress/classify.go` | `egress.TestDialControl`, `egress.TestDialledAddressIsChecked`, `egress.TestNoRedirectNoEnvironmentProxy`, `egress.TestClassifyMetadata`, `e2e.TestEgressAttacks`, `repo.TestOutboundHTTPInOnePlace` |
| TM-40 | A private endpoint is used to reach internal services | An endpoint may use `http` or a private address only when an administrator declared it `private`; a public endpoint is refused any private address when it is dialled, whatever its name resolved to when it was written. Private endpoints never use the proxy and can never be on a metadata address, the services named in the previous row included; a private webhook host or private token source cannot be on one either | `internal/kernel/egress/classify.go`, `internal/modules/llmgateway/gateway` | `gateway.TestEgressClassFollowsEndpoint`, `egress.TestClassify`, `egress.TestClassifyMetadata`, `outbox.TestValidateURL` |
| TM-41 | A body with two `model` members is used to pass the model check | Refused with `invalid_request`: exactly one top-level string member `model` is accepted, so the model that is authorized is the one the provider sees. A member whose name differs only in case from a member Pandokos reads (for example `Model`, or `Stream` beside `stream`) is refused too, with the reason `member_case` in the operator's log, because a provider that matches names without regard to case would read the other one; the body is never re-written ([ADR 0037](../adr/0037-request-pipeline-and-resolution.md), [ADR 0074](../adr/0074-threat-model-review-and-continuous-fuzzing.md)) | `internal/modules/llmgateway/family/jsonbody.go` | `family.TestParseModel`, `family.TestCaseConflict`, `openai.TestParseMemberCase`, `anthropic.TestParseMemberCase`, `gateway.TestMemberCaseRefused`, `openai.FuzzParseRequest` |
| TM-42 | A poisoned or hijacked price dataset (R-3) | The dataset is data, never code: it is parsed with a size limit, its regular expressions run in RE2, and it can only price models the catalogue already holds, never create one or name a destination. The embedded snapshot is pinned to a commit with its checksum. The download is off by default, goes only to an operator-configured `https` URL (no proxy, no redirects, bounded in size and time) and no request can set that URL. A changed price becomes a new immutable version with an audit record, and an operator override is never touched by an import. The worst a bad dataset does is wrong cost estimates, which the operator can see in the import report and correct with an override | `internal/modules/llmgateway/pricing/genaiprices/parse.go`, `internal/modules/llmgateway/catalog/fetch.go` | `genaiprices.TestParse`, `genaiprices.FuzzParse`, `catalog.TestFetch`, `catalog.TestImportDB`, `repo.TestPriceSnapshot` |
| TM-43 | The provider credential is sent elsewhere | It is attached only to requests for the registered host (GW-05) | `internal/modules/llmgateway/gateway/proxy.go` | `gateway.TestCredentialSwap`, `gateway.TestCredentialNeverReachesCaller`, `openai.TestAttachCredential` |
| TM-44 | Request smuggling, header injection | Strict parsing by the Go HTTP stack, a header allow-list, removal of hop-by-hop headers (GW-07) | `internal/modules/llmgateway/gateway/proxy.go`, `internal/server/server.go` | `gateway.TestRequestHeaders`, `gateway.TestResponseHeaderAllowList`, `gateway.TestInformationalResponsesAreDropped`, `gateway.TestProviderTrailersAreDropped`, `server.TestStrictParsing` |
| TM-45 | Secrets or content end up in logs or traces | No code path logs bodies or credential headers. Canary tests search every output (VLT-14, OBS-04) | `internal/modules/llmgateway/gateway`, `internal/telemetry` | `e2e.TestCanaries`, `e2e.TestGatewayCanaries`, `e2e.TestNoContentAnywhere`, `gateway.TestTelemetryCanaries` |
| TM-46 | A tenant overspends through concurrency | Reservation before forwarding, settlement after (LIM-07): requests per minute and requests in flight are strict, tokens per minute are strict on what is reserved and bounded on what is used, and there is no limit until a rule exists. With `limits.store.kind: valkey` the instances of an installation share one set of counters and a reserve is atomic across them; with `memory` each instance counts alone, so *N* instances admit up to *N* times a limit, and a gateway without the worker role is refused `memory`. While the store cannot be reached, `limits.on_store_failure: refuse` answers 503, and `allow` counts in each instance from empty windows and slots and the last period values read, the bound the [replicas guide](../operations/replicas.md#4-what-limits-guarantee-with-several-instances) states ([limits guide](../operations/limits.md), [ADR 0048](../adr/0048-reserve-and-settle.md), [ADR 0078](../adr/0078-the-shared-counter-store.md)) | `internal/modules/llmgateway/limits`, `internal/modules/llmgateway/limits/fallback.go` | `limits.TestReserveAtomic`, `limits.TestPropertyConservation`, `gateway.TestParallelLoad`, `limits.TestSharedReserveAtomic`, `limits.TestFallbackAllow` |
| TM-47 | A tenant spends more than its budget (LIM-03, LIM-12) | A budget is an amount in one currency per day or month, reserved before forwarding and settled after. **What it guarantees:** it is strict on what was reserved and bounded on what was spent (the excess of one request is at most the cost of a full context window and output at the highest rates of the price in force, times the requests in flight), and once passed nothing is admitted until the period ends; a request a budget cannot price is refused (409 `no_price`) unless the operator allowed it. **What it does not:** it counts known costs in its own currency only and never converts; with `limits.store.kind: memory` it is per instance, so *N* instances admit up to *N* times a budget (with `valkey` the instances count together, and the period counters follow the ledger); after a restart or while the ledger cannot be read it counts what the ledger holds, and with `limits.on_store_failure` `allow` it can be exceeded while counters are unavailable; records that never reach the ledger are not counted; the figures are estimates, not invoices (BYOK: the provider's invoice is the authority) ([limits guide](../operations/limits.md), [ADR 0050](../adr/0050-quotas-and-budgets-periods-attribution-currencies.md), [ADR 0051](../adr/0051-period-counters-and-the-ledger.md)) | `internal/modules/llmgateway/limits`, `internal/modules/llmgateway/gateway/limits.go` | `gateway.TestParallelBudget`, `limits.TestPropertyPeriods`, `gateway.TestNoPrice`, `e2e.TestMonthlyBudget`, `limits.TestSharedEqualsLedger` |
| TM-48 | Usage is evaded through unmetered endpoints | Only endpoints Pandokos can meter are exposed (GW-09) | `internal/modules/llmgateway/gateway`, `internal/modules/llmgateway/family` | `gateway.TestEndpointNotSupported`, `e2e.TestUnsupportedAnthropicPaths`, `gateway.TestRouteDeclaresAPermission`, `gateway.TestMemberCaseRefused` |
| TM-49 | Resource exhaustion | Limits on body size, duration and concurrency (GW-16). Bounded buffers everywhere. Rate, token, cost and concurrency limits and quotas per tenant, service account and key are enforced in each instance from sprint 5.1, when a rule exists; a request whose limits cannot be verified is refused with 503, not forwarded | `internal/modules/llmgateway/gateway/handler.go`, `internal/server/server.go` | `gateway.TestRequestTooLarge`, `gateway.TestMaxRequestDuration`, `gateway.TestConcurrencyLimit`, `gateway.TestStoreFailure`, `openai.TestStreamReaderBounded`, `server.TestHeaderLimits` |
| TM-50 | The audit log is altered | No update or delete grants to any runtime role. Every row is sealed in a hash chain per tenant and for the platform (AUD-04, [ADR 0065](../adr/0065-the-audit-hash-chain-reading-and-retention.md)): a row changed, removed, inserted or moved is detected by `pandokos audit verify`, which runs on the client over an export and checks the head and an expected head kept elsewhere ([audit guide](../operations/audit.md)). The residual: whoever can write the tables (the owner role, a superuser) can rewrite a whole chain and its head, which only a head anchored off the installation detects. Retention (`retention.audit_months`, off by default) deletes rows only through two audited functions under a switch (`pandokos.retention`) that no runtime role can set, and moves the chain's anchor, recording the removal in the chain | `internal/kernel/auditchain/auditchain.go` | `isolation.TestAuditIsAppendOnly`, `isolation.TestAuditChainSeal`, `e2e.TestAuditVerifyDetectsTampering`, `isolation.TestAuditRetention`, `auditchain.FuzzCanonical` |
| TM-51 | A dependency or the build is compromised | A small dependency set, pinned with checksums, updated by reviewed pull requests and scanned on every change and every night. Every action, image, tool and module directory is pinned and under automated update. The image published by the release workflow is signed by digest, carries provenance and an attested SBOM, and is scanned and verified by digest before it is published; the nightly checks also read the repository's rulesets. No binary is released: the artefacts are the image, its SBOM and the API description (SEC-06, [ADR 0018](../adr/0018-supply-chain.md), [ADR 0074](../adr/0074-threat-model-review-and-continuous-fuzzing.md)) | `go.mod`, `Dockerfile`, `.github/workflows` | `repo.TestDependencies`, `repo.TestActionsPinned`, `repo.TestEverythingPinned`, `repo.TestDependabotCoverage`, `repo.TestScheduledChecks`, `repo.TestDockerfile` |
| TM-52 | A caller forges trace or metadata to mislead | Metadata headers and trace context are read only after authentication, so an anonymous caller causes no span and no stored value. Both are recorded as declared by the caller, within bounds (eight short ASCII entries; a sampled flag only makes the caller's own requests sampled), and never used in a decision or forwarded (GW-13, OBS-02, [ADR 0039](../adr/0039-usage-record-admission-and-ledger-writer.md)) | `internal/modules/llmgateway/usage/metadata.go` | `gateway.TestNothingBeforeAuthentication`, `usage.TestParseMetadata`, `gateway.TestPropagation`, `usage.FuzzParseMetadata` |
| TM-53 | The gateway is used to rewrite or read the usage ledger | The gateway role holds `INSERT` on the listed columns of `usage_record` and nothing else: it cannot read, change or delete a row, even one it wrote; triggers stop the owner too. Rows of every tenant are written in that tenant's session under forced row-level security | `internal/kernel/store/migrations` | `isolation.TestUsageAppendOnly`, `isolation.TestUsageRecord` |
| TM-54 | A provider smuggles text into the ledger through its usage object | Only non-negative integer members, at most 32, are kept, under keys of a fixed alphabet; every text column of a record is format-checked by the database | `internal/modules/llmgateway/family/family.go` | `family.TestFlattenUsage`, `family.FuzzFlattenUsage`, `isolation.TestUsageRecord` |
| TM-55 | Someone reads the metrics without a right to | `GET /metrics` is off by default and, when on, needs a platform credential holding `metrics:read`; a tenant principal, a session and an anonymous request are refused, and the authentication failures are counted and logged | `internal/kernel/authz`, `internal/kernel/admin` | `e2e.TestScrapeEndpoint`, `authz.TestMetricsPermission` |
| TM-56 | A secret reaches the log inside an error text | One handler builds every logger and redacts values of sensitive keys and anything with the shape of a Pandokos secret; each redaction is counted and a test keeps the log reference and the shapes current ([ADR 0063](../adr/0063-the-log-redaction-and-the-log-reference.md)) | `internal/telemetry/redact.go` | `telemetry.TestRedactingHandler`, `telemetry.TestRedaction`, `repo.TestLogReference` |
| TM-57 | The trace or metrics collector is used as a way out | The exporter uses the egress guard: one operator-configured URL, certificates verified, no proxy, no redirect, forbidden and metadata addresses refused | `internal/telemetry/traces.go`, `internal/kernel/egress/guard.go` | `telemetry.TestExport`, `telemetry.TestCollectorNeverBlocks` |
| TM-58 | A provider, or whoever answers in its place, sends an answer made to crash or exhaust the gateway | Readers are bounded and fail soft; usage is read from a copy and never decides the answer | `internal/modules/llmgateway/family/openai/stream.go`, `internal/modules/llmgateway/family/anthropic/stream.go`, `internal/modules/llmgateway/family/sse` | `openai.TestStreamReaderBounded`, `anthropic.TestStreamReaderBounds`, `gateway.TestReaderFailsSoft`, `openai.FuzzStreamReader`, `anthropic.FuzzAnthropicStreamReader`, `sse.FuzzFraming` |
| TM-59 | The key service, an identity provider or the price source answers with crafted data | Answers are bounded in size, error bodies are never parsed, error texts are fixed, and keys that do not fit are skipped; each parser has a fuzz target (see Parsers that read from the network) | `internal/kernel/vault/transit_client.go`, `internal/kernel/jwks/keys.go`, `internal/kernel/oidc/flow.go` | `vault.TestTransitErrorClasses`, `jwks.TestLimits`, `oidc.TestCodeExchange`, `vault.FuzzTransitAnswer`, `jwks.FuzzParseKeySet`, `oidc.FuzzProviderAnswers` |
| TM-60 | A published image or its tag is replaced after the release, or the pipeline publishes something other than what it checked | The digest is what is signed, attested, scanned and verified, and verification is by digest, by the pipeline before it publishes and by the operator in the guides; the chart names the image by `image.digest` when it is set, in every pod and in the migration job, and the Kubernetes guide says to set it | `.github/workflows/release.yml`, `docs/operations/container.md`, `deploy/helm/pandokos/templates/_helpers.tpl` | `repo.TestReleaseWorkflowShape`, `repo.TestReleaseVerifiesWhatItPublishes`, `chart.TestImageByDigest` |
| TM-61 | An attacker on the internal network reaches the counter store, to read it, to write it or to lift or exhaust a tenant's limits | The connection uses TLS with the chain verified against `limits.store.valkey.tls.ca_file` and the name against the address dialled, by default (`verify-full`); `disable` to an address that is not loopback is a warning; a password is required and read from a file; an ACL user may touch the key prefix and the commands of the scripts only (`+role` added with Sentinel); the store is on a network that neither the load balancer nor the outside reaches. Residual: whoever holds the password and the network can set any counter; the ledger and the hourly rebase restore the period counters, rate windows and slots are not recoverable | `internal/valkey/valkey.go`, `cmd/pandokos/counterstore.go`, `deploy/compose/replicas/setup.sh` | `limits.TestSharedACL`, `main.TestValkeyTLS`, `config.TestStoreTLSWarning`, `repo.TestReplicasCompose`, `valkey.TestSentinelDiscovery` |
| TM-62 | The counter store reveals more than it should to someone who can read it | Keys carry identifiers and a period start, values are counts, token counts, costs and times, a reservation record holds the request ID: no name, no model name, no content, no credential, no key material, no request body. A scan of the key space for canary values finds none. Residual: it shows which tenants are active and how much they spend, which is inside the installation's trust boundary | `internal/modules/llmgateway/limits/shared_keys.go`, `internal/modules/llmgateway/limits/shared_wire.go` | `limits.TestSharedCanary`, `limits.TestStoreKeys`, `compose.TestReplicasCanary` |
| TM-63 | A value a caller controls becomes script text in the counter store, or a reply from the store is made to crash an instance | The scripts are constant embedded files and every key and value travels in `KEYS` and `ARGV`; a contract violation is an error reply, never retried; the decoders of replies are fuzzed and never panic or return a negative amount | `internal/modules/llmgateway/limits/lua/reserve.lua`, `internal/modules/llmgateway/limits/shared_wire.go` | `repo.TestLuaScripts`, `limits.FuzzDecodeStoreReply`, `limits.TestDecodeReplies` |
| TM-64 | The counter store fills, evicts counters in silence, or is made to refuse writes | Every key has a lifetime but the two indexes of the installation (reservations by expiry, tenants by period), whose entries the scripts remove (a settle, a release or the sweep; the fold of a tenant whose state is gone); the number of keys of a tenant is bounded by its limits and the minutes between the cut and now. `maxmemory-policy noeviction` makes exhaustion an error instead of a silent reset: the error reply is not a failure of the store, so the breaker stays closed and the request is refused with 503 whatever `limits.on_store_failure` says; any other policy is a warning at first contact; scripts are bounded, so none blocks the server for long | `deploy/compose/replicas/valkey/valkey.conf`, `internal/modules/llmgateway/limits/shared.go`, `internal/modules/llmgateway/limits/fallback.go` | `limits.TestSharedExpiry`, `limits.TestSharedKeysExpire`, `limits.TestFallbackStoreFull`, `limits.TestSharedWarnsOfEviction`, `repo.TestReplicasCompose` |
| TM-65 | The counter store is used to lift limits: counters are set low, deleted, or a stale store is put back after a restore | Period counters follow the ledger: a generation that changed reloads them from the ledger and an hourly rebase corrects any divergence; a backup does not hold the store and the restore procedure deletes the generation. Rate windows and slots are not recoverable and the bound is stated (up to twice the rate and the concurrency in the minute of a loss). Residual: whoever writes the store can lift those for a minute | `internal/modules/llmgateway/limits/shared.go`, `internal/modules/llmgateway/limits/shared_period.go` | `limits.TestSharedGeneration`, `limits.TestSharedEqualsLedger`, `resolver.TestStoreRestartedEmpty` |
| TM-66 | Whoever can write the counter store makes workers read the ledger: requests to load counters in bulk | The queue holds at most 1024 requests with a lifetime, a request names at most 64 counters, a worker serves four loads at a time and a tenant's load takes its lock, so the cost is bounded; what a worker reads from the ledger leaves it only as counter values in the store; a request holds identifiers and two instants, no name, amount or secret | `internal/modules/llmgateway/limits/loadserver.go`, `internal/modules/llmgateway/limits/remote.go` | `limits.TestLoadServerDrops`, `limits.TestRemoteEnsure`, `limits.TestLoadQueue`, `topology.TestSplitCanary` |
| TM-67 | A forged load request names counters that do not exist, or another tenant's | The decoder is strict (unknown fields, another version, a tenant that is not a UUID, a counter identifier the encoder cannot have produced: dropped, logged and counted) and fuzzed; a counter that does not exist is created with its true sum from the ledger and expires; a request for a counter that exists changes nothing. Residual: whoever writes the store can make a worker do a bounded read | `internal/modules/llmgateway/limits/shared_wire.go`, `internal/modules/llmgateway/limits/loadserver.go` | `limits.TestLoadRequestWire`, `limits.FuzzDecodeLoadRequest`, `limits.TestLoadServerDrops` |
| TM-68 | A binary runs on a schema it was not built for | A binary accepts a newer schema only when every migration beyond its own records `compatible_from` at most its own schema version; the migration ledger is written by the owner role alone, so only whoever owns the schema can make an old binary accept it; `migrate` itself never applies a schema newer than its own, and `--rolling-only` refuses a migration that does not allow the schema in place | `internal/kernel/store/migrate/migrate.go`, `cmd/pandokos/migrate.go` | `migrate.TestAcceptNewerSchema`, `store.TestReadyOnNewerSchema`, `upgrade.TestIncompatibleNextIsRefused` |
| TM-69 | The chart leaks a secret through the cluster: a values file, a release object, a pod's token or another role's secrets | The chart renders no Secret and the values hold names and keys, never contents; each pod mounts only the secrets of its role, read-only, mode 0440; no service account token is mounted; every container runs as a non-root user with a read-only root file system and no capability | `deploy/helm/pandokos/templates/_secrets.tpl`, `deploy/helm/pandokos/values.schema.json` | `chart.TestRenderedObjects`, `chart.TestMountsByRole`, `chart.TestSecurityContext`, `chart.TestManagedKeys` |
| TM-70 | The password of the schema's owner is reachable from a running process | Only the pod of the migration job mounts it, and the job has its own ConfigMap, a network policy that allows DNS and the database only, and `backoffLimit: 0`; the three runtime pods never hold it | `deploy/helm/pandokos/templates/job-migrate.yaml`, `deploy/helm/pandokos/templates/_secrets.tpl` | `chart.TestMigrationHook`, `chart.TestMountsByRole`, `chart.TestNetworkPolicies` |
| TM-71 | An authority registered by one tenant is used to satisfy another registration's binding | A chain is verified against the authorities of the token's registration only; the pools are per registration and never merged | `internal/kernel/authn/binding.go`, `internal/kernel/authn/authorities.go` | `authn.TestTokenBinding` |
| TM-72 | A caller forges a forwarded-certificate header | No header is read as a certificate, with or without a proxy, and none is forwarded to a provider; the certificate is the one of the TLS connection the gateway ended | `internal/modules/llmgateway/gateway/handler.go` | `gateway.TestPeerCertificates` |
| TM-73 | A certificate on the connection (a mesh, a stolen one) changes who a caller is | The certificate is never a credential: a request without a key or a token is refused whatever the connection carries; a key ignores it | `internal/modules/llmgateway/gateway/handler.go`, `internal/kernel/authn/binding.go` | `gateway.TestPeerCertificates` |
| TM-74 | A valid credential of another tenant reaches a silo (a wrong import, a restored backup, a token issuer that asserts another tenant) | The pin at four places (store, authentication, administration decision, `createOrganization` and `createOrganizationTenant`); start is refused when the database holds an organization or a tenant outside the pin, in any state (the pin names an organization, TM-88); a running cell turns not ready while it does | `internal/kernel/store/cells.go`, `internal/kernel/authn/authn.go`, `cmd/pandokos/cellpin.go` | `main.TestPinnedStartRefusesOtherTenants`, `main.TestPinCheckWhileRunning`, `cells.TestSiloRejectsAnotherTenantsCredential` |
| TM-75 | A bundle of a move is stolen | No clear secret in it; credentials need a key-encryption key; handled as a backup; the tool never prints its content | `internal/kernel/move/export.go`, `internal/kernel/move/bundle.go` | `move.TestOrganizationExport`, `cells.TestMoveCanary` |
| TM-76 | The transfer user is misused or left behind | Not a Pandokos role; no stored password (a file named by a flag); every command checks its three properties and refuses; the guide's last step drops it; every command writes an audit row in the platform's log | `internal/kernel/move/export.go`, `cmd/pandokos/organizationmove.go` | `move.TestOrganizationExportPreconditions`, `main.TestOrganizationMoveCommand` |
| TM-77 | `release` destroys an organization that did not arrive | Needs the import's receipt for this manifest, a still-suspended organization and its name, the tenants of the manifest and no other, and record files that still equal the cell's rows; every table with a tenant or an organization column is counted to zero or the transaction rolls back | `internal/kernel/move/release.go` | `move.TestOrganizationReleaseGuards`, `move.TestOrganizationRelease` |
| TM-78 | The re-wrap host sees two key-encryption keys and clear data keys | An offline step with no database and no network listener; keys read from the two configurations only (a key service is called where a cell keeps its keys in one); only the organization keys are re-wrapped, and the data keys and every sealed secret are opened under the new wrapping before the bundle is written; a refused re-wrap leaves the bundle as it was; nothing clear is written; a canary scan of the bundle and of the report for both cells' keys | `internal/kernel/move/rewrap.go` | `move.TestOrganizationRewrap`, `move.TestOrganizationRewrapChecksTheSecrets`, `cells.TestMoveCanary` |
| TM-79 | An old bundle is imported again, or into the wrong cell | An organization or a tenant whose ID or name exists is refused; a cell pinned to another organization is refused; the ledger of both cells must be equal; every reason is reported before anything is written | `internal/kernel/move/import.go` | `move.TestOrganizationImportPreflight` |
| TM-80 | A certificate outlives its workload, or a connection outlives the certificate | Validity is checked at every request; a certificate alone opens nothing, and the token it must come with is bounded by `tokens.max_lifetime` | `internal/kernel/authn/binding.go` | `authn.TestTokenBinding` |
| TM-81 | A stolen bound token is replayed without the certificate, with another certificate, or on the administration listener | `certificate_missing`, `certificate_mismatch`; the thumbprint is in the signed payload; no listener accepts a bound token as a bearer token | `internal/kernel/authn/binding.go`, `internal/modules/llmgateway/gateway/handler.go` | `authn.TestTokenBinding`, `authn.TestBoundTokenWithoutConnection`, `e2e.TestCertificateBoundToken` |
| TM-82 | Downgrade: an attacker obtains or replays an unbound token of an issuer whose workloads are meant to bind | `require_certificate_binding` refuses every unbound token of the registration; a malformed `cnf` is refused, not ignored | `internal/kernel/authn/binding.go` | `authn.TestConfirmationClaim`, `authn.TestTokenBinding` |
| TM-83 | A stolen client secret is used at the identity provider to obtain a token bound to the thief's own certificate (an identity provider binds to whatever certificate its own trust store accepts) | The certificate must also chain to the registration's authorities, which are the customer's private authority; the guide recommends `tls_client_auth` at the provider, which ties the client to its certificate | `internal/kernel/authn/binding.go`, `docs/operations/certificate-bound-tokens.md` | `idp.TestKeycloakCertificateBoundToken` |
| TM-84 | An empty or broken trust configuration falls back to the system's authorities | A registration with no authority refuses every bound token before `crypto/x509` is called; the pool is never nil; no public authority is implied | `internal/kernel/authn/binding.go`, `internal/kernel/authn/authorities.go` | `authn.TestVerifyClientCertificate` |
| TM-85 | A tenant or the platform weakens a registration (clears the flag, adds an authority) unnoticed | Both members are written under the issuer's write permission and audited with the authority fingerprints, in the log of the registration's owner. On a tenant's issuer, clearing the flag or adding an authority is a grant: the caller must hold what the mapped service accounts can do (`403 escalation_refused`), while removing an authority or requiring the binding is not. A platform-level issuer is not guarded this way (the residual of TB-6) | `internal/kernel/admin/issuer_fields.go`, `internal/kernel/admin/token_issuers.go` | `admin.TestIssuerCertificateBinding`, `admin.TestNoEscalationCredentials` |
| TM-86 | A move bundle is altered between `export` and `import`: rows added or changed (a membership, a key's hash, an issuer, a webhook destination, a platform row the destination lacks) with the manifest's digests changed to match | Every command checks each file against the manifest's digest and refuses a missing or an extra file; `rewrap` and `import` require the digest of the manifest that the command before printed, refuse another before a key or a database is opened, and check the bytes they use as they read them, so a file replaced meanwhile is refused (F-30, F-39 and F-42, fixed); `import` refuses an existing organization or tenant, ID or name, a cell pinned to another organization and a different ledger, before anything is written; `release` refuses while a record file differs from the source's rows; the tenant's audit chain moves verbatim, so a head kept before the move still verifies after it. The bundle is handled as a backup. Residual: an operator who takes the digest from the altered bundle itself, or runs a command on a host that somebody else controls, is not protected | `internal/kernel/move/bundle.go`, `internal/kernel/move/import.go`, `internal/kernel/move/release.go` | `move.TestBundleFileDigests`, `move.TestManifestDigestGiven`, `move.TestFileReplacedDuringImport`, `credentialbroker.TestMoveOfAConsentedConnection`, `move.TestOrganizationImportPreflight`, `move.TestOrganizationReleaseGuards` |
| TM-87 | A process of one role holds or uses another role's credentials (separate roles, `serve --role`) | Configuration reads the secret files of the process's roles only, and never opens the others; `serve` opens the database pools of its roles only, each with its own database role; in the chart each pod mounts only its role's secrets, and each role has its own network policy. Residuals: every role holds the key-encryption key; the gateway and the worker share the counter store's credential ([ADR 0081](../adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md)) | `internal/config/roles.go`, `cmd/pandokos/roles.go`, `deploy/helm/pandokos/templates/_secrets.tpl` | `config.TestSecretsByRole`, `main.TestProcessOpensOnlyItsPools`, `topology.TestSplitCredentials`, `chart.TestMountsByRole`, `chart.TestNetworkPolicies` |
| TM-88 | A cell pinned to an organization serves another organization or a tenant of one | The pin is an organization's ID; the store asks the database whether a tenant is of it, below every caller (before a transaction opens, or on the transaction a nested entry point already holds, where an answer is not remembered because the transaction may still roll back), and remembers only positive answers; authentication, the administration decision and the creating operations refuse as well; a pinned cell counts organizations and tenants outside the pin in any state and is not ready while there are any | `internal/kernel/store/cells.go`, `internal/kernel/tenant/pin.go` | `store.TestOrganizationPin`, `store.TestCellOutside`, `authn.TestOrganizationPinRefusesOtherOrganization` |
| TM-89 | The token of the key service is used to destroy or read keys that are not an organization's | The token creates and deletes only under the prefix of the organization keys (two policy files; the gateway's decrypts only); the installation's key is never made, configured or deleted; a key is destroyed only after the erasure committed, recorded and retried; a name outside the prefix is refused by the policy | `internal/kernel/vault/transit_orgkeys.go`, `deploy/transit/pandokos-organization-keys-policy.hcl` | `vault.TestOrganizationTransitErasure`, `transit.TestOrganizationKeysDouble`, `transit.TestOrganizationPolicyFilesAreTheDoublesPaths` |
| TM-90 | The client secret of an organization's sign-in provider leaks, or is read by a role that should not | It is sealed under the organization's key with the purpose `signin-provider`, written under the active version only, sealed again when the key rotates, and is in no response, audit detail, log line, problem, metric, export or document; a canary scan covers each | `internal/kernel/vault/orgsignin.go`, `internal/kernel/admin/organization_signin_provider.go` | `signin.TestSigninCanary`, `vault.TestResealOfTheSigninProvider` |
| TM-91 | A sign-in at one organization's provider is completed as another organization | The organization of a sign-in is stored with the transaction when it starts and never read from the callback; a code of another provider, a replayed state and a state of a plain sign-in are refused | `internal/kernel/admin/organization_signin.go`, `internal/kernel/admin/auth.go` | `signin.TestOrganizationFromTransaction` |
| TM-92 | An organization's administrator makes the gateway request an internal address through the provider's issuer, or learns whether one is reachable | The issuer, its metadata, key set and token endpoint go through the egress guard and resolve to public addresses unless the host is listed in `auth.organization_oidc.private_hosts`; a literal private address is refused at registration; registration contacts nothing; every start failure gives the one outage redirect | `internal/kernel/admin/organization_signin_provider.go`, `internal/kernel/oidc/oidc.go` | `signin.TestEgress`, `signin.TestPutSigninProvider`, `signin.TestOrganizationRefusals` |
| TM-93 | A principal of one organization reads or administers another organization, or reads a tenant's rows through the organization scope | One scope per transaction; a tenant is bound inside an organization's transaction only after the database answered that it belongs to it; no policy of a tenant table names the organization scope, and what an organization reads across its tenants comes from definer functions that return metadata; every operation under `/v1/organizations/{organization}` answers the principal of another organization as an unknown resource; every organization table is in the matrix of the isolation suite | `internal/kernel/store/tx.go`, `internal/kernel/store/migrations/sql/0021_organizations.sql` | `admin.TestOrganizationOperationsAreIsolated`, `governance.TestGovernanceRoutesAreIsolated`, `isolation.TestOrganizationSessionSeesNoTenantRow`, `isolation.TestOrganizationTableMatrix`, `isolation.TestOrganizationDefinerFunctions` |
| TM-94 | A mistake or a forgery at an organization's identity provider makes one identity act as two accounts, or cross a tenant | One identity of an issuer is mapped onto at most one account of the organization, by a unique constraint that holds against concurrent writers of different tenants; no tenant claim is read on an organization's issuer; a second mapping is refused with `identity_already_mapped`, which reveals that the identity is mapped somewhere in the organization and nothing else. Residual: legacy platform issuers read the claim until v1.0.0 | `internal/kernel/store/migrations/sql/0022_identity.sql`, `internal/kernel/authn/tokens.go` | `admin.TestIdentityIsMappedOnce`, `isolation.TestIdentityMappingRules` |
| TM-95 | A credential of an account that administers (the platform's or an organization's) calls a model, or a bearer token administers where the operator did not allow tokens | The inference listener refuses such an account with `401 account_not_for_inference`; the administration listener accepts a token only with `tokens.admin_listener`, only for a subject mapped onto an enabled account, with that account's roles and nothing from the token. Residual: a stolen token acts until it expires, bounded by its lifetime, the certificate binding and the removal of the mapping | `internal/kernel/authn/authn.go`, `internal/kernel/authn/tokens.go` | `gateway.TestAccountsNotForInference`, `authn.TestTokenOnAdminListenerOfAccounts` |
| TM-96 | An organization's administrator makes the worker request an internal address through the organization's webhook, or the signing secret of the webhook leaks | The address is checked at the write (HTTPS, no credentials, no loopback, private or metadata literal, `localhost` unless the operator lists it) and every delivery goes through the deliverer of the tenants' destinations (the egress guard at the connection, no redirect followed); the secret is generated by the server, shown once, sealed under the organization's key, and is in no later response, log line, problem, audit row or export, nor in clear in the database | `internal/kernel/admin/organization_events.go`, `internal/kernel/outbox/organization.go`, `internal/kernel/outbox/deliver.go` | `governance.TestOrganizationWebhookAPI`, `governance.TestOrganizationWebhookCanary`, `outbox.TestDeliver`, `outbox.TestOrganizationDelivery` |
| TM-97 | A level reads more than the totals of the level below it (the platform a tenant, an organization a principal, a key or a record), or a tenant learns the usage of its siblings from a refusal | Totals are sums of the hourly roll-ups through definer functions; the platform's rows name no tenant; an organization has no route to a usage record, a principal, a key, caller metadata, a tenant's limit events or its prices; a refusal by the platform's ceiling on the organization names its level and carries no limit, remaining amount or currency | `internal/modules/llmgateway/migrations/sql/0025_governance.sql`, `internal/modules/llmgateway/gateway/limits.go` | `governance.TestPlatformUsageReport`, `governance.TestOrganizationReadsNoDetail`, `gateway.TestRefusalOfEachLevel` |
| TM-98 | A tenant points a connection, or its token address, at an internal service, a metadata address or loopback, by a literal, a name or an address written in another form | The guard classifies the address dialled, not the name; a public connection reaches public addresses only; a private one only the networks of the operator's list, empty by default, and never a forbidden address even inside one; token addresses go the same way; nothing of the refusal's cause is told to the caller. Residual: behind `upstream.proxy.url` Pandokos cannot see the address reached, and `serve` warns | `internal/kernel/egress/guard.go`, `internal/kernel/egress/classify.go`, `internal/modules/credentialbroker/call/handler.go` | `egress.TestWithin`, `call.TestClasses`, `call.TestProxy`, `call.TestTokenAddresses`, `call.TestApplicationAddresses`, `config.TestBrokerProxyWarning` |
| TM-99 | A caller leaves the base address of a connection with a path, a query or a `Host` of its own | The target is read from the raw request line and joined under the base path; a dot segment is refused after as many as three decodings, as are control bytes and backslashes; the scheme, the host and the port are the connection's; `Host` and every forwarding header of the caller are dropped | `internal/modules/credentialbroker/call/target.go`, `internal/modules/credentialbroker/call/headers.go` | `call.TestTargetPathSafety`, `call.TestTargetJoin`, `call.TestTargetQueryBytes`, `call.TestHostAndRequestLine`, `call.FuzzTarget` |
| TM-100 | A caller overrides, duplicates or smuggles the header that carries the credential, or its Pandokos credential reaches the external service | Closed lists of headers removed on the way out, `_` read as `-`, what `Connection` names removed, the connection's header written once after the removal; the caller's `Authorization`, `Cookie` and proxy headers never leave | `internal/modules/credentialbroker/call/headers.go`, `internal/modules/credentialbroker/call/handler.go` | `call.TestRequestHeaders`, `call.TestRequestHeadersUnderscore`, `call.TestInjection`, `call.TestInboundCredentials`, `call.TestCalendarMethods` |
| TM-101 | The answer of the external service gives the caller the credential: an echo in a header, a redirect, a trailer, a cookie | A header that holds the credential, plain, percent-encoded or as presented, is removed; no redirect is followed; cookies, trailers, informational answers and protocol switches are dropped. Residual: a body is returned as it is, so a service that writes the credential in a body gives it to the caller; an echo in another encoding is not found; a secret shorter than eight bytes is found only as a whole value | `internal/modules/credentialbroker/call/headers.go`, `internal/modules/credentialbroker/call/handler.go` | `call.TestEcho`, `call.TestEchoEncoded`, `call.TestResponseHeaders`, `call.TestRedirects`, `call.TestResponseTrailersAndRequestID`, `instance.TestBrokerCanary` |
| TM-102 | A credential, a token, a code, a state or a client secret is read in an answer of the administration, a log line, a span, a metric, an audit record, an export or a table | Values are sealed and carried as `secret.Value`; the administration role has no privilege on the sealed columns; the log line, the spans and the metrics of a call have closed lists of keys and name no tenant, connection or address; an export holds neither secrets nor sealed bytes | `internal/modules/credentialbroker/call/observe.go`, `internal/modules/credentialbroker/migrations/sql/0028_connections.sql`, `internal/modules/credentialbroker/export.go` | `call.TestNoTenantData`, `cbadmin.TestCanary`, `credentialbroker.TestColumnPrivileges`, `instance.TestBrokerCanary`, `instance.TestBrokerConsentCanary`, `instance.TestBrokerLifecycleCanary` |
| TM-103 | Whoever may edit a connection sends its stored credential to an address of their own | A change of address, private mark, scheme or client discards the credential and the grant; a trigger refuses the change while a credential exists, and a write and a change that race end with one of them refused; the client secret of an application is asked again when its token or revocation address or its client changes. Residual: a person who enters the secret again without reading the address. An address changed in a move bundle is refused by the digest of the manifest (TM-86; F-42, fixed) | `internal/modules/credentialbroker/cbadmin/connections.go`, `internal/modules/credentialbroker/migrations/sql/0028_connections.sql`, `internal/modules/credentialbroker/connection/connection.go` | `credentialbroker.TestGuard`, `credentialbroker.TestCredentialAndDestinationDoNotRace`, `cbadmin.TestChangeOfDestinationDiscards`, `cbadmin.TestWritesAgainstChangesOfAddress`, `call.TestSettingsChangedDuringRenewal` |
| TM-104 | A program uses a connection it was not admitted to, or one of another tenant, or learns that it exists | `connection:use` and the connection's list, both; an unknown name and a refused account get the same 404; the tenant comes from the credential and row-level security binds every table; giving access is a grant, so a manager of credentials cannot admit itself | `internal/modules/credentialbroker/call/resolve.go`, `internal/modules/credentialbroker/cbadmin/connections.go`, `internal/modules/credentialbroker/perm/perm.go` | `call.TestPermission`, `call.TestConnectionRefusals`, `call.TestResolve`, `cbadmin.TestAccessIsAGrant`, `cbadmin.TestCrossTenant`, `isolation.TestBrokerTablesIsolation` |
| TM-105 | A call through a connection leaves no trace of who made it | The record of the call is committed before anything is sent, and a call whose record cannot be written is refused; the tenant lists its records. Residual: a record holds neither the outcome nor the path | `internal/modules/credentialbroker/call/record.go`, `internal/modules/credentialbroker/call/handler.go` | `call.TestRecordBeforeForward`, `call.TestOrderOfSteps`, `cbadmin.TestListConnectionCalls` |
| TM-106 | Brokered calls, slow services or slow callers exhaust the gateway or stop inference | A bound on the calls in flight, with a refusal at once and no queue, and a share of it for each tenant; a call that comes back to Pandokos is refused by its mark (F-43, fixed); a bound on the body and on the duration of a call; no database connection held during a call; inference keeps answering with every place taken. Residual: an organization has no share of its own, and with the defaults four tenants at their share fill an instance; a service between that drops the mark hides a loop, which the share still bounds; a caller that does not read holds its place until `max_duration` and 5 s more | `internal/modules/credentialbroker/call/handler.go`, `internal/modules/credentialbroker/call/places.go`, `internal/config/broker.go` | `call.TestCap`, `call.TestTenantShare`, `call.TestCallThatComesBack`, `call.TestStalledCaller`, `call.TestRequestBody`, `instance.TestBrokerStarvation` |
| TM-107 | A forged, replayed or injected return binds an attacker's account to a connection, crosses two tenants or sends the browser elsewhere | A state of 256 random bits, stored as a hash, for ten minutes and one use, bound to the tenant, the connection and the versions of its settings and of the application; the code bound by PKCE; a redirect only for a state that exists, to the address stored by a holder of `connection:rotate`; an earlier start is void once another begins. Residual: who opens the authorization address decides the account | `internal/modules/credentialbroker/call/callback.go`, `internal/modules/credentialbroker/oauth/authorize.go`, `internal/modules/credentialbroker/cbadmin/consent.go` | `call.TestConsentBinding`, `call.TestConsentFailures`, `call.TestCallbackUnknownState`, `call.TestConsentOvertaken`, `cbadmin.TestStartConsent`, `call.FuzzParseReturn` |
| TM-108 | Two instances renew at once, spend a refresh token twice or store a token for settings that changed or were revoked | One renewal at a time by a lease in the database; a result is stored only by the holder of the lease and at the versions it was asked for; a revocation or a stop during the exchange wins; a refused refresh token is destroyed and asks for a consent. Residual: a rotated token lost before the commit costs a new consent | `internal/modules/credentialbroker/call/renew.go`, `internal/modules/credentialbroker/queries/sql/grants.sql` | `call.TestOneRenewalAtATime`, `call.TestLease`, `call.TestSettingsChangedDuringRenewal`, `call.TestRefreshLost`, `call.TestConsentOvertakenByOversight`, `instance.TestBrokerTwoInstancesOneRefresh` |
| TM-109 | A hostile or broken authorization server feeds the gateway: a redirect, an endless or compressed answer, a token with control bytes | No redirect followed, the answer bounded in time and size and read as one JSON object, a token accepted only in the alphabet of a header, `error_description` neither read nor stored | `internal/modules/credentialbroker/oauth/oauth.go` | `oauth.TestTokenRequests`, `oauth.TestParseAnswer`, `oauth.FuzzTokenAnswer` |
| TM-110 | A tenant reads or uses the application of another organization, or the client secret of its own | A tenant's session reaches applications only through functions bound to its own organization, which return no secret; the secret is sealed under the organization's key for one record and one purpose and opened by the gateway role alone; two tenants of one application hold separate grants | `internal/kernel/vault/orgrecord.go`, `internal/modules/credentialbroker/cbadmin/applications.go`, `internal/modules/credentialbroker/migrations/sql/0034_oauth_applications.sql` | `vault.TestOrganizationRecord`, `vault.TestOpenTenantOrganizationSecret`, `cbadmin.TestOAuthApplicationAccess`, `cbadmin.TestTenantApplications`, `call.TestTwoTenantsOneApplication` |
| TM-111 | The platform or an organization uses its oversight to read a secret, to use or to change a connection, or reaches a tenant that is not its own | Oversight reads what the tenant reads, stops and destroys with a reason the tenant reads, and takes no other member; auditors only read; a foreign tenant is the same 404 as one that does not exist; a stop reaches every instance. The list of an application's connections counts a consent as the tenant does, one without an expiry included (F-44, fixed). Residual: a stop is not a lock | `internal/modules/credentialbroker/cbadmin/oversight.go`, `internal/modules/credentialbroker/migrations/sql/0035_connection_lifecycle.sql`, `internal/modules/credentialbroker/migrations/sql/0037_application_connections.sql` | `cbadmin.TestOversightIsNotAdministration`, `cbadmin.TestOversightRevoke`, `cbadmin.TestOrganizationOversight`, `cbadmin.TestApplicationConnections`, `instance.TestBrokerOversightReachesEveryInstance` |
| TM-112 | The credentials of a tenant outlive it, stay at the source of a move, or travel in clear; after the loss of a key, a connection looks usable with a credential that nothing can open | The deletion erases the module's rows before the kernel's; the bundle carries sealed values only, each opened by the re-wrap before anything is imported, and the source loses its rows at the release; started consents and queued revocations do not travel. The recovery after a lost key removes what the lost key sealed and disables the applications whose secret is lost, and reports each number | `internal/modules/credentialbroker/lifecycle.go`, `internal/modules/credentialbroker/movecheck.go`, `deploy/postgres/recover-lost-kek.sql` | `credentialbroker.TestDeletionErasesConnections`, `credentialbroker.TestDeletionErasesConsents`, `credentialbroker.TestMoveCheckSecrets`, `e2e.TestDeletionOfATenantWithConnections`, `cells.TestOrganizationMoveWithConnections`, `instance.TestBrokerLostKeyRecovery` |
| TM-113 | While v0.5 and v0.6 run together an old instance ignores a connection, or a tenant's own role named `connection-user` becomes the built-in one | Connections and applications cannot be created until the operator declares the upgrade complete; the migrations roll from v0.5; a custom role of that name keeps what it held, cannot be mistaken for the built-in one in an assignment, and cannot be created any more | `internal/modules/credentialbroker/cbadmin/connections.go`, `internal/kernel/store/migrations/sql/0029_role_names.sql`, `internal/kernel/authz/roles.go` | `cbadmin.TestCreationWaitsForTheUpgrade`, `cbadmin.TestBuiltinRoleShadowedByACustomRole`, `migrations.TestUpgrade0029`, `migrations.TestUpgrade0030` |
| TM-114 | An organization cancels a deletion that the platform requested, or its operations stop each other in the database | A deletion is cancelled by the organization only when one of its own keys or users requested it, a user who existed at the time of the request; the rows of an organization are locked in a mode that lets its audit log through; a deadlock is a 503 that names nothing | `internal/kernel/store/migrations/sql/0036_organization_tenants.sql`, `internal/kernel/store/errors.go` | `admin.TestOrganizationUsersCancelDeletion`, `store.TestOrganizationCancelsDeletionOfItsUsers`, `store.TestOrganizationCancelPlatformDeletion`, `store.TestOrganizationErasureAndWriters`, `admin.TestOrganizationOperationsDoNotDeadlock`, `admin.TestFailDeadlock` |

## Parsers that read from the network

"From the network" means bytes whose author is not the operator: a caller, an administrator's client, a provider, an identity provider, the key service, the price source, a webhook receiver. Each parser has a fuzz target that `make fuzz` runs on every pull request (10 seconds each) and every night (3 minutes each); `TestNetworkParsersAreFuzzed` holds this table against the code and the Makefile, so a parser without a target or a target missing here fails the build. The seeds of a target run as ordinary tests, and an input that once made a target fail is committed under `testdata/fuzz/` of its package.

| Input | Parser | Fuzz target |
|---|---|---|
| Inference credential header | `openai.InboundCredential`, `anthropic.InboundCredential` | `openai.FuzzInboundCredential`, `anthropic.FuzzInboundCredential` |
| Virtual key | `authn.Parse` | `authn.FuzzParse` |
| Bearer token (JWS and claims) | `authn` (`peek`, `verifyJWT`) | `authn.FuzzParseToken` |
| Confirmation claim of a token (`cnf`) | `authn.confirmation` | `authn.FuzzConfirmationClaim` |
| Certificate authorities of an issuer (a PEM bundle written through the API) | `authn.ParseAuthorities` | `authn.FuzzParseAuthorities` |
| Request body, `openai` family | `openai` (parse, prepare, output bound), `family.ScanObject` | `openai.FuzzParseRequest`, `openai.FuzzPrepareRequest`, `openai.FuzzOutputBound` |
| Request body, `anthropic` family | `anthropic` (parse, output bound) | `anthropic.FuzzAnthropicParseRequest`, `anthropic.FuzzOutputBound` |
| Caller metadata headers | `usage.ParseMetadata` | `usage.FuzzParseMetadata` |
| Provider answer, usage object | `openai.ReadUsage`, `anthropic` (usage reader), `family.FlattenUsage` | `openai.FuzzReadUsage`, `anthropic.FuzzAnthropicReadUsage`, `family.FuzzFlattenUsage` |
| Provider stream | `openai` and `anthropic` stream readers, `sse` framing | `openai.FuzzStreamReader`, `openai.FuzzResponsesStreamReader`, `anthropic.FuzzAnthropicStreamReader`, `sse.FuzzFraming` |
| Provider stream of a protected call, its texts restored | `family.NewAnswerStream`, `openai.NewStreamRestorer`, `anthropic.NewStreamRestorer` | `wire.FuzzStreamRestorers` |
| Key service answers (encrypt, decrypt, describe, identify, lookup, renew, login) | `vault` (`decodeEnvelope`, `transitCiphertext`, `transitUnquote`, `transitDecode` and the grant and description types) | `vault.FuzzTransitAnswer` |
| Replies of the counter store (the answer of every script, the member information) | `limits` (the decoders of the store's replies) | `limits.FuzzDecodeStoreReply` |
| A request to load period counters, read by a worker from the load queue of the counter store | `limits.decodeLoadRequest` | `limits.FuzzDecodeLoadRequest` |
| Key set of an issuer | `jwks.parseKeySet` | `jwks.FuzzParseKeySet` |
| Discovery document of an issuer | `jwks` (the decoding of `discover` and `fetchMetadata`) | `jwks.FuzzMetadata` |
| Token endpoint answer and ID token claims of the people's provider | `oidc` (the decoding of `redeem`; `stringClaim`, `audienceCount`, `readGroups`) | `oidc.FuzzProviderAnswers`, `oidc.FuzzGroups` |
| Price dataset (embedded or downloaded) | `genaiprices.Parse`, `genaiprices.Extract` | `genaiprices.FuzzParse` |
| Decimal amounts of the admin API | `pricing.ParseDecimal` | `pricing.FuzzParseDecimal` |
| Cursor of a list request | `admin.DecodeFullCursor` | `admin.FuzzDecodeCursor` |
| Request body of the admin API | `adminapi.decodeBody` | `adminapi.FuzzDecodeBody` |
| Path of the admin API | `adminapi.Match` | `adminapi.FuzzMatch` |
| `Host`, `Origin` and forwarding headers of the admin API | `admin` (`splitHost`, `expectedOrigin`, `sourceAddr`) | `admin.FuzzOrigin` |
| Session cookie | `session.ParseToken` | `session.FuzzParseToken` |
| Webhook URL given by a tenant | `outbox.ValidateURL` | `outbox.FuzzValidateURL` |
| Base address of a connection, written by a tenant | `connection.CanonicalBaseURL` | `connection.FuzzCanonicalBaseURL` |
| Header name of a connection's presentation scheme | `connection` (the canonical form of a scheme) | `connection.FuzzHeaderName` |
| Token address of a connection, written by a tenant | `connection.CanonicalEndpointURL` | `connection.FuzzEndpointURL` |
| Answer of a token endpoint | `oauth` (the reading of an answer) | `oauth.FuzzTokenAnswer` |
| Path and query of a brokered call, written by a caller | `call.parseTarget` | `call.FuzzTarget` |
| Query of the return of a consent, written by whoever reaches the address | `call.parseReturn` | `call.FuzzParseReturn` |
| Address a name resolved to | `egress.Classify` | `egress.FuzzClassify` |
| Answer of the recognizer | `recognizer` (the decoding of an answer) | `recognizer.FuzzDecode` |
| A text to be protected, written by a caller | `rules.Find` | `rules.FuzzFind` |
| An expression of a tenant's policy of pseudonymization, written by a caller | `policy.Validate`, `policy.Compile` | `policy.FuzzExpression` |
| A text to be protected, in which values of a written shape are looked for | `pattern.Find` | `pattern.FuzzFind` |
| A text with tokens in it, or that imitates them, written by a caller or a model | `token.Scan`, `token.ScanBare` | `token.FuzzScan` |
| A text that holds JSON escapes or documents, written by a caller or a model | `jsontext.Decode` | `jsontext.FuzzDocument` |
| Audit export read by `pandokos audit verify` | `auditchain.Canonical` | `auditchain.FuzzCanonical` |
| Roles and grants (data of the database, reached by the API) | `authz` (`Effective`) | `authz.FuzzEffective` |
| Manifest of a tenant's move bundle (a file the operator carries between cells, not network input; kept) | `move.ReadManifest` | `move.FuzzReadManifest` |
| A row of a move bundle's file (text of the bulk copy format, not network input; kept) | `move.decodeField` | `move.FuzzCopyText` |
| Stored password hash (not network input; kept) | `password.parse` (reached through the hasher's verification) | `password.FuzzParsePHC` |

Not fuzzed, with the reason: a provider's error body and a webhook receiver's answer (never parsed: passed through or discarded); the answer of a credential validation (the status only); the trace context (parsed by the OpenTelemetry propagator after authentication and never used in a decision); the declarative file and the configuration (a local file of the operator, bounded by `declare.checkNode`); multipart bodies (no route accepts one); the answer of a revocation endpoint (only its status is read).

## Replay exposure

A virtual key is a bearer credential (SEC-02): whoever holds it can use it. It is protected in transit
by TLS on the listener or in front of it. A captured key can be replayed until it expires or is
revoked, within the bound of the principal cache ([ADR 0030](../adr/0030-keys-format-storage-lookup.md)).
There is no nonce and no request signature. Scopes, the tenant's model list and limits bound what a
replay can do. A virtual key is never bound to a certificate. The sender-constrained mechanism, which makes a
captured request useless to anyone else, is the token bound to the client certificate (IAM-16, built in sprint 8.4, with the
listener's request for a certificate, IAM-15):
it is **sender-constrained** because the proof is the private key of the connection and not a value in the request.
The binding is the issuer's to make and Pandokos's to verify; an unbound token of an issuer that does not require
binding stays a bearer token.

A token of a trusted issuer is a bearer credential too, valid until its `exp`. TLS on the listener, the short lifetimes the identity provider issues, and `tokens.max_lifetime` (24 hours by default, any longer token is refused) bound the exposure; the signature is checked on every request, so there is no cache of tokens to outlive one. A single token cannot be revoked; deleting its subject mapping or disabling its registration stops the subject within `cache.principal_ttl`. A refusal before the signature check is slightly faster than one after it; this reveals at most that an issuer and audience pair is registered, which a tenant administrator already learns from a conflict.

A session is a bearer credential as well: whoever holds the cookie value can use it until it ends. It is
not readable by scripts, is sent over TLS only (the `__Host-` prefix and `Secure`; HSTS is the duty of a
proxy that ends TLS) and never cross-site, and it ends within the idle and absolute lifetimes, by sign-out,
by a password change or reset, by the disabling of the user and by revocation, all effective at the next
request because nothing is cached. There is no binding of a session to an address or a device. What a
group gave through an identity provider lasts until the user's next sign-in.

**Residual exposures of people.** Local accounts have one factor and no multi-factor authentication
(ADR 0022): production use should prefer an identity provider or a private administration network. A
session is a bearer credential until it ends. An operator of the database reads user records (display
names, e-mail addresses, usernames, hashes). A throttle row is a digest of a typed username and lives for
at most the window plus the lock. New passwords are not checked against a list of breached passwords (the
one unmet row of the ASVS 4.0.3 chapters V2 and V3 table of the sprint design, which a reviewer reads
against the code). Concurrent attempts that passed the throttle together are all verified. What a group
gave lasts until the next sign-in. A membership or role gained while a platform-issued password
(`resetUserPassword` or `createUser`) is still pending, until it is changed or expires, is not checked
against the caller that obtained the password: a known gap, to be closed in sprint 10.2, for example by
refusing or invalidating a pending platform-issued password when a membership or role is added. The
maintainer accepted it until then on 2026-11-23.

## The organization scope

An organization is the third scope of isolation ([ADR 0089](../adr/0089-organizations-the-third-scope-of-isolation-and-authorization.md)).

| Principal | Reads | Writes | Never |
|---|---|---|---|
| Platform | organizations (rows, states, counts), tenants as before, the platform's log | organizations through functions, emergency controls on tenants | creates a tenant (`tenant:write` is gone); reads an organization's audit log |
| Organization (`pdk_o…`) | its own row, the metadata of its tenants, its keys, its audit log | its tenants' lifecycle through functions, its keys | any table of a tenant; another organization (`404`); a tenant suspended by the platform back to life; the key-encryption key of its organization |
| Tenant | as before, plus its own `organization_id` and the wrapped key row of its organization | as before | the organization's tables |

- **One scope per transaction.** `app.scope` is a single setting: platform or organization. A tenant is bound inside an
  organization transaction only after the database answered that it belongs to the organization; the Go sources are
  linted so that nothing else sets `app.organization_id`.
- **No policy of the organization on tenant data.** What an organization reads across its tenants comes from definer
  functions that return identifiers, names, states, timestamps and counts. The negative-test rule: every organization
  table is in the matrix of the isolation suite, every table of a tenant is read from an organization session and must
  show nothing, and every operation of the organization is called by the principal of another organization and must answer as
  an unknown resource. A new table or operation outside those lists fails the build.
- **Organization keys** (`pdk_o…`) are stored as hashes like other keys; an unknown or deleted organization's key fails
  as any unknown key and the failure is audited in the platform's log. Since sprint 13.2 a key belongs to a service account of
  the organization and holds its roles; a token mapped onto the same account does the same things.
- **Residuals.** Tenant names are unique in the installation, so a `409` on a name can reveal that another organization has
  it (decided for 13.1, O-6). Until the non-rolling migration "every tenant has an organization" is held by functions and
  adoption. The organization key is wrapped by the installation's key even with the transit provider: the isolation between
  organizations is cryptographic in the database but the same key service opens both organizations' keys, unless the installation
  gives each organization a key of its own in the service (sprint 13.4, below).

## Identity by level (sprint 13.2)

[ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md) changes four
boundaries (TM-94, TM-95); the review of the threat model is in [the record of release v0.5.0](threat-model-review-2026-12b.md).

- **One identity, one account.** An identity of an organization issuer is mapped onto at most one account in the
  organization (a unique constraint, so it holds against concurrent writers of different tenants). A token carries no
  tenant claim and none is read on an organization issuer: a mistake or a forgery of the identity provider cannot make
  a token cross a tenant. The refusal of a second mapping reveals that the identity is mapped somewhere in the organization
  and nothing else. Legacy platform issuers still read the claim (v0.4 path) until v1.0.0, counted by M81.
- **Accounts that administer never call a model.** A token of a platform or organization account on the inference
  listener is `401 account_not_for_inference`; an organization acts in a tenant only through a support action named by
  a header, in the organization's transaction with the tenant bound, audited in the tenant's log.
- **Bearer tokens on accounts that administer** are the new residual: a stolen token acts until `exp` (no revocation of one
  token). Mitigations: short lifetimes, `require_certificate_binding` and the administration listener's client
  certificate request, a dedicated issuer and account, disabling the account or deleting the mapping.
- **Sign-in per organization** does not reveal whether an organization or a username exists; a password hash is copied by
  the split inside the database and never leaves it. Organization users are written and read through definer functions;
  no policy of `app_user` names the organization scope.
- **Owner policies** of migration 0022 serve its definer functions only; the gateway reaches the platform's and the
  organization's logs only through `record_organization_token_failure`.

## Governance (sprint 13.3)

[ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md), [ADR 0093](../adr/0093-usage-totals-by-level.md) and
[ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md) change three boundaries (TM-96, TM-97); the review is in
[the record of release v0.5.0](threat-model-review-2026-12b.md).

- **Each level reads the totals of the level below it and nothing further down.** Totals are sums from the hourly rollups through definer
  functions; the platform's function returns no tenant. No organization policy exists on `usage_record`, and the organization has no route to
  a principal, a key, caller metadata, a tenant's limit events or price lists. A tenant can read which organization it belongs to and that
  the organization reads its totals.
- **A refusal does not reveal the siblings.** A request refused by the platform's ceiling on its organization gets no `limit` and no
  `remaining`: they are the organization's total. The answer names the level (`X-Pandokos-Limit-Level: platform`), as the operator's log and M10 do, and nothing of the amounts.
- **Counters have two kinds of owner.** The organization's counters are keyed by the organization's identifier in the store the tenants use; an
  identifier is never both. The gateway never reads an organization's ledger: the worker loads it through the load queue.
- **A new outbound channel with its own secret.** The webhook of an organization goes through the egress guard like a destination, with the
  secret sealed under the organization's key and shown once (TM-96).
- **The kernel is the contract of the module's SQL.** The gateway's migration reads the organization of a tenant, its state and the
  completion of the upgrade through functions of the kernel and names no table of the kernel (T-R144).

## Cells, keys and the sign-in provider (sprint 13.4)

[ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md),
[ADR 0096](../adr/0096-the-sign-in-provider-of-an-organization.md) and
[ADR 0097](../adr/0097-a-transit-key-per-organization.md) change three boundaries.

- **The pin is an organization's.** A silo serves one organization with all its tenants and refuses any other at the four places of
  ADR 0084; it counts organizations and tenants outside the pin in any state. The unit of a move is the organization, with the
  guarantees of ADR 0085; keys cross wrapped, and only the organization keys are re-wrapped (TM-76 to TM-79, TM-88).
- **A key in the key service for each organization (opt-in).** The token of the administration and the worker may create and delete
  keys under a prefix and nothing else; the gateway's only decrypts. This reverses decision 6 of ADR 0073 for those keys; the
  installation's key is still untouched. Destroying an organization's key erases it in every backup at once (TM-89).
- **A customer's identity provider signs people in.** The client secret is sealed under the organization's key; the organization of a
  sign-in is the stored transaction's, never the request's; an address a customer supplies passes the egress guard and is public
  unless listed; discovery says only that an organization has a provider (TM-90 to TM-92).
- **Residuals.** A bundle is handled as a backup (TM-86). An organization's administrator chooses where its people authenticate, and its
  provider decides who they are within the roles its rules may give. A key in the service that no row uses any more is listed and
  not destroyed.

## Key hierarchy

```mermaid
flowchart TB
    kek[Installation key-encryption key<br/>outside the database<br/>file or transit key service] --> ok1[Organization X key<br/>wrapped, in the database]
    kek --> ok2[Organization Y key<br/>wrapped, in the database]
    ok1 --> dek1[Tenant A data key<br/>wrapped, in the database]
    ok2 --> dek2[Tenant B data key<br/>wrapped, in the database]
    dek1 --> c1[Credential ciphertexts of A]
    dek2 --> c2[Credential ciphertexts of B]
```

- **Organization keys** ([ADR 0090](../adr/0090-a-key-encryption-key-per-organization.md)). Each organization has a 32-byte key per
  version, generated by Pandokos and wrapped by the installation's key (associated data `pandokos/okek/v1`, the organization and
  the version); it wraps the data keys of the organization's tenants (form `0x03`, associated data `pandokos/dek/v2`, the
  organization, the tenant and the data key version). No key opens the data keys of two organizations. The organization key
  rotates and is erased per organization, by the platform only; the plaintext is in memory and zeroed on eviction. The form
  `0x03` is written only after `pandokos upgrade complete`, since a v0.4 instance cannot open it; the v0.4 form is read for ever.
  `tenant_data_key.kek_version` names the installation version that wraps the organization key.
- The data key is a 32-byte root and is never used directly: HKDF-SHA-256 derives from it an
  encryption key (AES-256-GCM) and a separate fingerprint key. A credential is sealed with a random
  nonce and with associated data that name the tenant, the credential and the data key version.
- A credential shows a fingerprint (the first 16 bytes of an HMAC under the fingerprint key) and a
  hint (the last four characters, withheld for secrets shorter than 16 characters). The fingerprint
  is keyed per tenant: it identifies a secret within a tenant, and the fingerprints of one secret
  in two tenants cannot be compared. Formats and numbers: [ADR 0033](../adr/0033-vault-formats-and-key-identifiers.md).
- One data key per tenant limits the effect of a leaked data key to one tenant and makes
  cryptographic erasure a single deletion.
- A value is sealed in a **key domain**: a module and a purpose, with a label that goes into the subkeys and the
  associated data ([ADR 0088](../adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md),
  decision 10). A sealer and an unsealer are bound to one domain, and a module asks the kernel to seal, open or
  fingerprint in its domain and never receives a key. A value of one domain does not open in another. The two
  domains in use share the encryption subkey and differ by the label of the associated data, as before key domains
  existed:

  | Domain | Encryption subkey | Fingerprint subkey | Label of the associated data |
  |---|---|---|---|
  | `llm-gateway/provider-credentials` | `pandokos/vault/v1/credential-encryption` | `pandokos/vault/v1/credential-fingerprint` | `pandokos/credential/v1` |
  | `kernel/webhook-secret` | `pandokos/vault/v1/credential-encryption` | none | `pandokos/webhook-secret/v1` |
  | `credential-broker/connection-credentials` | `pandokos/credential-broker/v1/connection-credentials/encryption` | `pandokos/credential-broker/v1/connection-credentials/fingerprint` | `pandokos/credential-broker/v1/connection-credentials` |

  Every new domain has a subkey of its own. Deleting a tenant destroys its data key, so no domain of any module
  opens for it afterwards.
- Rotating the key-encryption key re-wraps the data keys; credentials are not touched. Versions have a state (`active`, `retiring`, `retired`), exactly one is active, and the database refuses a data key under any other.
- Losing the key-encryption key makes every tenant credential unrecoverable. Tenants must then
  re-enter them. This is stated in the operations guide and is the reason the key has its own
  backup procedure.
- Backups and erasure, stated exactly ([ADR 0068](../adr/0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md)).
  When a tenant is deleted, its wrapped data keys and sealed secrets are gone from the database at
  once; the gateways forget the data key within `cache.data_key_ttl` plus `cache.credential_ttl`. A
  **backup taken before** still holds them: whoever has that backup and a key file of the version
  that wrapped the data key can open them, and deleting the tenant does not change that. Only two
  things do: the backup expires, or the key version is retired and every copy of its file destroyed.
  The deletion records the versions concerned; `getTenantDeletion` shows `backup_erasure` as `pending`
  until they are retired, `listKEKVersions` shows how many completed deletions wait for each, and the
  gauge `pandokos.vault.erasures.pending` counts them. The product cannot see whether the file was
  destroyed: that is the operator's act. The rule is to rotate the key within the time erasure is
  promised in, wait for `key rotation complete`, take a new backup and destroy the old file; the price
  is that backups older than the rotation open no credential afterwards. A restored backup also brings
  deleted tenants back and takes the platform's log with it: the backup guide says to keep the list of
  completed deletions outside the database. The [vault guide](../operations/vault.md) and the
  [backup guide](../operations/backup-and-restore.md) state the procedure.

## Connections of the credential broker

A connection is written by a tenant, which so chooses where its credential is sent
([ADR 0098](../adr/0098-connections-of-the-credential-broker.md)). The credential is never read back, and the
administration role cannot select it. A stored credential cannot be redirected: a change of address, private mark or
scheme discards it, a database trigger refuses the change while it exists, and each write has a new record, so an old
ciphertext put back does not open. Using a connection needs `connection:use` and the connection's access list, and
admitting an account is a grant. A private address needs a network that the operator listed
(`credential-broker.private_networks`, empty by default, deprecated). Residual: a person who enters the secret again
without reading the new address. A brokered call checks the address it dials
([ADR 0099](../adr/0099-the-brokered-call.md)). The platform and an organization read a tenant's connections, stop one
and destroy what it holds, with a reason the tenant reads, and are given no secret; a stop is not a lock, since the
tenant can enable the connection again. An export holds no secret and no sealed value
([ADR 0101](../adr/0101-records-export-and-oversight-of-connections.md)).

**`PROPFIND` and `REPORT`**, by which a program reads a CalDAV calendar, pass through the same steps as the other methods:
the permission, the access list, the record, the places, the bounds and the header rules are the same, and neither is
retried nor has its redirects followed. Their XML body is forwarded and the XML of a `207` is returned without being read,
so Pandokos has no XML parser to attack and does not judge what the XML asks for or says: the external service and the
program parse it. An `href` in a `207` may name another host; Pandokos neither follows nor rewrites it, and the credential goes
to the address of the connection only. Residual: a program that follows such an `href` by itself, with its Pandokos key,
gives the key to that host. `Depth` is forwarded as sent: `infinity` can make a service work long and answer much, within
the same bounds of time and places (TM-106); an answer has no bound of size.

A connection with client credentials also names a token address, to which the gateway role sends the client secret
([ADR 0100](../adr/0100-credentials-that-renew-themselves.md)): it is dialled through the egress guard as the base
address is, no redirect is followed, the exchange is bounded in time and size, and `error_description` is never read.
The access token it obtains is sealed with the tenant's data key under a record of its own; the administration role
cannot select it, and a change of what it was obtained for discards it.

A connection of an OAuth application holds no address and no secret: the organization chooses them all, a tenant's
session reads them only through functions bound to its own organization, and the client secret, sealed under the
organization's key, is opened by the gateway role alone. **The return of a consent** (`GET /-/oauth/callback`) is the
one entry of the data plane without a Pandokos credential that a browser reaches. The rows TB-14, TB-15 and TM-98 to
TM-113 hold the controls with their code and proofs. In short, for the consent:

| Threat | Answer |
|---|---|
| Forging a return, binding an attacker's account to a connection | The state holds 256 random bits, kept hashed, valid once and ten minutes, and the code is bound to it by PKCE. Residual: whoever obtains the authorization address in time decides the account; the caller binds the browser |
| Open redirect | Only for a state that exists, to the address stored by an authenticated holder of `connection:rotate` |
| Learning or using a tenant's identifier through the state | The state begins with the identifier of the tenant, in whose session alone the return works: it authorizes nothing, and an identifier of no active tenant gets the answer of an unknown state |
| A code, a token or a client secret sent to an address an attacker chose | No tenant sets an address; a code goes only to the token address of the application at the version the consent started at |
| Replay, reflection, flood | Single use of state and code; nothing of the request is answered; the form is checked before the database, sixteen at a time |
| A tenant using the application against a person | Audited in the tenant's log; the application's `enabled` stops it |

Residuals of renewal, consent and revocation are in ADR 0100.

## The vault of pseudonymization

The module `pseudonymization` keeps the link between tokens and personal values
([ADR 0103](../adr/0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md),
[guide](../operations/pseudonymization.md)). It has no row in the table of threats yet: it is added with the next review
record, when it has been reviewed.

**The administration and gateway roles open the vault.** The direct API is part of the administration API, so the
process with that role holds personal values in clear: it receives the texts, opens sealed values through its data keys and calls the
recognizer. It never read a readable secret before: the administration role still cannot select a sealed credential.
Whoever controls that process, or the database and the key-encryption key, can read every value of every tenant. The
gateway role reads and writes the vault of the tenant of its session, to protect model calls: a compromise of the
gateway reaches the vault of every tenant, not only the provider credentials. This is the cost of protecting in process
([ADR 0105](../adr/0105-protection-inside-the-gateway-and-the-restoring-of-answers.md)). The worker role cannot select a
sealed value.

**Controls.** Forced row-level security on the six tables. Values are sealed under the tenant's data key and found by a
keyed fingerprint that holds the scope, so two scopes show nothing in common; the token is sealed with its value and
compared when opened. Restoring needs a permission of its own that only `owner` and `tenant-admin` hold among built-in
roles, and is audited with tokens, never values. No value is in a log, metric, trace, audit row, event, error or stored
idempotency record; tests plant values and search for them.

**What it does not protect against.** A scope is not an access control: any account of the tenant with the permission
can name any scope. A name the recognizer misses reaches the caller's destination in clear. A log of PostgreSQL can show
the name of a scope and the identifier of a person, which the caller must keep free of personal data. Erasure deletes
rows and is not cryptographic erasure: a backup still opens them until it expires
([guide](../operations/pseudonymization.md#what-erasure-does-and-does-not)). A process with the administration role
alone may keep the derived keys of a deleted tenant for the lifetime of its cache.

**Policies** ([ADR 0104](../adr/0104-detection-policies-and-refusal.md)). The expressions, terms and allow values of a
policy can be personal data: they are sealed as one value under the tenant's data key, shown only to who may write, and
absent from logs, audit rows and errors. The declarative document holds them in clear, in the tenant's own hands. A
change that protects less needs `pseudonymization_policy:weaken`; no organization or platform principal and no support
action has any of the three permissions of policies. Two things weaken without it: whoever can issue keys of an exempt
or weakly bound account gets its protection, and the operator of the catalogue can change where the provider of an
exempt model points.

### Protected model calls

For an account with a policy the gateway replaces values with tokens before it forwards, and restores the answer
([protected model calls](../operations/protected-calls.md),
[ADR 0105](../adr/0105-protection-inside-the-gateway-and-the-restoring-of-answers.md)). Their rows in the table of threats
are added with the next review record, when they have been reviewed; the threats are these.

| Threat | What answers it |
|---|---|
| A protected call leaves in clear by an error, a retry, a route or a new operation | one step and one body; every failure is a refusal; every operation has a row in a table that a test walks; a gateway without the module's port does not start |
| A part of a request that the gateway does not know carries text | every string is text unless a table says it is structure; an unknown type is unreadable and refused |
| A replica of the previous release serves a bound account | policies and bindings cannot be written before the upgrade is declared complete; no rollback after the first binding |
| A model, or text it was given, makes the gateway reveal a value | only the tokens written into this request are restored; a token the caller typed comes back as typed |
| A value breaks the arguments of a tool, or arguments arrive half restored | restored as JSON once complete; over the bound the call ends with an error |
| Reasoning carries a value out, or restoring changes a signed block | reasoning is never changed; readable blocks are searched for known values and patterns |
| A restoration is not traceable | an audit row with the tokens; a whole answer is not delivered without it |
| Values reach logs, metrics, traces or the usage record | none holds a text, a token, a scope name or a marker code |

**What stays open.** A name that neither the recognizer nor a list knows leaves in clear, and so does one in a readable
reasoning block that the scope does not know yet. The definitions of tools, the settings of connectors and the keys of
documents are not analysed. A caller that may mark chooses, under `analyse: marked`, what is protected. A stream whose
audit row cannot be written was already delivered. The text of the history that the gateway remembers is kept as a keyed
hash with positions, never characters.

**The export of the text** ([ADR 0106](../adr/0106-the-text-of-protected-calls-over-otlp.md)). Off by default. A
tenant that turns it on has the gateway send the texts of its protected calls, with tokens and with whatever was not
replaced, to an address it chose: another way out, checked by the egress guard, to which `events.webhook.private_hosts`
also opens its hosts. The headers of the destination are sealed. It is best effort and never changes a call.

## Credentials issued by Pandokos

A virtual key looks like `pdk_<key id>_<secret><checksum>`. The key ID is public and is how the
key is found and named in logs. The secret has 256 bits of entropy, which is why a plain SHA-256
hash is sufficient storage: there is nothing to brute-force. The checksum lets scanners and the
gateway reject malformed strings without a lookup. The layout is 81 characters: `pdk_`, a key ID of
17 characters (kind letter `t` or `p`, 16 characters), `_`, a 52-character secret and a 7-character
CRC-32 checksum, in lower-case base32; the pattern is in [keys](../operations/keys.md). Only the
SHA-256 of the secret is stored, and only a key ID can be looked up without a tenant: the lookup
function returns the tenant of a key ID and nothing else.

A local account's password is chosen by a person and is therefore guessable: it is stored with
Argon2id, a deliberately slow, memory-hard hash, with a per-account salt. This is the opposite
trade-off from virtual keys, and the reason the two are never verified by the same code path.

## Reviews

- [Review record, 2026-11](threat-model-review-2026-11.md): sprint 12.2, against the commit `96cb793c0359b339c4c98785c29a0776e2dada0f`. Identifiers, code and proof for every row, 21 findings with their decisions, the residual exposures with their dates, the supply chain as checked and what was not reviewed.
- [Review record, 2026-12](threat-model-review-2026-12.md): release v0.4.0 (epic 8: the counter store, separate roles and the chart, cells and the move of a tenant, certificate-bound tokens), against the commit `444743d382eff483de0f73ca4248173e2edaa588`. TB-12, TB-13, TM-86 and TM-87 added, findings F-22 to F-32 with their decisions, the residual exposures, the supply chain of the chart and the counter store, and what was not reviewed.
- [Review record, 2026-12b](threat-model-review-2026-12b.md): release v0.5.0 (epic 14: the kernel and the module; epic 13: organizations, identity by level, governance, cells and keys of an organization, the sign-in provider), against the commit `e12046db2ef64d2003746363d737a9cd31f80159`. TM-93 to TM-97 added, findings F-33 to F-39 with their decisions, the residual exposures, the supply chain and what was not reviewed.
- [Review record, 2026-12c](threat-model-review-2026-12c.md): release v0.6.0 (epic 15: the credential broker; the corrections of #202), against the commit `cdaf2c58d8c5f080ceb2fff66580c9890a980c4d`. TB-14, TB-15 and TM-98 to TM-114 added, findings F-40 to F-45 with their decisions, the residual exposures, the supply chain and what was not reviewed. A section written after it, by the author of the change, assesses the forwarding of `PROPFIND` and `REPORT`; no independent reviewer read it.

A review is a new file `threat-model-review-YYYY-MM.md` in this directory (a second review in one month takes a letter after the month, as `2026-12b`), written at every release (a short one when nothing changed) and before 1.0 by someone who did not write the code (SEC-05, SEC-09). The status line above links the newest one.

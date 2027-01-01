# Data flows

What leaves the Pandokos process, to whom, and what never does (PRV-02). The first table is the
summary; the sections after it add the detail. It describes the inference listener as of sprint 4.1, with the metrics of sprint 6.1.

| Destination | Receives | Never receives |
|---|---|---|
| LLM provider (the endpoint of the catalogue) | the request body as the caller sent it, with the two documented changes (the usage option added to a chat stream of the `openai` family unless the provider's `stream_usage_option` is `omit`, and the model name replaced by the upstream identifier; for an account with a pseudonymization policy, personal values replaced with tokens); the allow-listed request headers; the tenant's provider credential in the provider's own authentication header (`Authorization: Bearer` for the `openai` family, `X-Api-Key` for `anthropic`); for `anthropic` the caller's `Anthropic-Version` and `Anthropic-Beta` headers, as sent; optionally a `traceparent` of Pandokos's own span, when `telemetry.traces.propagate` is on (in a trace that the caller began, with the caller's trace ID) | the Pandokos virtual key; the caller's other headers (`Cookie`, `Forwarded`, `X-Forwarded-*`, the caller's own `traceparent`, `tracestate`, `baggage` and idempotency headers); caller metadata (`X-Pandokos-Metadata-*`); tenant, principal, key and request identifiers; the caller's address; any other tenant's data |
| Recognizer of personal data (`pseudonymization.recognizer.address`, when set; loopback, a network the operator listed, or `https` with mutual TLS) | the request for its description, `GET /v2/info`, at start, every 30 s and after an answer with another digest, with no body; and `POST /v2/analyze` with the texts of the direct API of pseudonymization and of protected model calls, in clear, the kinds looked for, the language and the country, the places of the known name words to judge, and the request ID | no tenant, principal, key or credential; never a header or a credential of the caller, a provider key or the Pandokos key |
| External API of a connection (the address a tenant wrote; only when `credential-broker.call.enabled` is true) | the request as the caller sent it (method, path after the connection's name, query, body and headers but a closed list: [ADR 0099](../adr/0099-the-brokered-call.md)) and the connection's credential, put where its scheme says; optionally `traceparent` of Pandokos's own span, when `telemetry.traces.propagate` is on | the Pandokos key or token; `Cookie`, forwarding headers and the caller's address; tenant, principal and request identifiers, unless the caller itself wrote them |
| Token and revocation endpoints of a connection or of an OAuth application (the address a tenant wrote for its own client, or the organization for its application; only when `credential-broker.call.enabled` is true) | the grant's request: the client identifier and secret, and the scopes, the authorization code with its PKCE verifier and redirect address, the refresh token, or the token being revoked | anything of a call; tenant, organization, principal and request identifiers; the caller's address. The person's browser, not Pandokos, goes to the authorization address, with the client identifier, redirect address, scopes, state, challenge and the application's parameters |
| Identity provider of a registered issuer (the host of an `issuer` or `jwks_uri` that a tenant or platform administrator registered; only when a token arrives) | one `GET` of the discovery document and one of the key set, at most every 10 seconds per source (`tokens.jwks.min_refetch_interval`), with no body, no cookie, no credential and no header of the caller | the token, any claim, the caller's address, tenant, principal and request identifiers, and every other tenant's data |
| Collector of a tenant (the address the tenant wrote, or its organization; only when the tenant turned the [export of the text](../operations/protected-calls.md#10-the-export-of-the-text) on) | for each protected call that reached the provider, the texts as the provider had them and as the model answered, with tokens, and what was left in clear in them; the headers the tenant gave | the places of a request that are not texts; images, files and reasoning; anything of another tenant; the telemetry of the operator |
| OTLP trace collector (`telemetry.otlp.endpoint`, when set; the same collector receives the metrics, next row) | two spans per authenticated request carrying only the attributes the OpenTelemetry conventions make Required (HTTP method, path without query string and scheme of the server span; GenAI operation name and provider name of the provider span), the span status and the trace and span IDs; resource attributes; the headers of `telemetry.otlp.headers_file`, which are for the collector | tenant, principal, key, credential and request identifiers; model names; usage, token counts and costs; request and response bodies; the provider credential; the Pandokos virtual key; any header value of the caller; caller metadata; anything of an unauthenticated request |
| OTLP metrics collector (`telemetry.otlp.endpoint` with `telemetry.metrics.otlp`, when set) | the 51 instruments of the [metrics reference](metrics.md), aggregated in memory and sent every `telemetry.metrics.export_interval`: counts and distributions of requests by outcome, error code and limit state; latency, time to first chunk, tokens, estimated tokens and cost by provider, catalogue model and currency; limit refusals by code, metric, level, subject kind and scope; provider answers of 429 by provider and provider credential ID; state of the ledger, authentication, issuer keys, sign-in, limiter and telemetry; steps of tenant deletions, re-wrapped data keys and key versions by state, with no tenant; resource attributes; the headers of `telemetry.otlp.headers_file` | any tenant, caller, key, request or trace identifier (the one identifier is the provider credential ID on the counter of 429 answers); the model name a caller sent; request and response bodies; headers; metadata; URLs and hosts; a content-bearing value |
| Scraper of `GET /metrics` (Prometheus or another client of a platform key holding `metrics:read`, when `telemetry.metrics.prometheus` is on) | the same metrics, in the Prometheus text format, on the administration listener, to the holder of a platform key (or a platform-level issuer's token) whose role holds `metrics:read`; the scraper presents that credential | the same as the metrics collector: no tenant, caller, key, request or trace identifier but the provider credential ID of the 429 counter, no content; and nothing to a tenant principal, a session cookie or a request without a credential |
| Caller of a usage or audit export (the administration listener, `usage:read`, `audit:read` or `platform_audit:read`) | the tenant's usage records of a window of at most 31 days, or the rows of its audit log or of the platform's, as NDJSON or CSV, streamed to the authenticated caller; audit details of prices are withheld from a reader without `price_list:read` | the records or events of any other tenant (the platform's usage reads nothing of a tenant); content, keys, secrets |
| Operator or tenant running `pandokos tenant-export` | a directory of NDJSON files and a manifest, written locally by the caller from what the tenant may read through the administration API: its configuration, people, key and credential metadata, limits, price lists, usage records and audit log ([export guide](../operations/tenant-export.md)) | any secret of a credential or of a key, a password hash, a session token, the data of another tenant; the platform cannot make it |
| Operator running `pandokos export` | the declarative document of the platform or of one tenant, written to standard output or a file the operator names | any secret, key, credential, person or usage figure, and the rules of subject mappings |
| Database (PostgreSQL) | configuration; the registrations of trusted issuers and subject mappings; the sealed provider credentials (ciphertext); the usage ledger, one content-free row per authenticated request; the audit log, which for a refused token holds the reason, the registration's ID and, once the signature verified, the subject | request and response bodies; the provider's text; a provider credential or virtual-key secret in clear (keys are stored as hashes, credentials as ciphertext); a token, a segment of one or a digest of one |
| Standard output (the structured log) | one line per request with the request and trace IDs, route, status, outcome, error code, provider, endpoint, durations and limit state; warnings and errors of the server; for a refused credential, the reason | tenant, principal, key, credential and registration identifiers; the subject of a token; model names; sizes, usage, token counts, costs and limit rules; usage records; bodies; a token or any part of one; any header value; query strings; secrets of any kind (values of sensitive keys are replaced); caller metadata; the text of an upstream error |

## The provider

Pandokos builds the outbound request from an empty header and copies only the allow-list of the
family ([gateway guide](../operations/gateway.md), section 3). The provider therefore sees what a
direct call from your network would show it, plus the tenant's credential and, only if you enable
it, a trace context that belongs to Pandokos. It does not see which tenant or principal called.
Caller metadata is stored in the ledger and is on no forwarding list.

## The recognizer

A second container that the operator runs says where names and addresses are in a text
([recognizer guide](../operations/recognizer.md)). It is reached through the egress guard with a transport of its
own: no proxy, no redirect, `http` only to loopback or to the networks of
`pseudonymization.recognizer.local_networks`, `https` only with a client certificate. Pandokos sends it the texts of the direct API of
pseudonymization and of protected model calls; those leave the process in clear towards it, and nowhere else: the recognizer keeps none of it and writes
none of it (its log holds the request ID, path, status, error code and times). Its telemetry client is switched off
and it needs no outbound connection.

## The external API of a connection

A brokered call copies the caller's request and removes from it what
[the connections guide](../operations/connections.md#headers-removed-from-the-request) lists: unlike a provider call, what is not on a
list is forwarded. Behind `upstream.proxy.url` a public destination is reached through the proxy, which sees the host
of the destination and not the content, since such a connection is always `https`. A private destination is reached
directly. Pandokos keeps, in the tenant's own table, who called through which connection, when and with which
method, and nothing of the path, the query or the bodies.

A connection whose token Pandokos obtains also reaches a token endpoint, and a revoked consent the revocation endpoint,
from the gateway role, through the egress guard, with no redirect followed ([connections
guide](../operations/connections.md#2c-a-persons-consent)). The consent returns to
`GET /-/oauth/callback` of the inference listener, an inbound request that carries the provider's code and state.

## The identity provider

The gateway fetches the documents of an issuer that an administrator registered: `https` only, through
the egress guard (the proxy of `upstream.proxy.url` for public hosts, forbidden addresses refused, no
redirect), and a host that resolves to a private address only if the operator listed it in
`tokens.private_hosts`. The requests carry nothing of the caller or of the token, so the provider
learns that a Pandokos instance verifies tokens of its issuer, and when. Nothing of an answer is
logged or returned to anyone. The administration API makes such requests only with sign-in through an identity provider (below) or, with `tokens.admin_listener`, for the issuers that administrators registered. Because the address is
supplied by a tenant administrator (or a platform administrator), the egress controls and the
operator's host list, not the registration, decide where the gateway may connect.

### Sign-in of people

With `auth.oidc.enabled` the administration role sends the browser of a person to the provider and
receives it back with a code. It then fetches the provider's metadata and key set and redeems the code at
its token endpoint, through the egress guard (no redirect, 10 seconds, 64 KiB; a private address only for a
host in `auth.oidc.private_hosts`). The redeem carries the client ID and secret, the code, the redirect URI
and the PKCE verifier. The provider learns that this instance signs people in and when, and sees the
person at its own login page. Pandokos receives an ID token, reads the subject, the display name, the e-mail
address and the groups from it, and drops the access, ID and refresh tokens at once: they are never stored,
logged or sent to the browser. Passwords of local accounts reach no other system.

## Limits

With `limits.store.kind: memory` (the default) limits add no outbound connection. The counters are in the memory of each instance, and the rules are read from the database, which the gateway already uses. Nothing of a request, a header or a credential is passed to the limiter: it sees tenant, service account and key identifiers, metric names and token counts ([limits guide](../operations/limits.md)).

With `limits.store.kind: valkey` each instance also connects to the counter store the operator configured (`limits.store.valkey.addresses`, or the Sentinels), over TLS verified by default and with a password from a file; no other address is ever connected. The counter store receives **identifiers and amounts only**: tenant, service account, key or mapping, provider and model identifiers, the metric, a currency code, period starts, the request ID of a reservation, counts, token counts, costs and times, and the instance's ID, its version, its clock and a digest per `installation` setting (never a value) in the member registry. It never receives a name, a model name, a prompt, a response, a header, a credential, key material or a metadata value ([replicas guide](../operations/replicas.md#2-the-counter-store)).

## The collector

Nothing is sent without an endpoint. The connection is made with the egress guard: certificates
verified, no proxy, no redirect. A collector receives, for traces and for metrics, what the
[telemetry guide](../operations/telemetry.md) and the [metrics reference](metrics.md) list and nothing
else; no setting turns content or a tenant identifier on.

## The scrape endpoint

`GET /metrics` sends nothing out: it answers a request on the administration listener that carries a
platform credential with `metrics:read`, with the same metrics as the collector receives. What the
scraper then does with them is its own; the [telemetry guide](../operations/telemetry.md#11-what-a-metric-may-say)
says what they may reveal.

## The database

The [usage guide](../operations/usage.md) lists the columns of a usage record. The only text a caller
controls in a row is `metadata`, which the caller is told to keep free of personal data. A
provider's usage object reaches the row only as non-negative integers under keys of a fixed
alphabet.

## Exports and the declarative document

An export is the answer to an authenticated request on the administration listener: the tenant's own
records (`usage:read`) or log (`audit:read`), or the platform's log (`platform_audit:read`), streamed to
that caller and to nobody else; Pandokos stores no copy and sends nothing to another system. What the
caller does with the file is outside the product: a usage export holds the tenant's caller metadata and
costs, an audit export holds the actors and details of the log, and neither is protected once saved. The
declarative document of `pandokos export` holds configuration only (names, limits, price lists, roles,
permissions) and no secret, key, credential, person or usage figure; `pandokos apply` sends it back
through the same API.

## Tenant export and deletion

`pandokos tenant-export` sends nothing to another system: it reads the administration API as the tenant
and writes files the caller names, among them, only with `--with vault`, the values of the vault in clear ([ADR 0069](../adr/0069-tenant-data-export.md)); what the caller does
with them is outside the product, and they are not protected once saved. A tenant deletion
([deletion guide](../operations/tenant-deletion.md)) moves nothing out of the database. It removes the
tenant's configuration and secrets, keeps its ledger and audit log with every identifier of a person or a
workload replaced by a pseudonym, and writes a completion record in the platform's log that holds counts
by table, key versions and the two heads of the tenant's log, and no usage figure. The log and the metrics
of the jobs hold no tenant, name or count of one tenant ([ADR 0067](../adr/0067-tenant-deletion-stages-closed-tenants-and-kept-records.md)).

## The move of an organization and client certificates

`pandokos organization-move` sends nothing to another system. It reads and writes the databases of two cells that the
operator names, as a transfer user, and writes a directory, the bundle, on the operator's host: the organization's rows and
those of its tenants, the wrapped keys and a manifest of digests. The bundle is the organization's data at rest and is handled
like a backup ([move guide](../operations/organization-move.md), [ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md));
the re-wrap reads both key-encryption keys on one host and writes nothing in clear. With a key of its own in the key service for
each organization, the key service is asked to open the organization's key at the source and, only when the operator asks, to
destroy it at release ([ADR 0097](../adr/0097-a-transit-key-per-organization.md)). Its output and the audit rows it writes name no
secret. A client certificate is read from the TLS connection of the inference listener, only to check the token that is bound
to it, and nothing of it (thumbprint, name, authority) is kept in a log line, a metric, a span, an audit row or the
ledger, which records only whether the token was bound ([certificate-bound tokens guide](../operations/certificate-bound-tokens.md)).

## The log

The log is the operator's and holds nothing of a tenant ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)); every message and field is in the [log reference](logs.md), and values with the shape of a secret are redacted ([ADR 0063](../adr/0063-the-log-redaction-and-the-log-reference.md)):
no tenant, principal, key, credential or registration identifier, no subject, no model, no size,
usage, cost or limit rule, and no usage record (a record that cannot be written at shutdown is
counted, not logged). It is not a copy of the ledger. An operator reaches one request by its
`request_id`, which the tenant holds. Platform principals are named in the `admin request` lines,
since their activity is the platform's; the issuer's host appears in the key-retrieval lines, with an
address literal shown as `(address)`.

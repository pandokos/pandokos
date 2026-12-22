---
id: SPRINT-15.2
title: The brokered call
epic: EPIC-15
release: v0.6
status: in-progress
design: frozen 2026-12-22
---

# Sprint 15.2 — The brokered call

- Epic: [15 — Credential broker](../epic.md)
- Implementation plan: [plan.md](plan.md)
- Scope: the epic file, section 15.2; the accepted
  [kernel and modules proposal](../../../proposals/kernel-and-modules-high-level-design.md) (§9.1, §11.3); the
  requirements BRK-03 to BRK-07 with GW-05, GW-06, GW-08, VLT-06, VLT-14, VLT-15, OBS-07, AZ-01, TEN-02, TEN-08 and
  ORG-10; [sprint 15.1](../15.1-connections/sprint.md), §5, §11 and §13. "§n of 15.1" refers to that document;
  "§n" alone refers to this one.
- Risk class: **high** (tenant credentials leave the process towards addresses chosen by tenants; a new entry on the
  data plane; a third transport of the egress guard; a new table written on every call)
- Decisions implemented: ADR 0020, 0037, 0038, 0055, 0062, 0063, 0081, 0088, 0098
- Decision records changed: **new ADR 0099** (the brokered call: the entry, what is removed and what is returned,
  the error contract, the record of a call); **amendments** of ADR 0020 (three codes, the shape of the broker's
  errors), 0038 (a transport bounded by networks, a seventh reason, the proxy and tenant-chosen names), 0055 (how it
  applies to a destination that is tenant data), 0062 (four instruments), 0063 (one line), 0081 (what the gateway role
  serves and writes), 0088 (the three questions of epic 14). Texts in plan.md, part E.

## 1. Outcome

After this sprint a program of a tenant calls an external API through a connection without holding its credential.

- **The call.** The program sends the request it would send to the external API to
  `/-/connections/<connection>/<the rest of the path>` on the data-plane listener, with its own Pandokos key or token
  in `Authorization: Bearer`. Pandokos authenticates it, checks the permission and the connection's access, writes the
  record of the call, opens the credential, injects it and sends the request to the connection's address only.
- **Transparent.** Method, path, query, body, status, body of the answer and headers pass as they are, in both
  directions, but for two closed lists of headers (§5.4). Bodies are streamed, never held whole.
- **Two origins, one header.** An answer made by Pandokos carries `X-Pandokos-Error: <code>` and a problem document;
  an answer of the external API never carries that header (§5.6).
- **The address.** The caller cannot leave the base address (§5.3). A connection that is not private reaches public
  addresses only; a private one reaches only the networks the operator listed; both are checked on the address
  dialled (§5.7). No redirect is followed.
- **Attribution.** Every call has a row in a table of the tenant, written before the credential is used: when,
  request, account and key, connection, method (§5.9). The operator's log, traces and metrics name no tenant, no
  account, no connection and no destination.
- **Off by default.** The entry exists when `credential-broker.call.enabled` is true (§5.1).

## 2. Scope

### In scope

1. The package `internal/modules/credentialbroker/call`: the handler, the request target, the header rules, the
   resolver of a connection with its cache, the recorder (§5.2 to §5.9).
2. The dispatch of `/-/` on the inference listener and the wiring in the composition root (§5.1).
3. `egress.Guard.Within`: the transport of private connections, bounded by networks (§5.7).
4. Migration `0030_connection_calls.sql` in the module's directory: the table `connection_call`, the notification
   triggers on the three tables of 15.1 (§5.8, §5.9).
5. The minimum of the lifecycle for the new table: the eraser and the move (§5.9).
6. Five configuration keys (§5.11), four metrics, one log line, two spans (§5.10).
7. ADR 0099, the amendments, the guide of the call and the references (plan part E).

### Not in scope

- Expiring credentials and their renewal (15.3).
- Reading the records of calls through the API, their kind in the tenant export, their retention; the oversight of an
  organization and of the platform; the end-to-end proofs against real services; the user documentation (15.4).
- Limits, counters and quotas per connection or per tenant; retries, fallback, load balancing, transformation of
  bodies; WebSocket and any protocol upgrade; cookies; a listener of its own.
- Any change to the pipeline of `llm-gateway`, to a released migration or to the release pipeline.

## 3. Requirements claimed

| ID | Meaning (from [the requirements](../../../../docs/requirements/README.md)) | Claimed here |
|---|---|---|
| BRK-03 | "A program calls through a connection with its own key or token and names the connection; the tenant derives from the credential (TEN-02). The call is refused unless its account holds the permission to use that connection. A connection of another tenant answers as one that does not exist (TEN-08). Service accounts of an organization or of the platform make no brokered call" | In full (§5.2, §5.5) |
| BRK-04 | "The credential is opened only after the call is authenticated and authorized, for the time of the call plus a bounded cache lifetime, and injected … Inbound credentials are removed. The credential never reaches the caller, including through errors and echoed headers" | In full, with the residual of §5.4 for bodies (§5.4, §5.8) |
| BRK-05 | "A brokered call goes only to the connection's address, through the egress guard: the caller cannot change host or base path, redirects are not followed, and private, loopback and link-local addresses are refused unless the connection is explicitly marked private, checked on the address actually dialled" | In full, with the residual of §5.7 behind a proxy (§5.3, §5.7) |
| BRK-06 | "What the external API answers is returned unchanged except for sensitive headers. Errors raised by Pandokos have a documented shape and a stable code. Timeouts are configurable and the caller's disconnect cancels the call" | In full (§5.4, §5.6, §5.7) |
| BRK-07 | "… every brokered call is attributable to request, tenant, caller and connection. Metrics of brokered calls carry no secret and no tenant identifier as a label (OBS-07). Canary tests search every output for the credential (VLT-14)" | The record, the metrics and the canaries (§5.9, §5.10); reading the records through the API is 15.4 |
| VLT-06, VLT-15, GW-05, GW-06, GW-08 | As the gateway, for the broker's credential | Through BRK-04, BRK-05, BRK-07 |
| AZ-01, TEN-02, TEN-08, ORG-10 | Authorized after authenticated, default deny; the tenant from the credential; no existence revealed; accounts of organizations and of the platform do not call | §5.2, §5.5 |

## 4. Repository layout

```text
internal/modules/credentialbroker/call/     NEW (module credential-broker)
  handler.go   target.go   headers.go       the steps of a call; the request target; the two lists, injection, echo
  resolve.go   record.go                    the connection of a call with its cache; the record of a call
  problem.go   observe.go                   the codes and the problem; the line, the spans, the observation
internal/modules/credentialbroker/
  migrations/sql/0030_connection_calls.sql  NEW
  queries/sql/calls.sql                     NEW: three statements
  module.go, lifecycle.go                   Tables() has four; the eraser and the move know the fourth
internal/kernel/egress/guard.go             Guard.Within; the reason network_not_allowed
internal/server/server.go                   Options.Broker; "/-/" goes to it
internal/config/broker.go                   five keys under credential-broker.call
internal/telemetry/broker.go                NEW: M84 to M87
cmd/pandokos/serve_broker.go                NEW: the wiring of the gateway role's part of the broker
test/probe/sql/0030_probe.sql               -> 0031_probe.sql
test/isolation/spec.go                      the fourth table
docs/adr/0099-…md, docs/operations/connections.md, the references, docs/architecture/ownership.yaml
```

## 5. Architecture

### 5.1 The entry

**Where.** Brokered calls are served by the listener the data plane already has (`listeners.inference`), by processes
with the gateway role, under a first path segment that no provider can have:

```text
/-/connections/<connection>[/<rest>][?<query>]
```

A provider name starts with a letter (`catalog.ValidateProviderName`), so `-` collides with nothing and needs no
reserved name and no migration. `/-/` is the place of everything on this listener that is not a provider; the
broker takes `connections` under it.

- **The shell dispatches.** `server.Options` gains `Broker http.Handler`. `Server.route` sends a request whose raw
  target (`r.RequestURI`) starts with `/-/` to it, and everything else to the gateway as today; with a nil `Broker`
  nothing changes (the gateway answers its `404 endpoint_not_supported`, as v0.5 does). The handlers of both count for
  the shutdown.
- **Wired by the composition root.** `cmd/pandokos/serve_broker.go` builds the resolver and the handler from the
  process's components, as `serve_gateway.go` does for the gateway; `Register` is not involved and the module contract
  does not change (§5.12).
- **One authenticator.** The broker uses the authenticator of the inference listener (`gatewayParts.auth`): the same
  kinds (tenant keys; tokens of trusted issuers when `tokens.enabled`), the same principal cache and invalidation, the
  same pin of a silo cell, the same handling of client certificates. Keys and tokens of an organization or of the
  platform are refused by it, as on inference.
- **Roles, replicas, chart, Compose.** No new port, Service, Ingress rule, TLS block, network policy or health check.
  A process without the gateway role serves nothing of the broker. Replicas share nothing but the database: the
  cache of each is invalidated by notification (§5.8).
- **The switch.** `credential-broker.call.enabled`, false by default. The administration of connections exists in
  every installation (D-22 of 15.1); the entry that sends requests to addresses chosen by tenants is something the
  operator turns on.
- **Shutdown.** As inference: readiness goes down, calls in flight continue for `shutdown.drain_timeout`, what is left
  is cancelled (outcome `shutdown_aborted`). Nothing is flushed: the record of a call is written before the call.

**Methods.** `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS` are forwarded as they are. Every other method
(`CONNECT`, `TRACE`, extension methods) is refused with `405`. `TRACE` is refused by design: it is the method that
echoes headers. A protocol upgrade is not offered: `Upgrade` is a hop-by-hop header and is not forwarded, and an
answer `101` of the external API is a failure (`502 upstream_unreachable`). Interim answers (`1xx`) are not forwarded.

### 5.2 The steps of a call

In this order; the first refusal answers. Nothing of the body is read before step 8.

| # | Step | Refusal |
|---|---|---|
| 1 | A request ID; `X-Pandokos-Request-Id` on the answer | |
| 2 | **Authenticate**: the value of `Authorization: Bearer …`, with the client certificates of the connection | `401 unauthenticated`; `503 unavailable` when it cannot be verified |
| 3 | **The request**: the method; the target (§5.3) | `405 invalid_request`; `400 invalid_request`; `404 not_found` for a path under `/-/` that is not `connections/<name>` |
| 4 | **Permission**: `authz.Decide(p, connection:use, Target{TenantID: p.TenantID})` | `403 tenant_suspended`; `403 forbidden` |
| 5 | **Room**: one of `credential-broker.call.max_concurrent` slots | `503 unavailable`, `Retry-After: 1` |
| 6 | **The connection** of the principal's tenant by name, its access, its status, its credential opened (§5.8) | `404 connection_not_found`; `409 connection_disabled`; `409 no_credential`; `503 unavailable` |
| 7 | **The record** of the call (§5.9) | `503 unavailable` |
| 8 | **Forward** through the transport of the connection's class, with the credential injected (§5.4, §5.7) | `413`, `403 destination_not_allowed`, `502`, `504` (§5.6) |
| 9 | **Answer**: the filtered headers, the status and the body, streamed | the connection is aborted when it fails after the status was sent |

Authentication comes first, so that a caller without a credential learns nothing, not even whether a method is
accepted. The permission comes before the connection, so that an account without `connection:use` cannot probe names.
The slot is taken before the first read of the database and released when the handler returns, by `defer`.

### 5.3 The request target

The handler works on the raw target (`r.RequestURI`), never on the decoded path.

1. **Form.** Origin form only. A target in absolute form, in authority form or `*`, and a request whose URL has a
   scheme, a host or opaque data, do not start with `/-/` and never reach the handler; the handler checks again and
   answers `400`.
2. **Split.** The target is `/-/connections/` + `name` + `rest` + optional `?query`. `name` is up to the next `/` or
   `?`, and must match the pattern of a connection name (`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`, literally: no
   percent-encoding); anything else is `404 connection_not_found` (an impossible name is a connection that does not
   exist). `rest` is empty or starts with `/`.
3. **The rest is kept byte for byte**, and is refused (`400 invalid_request`, the title says "path") when:
   - a byte is not one of `A-Z a-z 0-9 - . _ ~ ! $ & ' ( ) * + , ; = : @ [ ] / %` (RFC 3986 path characters; the
     caller encodes anything else), or a `%` is not followed by two hexadecimal digits;
   - a segment is empty, except the last (a trailing slash is kept; `//` is refused, not collapsed);
   - a segment is a dot segment under any reading: the segment is percent-decoded, split at `/` and `\`, each piece
     cut at its first `;`, `?` or `#`, and no piece may be `.` or `..`; the check is repeated on the decoded text while decoding
     changes it, three times at most, and a text that still changes is refused;
   - a decoded piece holds a byte below `0x20` or `0x7F`.
   So `group%2Fproject`, `items;v=2`, `a:b@c` and a trailing slash pass; `..`, `%2e%2e`, `.%2E`, `%252e%252e`,
   `..;x`, `..%3F`, `..%23`, `a%2F..%2Fb` and `a%5C..` are refused.
4. **The query** is everything after the first `?`, kept byte for byte (an empty query keeps its `?`). No scheme of
   presentation uses it.
5. **The join.** The outgoing URL has the scheme and the host of the base address, the raw path `base path + rest`
   (the base path has no encoding and no trailing slash, §5.4 of 15.1) and the query. `Host` of the outgoing request is
   the base's. The handler then checks that `URL.EscapedPath()` of what it built equals `base path + rest`, and
   answers `500 internal` otherwise: the request line is what was checked or nothing is sent.

What holds: the outgoing host is the connection's; the outgoing path starts with the base path followed by `/` or is
the base path; no dot segment exists under any number of percent-decodings. The caller's `Host`, its forwarding headers and
an absolute target never reach the outgoing request. **Residual:** an external API that treats another character as
a separator, or decodes in another way than percent escapes, could leave the base path inside its own host; the credential still
goes to that host only.

### 5.4 Headers, in both directions

**The caller's credential.** One place: `Authorization: Bearer <Pandokos key or token>`. Any other form is
`401`. `Authorization` belongs to the hop between the caller and Pandokos: it is consumed and never forwarded, and the
connection's scheme then writes the outgoing one.

**Removed from the request** (closed list; names compared without case; everything else is forwarded unchanged, in
values and in order). A `_` in a name is read as a `-` (servers of the CGI and WSGI kind merge the two), so
`X_Api_Key` or `X_Forwarded_For` are removed too:

| Group | Headers |
|---|---|
| Credentials of the caller | `Authorization`, `Cookie`, every name starting with `Proxy-`, and the connection's `header_name` (scheme `api_key_header`) |
| Hop-by-hop | `Connection` and every header it names, `Keep-Alive`, `TE`, `Trailer`, `Transfer-Encoding`, `Upgrade`, `Expect` (Pandokos answers an expectation itself); request trailers |
| Who the caller is on the network | `Forwarded`, `Via`, `X-Real-Ip`, every name starting with `X-Forwarded-`; Pandokos adds none |
| Reserved | every name starting with `X-Pandokos-` |
| Trace context | `Traceparent`, `Tracestate`, `Baggage` (with `telemetry.traces.propagate`, the context of the client span is written instead, as the gateway does) |
| Set by Pandokos | `Host` (the base address's), `Content-Length` (computed again from the same body) |

**Injected** (§5.3 of 15.1), after the removal, exactly one value: `api_key_header` → `<header_name>: <secret>`;
`bearer` → `Authorization: Bearer <secret>`; `basic` → `Authorization: Basic base64(<username>:<secret>)`.
`Accept-Encoding` is forwarded and the transport does not decompress: the bytes of the answer are the API's.
A request without `User-Agent` is sent without one.

"Inbound credentials" are the HTTP authentication headers, cookies and the header the connection injects. A header
of another name that the external API would read as a credential is an ordinary header and passes; it reaches the
connection's address only.

**Removed from the answer** (closed list; everything else is returned unchanged):

| Group | Headers |
|---|---|
| Hop-by-hop | `Connection` and every header it names, `Keep-Alive`, `TE`, `Trailer`, `Transfer-Encoding`, `Upgrade`, every name starting with `Proxy-`; every trailer |
| State and credentials the API gives its client | `Set-Cookie`, `Set-Cookie2`, `Authentication-Info` |
| About the connection to the API | `Alt-Svc` |
| Reserved | every name starting with `X-Pandokos-` |
| An echo of the credential | every header one of whose values contains the secret, or the value that was injected (the base64 text of `basic`), as it is or percent-encoded as a path or a query writes it; for a secret shorter than 8 bytes, a header whose value equals it |

Pandokos adds `X-Pandokos-Request-Id` and nothing else. `ETag`, `Retry-After`, `Location`, `Link`,
`WWW-Authenticate`, `Content-Encoding`, `Content-Length`, the API's own request ID and rate-limit headers are in
"everything else".

**Redirects.** An answer `3xx` is returned as any answer, `304` included, with `Location` as the API sent it.
Pandokos follows none and rewrites none. A location under the connection's base is called again through the
connection by the caller; the guide says that a client should not follow redirects on its own.

**What is promised about the credential, and what is not.** It is in no answer made by Pandokos, in no header of an
answer it returns, in no log line, span, metric, audit row or record. **Residual, stated in ADR 0099 and pinned by a
test:** the body of the API's answer is not read. An API that writes the credential it received into a body (an
echo or debug endpoint) gives it to the caller, and so does an API that answers with a credential of its own (a
token endpoint). The tenant administrator chooses the destination and can narrow it with the base path. A scan of
bodies was not chosen: it would hold only for bodies that are neither compressed nor escaped, and would have to cut
an answer already begun (O-7).

### 5.5 Who may call, and what a refusal reveals

- A call needs `connection:use` (through `connection-user` or a custom role, limited by the scopes of the key) **and**
  the connection's access: `use_all`, or the principal's account in `connection_service_account` (§5.6 of 15.1). A key
  and a token of the same account are the same principal ID.
- **One answer for a connection that does not exist and for one that does not admit the account**:
  `404 connection_not_found`, with the same body. Another tenant's connection is never seen at all: the read runs in
  the session of the principal's tenant. An admitted account does learn that a connection is disabled or has no
  credential. The operator's line says which case it was (`refusal: unknown | not_admitted`), without a name.
- Suspended tenants, tenants being deleted, the pinned cell, certificate-bound tokens, tokens of issuers: decided by
  the authenticator and by `authz.Decide`, with no code of the module. A support action gives no access: the
  data-plane authenticator accepts no platform principal.

### 5.6 Errors

An answer made by Pandokos has: the header `X-Pandokos-Error: <code>` (ADR 0020), `X-Pandokos-Request-Id`,
`Cache-Control: no-store`, and the body of the administration API's problem
(`application/problem+json`: `type` `urn:pandokos:problem:<code>`, `title`, `status`, `code`, `request_id`; no body
for `HEAD`). The title is a constant text per code; nothing of an error of the transport, of the URL or of the
external API is ever in it. **A caller tells the origins apart by the header:** present, the answer is Pandokos's;
absent, it is the external API's, whatever its status.

| Code | Status | When | New |
|---|---|---|---|
| `unauthenticated` | 401 | No bearer credential, or one that is not accepted; `WWW-Authenticate: Bearer` | |
| `invalid_request` | 400, 405 | The target or the path breaks a rule of §5.3; a method that is not forwarded (`Allow` lists the seven) | |
| `not_found` | 404 | A path under `/-/` that is not a connection | |
| `tenant_suspended` | 403 | The tenant is not active | |
| `forbidden` | 403 | The principal does not hold `connection:use` | |
| `connection_not_found` | 404 | No connection of that name in the tenant, or it does not admit the account | yes |
| `connection_disabled` | 409 | The connection is disabled | yes |
| `no_credential` | 409 | The connection has no credential | |
| `request_too_large` | 413 | The body is over `credential-broker.call.max_request_body_bytes` | |
| `destination_not_allowed` | 403 | The egress guard refused the address: private for a connection that is not, outside the listed networks, forbidden | yes |
| `upstream_unreachable` | 502 | No connection, a TLS failure, a broken answer, an answer `101` | |
| `upstream_timeout` | 504 | No answer headers within `credential-broker.call.timeout`, or `max_duration` passed before them | |
| `unavailable` | 503 | No slot (`Retry-After: 1`); the database or the key service is out of reach, the record cannot be written (`Retry-After: 5`) | |
| `internal` | 500 | Unexpected failure | |

15.3 adds the code of a connection whose renewal failed; a client treats an unknown code by its status.
Once the status of the API's answer was sent, a failure (the API stalls or breaks, `max_duration` passes, the caller
leaves) aborts the connection to the caller: an incomplete transfer, never a second status.

### 5.7 The egress

- **One transport per class.** A connection with `private: false` uses `Guard.Transport(false)`: `https`, public
  addresses, the operator's proxy when `upstream.proxy.url` is set. A connection with `private: true` uses a third
  transport, `Guard.Within(credential-broker.private_networks)`: its own connection pool, no proxy, `http` allowed,
  and every dialled address must be inside one of the networks. A forbidden address is refused by both. The key is
  deprecated (O-1 of 15.1): it is read, and nothing else is built on it.

  ```go
  // Within returns a transport of the private class that connects only to addresses inside one of networks: its own
  // connection pool, no proxy. An empty list reaches nothing. An address outside is refused as network_not_allowed.
  func (g *Guard) Within(networks []netip.Prefix) http.RoundTripper
  ```

  The check is in the dialer's control hook, on the literal address after resolution, and before dialling for an
  address literal, as for the two existing transports; `BlockReasons` gains `network_not_allowed` (the seventh value
  of `pandokos.egress.reason`, M16). `CloseIdleConnections` closes it. The kernel learns no name of a module.
- **Trust.** The system roots and `upstream.tls.ca_file`; TLS 1.2 or later; no switch turns verification off; no
  authority per connection.
- **Pools are shared between tenants** that call the same host: the credential is a header of each request, HTTP/1.1
  and HTTP/2 carry no identity from one request to the next, and the schemes that authenticate a connection (NTLM,
  Negotiate) cannot be started through the broker, because the caller's `Authorization` is removed and the list of
  schemes is closed. **Residual:** an API that, against HTTP, keeps the identity of the first request for the whole
  connection would serve one tenant as another; a transport per tenant is the remedy if such an API appears.
- **Behind the operator's proxy** the connection Pandokos checks is the one to the proxy, and the proxy resolves the
  name (ADR 0038, decision 6). For provider endpoints the names are the platform's; here they are tenants'. A
  connection that is not private and whose name resolves to an internal address is stopped by the dial check without
  a proxy, and **only by the proxy's own rules with one**. The guide states it as a requirement on the proxy (O-9).
- **Timeouts.** `upstream.connect_timeout` for the connection and the TLS handshake (the guard's, shared);
  `credential-broker.call.timeout` from the forward to the answer headers; `credential-broker.call.max_duration` for
  the whole call, streaming included. There is no idle timeout between two pieces of a body: the whole is bounded.
- **Bodies.** The request body is streamed through `http.MaxBytesReader`
  (`credential-broker.call.max_request_body_bytes`); a declared length over the limit is refused before anything is
  dialled. The answer is streamed and flushed as it arrives; it has no size limit, because a limit could only cut an
  answer the caller already began to receive; the time bounds it.
- **No retry.** Pandokos sends a request once. The body has no `GetBody`, so the transport cannot send it twice. What
  the HTTP library does on its own stays: a request without a body is sent again on a new connection when a kept-alive
  connection turned out closed before any byte of answer.
- **The caller leaves:** the context of the request ends, the outgoing request is cancelled, the slot is released.
- **Protection of the process.** At most `max_concurrent` calls are in flight; one more is refused at once, never
  queued. The pool of the database is held only for the reads and the insert of steps 6 and 7, never while the
  external API is awaited. So a slow API costs at most `max_concurrent` goroutines and connections, each for at most
  `max_duration`. The cap protects the process and the gateway's traffic; it is not a limit between tenants (limits
  per connection are after 1.0).

### 5.8 The connection of a call and the cache

```go
// Resolver returns the connection a call is made through: read in the session of the principal's tenant with the
// gateway role, its credential opened by an unsealer of the module's key domain, kept in a bounded cache.
type Resolver struct{ … }
func NewResolver(o ResolverOptions) (*Resolver, error) // DB (gateway pool), Keyring, Logger, Now, CredentialTTL, DataKeyTTL
func (r *Resolver) Resolve(ctx context.Context, p authz.Principal, requestID, name string) (Resolved, error)
func (r *Resolver) Invalidate(payload string)
func (r *Resolver) Flush()

type Resolved struct {
	ID, Name string
	Base     *url.URL
	Private  bool
	Scheme   connection.Scheme // type, header name, username
	Secret   secret.Secret
}
// ErrNotFound (unknown, or the account is not admitted; Admitted tells the log which), ErrDisabled, ErrNoCredential;
// anything else wraps vault.ErrUnavailable.
```

- **One read**: the connection with its credential row (`sealed` included: the gateway role may read it, §5.2 of 15.1)
  and, when `use_all` is false, its accounts. The order of the checks on what was read: access, then `enabled`, then
  the credential.
- **The cache** holds, per tenant and connection name, a ready connection with its opened secret and its access, for
  `cache.credential_ttl` (1 s to 60 s, 30 s by default: the key the gateway already uses; its description now names
  both). At most 10 000 entries; a full map is emptied, as the gateway's. A connection that is not ready, and a name
  that does not exist, are not cached. Access is checked on every call, on the cached list. A read that raced an
  invalidation is not cached (the epoch of the gateway's opener).
- **Invalidation across replicas.** Migration 0030 puts the existing trigger function `pandokos.notify_vault()` on
  the three tables of 15.1 (row triggers after insert, update and delete): every change of a connection, of its
  credential or of its access sends `vault:<tenant>` on `pandokos_cache`, the payload that already means "vault data
  of this tenant changed". The resolver drops the tenant on `vault:<tenant>` and `tenant:<tenant>`, ignores the
  payloads the gateway's opener ignores, and flushes on an unknown one and on every reconnection of the listener. No
  new payload: a new one would flush every cache of every process, v0.5 processes included, at each change of a
  connection. The cost of the shared payload: a change of a connection also drops that tenant's opened provider
  credentials in the gateway, which are read again at the next call.
- **How fast a revocation takes effect.** At the commit, in every process whose listener is connected (milliseconds).
  When notifications are not delivered: at the reconnection (a flush), and in any case within
  `cache.credential_ttl`. A call already forwarded ends with the credential it was given, within `max_duration`.
- The module's one opening of a credential is here, and its one `Reveal` beside `connection.CheckSecret` is the
  function that injects (T-R156 as amended).

### 5.9 The record of a call

BRK-07 asks that every call be attributable to request, tenant, caller and connection. ADR 0055 keeps all four out of
the operator's log, traces and metrics. An audit row per call would serialize a tenant's calls on the lock of its
chain and turn the audit log into a traffic log, and the gateway role cannot insert there. The gateway's usage record
is the gateway's. So the broker has the smallest thing that is the tenant's and lasts: **one row per call in a table
of its own, written before the credential is used.**

```sql
CREATE TABLE pandokos.connection_call (
    tenant_id       uuid        NOT NULL,
    id              uuid        NOT NULL DEFAULT pandokos.uuid_v7(),
    started_at      timestamptz NOT NULL DEFAULT now(),
    request_id      text        NOT NULL,   -- 32 hexadecimal digits: X-Pandokos-Request-Id
    connection_id   uuid        NOT NULL,   -- no foreign key: the row outlives the connection
    connection_name text        NOT NULL,
    actor_id        text        NOT NULL,   -- audit.ActorOf(principal): the service account
    actor_name      text        NOT NULL,
    key_id          text        NOT NULL,   -- the key, or the subject mapping of a token
    method          text        NOT NULL
);  -- primary key (tenant_id, id); foreign key to tenant; index (tenant_id, request_id); full text in plan C2
```

- **Written in step 7**, one insert in a transaction of the tenant, with a deadline of 5 seconds. When it fails the
  call is refused (`503`) and nothing is sent: no credential is used for a call that has no row.
- **What it does not hold:** the path and the query (they can carry personal data, and Pandokos stores no content),
  and the outcome. The row says that the account began a call through the connection; how it ended is in the caller's
  own answer and, by `request_id`, in the operator's line (ADR 0055, decision 9). A refused call (steps 2 to 6) has no
  row: no credential was used.
- **Grants.** `pandokos_gateway`: insert of the columns it gives, nothing else. `pandokos_admin`: select.
  `pandokos_worker`: select and delete (the eraser). Nobody updates. Forced row-level security with `tenant_isolation`
  and `tenant_open`, as the tables of 15.1.
- **Lifecycle, now** (a tenant-scoped table without them breaks an invariant, as in 15.1): the eraser deletes the
  rows in batches and reports what is left; the move carries the table as a record, order 68. The rows of a deleted
  tenant are deleted, not kept.
- **Later (15.4):** an operation that lists the rows, their kind in the tenant export, their retention.

### 5.10 Log, traces, metrics

Nothing here names a tenant, an account, a key, a connection, a host, a path or a query (ADR 0055); the connection's
name and its address are the tenant's data.

- **One line per call**, `brokered call`, at info: `request_id`, `trace_id`, `method`, `status`, `outcome`,
  `error_code`, `refusal`, `duration_ms`, `upstream_status`, `ttfb_ms`, `upstream_error` (`connect`, `timeout`,
  `protocol`, `egress`), `egress_reason`, `echo_removed`. `outcome` is the gateway's list: `ok` (an answer of the API
  was delivered whole, whatever its status), `pandokos_error`, `client_cancelled`, `client_error`, `timeout`,
  `upstream_aborted`, `shutdown_aborted`. A failed authentication is the kernel's line `authentication failed` with
  `listener: inference`, and is audited as on inference. `egress blocked` (warning) has the request ID, the reason and
  the refused address, as the gateway's.
- **Two spans**, as the gateway: a server span named `<method> /-/connections/{connection}` with
  `http.request.method`, `url.path` (the constant `/-/connections`) and `url.scheme`, child of the caller's trace
  context; a client span named `<method>` with `http.request.method` only. The convention's `server.address` and
  `url.full` of a client span are the tenant's data and are not set (amendment of ADR 0055). Status `Error` for
  `pandokos_error`, `timeout` and `upstream_aborted`.
- **Metrics** (closed catalogue, ADR 0062; the port has no field that could hold an identifier):

| ID | Instrument | Type, unit | Attributes (closed values) |
|---|---|---|---|
| M84 | `pandokos.broker.call.duration` | histogram, `s` | `http.request.method` (the seven, `_OTHER`), `pandokos.broker.outcome` (the seven outcomes), `pandokos.broker.status_class` (`2xx`, `3xx`, `4xx`, `5xx`, `none`) |
| M85 | `pandokos.broker.errors` | counter, `{call}` | `pandokos.error.code` (the fourteen codes of §5.6) |
| M86 | `pandokos.broker.calls.active` | up-down counter, `{call}` | none |
| M87 | `pandokos.broker.echo_removed` | counter, `{header}` | none |

  At most 280 attribute sets for M84. Egress refusals are in M16 already.

### 5.11 Configuration

| Key | Variable | Type | Default | Bounds |
|---|---|---|---|---|
| `credential-broker.call.enabled` | `PANDOKOS_CREDENTIAL_BROKER_CALL_ENABLED` | boolean | `false` | |
| `credential-broker.call.timeout` | `…_CALL_TIMEOUT` | duration | `60s` | 1 s to 10 m |
| `credential-broker.call.max_duration` | `…_CALL_MAX_DURATION` | duration | `5m` | 1 s to 1 h; not below `timeout` |
| `credential-broker.call.max_request_body_bytes` | `…_CALL_MAX_REQUEST_BODY_BYTES` | integer | `10485760` | 1 to 1073741824 |
| `credential-broker.call.max_concurrent` | `…_CALL_MAX_CONCURRENT` | integer | `128` | 1 to 10000 |

All of scope installation, read by `serve`. Used as they are: `listeners.inference.*`, `cache.credential_ttl`,
`cache.data_key_ttl`, `cache.principal_ttl`, `upstream.connect_timeout`, `upstream.tls.ca_file`,
`upstream.proxy.url`, `telemetry.traces.propagate`, `shutdown.*`, `credential-broker.private_networks`.

### 5.12 The three questions epic 14 left

| Question | Answer | Why |
|---|---|---|
| Does the kernel offer a cache of opened values? | **No.** | The kernel already caches what is expensive and shared, the data key (`vault.Unsealer`). What a module caches beside the opened value is its own (the gateway: the default and the pin of a provider; the broker: the connection and its access), and the shared part would be a map with a lifetime |
| Does the wiring of a data-plane entry and of jobs move behind `Register`? | **No, not now.** | `Register` runs before the gateway role's components exist (`serve.go`), and a data-plane handler needs five of them: the authenticator, the notification listener, the tracer, the metrics, the guard's transports. Passing them through `Kernel` means late binding of each, and a change of the start sequence that the gateway's pipeline shares. The composition root wires the broker as it wires the gateway (ADR 0088, decision 8). Jobs already go through `Registrar.Job`; the broker has none in this sprint |
| Do two unsealers of one tenant share one unwrap? | **No.** | Each domain's unsealer unwraps the tenant's data key once per `cache.data_key_ttl` and process. Sharing would keep the raw data key in a second place to save one call to the key service per tenant every five minutes, for tenants that use both modules |

## 6. Isolation, permissions, security

- The fourth table is in the isolation harness with its fixtures and grants; the schema lint has no finding.
- The connection is read in the session of the tenant that the credential gave (TEN-02): a name supplied by the
  caller selects among that tenant's rows only.
- The credential exists in clear in the resolver's cache and in the outgoing header, as a `secret.Secret` until the
  one function that injects it.
- The threat list the tests follow: leaving the base (§5.3); smuggling a credential or an identity in (§5.4); taking
  the credential out by a header (§5.4); reaching the operator's network (§5.7); starving the process (§5.7); probing
  names (§5.5); using a revoked credential (§5.8); an unrecorded use (§5.9).
- Canaries on every output (T-1743); the fuzz target of the request target runs in the continuous fuzzing.

## 7. Test infrastructure and CI

- The fake external API is an `httptest` server on loopback that records what it received and answers by script
  (status, headers, body, delays, a body that echoes); private connections with `127.0.0.0/8` listed reach it through
  `Guard.Within`. The handler's tests take a fake resolver and a fake recorder and need no database; the resolver,
  the recorder and the wiring have database tests.
- `test/instance` gains the broker: the switch, a connection and its credential, calls through the real listener.
- No new CI job, container or dependency. `make test-upgrade` runs v0.5.0 on schema 30.

## 8. Decisions

| # | Decision |
|---|---|
| D-1 | Brokered calls are served on the inference listener, by the gateway role, under `/-/connections/<connection>/…`; no listener of its own |
| D-2 | `/-/` is dispatched by the shell (`server.Options.Broker`); the handler is wired by the composition root; the module contract does not change |
| D-3 | `credential-broker.call.enabled`, false by default; without it the path is the gateway's `404`, as in v0.5 |
| D-4 | Seven methods are forwarded; `CONNECT`, `TRACE`, others: `405`; no upgrade; `1xx` not forwarded |
| D-5 | The caller's credential is `Authorization: Bearer` and nowhere else; the authenticator is the inference listener's |
| D-6 | The order of the steps is §5.2: authenticate, the request, permission, room, connection, record, forward |
| D-7 | The request target is handled raw and kept byte for byte; the refusals of §5.3; the join is verified before sending |
| D-8 | Request headers: forwarded except the closed list of §5.4; then the injection of the scheme |
| D-9 | Answer headers: returned except the closed list of §5.4, which has `Set-Cookie` and every header that echoes the credential |
| D-10 | The body of an answer is not scanned for the credential; the residual is stated and pinned by a test |
| D-11 | `3xx` is returned unchanged with its `Location`; nothing is followed or rewritten |
| D-12 | A connection that does not exist and one that does not admit the account answer the same `404 connection_not_found` |
| D-13 | Errors of Pandokos: `X-Pandokos-Error`, the problem document, the codes of §5.6; three new codes |
| D-14 | Private connections use `Guard.Within(private_networks)`; `network_not_allowed` is the seventh reason; nothing more is built on the deprecated key |
| D-15 | Connection pools are shared between tenants of one host |
| D-16 | Behind the operator's proxy, the proxy must refuse internal destinations; Pandokos adds no check of its own |
| D-17 | Timeouts: `upstream.connect_timeout`, `call.timeout` to the headers, `call.max_duration` for the whole; no idle timeout |
| D-18 | The request body is streamed under a size limit; the answer is streamed with no size limit; no retry |
| D-19 | At most `call.max_concurrent` calls in flight; one more is `503` at once |
| D-20 | The resolver caches ready connections with their opened secret for `cache.credential_ttl`, 10 000 entries |
| D-21 | Changes of the three tables notify `vault:<tenant>` through the existing trigger function; no new payload |
| D-22 | Every forwarded call has a row of `connection_call`, inserted before the credential is used; a failed insert refuses the call |
| D-23 | The row holds no path, no query and no outcome; refused calls have no row |
| D-24 | The eraser and the move know `connection_call` now; its rows are deleted with the tenant; reading, export and retention are 15.4 |
| D-25 | Log, spans and metrics name no tenant, account, connection, host or path; the client span has the method only |
| D-26 | Four instruments, M84 to M87; one line `brokered call` |
| D-27 | Migration 0030 in the module's directory, `compatible-from 27`; the probe's becomes 0031 |
| D-28 | No kernel cache of opened values; no data-plane wiring behind `Register`; no shared unwrap (§5.12) |

## 9. Tests

IDs continue after T-1700 and T-R160. "unit" needs nothing; "pipe" = the handler against the fake external API with a
real guard, no database; "db" = PostgreSQL; "inst" = a whole instance.

### New tests

| ID | Kind | What it proves |
|---|---|---|
| T-1701 | unit | The target: the table of §5.3 points 1 and 2 (the literal prefix, the name, `rest` and query split; absolute form, `*`, an encoded prefix or name) |
| T-1702 | unit | Path safety: every refusal of §5.3 point 3 in each spelling (`..`, `%2e%2e`, `.%2E`, `%252e%252e`, `..;x`, `a%2F..%2Fb`, `a%5C..`, `//`, a bad escape, an encoded control byte, a byte outside the set); the accepted forms are kept byte for byte |
| T-1703 | unit | The join: bases with and without a path against each kind of rest; scheme, host and `Host` are the base's; the escaped path is `base path + rest`; the query is kept raw (empty, repeated keys, `+`, encodings) |
| T-1704 | unit | `FuzzTarget`: for an accepted target the outgoing path has the base path as a prefix, has no dot segment after one, two and three decodings, and the host is the base's; seeds run as tests |
| T-1705 | unit | Request headers: every name and prefix of the list is removed in any case, with the headers `Connection` names; everything else passes with values and order; no forwarding header is added; no `User-Agent` is invented |
| T-1706 | unit | Injection for each scheme: one value, the caller's header of the same name gone, UTF-8 user and password in `basic` |
| T-1707 | unit | Answer headers: the list is removed; `ETag`, `Retry-After`, `Location`, `Link`, `WWW-Authenticate`, `Content-Encoding`, repeated headers pass unchanged; trailers are dropped; `X-Pandokos-Request-Id` is there once |
| T-1708 | unit | The echo: a header holding the secret, the injected value or the base64 text is removed and counted; the rule for a short secret; other headers stay |
| T-1709 | pipe | Transparency, for each method: status, headers and body bytes of the API reach the caller for 200, 201 with `Location`, 204, 304 after `If-None-Match`, 412 after `If-Match`, 429 with `Retry-After`, 404 and 500 with the API's bodies, a body with pagination links, a compressed body (bytes equal), `HEAD` |
| T-1710 | pipe | Origin: no answer of the API has `X-Pandokos-Error`, even when the API sends one; every answer of Pandokos has it, with the problem's members, the same request ID in header and body, `no-store`; `HEAD` has no body |
| T-1711 | pipe | Authentication: no header, `Basic`, a malformed value, an unknown key, a key in `X-Api-Key` only: `401` with `WWW-Authenticate: Bearer` and equal bodies; unavailable is `503` with `Retry-After`; nothing is forwarded; the failure reaches the failure recorder with its reason |
| T-1712 | pipe | The order of §5.2: requests wrong in two ways get the earlier refusal, for each adjacent pair of steps |
| T-1713 | pipe | Permission: no `connection:use`, a key whose scopes leave it out, a suspended tenant: `403` with the right code; the resolver is not asked |
| T-1714 | pipe | The connection: unknown and not admitting answer byte-equal bodies but for the request ID; disabled `409 connection_disabled`; no credential `409 no_credential`; resolver unavailable `503`; the line's `refusal` tells the first two apart |
| T-1715 | pipe | Methods: the seven arrive as sent; `CONNECT`, `TRACE` and `PROPFIND` are `405` with `Allow`; `Upgrade` is not forwarded; an answer `101` is `502`; a `103` is not forwarded |
| T-1716 | pipe | Inbound credentials: the Pandokos key, `Cookie`, `Proxy-Authorization` and the caller's copy of the connection's header never reach the API, for each scheme |
| T-1717 | pipe | Host: the caller's `Host` and forwarding headers do not reach the API; the API sees the base's host and the exact request line |
| T-1718 | pipe | Redirects: 301, 302, 303, 307, 308 are returned with their `Location` untouched; the API received one request and the redirect's target none |
| T-1719 | pipe | Request body: streamed (the API reads the first piece before the caller sent the last); a declared length over the limit is `413` with nothing dialled; a chunked body over the limit aborts the outgoing request and answers `413`; the limit itself passes |
| T-1720 | pipe | Answer body: the caller reads the first piece of a stream while the API holds the rest; a 64 MiB answer passes with bounded memory |
| T-1721 | pipe | Failures: a silent API is `504` after `timeout`; an API that stalls after its headers is cut at `max_duration` with outcome `timeout`; a refused connection and an untrusted certificate are `502`; no text of the transport's error is in an answer |
| T-1722 | pipe | The caller leaves before and during the answer: the API sees its request cancelled within a second; outcome `client_cancelled`; the slot is free |
| T-1723 | pipe | The cap: with N calls held by the API the next is `503` with `Retry-After: 1` at once and is not queued; after a release it passes; the count is zero after every way out (refusal, failure, panic, cancellation) |
| T-1724 | pipe | No retry: an API that closes the connection after reading a `POST` received one request; the caller gets `502` |
| T-1725 | pipe | Classes: a connection that is not private and resolves to loopback is `403 destination_not_allowed` with nothing dialled; a private one inside a listed network passes; outside the list, and with an empty list, `403`; `egress blocked` is logged with the reason |
| T-1726 | pipe | The proxy: with one configured, a public connection leaves through `CONNECT` and a private one never does |
| T-1727 | pipe | The record: it is written, with the request ID, the connection, the actor, the key and the method, before the API receives anything; when the recorder fails the call is `503` and the API receives nothing; refused calls write none |
| T-1728 | pipe | A panic in the pipeline is `500 internal`, logged with its type and no value; an abort after the status aborts the connection |
| T-1729 | unit | `Guard.Within`: inside passes; a private address outside, a public address and a forbidden one are refused with their reasons, for names and literals, IPv4-mapped included; an empty list reaches nothing; its pool is not the private transport's; no proxy; `http` allowed; closed by `CloseIdleConnections`; `BlockReasons` and `Stats` have seven |
| T-1730 | db | `Resolve` with the gateway role: a ready connection gives its members and the secret that was written, for each scheme; another tenant's name is `ErrNotFound`; access by `use_all`, by the list, and refused |
| T-1731 | db | The cache: within the lifetime a second call reads nothing; after it, it reads again; a full map is emptied; a connection that is not ready and an unknown name are not cached; access is checked on a cached entry; a read that raced an invalidation is not cached |
| T-1732 | db | Invalidation between two instances: after a revocation, a replacement, a disable, the removal of the account from the access, a change of the base address and a deletion made through one, the other refuses or uses the new value within two seconds, with a lifetime of sixty; the table of payloads (dropped, ignored, unknown); a reconnection flushes |
| T-1733 | db | Migration 0030: the three triggers exist and each kind of change sends `vault:<tenant>` once per transaction; `compatible-from 27`; L-24 and the schema lint have no finding; the gateway's opener treats the payload as known |
| T-1734 | db | `connection_call`: isolation for each role (the harness); the gateway inserts and can neither read, update nor delete; the admin role reads only; the worker reads and deletes; the constraints; an insert for a closed tenant is refused |
| T-1735 | db | The recorder: one row with the actor of `audit.ActorOf`, in the tenant's session; its deadline; a failure is returned |
| T-1736 | db | Lifecycle: the eraser removes a tenant's records in batches and reports what is left; T-1593 holds with four tables; the move carries `connection_call` unchanged, order 68 |
| T-1737 | db | The key service away: `Resolve` is unavailable, the call is `503` with `Retry-After: 5`, the line has the cause and the request ID and no tenant; two unsealers of one tenant unwrap once each per lifetime, and concurrent first calls of one share a load |
| T-1738 | inst | End to end on the composition: a connection made through the administration API, its credential written, an account with `connection-user` admitted; a call with a key and one with a token of an issuer arrive with the credential injected; an organization key and a platform key are `401`; another tenant's key with the same connection name is `404`; a bound token passes with its certificate and not without |
| T-1739 | inst | The switch: off, `/-/connections/x` answers what v0.5 answers (the gateway's `404`), and no part of the broker is built; on, a process without the gateway role serves nothing of it |
| T-1740 | unit | The dispatch: `/-/…` goes to the broker; every other target goes to the gateway, `/%2D/…` and an absolute target included; the health paths are as before; a brokered handler counts for the shutdown and a forced close gives `shutdown_aborted` |
| T-1741 | inst | A pinned cell refuses a key of another tenant on a brokered path as on inference |
| T-1742 | unit | Configuration: the five keys, their variables, defaults, bounds and scope; `max_duration` below `timeout` is refused naming both; the description of `cache.credential_ttl` names both modules |
| T-1743 | inst | **Canary.** For each scheme, a canary credential and a canary Pandokos key through successes and every failure of §5.6, an API that echoes the credential in a header, an API that answers `401`, a panic: the credential is in no header returned, no body made by Pandokos, no log line, span (name, attribute, event, status), metric text, row of any table but `sealed` (`apitest.Snapshot`), audit row; the Pandokos key is in nothing the API received and in none of those outputs. An API that echoes the credential in a **body** returns it: the test asserts the residual as stated |
| T-1744 | pipe | No tenant data in operational telemetry: with distinctive tenant, account, key, connection, host, path and query, none is in the log, the spans or the metrics; the keys of `brokered call` are the list of §5.10 |
| T-1745 | pipe | Spans: a server span and a client span, parent and child, with the attributes of §5.10 only; the caller's trace context is the server span's parent and is never sent; with `propagate`, the API receives the client span's context |
| T-1746 | unit | Metrics: the names, units and attributes of M84 to M87; every value from the closed lists (an unknown method is `_OTHER`); a failure of the port does not reach the caller |
| T-1747 | pipe | Load and leaks: two thousand calls, sixty-four at a time, of every outcome: the goroutines return to the baseline, no call is in flight, idle connections are bounded; clean under the race detector |
| T-1748 | inst | Starvation: with every slot held by a stalled API, inference requests on the same listener are answered and no connection of the database pool is held |
| T-1749 | upgrade | The previous release on schema 30: its gateway and its administration work, and it handles the notifications of a connection's change |

| ID | Kind | What it proves |
|---|---|---|
| T-R161 | repo | Under the module, `Reveal` is called by `connection.CheckSecret` and by the injecting function of `call` only; `call` is the only package that names `vault.NewUnsealer` |
| T-R162 | repo | The two lists of headers and the codes in the code are those of ADR 0099 and of the guide, name for name |
| T-R163 | repo | The module's statements name its four tables only; the ownership map has the package `call` and the table; no file under `internal/kernel` names the module; `internal/server` knows the broker as an `http.Handler` |
| T-R164 | repo | The record: ADR 0099 exists, is in the index and names BRK-03 to BRK-07 and D-10, D-12, D-16, D-22; the amended ADRs name it; the metrics reference has M84 to M87 and seven reasons; the log reference has `brokered call` with its keys; the configuration reference has the five keys; the guide has the call; the epic file says where calls are served and what 15.4 gained |

### Changed tests of earlier sprints

| Test | Change |
|---|---|
| T-R156 | `Reveal` has two callers (T-R161 is this test, extended) |
| T-1654, T-R152, T-R153 | The module declares four tables and two query files |
| T-1655, T-R154, the tests of merged migrations | The list ends at 30, the probe at 31 |
| T-1656, T-1657 | The spec has the fourth table, its grants and fixtures |
| T-1684, T-1685 | The eraser and the move have the fourth table |
| The tests that list the reasons of the guard, the instruments, the log lines, the configuration keys, the problem codes | Extended by the new entries, never loosened |
| The tests of `server.Options` | A nil `Broker` is the behaviour of v0.5 |

### Requirement coverage

| Requirement | Tests |
|---|---|
| BRK-03, AZ-01, TEN-02, TEN-08, ORG-10 | T-1711 to T-1714, T-1730, T-1738, T-1741 |
| BRK-04, GW-08, VLT-06 | T-1705 to T-1708, T-1716, T-1730 to T-1732, T-1743 |
| BRK-05, GW-05, GW-06 | T-1701 to T-1704, T-1717, T-1718, T-1725, T-1726, T-1729 |
| BRK-06 | T-1709, T-1710, T-1719 to T-1722, T-1742 |
| BRK-07, VLT-15, OBS-07, VLT-14 | T-1727, T-1734, T-1735, T-1743 to T-1746 |
| The process (not a requirement of the broker) | T-1723, T-1747, T-1748 |

## 10. Definition of done for this sprint

- Every test of §9 passes; `make check generate-check secrets` pass; `make test-upgrade` passes from v0.5.0; the
  CI-only suites are green on the pull request.
- The fourth table is in the isolation harness; the canary T-1743 and the fuzz seeds pass.
- `llm-gateway` has no changed non-test file; `internal/server` changed in the dispatch only; no released migration
  changed.
- ADR 0099 and the amendments are merged with status `proposed`; the guide, the references and the ownership map are
  current; the epic file is corrected (§12).
- §13 "As built" is written at closing.

## 11. Consequences for later sprints

- **15.3 (renewing credentials).** The resolver is where a credential that expires is obtained: `Resolved.Secret`
  becomes the current access token, and the module's table of renewal state is read there. Request bodies are streamed
  and nothing is retried: a renewal "on the provider's refusal" cannot replay a request that had a body, so it renews
  for the calls that follow unless 15.3 decides to hold small bodies. New statuses get their code in the table of
  §5.6. The token and authorization addresses use the same two transports. The return of the consent comes from a
  browser without a Pandokos credential: it is not a brokered call and does not belong under
  `/-/connections/<name>/`; 15.3 chooses its listener. Tokens renewed by one replica reach the others by the
  notification of §5.8 if the table that holds them gets the same trigger.
- **15.4 (lifecycle and proof).** Gains from this sprint: the operation that lists `connection_call` (a permission
  from rank 1170, so the oversight starts at 1180), its kind in the tenant export, its retention (a function run by
  the worker, as the kernel's), the proofs against real services, and the guide for integrators.
- **Epic 16.** A direct API of a module on the data plane takes a word under `/-/`, wired as the broker's.
- **Epic 10.** The threat model of the entry; the proxy and tenant-chosen names (D-16); the residuals of §5.3, §5.4
  and §5.7. Issue 189 gains one item: the authentication line and the audit of a failure say `listener: inference`
  for a brokered call.

## 12. Risks and open points

### What was verified while designing

- A provider name starts with a letter (`catalog/names.go`), and the gateway answers `404` to any other first segment
  today (`gateway/handler.go`, `route`).
- `Register` runs before `setupGateway` (`cmd/pandokos/serve.go`); the authenticator, the notification listener, the
  tracer and the metrics do not exist yet at that point.
- Every cache flushes on a payload it does not know (`credentials/opener.go`, `catalog/cache.go`); `vault:<tenant>` is
  known to all of them in v0.5.
- The gateway role has no insert on `audit_event`; an audit row is sealed under a lock of the chain's head (ADR 0065).
- The guard's transports set no response-header timeout and do not decompress (`egress/guard.go`); the handler has its
  own timer. Through a proxy the dial check sees the proxy only (ADR 0038, decision 6).
- A principal of a token has the service account's ID (`authn/tokens.go`), so the access list holds for tokens.
- `url.URL.EscapedPath` returns the raw path only when every byte is one Go accepts in a path: the set of §5.3 is that
  set, which is why other bytes are refused rather than passed.

### In the epic file and in 15.1

- The epic speaks of "the call listener"; there is none of its own (D-1). Part E corrects the wording.
- 15.1, §5.2, gave the gateway role its grants "so that 15.2 needs no migration". It needs one: the notification
  triggers and the record of calls.
- 15.1, §5.4, says a connection that is not private "reaches public addresses only, through the public transport and
  the operator's proxy". With a proxy that is the proxy's doing, not Pandokos's (D-16).
- No sprint of the epic planned how a call is attributed (BRK-07). This sprint writes the row; 15.4 gains reading,
  export and retention.
- The description of `cache.credential_ttl` names the gateway and the inference listener only.

### Risks

| # | Risk | Mitigation |
|---|---|---|
| R-1 | The caller leaves the base path through a reading of the path that the API has and Pandokos did not foresee | The rest is refused, not repaired; three decodings; `;` and `\`; the fuzz target; the residual is stated |
| R-2 | The credential reaches the caller in a body | Stated residual (D-10); `TRACE` refused; the base path narrows what a caller reaches; the guide warns about echo endpoints |
| R-3 | A tenant reaches the operator's network through a name that resolves inside, behind a proxy | The requirement on the proxy in the guide and in the description of the switch (D-16); without a proxy the dial check holds |
| R-4 | Every call writes a row: the database is on the path of every call, and the table grows | One short insert; calls are refused, not unrecorded, when the database is away; retention in 15.4; the eraser works in batches |
| R-5 | A slow API takes the process | The cap, the two timeouts, no queue, no pool connection held while waiting (T-1723, T-1748) |
| R-6 | A change of a connection drops the tenant's provider credentials in the gateway | One read at the next call; changes of connections are rare |
| R-7 | Sharing the inference listener exposes the broker wherever inference is exposed | Off by default; the path can be closed at the ingress; a listener of its own stays possible later without changing the contract of a call but for the address (O-1) |
| R-8 | The handler repeats mechanics of the gateway's pipeline | The broker's is generic and the gateway's is per family; a shared kit is left until a third data-plane entry shows what is common |

### Open points (raised to the maintainer)

| # | Question | Recommendation |
|---|---|---|
| O-1 | Where are calls served: on the inference listener under `/-/connections/`, or on a listener of the broker's own? | **The inference listener** (D-1). An integrator sets one base address; the operator has no new port, Service, certificate or policy. The cost: who reaches inference reaches the broker, unless a proxy in front filters the path. A listener of its own gives separate exposure and the plain shape `/<connection>/…`, for a fourth listener in the server, the chart and Compose |
| O-2 | Is the entry on or off by default? | **Off** (D-3): sending requests to addresses chosen by tenants is something an operator decides |
| O-3 | Where does the caller put its Pandokos credential? | **`Authorization: Bearer` only** (D-5). An adapter for an API that uses bearer tokens changes its base address and its token and nothing else; one for an API with a key header or a password must also send this header. Accepting the credential in other places (a password, a key header) would mean guessing before the tenant is known |
| O-4 | Does an account that is not admitted learn that the connection exists? | **No**: the same `404` as an unknown name (D-12), as `model_not_allowed` does for models; the operator's line tells the cases apart |
| O-5 | Redirects of the external API: returned, or refused? | **Returned unchanged**, never followed (D-11): `304` must pass in any case, and a `Location` to a download is what the caller needs. The alternative, a `502` for every `3xx` but `304` as the gateway does, is stricter and breaks those APIs |
| O-6 | How is a call attributed: a row of a table of the module written before the call, or an audit row? | **The table** (D-22), with reading, export and retention in 15.4. An audit row per call would put a lock of the tenant's chain on every call and fill the audit log with traffic |
| O-7 | Is the body of an answer scanned for the credential? | **No** (D-10): it cannot hold for compressed or escaped bodies, and would cut answers already begun. Headers are scanned. The requirement names errors and echoed headers |
| O-8 | Are cookies of the external API returned? | **No**: `Set-Cookie` is removed and `Cookie` is not forwarded (D-8, D-9). A session the API opens for the tenant's credential is a credential; APIs that work by cookie session are not served |
| O-9 | Behind the operator's proxy, who stops a public connection whose name resolves inside? | **The proxy**, stated as a requirement (D-16). The alternatives: brokered calls never use the proxy (installations whose only way out is the proxy could not use the broker), or Pandokos resolves the name first (it does not bind what the proxy then resolves) |
| O-10 | The three questions of epic 14 | **No, no, no** (§5.12, D-28): each is the answer that changes nothing in the kernel |
| O-11 | Are the records of calls of a deleted tenant kept? | **Deleted** with the tenant (D-24): they serve the tenant's own attribution, not the platform's accounts |

**Validated by the maintainer (2026-12-22): O-1 to O-11, all as recommended.** Two additions came from the discussion:

- O-5: the guide says to turn off automatic redirects in the client, and why: a location of the same API needs the
  connection again, and some clients send their `Authorization` header, here the Pandokos key, to the new host.
- O-9: `serve` warns at start when `credential-broker.call.enabled` is true and `upstream.proxy.url` is set: the proxy
  must refuse internal destinations (plan part C6).

## 13. As built

Built as designed, in the parts of the plan. What differs from the text above and from the plan:

### Changed during the implementation

- **Three stricter readings** (§5.3 and §5.4 above are amended): a segment is also cut at a decoded `?` or `#` before
  the dot-segment check, so `..%3F` and `..%23` are refused; the echo filter also looks for the percent-encoded forms
  of the secret and of the injected value, with either case of the hexadecimal digits; a `_` in the name of a request
  header is read as a `-`, so `X_Api_Key` or `X_Forwarded_For` are removed too.
- A query with a space or a control byte is refused (`400`): HTTP/2 can carry one.
- The echo filter also removes a header whose **name** holds the secret or the injected value (8 bytes or more); for a
  shorter secret, also a header equal to `Bearer <secret>` or `Basic <secret>`.
- A base path with a trailing slash is refused by the join.
- The credential is not opened and nothing is cached for an account the connection does not admit.
- **Deadlines on the caller's connection**, not in the design: reading and writing end at `max_duration` + 5 s, and a
  body read still waiting is interrupted when the call ends before the body was read whole. Without them a caller that
  stops sending or reading would hold its place for ever. A stalled body is answered `504 upstream_timeout`, with
  HTTP/1.1 and HTTP/2; a caller that does not read holds its place for `max_duration` + 5 s (tested on HTTP/1.1).
- An address of a stored connection that does not parse and a failure of the unsealer are `503 unavailable`.
- The reverse proxy's own error log is discarded: its lines quote the address of the destination.
- `connection.CredentialDomain()` is exported; `call.ErrNotAdmitted` and the resolver's bound on entries are exported
  for the tests.
- M86 is catalogued as an up-down counter of a new kind, `UD`; `status_class` is derived from the status of the API.

### Review round 1

One finding, major, fixed. A tenant with more than about 40 000 records of calls could never be deleted: the erasers
ran only in the transaction of a step, one batch each, and the last step, rolled back for the rows left
(`module_residue`), undid its own batch too, so every later pass failed the same way. The deleter is changed in the
kernel, naming no module: when the last step fails with `module_residue`, it runs the erasers alone, each round in a
transaction that commits, until none reports rows, then asks for the step again. This stays within the 30 s a pass
gives a tenant and at most 1 000 rounds (an eraser that never reports zero ends the pass when the clock does not
move); rows left then are still a failed step of class `module_residue`, and the next pass goes on. A tenant large
enough to need several passes therefore logs `tenant deletion failing` until it is done. Tests: four cases of
T-1393 (`TestDeleterCallsTheModules`), `TestDeletionErasesManyRecords` with the module's eraser and 60 000 records,
and `TestStalledStream` (HTTP/2). ADR 0088 and 0099, the deletion guide and the data model say it.

### Residual found while building

- When an answer says `Connection: close`, Go's client removes the whole `Connection` header before Pandokos sees it:
  the other headers it named are returned to the caller. Echoes of the credential are still removed. Stated in ADR 0099
  and in the guide.

### Tests

- **Corrected:** the merged migrations (the kernel's last is 29, 30 is the broker's); the move of connections (the
  destination must also empty `connection_call`); the populated tenant of `test/dbtest` has a record of a call; T-1749
  completes the upgrade before the previous release hears of connections (`createConnection` is `upgrade_pending`
  before); the listener of the reconnection case starts after its writes (timing); the load case sets the server's
  `ConnState` before the server starts (data race); accessors of the five keys in the configuration test, and the model
  name of the starvation case.
- **Added:** the stalled caller (`call/slow_test.go`), the echo cases (`call/echo_test.go`), the stricter readings.
- T-R156 allows `crypto/x509` in `credentialbroker/call`, for the certificates handed to the authenticator.
- T-R163 skips test files: the forced shutdown of T-1740 uses the real handler from `internal/server`.
- T-1729: a public address outside the list is `network_not_allowed` (forbidden is checked first, then membership).
- T-1743 cannot provoke a panic or `internal` in a built binary: T-1728 covers them. It reads no tenant's audit rows
  apart from the dump of every table.
- T-1746's failure of the port is in `call/observe_test.go`.

### Documents and packaging

- The fuzz target is in `make fuzz` (which CI runs) and in the table of parsers of the security model.
- The move guide and `ownership.yaml` have the table since C2.
- The chart needs no template change. Its network policy opens port 443 outside the private ranges only, so other
  destinations go in `networkPolicy.egress.extra.gateway`, as its README says.
- In the guide, `connection:use` is the third thing to check on `connection_not_found` with the note that without it
  the answer is `403 forbidden`: the permission is checked first.

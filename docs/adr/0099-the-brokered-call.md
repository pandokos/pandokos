# 0099. The brokered call: the entry, what is removed and what is returned, the error contract and the record of a call

- Status: accepted
- Date: 2026-12-22

Refines [ADR 0007](0007-authorization-rbac.md) and [ADR 0098](0098-connections-of-the-credential-broker.md). Amends
[ADR 0020](0020-error-contract.md), [ADR 0038](0038-egress-guard-upstream-tls-and-proxy.md),
[ADR 0055](0055-operational-telemetry-holds-no-tenant-data.md),
[ADR 0062](0062-metrics-instruments-attributes-cardinality-and-scrape.md),
[ADR 0063](0063-the-log-redaction-and-the-log-reference.md),
[ADR 0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md) and
[ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md). Requirements BRK-03,
BRK-04, BRK-05, BRK-06 and BRK-07. Design:
[sprint 15.2](../../planning/epics/15-credential-broker/15.2-the-brokered-call/sprint.md), whose decision numbers are
cited below. The guide for who calls and who operates is [connections](../operations/connections.md).

## Context

[ADR 0098](0098-connections-of-the-credential-broker.md) defines a connection and keeps its credential. A program of
the tenant now calls the external API through it without holding that credential (BRK-03 to BRK-07). The first
integrator's needs are general ones: an adapter written for the external API changes its base address and its
credential and nothing else; it must tell an error of Pandokos from one of the API; nothing is buffered. What is new
for the platform is that the credential of a tenant leaves the process towards an address the tenant chose.

## Decision

1. **The entry** (D-1 to D-4). Brokered calls are served by the inference listener, by processes with the gateway role,
   under `/-/connections/<connection>[/<rest>][?<query>]`; no provider name can start with `-`. The shell dispatches
   every raw target that starts with `/-/` to the module's handler, wired by the composition root; the module contract
   does not change. The entry exists when `credential-broker.call.enabled` is true, false by default; without it the
   path answers the gateway's `404 endpoint_not_supported`, as before. `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`,
   `OPTIONS`, `PROPFIND` and `REPORT` are forwarded; `CONNECT`, `TRACE` and every other method get `405`. The last two are
   how a program reads a CalDAV calendar (RFC 4918, RFC 3253, RFC 4791), for which there is no standard substitute; the
   other methods of WebDAV stay refused, and there is no choice of methods by connection. There is no protocol upgrade, and
   interim `1xx` answers are not forwarded.
2. **The caller's credential** (D-5) is `Authorization: Bearer <Pandokos key or token>` and nowhere else. The
   authenticator, the principal cache, the pin of a silo cell, certificate-bound tokens and the audit of failures are
   those of inference.
3. **The order of the checks and what a refusal reveals** (D-6, D-12): authenticate; the method and the target; the
   permission `connection:use`; the mark of a call that comes back (point 5); a place, within `call.max_concurrent` for the
   instance and `call.max_concurrent_per_tenant` for the tenant; the connection, its access, its state and its
   credential; the record of the call; the forward. A caller without a credential learns nothing, and an account
   without the permission cannot probe names. A connection that does not exist and one that does not admit the account
   answer the same `404 connection_not_found`; the operator's line tells them apart (`refusal`). Nothing is opened, and
   nothing is cached, for an account the connection does not admit. Another tenant's connection is never seen: the read
   runs in the session of the principal's tenant.
4. **The request target** (D-7) is handled raw and kept byte for byte. It is refused, not repaired, when a byte is not
   a path character of RFC 3986 or a `%` escape, when a segment other than the last is empty, when a segment is a dot
   segment under any reading (percent-decoded up to three times, split at `/` and `\`, each piece cut at its first `;`,
   `?` or `#`; a text that still changes is refused), or when a decoded piece holds a control byte; a query with a space
   or a control byte is refused too. The outgoing URL is the base address's scheme and host, its path followed by the
   rest, and the query; the handler checks that what it built is that before it sends anything.
5. **Request headers: a closed list is removed, everything else is forwarded** (D-8), values and order unchanged.
   Names are compared without case, and a `_` is read as a `-`, because servers of the CGI and WSGI kind merge the two.
   - Names: `Authorization`, `Cookie`, `Connection`, `Keep-Alive`, `Te`, `Trailer`, `Transfer-Encoding`, `Upgrade`,
     `Expect`, `Forwarded`, `Via`, `X-Real-Ip`, `Traceparent`, `Tracestate`, `Baggage`, `Host`, `Content-Length`.
   - Prefixes: `Proxy-`, `X-Forwarded-`, `X-Pandokos-`.
   - And every header that `Connection` names, the connection's own `header_name` (scheme `api_key_header`) and the
     request trailers.

   `Host` is then the base address's, `Content-Length` is computed again, and Pandokos adds no forwarding header and no
   `User-Agent` (with `telemetry.traces.propagate`, the context of its client span is written). After the removal the
   scheme of the connection **injects** exactly one value: `<header_name>: <secret>`, `Authorization: Bearer <secret>`
   or `Authorization: Basic base64(<username>:<secret>)`. Pandokos then adds `X-Pandokos-Hop: 1`. A call that arrives with a
   header of that name, whatever its value, was already forwarded by a Pandokos and is refused before it takes a place:
   without the mark, a connection whose address leads back to Pandokos takes one more place at every turn.
6. **Answer headers: a closed list is removed, everything else is returned** (D-9).
   - Names: `Connection`, `Keep-Alive`, `Te`, `Trailer`, `Transfer-Encoding`, `Upgrade`, `Set-Cookie`, `Set-Cookie2`,
     `Authentication-Info`, `Alt-Svc`.
   - Prefixes: `Proxy-`, `X-Pandokos-`.
   - And every header that `Connection` names, every trailer, and **every header that echoes the credential**: one whose
     value contains the secret or the injected value (the base64 text of `basic`), as it is or percent-encoded, whichever
     bytes the encoder escaped and with either case of the hexadecimal digits, or whose name contains it; for a value shorter
     than 8 bytes, a header equal to it, alone or after `Bearer` or `Basic`.

   Pandokos adds `X-Pandokos-Request-Id` and nothing else.
7. **The body of an answer is not scanned** (D-10), and **redirects are returned** as any answer, with their
   `Location` as sent; none is followed or rewritten (D-11).
8. **The error contract** (D-13). An answer made by Pandokos has the header `X-Pandokos-Error: <code>`,
   `X-Pandokos-Request-Id`, `Cache-Control: no-store` and the problem of the administration API as its body (none for
   `HEAD`), with a constant title per code and nothing of an error of the transport or of the API. An answer of the
   external API never carries `X-Pandokos-Error`: that is how the two are told apart.

   | Code | Status | When |
   |---|---|---|
   | `unauthenticated` | 401 | No bearer credential, or one that is not accepted |
   | `invalid_request` | 400, 405 | The target or the path breaks a rule; a method that is not forwarded |
   | `not_found` | 404 | A path under `/-/` that is not a connection |
   | `tenant_suspended` | 403 | The tenant is not active |
   | `forbidden` | 403 | The principal does not hold `connection:use` |
   | `connection_not_found` | 404 | No connection of that name, or it does not admit the account (new) |
   | `connection_disabled` | 409 | The connection is disabled (new) |
   | `no_credential` | 409 | The connection has no credential |
   | `request_too_large` | 413 | The body is over `credential-broker.call.max_request_body_bytes` |
   | `destination_not_allowed` | 403 | The egress guard refused the address, or the call came back to Pandokos (new) |
   | `upstream_unreachable` | 502 | No connection, a TLS failure, a broken answer, an answer `101` |
   | `upstream_timeout` | 504 | No answer headers within the timeout, or the maximum duration passed before them |
   | `unavailable` | 503 | No free place in the instance or in the tenant's share, or the database or the key service is out of reach |
   | `internal` | 500 | Unexpected failure |

   Once the status of the API's answer was sent, a failure aborts the connection to the caller.
9. **The egress** (D-14 to D-19). A connection that is not private uses the public transport and the operator's proxy;
   a private one uses a third transport of the guard, `Within(credential-broker.private_networks)`: its own pool, no
   proxy, `http` allowed, every dialled address inside a listed network, the refusal `network_not_allowed`. Pools are
   shared between tenants that call one host. Behind the proxy the check of a public destination's address is the
   proxy's: **the proxy must refuse internal destinations** (D-16), and `serve` warns when calls are on and a proxy is set.
   Timeouts are `upstream.connect_timeout`, `call.timeout` from the forward to the answer headers (the sending of the
   body included) and `call.max_duration` for the whole call; there is no idle timeout. The caller's own connection (its stream,
   with HTTP/2) gets read and write deadlines at `max_duration` plus 5 s, and a body read that is still waiting is
   interrupted when the call ends: a caller who stops sending is answered at the timeout, and **a caller who does not
   read holds its place for `max_duration` plus 5 s**, not for longer (tested: the stalled body with HTTP/1.1 and
   HTTP/2, the unread answer with HTTP/1.1).
   Bodies are streamed, the request's under a size limit; nothing is retried by Pandokos; a call over
   `call.max_concurrent`, or over the tenant's share of it (`call.max_concurrent_per_tenant`, 32 by default), is refused at
   once.
10. **The cache and the notification** (D-20, D-21). A ready connection with its opened secret and its access is kept
    for `cache.credential_ttl`, at most 10 000 entries; access is checked on every call. Migration `0030` puts
    `pandokos.notify_vault()` on the three tables of ADR 0098, so every change of a connection, of its credential or of
    its access sends `vault:<tenant>`, a payload every release already knows: a revocation takes effect at the commit in
    every connected process, and in any case within the lifetime of the cache.
11. **The record of a call** (D-22 to D-25). One row of the tenant's table `connection_call`, written before the
    credential is used, with the request ID, the connection's ID and name, the account, the key and the method; when it
    cannot be written the call is refused and nothing is sent. It holds no path, no query (they can carry personal data)
    and no outcome; refused calls have no row. It is not an audit row, which would put the lock of the tenant's chain on
    every call and turn the audit log into a traffic log, and which the gateway role cannot write; and it is not a log
    line, because the operator's log, traces and metrics name no tenant, account, connection or destination
    (ADR 0055). The eraser and the move know the table; its rows are deleted with the tenant, however many they are:
    what the steps of the deletion leave is erased in committed batches before the last one
    ([ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), amended).

## Consequences

- **Residual of the request target:** an external API that treats another character as a separator, or decodes in another
  way than percent escapes, could leave the base path inside its own host; the credential still goes to that host only.
- **Residual of the credential in a body:** the body of the API's answer is not read. An API that writes the credential
  it received into a body (an echo or debug endpoint) gives it to the caller, and so does an API that answers with a
  credential of its own (a token endpoint). The tenant administrator chooses the destination and can narrow it with the
  base path.
- **Residual of the header filter:** an echo in an encoding other than those of point 6 is not recognised. And when an
  answer says `Connection: close`, the HTTP library removes the whole `Connection` header before Pandokos reads it, so
  the other headers it named are returned to the caller; echoes of the credential are still removed.
- **Residual of the pools:** an API that, against HTTP, keeps the identity of the first request for the whole
  connection would serve one tenant as another; a transport per tenant is the remedy if such an API appears.
- **Residual behind a proxy:** a connection that is not private and whose name resolves to an internal address is
  stopped by the dial check without a proxy, and only by the proxy's own rules with one.
- A header of another name that the external API would read as a credential is an ordinary header and passes, to the
  connection's address only.
- Every call costs one read (cached) and one insert; with the database away calls are refused, and the table grows
  until 15.4 gives the records a retention.
- A change of a connection also drops the tenant's opened provider credentials in the gateway, which are read again.
- **15.3** obtains the credential that expires in the resolver; a request body is not held, so a renewal after the
  provider refused a token serves the following calls. **15.4** adds the operation that reads the records, their kind
  in the tenant export and their retention.

- **Residual of the shares:** a share is of a tenant in one instance. There is none for an organization, whose tenants can
  add theirs up, and with the defaults four tenants at their share fill an instance. A share above `call.max_concurrent`
  counts as it, instead of stopping the start, so that an installation that lowered only the bound still starts.
- **Two installations of Pandokos cannot be chained** by a connection of one to the connections of the other: the mark does
  not say whose it is. None is known to do it; an identity in the mark is the way if one must.

## Alternatives considered

**A listener of the broker's own.** It would expose the broker separately, at the cost of a fourth listener in the
server, the chart and Compose; the path can be closed at an ingress, and one can be added later.
**The credential in several places** (a password, a key header) would mean guessing before the tenant is known.
**Refusing redirects** breaks `304` and APIs that answer with the address of a download. **Scanning bodies** would not
hold for compressed or escaped bodies and would cut answers already begun. **An audit row per call**: point 11. **A
kernel cache of opened values, and a `Register` that wires listeners:** the kernel already caches what is shared, the
data key; a data-plane handler needs components that do not exist when `Register` runs.

## History

- 2026-12-22: sprint 15.3 amends this record ([ADR 0100](0100-credentials-that-renew-themselves.md)): there are fifteen codes, with `renewal_failed` (`502`, no token is valid and none could be obtained); a `401` of the API marks a renewable access token, and the answer still passes unchanged; a renewal of the token precedes the record of the call of point 11 and has no row of its own.
- 2026-12-23: sprint 15.3 amends this record again ([ADR 0100](0100-credentials-that-renew-themselves.md)): there are sixteen codes, with `consent_required` (`409`); `GET /-/oauth/callback` is the one target under `/-/` that takes no Pandokos credential.
- 2026-12-23: sprint 15.4 ([ADR 0101](0101-records-export-and-oversight-of-connections.md)) builds what this record left to it: the read of the records of calls, their kind in the tenant export and their retention.
- 2026-12-23: accepted by the maintainer after review, for release v0.6.0.
- 2026-12-23: amended by decision of the maintainer, before v0.6.0 (finding F-43 of the [threat model review](../architecture/threat-model-review-2026-12c.md)): a share of the places for each tenant (points 3, 8 and 9) and the mark that refuses a call that comes back (points 3, 5 and 8).
- 2026-12-23: amended by decision of the maintainer, before v0.6.0: `PROPFIND` and `REPORT` are forwarded too (point 1), so that a program can read an external CalDAV calendar; migration `0038` admits them in the record of a call. Permissions, the order of the checks, limits and header rules do not change.
- 2026-12-26: a percent-encoded echo of the credential is recognised whichever bytes were escaped (point 6): the text of the answer is decoded before the credential is looked for.

# Connections of the credential broker

A **connection** is a tenant's definition of an external API: where it is, how a credential is presented to it and which
service accounts may use it. The `credential-broker` module keeps the credential of each connection sealed, so that a
program can reach the API without holding it. The reasons for the rules of this page are in
[ADR 0098](../adr/0098-connections-of-the-credential-broker.md) and, for the call,
[ADR 0099](../adr/0099-the-brokered-call.md).

A program calls the external API through Pandokos ([section 10](#10-calling-through-a-connection)). Brokered calls are
**off by default**: with `credential-broker.call.enabled` false, connections and their credentials are managed as
described here, and every call answers 404.

## 1. A connection

| Member | Meaning |
|---|---|
| `name` | Unique in the tenant, never changes: 1 to 63 lower-case letters, digits and hyphens, no hyphen at either end. The connection is addressed by it |
| `description` | Up to 500 characters |
| `base_url` | The base address of the API, `https://host[:port][/path]` |
| `private` | The address is in a private network (section 6); `false` by default |
| `scheme` | How the credential is presented (section 2) |
| `enabled` | `true` by default |
| `access` | The service accounts the connection admits (section 5); nobody by default |
| `credential` | Read only, absent while none is stored: `fingerprint`, `hint`, `key_version`, `written_at` |
| `status` | Read only (section 3) |

The base address is stored in one canonical form: scheme and host in lower case, no trailing slash, at most 2048
printable ASCII characters (an internationalized name in its ASCII form). User information, a query, a fragment, a
space, a backslash, percent-encoding and the path segments `.` and `..` are refused. `http` is accepted only for a
private connection. The host is an address literal or a name whose labels are neither empty nor start or end with a
hyphen (no trailing dot), and whose last label is not a number: spellings such as `127.1`, `0x7f.1` or `2130706433`,
which resolvers read as addresses, are refused. No name is resolved when the connection is written, and no error quotes
the address.

```sh
pandokos connection create crm --tenant acme --base-url https://crm.example.com/api --scheme bearer
pandokos connection set-credential crm --tenant acme --secret-file crm.secret
pandokos connection get crm --tenant acme
```

The commands are `pandokos connection list|get|create|update|delete|set-credential|revoke-credential`; the operations are
in the [administration API reference](../reference/admin-api.md#connections). The credential is read from a file, never
from an argument.

## 2. Schemes

There are three, and none puts a credential in the query string or in the body.

| `scheme.type` | Other member | The secret is | Presented as |
|---|---|---|---|
| `api_key_header` | `header_name` | the whole value of the header | `<header_name>: <secret>` |
| `bearer` | none | the token | `Authorization: Bearer <secret>` |
| `basic` | `username` (not a secret) | the password | `Authorization: Basic` with `base64(username:secret)` |

A member that does not belong to the scheme is refused.

```sh
pandokos connection create search --tenant acme --base-url https://search.example.com \
  --scheme api_key_header --header-name x-api-key
pandokos connection create crm --tenant acme --base-url https://crm.example.com/api --scheme bearer
pandokos connection create billing --tenant acme --base-url https://billing.example.com \
  --scheme basic --username <user-name>
```

- **`header_name`** is stored in lower case: 1 to 64 letters, digits and hyphens, not starting with a hyphen. Refused:
  `host`, `content-length`, `content-type`, `content-encoding`, `transfer-encoding`, `connection`, `keep-alive`, `te`,
  `trailer`, `upgrade`, `expect`, `cookie`, `set-cookie`, `forwarded`, `via` and every name that starts with `proxy-`,
  `sec-`, `x-forwarded-` or `x-pandokos-`. `authorization` is allowed, for an API that wants another word than `Bearer`:
  the secret is then the whole value.
- **`username`**: 1 to 255 characters, no colon, no control character.
- **`secret`**: 1 to 8192 bytes. For `api_key_header` and `bearer`, printable ASCII with no space at either end; for
  `basic`, UTF-8 without control characters. An error names the rule, never the value.

## 3. Status

| `status` | Meaning |
|---|---|
| `disabled` | `enabled` is `false` |
| `no_credential` | Enabled, and no credential is stored |
| `ready` | Enabled, with a credential |

The first that applies wins. Later releases may add values: treat an unknown one as not usable.
`connection list --status` filters on it.

## 4. The credential

`writeConnectionCredential` (`PUT .../credential`, permission `connection:rotate`) writes or replaces it;
`revokeConnectionCredential` (`DELETE .../credential`, `connection:delete`) removes it, and answers `409 invalid_state`
when none is stored. **No operation returns it.** It is sealed with the tenant's data key in the module's key domain,
bound to the tenant, its record and the key version, and the administration database role cannot read it. What the API
shows is the fingerprint (equal for equal secrets of one tenant), the hint (the last four characters of a secret of
sixteen or more) and when it was written. When the key-encryption key cannot be used, the write is refused with
`503 unavailable` and nothing is stored.

**A change of destination discards the credential.** An update that changes `base_url`, `private` or any member of
`scheme` (its type, `header_name` or `username`) removes the stored credential in the same transaction: the answer shows
none, and the audit record says `credential_discarded`. Whoever redirects a connection has to supply the credential, so
nobody sends a stored one to an address of their choosing. The same value in another spelling (the case of a host or of a
header name) changes nothing. Changing the description, `enabled` or `access` leaves the credential.

Check the address shown in the answer before you enter a secret again: the rule cannot stop a person who does not.

## 5. Who may use a connection

| Permission | Allows | Built-in roles, besides `owner`, `tenant-admin` and, for reads, `read-only` |
|---|---|---|
| `connection:read` | Reading and listing connections | `credential-manager`, `auditor`, `developer` |
| `connection:write` | Creating and changing a connection; enabling and disabling it | `credential-manager` |
| `connection:rotate` | Writing and replacing the credential | `credential-manager` |
| `connection:delete` | Revoking the credential; deleting a connection | `credential-manager` |
| `connection:use` | Calling an external API through a connection that admits the account | `connection-user` |

Using a connection takes **both**:

1. the account holds `connection:use`, from the role `connection-user` (for programs: a person cannot hold it) or a
   custom role; `inference` does not hold it;
2. the connection admits the account: `access.all` is `true`, or the account is in `access.service_accounts`. The list
   names service accounts only. A new connection admits nobody.

```sh
pandokos service-account update --tenant acme crm-agent --role connection-user
pandokos connection update crm --tenant acme --service-account crm-agent
pandokos connection update crm --tenant acme --no-service-accounts
```

`--service-account` replaces the list; `--all-service-accounts` admits every account that holds the permission.

**Admitting an account is a grant.** A request that makes a connection admit somebody needs the caller to hold
`connection:use`, otherwise it is refused with `403 escalation_refused` and nothing is written. A `credential-manager`
keeps the credentials and does not decide who uses them; an `owner` or a `tenant-admin` does. Service accounts of an
organization or of the platform hold no permission of a tenant and reach no connection.

## 6. Private addresses

**The key below is deprecated from its first release: leave it empty.** One list of the installation opens a private
network to the connections of every tenant, also of those that never asked for it. The need belongs to one organization
or tenant, and the direction to evaluate instead is a request that goes up from the tenant, through its organization, to
the authorization of the platform; whether private connections are needed at all is open. No removal date is promised.

A tenant writes its own connections, so the mark `private` alone would let a tenant administrator reach the operator's
network. The operator says which networks a private connection may reach, with `credential-broker.private_networks`
(`PANDOKOS_CREDENTIAL_BROKER_PRIVATE_NETWORKS`), a list of CIDR prefixes, **empty by default** (a
[warning](configuration.md#warnings) at start when it is not):

- an address that no connection may reach (a metadata service, multicast, the unspecified address) is always refused;
- a private address written as a literal needs `private: true`;
- `private: true` is refused while the list is empty, and for a literal outside every listed network;
- a host name is accepted: the address it resolves to is checked when a call dials it, against the list as it is
  then (behind a proxy, see [section 11](#11-what-it-does-not-do) for a connection that is not private).

## 7. Audit

One row of the tenant's [audit log](audit.md) for each change, with resource type `connection`; a request that changes
nothing writes none.

| Action | Detail |
|---|---|
| `connection.create` | name, `base_url`, `private`, `enabled`, scheme, access |
| `connection.update` | name, each changed member as old and new, `credential_discarded` when true |
| `connection.delete` | name, `base_url`, whether a credential was stored |
| `connection_credential.write` | name, fingerprint, hint, key version, `replaced` |
| `connection_credential.revoke` | name, fingerprint |

The first secret sealed for a tenant also creates its data key, which writes its own row.

## 8. Configuration as a document

A tenant [document](declarative.md) has the member `connections`; an entry has the members of a creation and **no
secret**. `export` writes every connection, by name, and lists `connection <name>: credential` as left out for each that
has one. `apply` creates what is missing and updates what differs; a member left out leaves what the connection has
(`description: ""` clears the description); an entry whose `base_url` is `http` states `private: true`; a
connection that is not in the document is reported and never deleted; an update that would discard a stored credential is
a `conflict` and is not made (revoke the credential first). A plan decides on what it read: a credential written after
the plan was read is discarded by the update, and the audit record says so.

Reading a tenant for `export` or `apply` reads its connections, so **the caller needs `connection:read`**, whatever the
document holds. Setting `access` needs `connection:use`.

## 9. After an upgrade, deletion and moves

- **After an upgrade** from a release without connections, `createConnection` answers `409 upgrade_pending` until the
  operator ran `pandokos upgrade complete` ([upgrade guide](upgrade.md#the-upgrade-to-v06-connections)): a worker of the
  previous release would not erase connections with a tenant. A new installation has no such wait.
- **A suspended tenant**, like a tenant being deleted, is refused on every operation, reads included.
- **Deleting a tenant** removes its connections, credentials and access lists, and its data key goes with the tenant.
- **Moving an organization** carries them; the credentials cross sealed, with the data keys. The `rewrap` step of a move
  does not open them as a check yet ([move guide](organization-move.md#8-the-keys-and-the-bundle)).

## 10. Calling through a connection

A program sends the request it would send to the external API to the **inference listener** of Pandokos, under
`/-/connections/<connection>`, followed by the rest of the path and the query:

```sh
curl https://pandokos.example.com/-/connections/crm/v1/contacts?limit=10 \
  -H "Authorization: Bearer $PANDOKOS_KEY"
```

Pandokos checks the caller, writes the record of the call, puts the connection's credential in the request, sends it to
the connection's `base_url` followed by `/v1/contacts?limit=10`, and returns the answer. Method, path, query, body,
status, body of the answer and headers pass as they are, but for the headers listed below. Bodies are streamed in both
directions.

### Turning it on

Set `credential-broker.call.enabled: true` (`PANDOKOS_CREDENTIAL_BROKER_CALL_ENABLED=true`) on the processes with the
gateway role and restart them. There is no new port or listener: whoever reaches inference reaches the path, unless a
proxy or an ingress in front filters `/-/`. When it is off, `/-/...` answers the gateway's `404 endpoint_not_supported`;
connections and credentials are managed as before. After an upgrade, turn it on when no instance of the previous release
runs ([upgrade guide](upgrade.md#the-upgrade-to-v06-connections)). The addresses a connection points at must be
reachable from the gateway processes (firewall, Kubernetes network policy).

**With `upstream.proxy.url` set, the proxy must refuse internal destinations.** For a connection that is not private,
the address Pandokos can check is the proxy's; the name of the destination, which a tenant chose, is resolved by the
proxy. `serve` warns at start when calls are on and a proxy is set.

### What a program needs

A service account of the tenant that holds `connection:use` (the role `connection-user`, or a custom role), a key of it
(or a token of a trusted issuer) whose scopes, when it has any, include `connection:use`, and a connection that admits
the account ([section 5](#5-who-may-use-a-connection)):

```sh
pandokos service-account create --tenant acme --role connection-user crm-agent
pandokos key create --tenant acme --service-account crm-agent --key-out ./crm-agent.key
pandokos connection update crm --tenant acme --service-account crm-agent
```

The key or token goes in **`Authorization: Bearer`** and nowhere else: a key in another header or as a password is
`401`. Pandokos consumes this header and never forwards it. Service accounts of an organization or of the platform make
no call. A client written for an API that uses a bearer token changes its base address and its token; one written for an
API with a key header or a password must send this header instead.

### The path

The base path of the connection cannot be left. The rest of the path is kept byte for byte and is refused with
`400 invalid_request` when it has a byte that is not a path character (encode it), an empty segment (`//`), a dot
segment under any spelling (`..`, `%2e%2e`, `%252e%252e`, `..;x`, `a%2F..%2Fb`) or an encoded control byte. A trailing
slash, `group%2Fproject` and `items;v=2` pass. `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE` and `OPTIONS` are
forwarded; other methods are `405`. There is no WebSocket or other protocol upgrade.

### Headers removed from the request

Everything else is forwarded unchanged. Names are compared without case, and `_` is read as `-` (so `X_Api_Key` is
removed where `X-Api-Key` is).

| Group | Headers |
|---|---|
| Credentials of the caller | `Authorization`, `Cookie`, every name starting with `Proxy-`, and the connection's `header_name` |
| Of one hop | `Connection` and every header it names, `Keep-Alive`, `Te`, `Trailer`, `Transfer-Encoding`, `Upgrade`, `Expect`; request trailers |
| Who the caller is on the network | `Forwarded`, `Via`, `X-Real-Ip`, every name starting with `X-Forwarded-` |
| Reserved | every name starting with `X-Pandokos-` |
| Trace context | `Traceparent`, `Tracestate`, `Baggage` |
| Set by Pandokos | `Host` (the base address's), `Content-Length` (computed again) |

Then the connection's scheme writes the credential ([section 2](#2-schemes)). Pandokos adds no forwarding header and no
`User-Agent`.

### Headers removed from the answer

Everything else is returned unchanged: `ETag`, `Retry-After`, `Location`, `Link`, `WWW-Authenticate`,
`Content-Encoding`, the API's request ID and rate limits.

| Group | Headers |
|---|---|
| Of one hop | `Connection` and every header it names, `Keep-Alive`, `Te`, `Trailer`, `Transfer-Encoding`, `Upgrade`, every name starting with `Proxy-`; every trailer |
| State and credentials the API gives its client | `Set-Cookie`, `Set-Cookie2`, `Authentication-Info` |
| About the connection to the API | `Alt-Svc` |
| Reserved | every name starting with `X-Pandokos-` |
| An echo of the credential | every header that holds the secret or the injected value, plain or percent-encoded |

Every answer, from either side, carries `X-Pandokos-Request-Id`: keep it, it is how a call is found again.

### Who answered: Pandokos or the external API

Look at the header **`X-Pandokos-Error`**. Present: Pandokos made the answer, its value is the code, and the body is a
problem document (`application/problem+json` with `type`, `title`, `status`, `code`, `request_id`; no body for `HEAD`).
Absent: the answer is the external API's, whatever its status, `401`, `404` or `500` included.

| Code | Status | What happened and what to check |
|---|---|---|
| `unauthenticated` | 401 | The key or token is missing, not in `Authorization: Bearer`, or not accepted |
| `invalid_request` | 400, 405 | The path or the query is refused (above), or the method is not forwarded (`Allow` lists those that are) |
| `not_found` | 404 | A path under `/-/` that is not `/-/connections/<name>` |
| `tenant_suspended` | 403 | The tenant is not active |
| `forbidden` | 403 | The account, or the scopes of its key, do not have `connection:use` |
| `connection_not_found` | 404 | See below |
| `connection_disabled` | 409 | The connection is disabled |
| `no_credential` | 409 | No credential is stored: write one (also after a change of destination, [section 4](#4-the-credential)) |
| `request_too_large` | 413 | The body is over `credential-broker.call.max_request_body_bytes` |
| `destination_not_allowed` | 403 | The address resolves to one the connection may not reach ([section 6](#6-private-addresses)) |
| `upstream_unreachable` | 502 | No connection to the API, a TLS failure (its authority in `upstream.tls.ca_file`), a broken answer |
| `upstream_timeout` | 504 | No answer headers in time |
| `unavailable` | 503 | Too many calls in flight, or the database or the key service is out of reach; `Retry-After` says when |
| `internal` | 500 | Unexpected failure: give the request ID to the operator |

**On `connection_not_found`** check, in order:

1. the **name**, and that the key belongs to the tenant that has the connection;
2. the **access list** of the connection: `access.all`, or the account in `access.service_accounts`
   (`pandokos connection get`);
3. `connection:use` of the **account**. It is checked before the connection is looked up, so an account that lacks it
   gets `403 forbidden`: a `404` after a change of roles means the key is not the account you think it is.
   A name that no connection can have (an upper-case letter, a forbidden character) is answered `404` before this check.

A connection that does not exist and one that does not admit the account answer alike on purpose. The operator's log
line of the request ID says which (`refusal`: `unknown` or `not_admitted`).

A failure after the status of the API's answer was sent (the API stalls or breaks, the maximum duration passes) cuts the
connection: the answer is incomplete, and no second status follows.

### Redirects

A `3xx` of the API is returned with its `Location` as the API sent it; Pandokos follows none. **Turn off automatic
redirects in your client.** The `Location` is an address of the external API: a resource under the connection's base has
to be asked through the connection again, where the credential is added, and some clients send their `Authorization`
header, here your Pandokos key, to the new host.

### Limits and timeouts

| Key (`credential-broker.call.…`) | Default | Effect |
|---|---|---|
| `timeout` | `60s` | From the forward to the headers of the answer, the sending of your body included; then `504` |
| `max_duration` | `5m` | The whole call, streaming included |
| `max_request_body_bytes` | 10 MiB | Larger bodies get `413` |
| `max_concurrent` | `128` | Calls in flight in one instance; one more gets `503` with `Retry-After: 1` at once, nothing is queued |

`upstream.connect_timeout` bounds the connection and the TLS handshake. There is no idle timeout inside a body. Your own
connection to Pandokos gets the same bound: a few seconds after `max_duration` it is no longer read or written, so send
your body and read the answer within it. These bounds are tested over HTTP/1.1. The answer has no size limit. Pandokos
retries nothing. The limits of the gateway (requests, tokens, budgets) do not apply to these calls.

### Revoking

A change of a connection, of its credential or of its access takes effect at its commit in every instance, and within
`cache.credential_ttl` (30 s by default, at most 60 s) even when notifications are not delivered. Disabling a key or
taking a role away works as for inference. A call already forwarded ends with the credential it was given.

### The record of every call

Before the credential is used, Pandokos writes one row in the tenant's table `connection_call`: the time, the request
ID, the connection (ID and name), the service account (ID and name), the key or subject mapping, and the method. It
holds no path, no query, no body and no outcome: how the call ended is in your answer and, by the request ID, in the
operator's line `brokered call`. A call that was refused before (401 to 409, 503 for no free place) has no row; one that
failed afterwards (413, `destination_not_allowed`, 502, 504) has one. When the row cannot be written, the call is
refused with `503` and nothing is sent. No operation of the API reads these rows yet. They are deleted with the tenant.

The operator's log, traces and metrics name no tenant, account, key, connection, host, path or query
([log reference](../reference/logs.md#credential-broker), [metrics reference](../reference/metrics.md)).

## 11. What it does not do

- **It does not read bodies.** An API that writes the credential it received into the body of an answer (an echo or
  debug endpoint), or that answers with a credential of its own (a token endpoint), gives it to the caller. Do not point
  a connection at such an endpoint, and use the base path to narrow what can be called.
- **It recognises an echo in a header only** as the secret or the injected value, plain or percent-encoded; another
  encoding passes. When an answer says `Connection: close`, the other headers its `Connection` names are returned,
  because the HTTP library drops that header before Pandokos sees it.
- **It does not take a header for a credential by its meaning.** A header of another name that the API reads as one
  passes, to the connection's address.
- **No cookies:** `Cookie` is not forwarded and `Set-Cookie` is not returned, so APIs that work by session are not served.
- **No protocol upgrade, no retry, no transformation, no limits per connection.**
- **It does not check names behind a proxy:** the proxy must refuse internal destinations (section 10).
- A connection with a private address is reached without the proxy, and only inside the listed networks.
- An API that reads a path in a way Pandokos does not foresee (another character as a separator, say) could be led out
  of the base path inside its own host; the credential still goes to that host only.


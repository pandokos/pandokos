# Mutual TLS: client certificates on the inference listener

A workload can authenticate to the inference API with a **client certificate** instead of a virtual key or a
token. The certificate proves who the workload is; Pandokos maps that identity to a service account of one
tenant, and the request is that service account's from then on, with its roles and limits, like a request
authenticated by a key. The certificate is bound to the connection it is presented on, so a copy of the request
is worth nothing without the private key: this is the sender-constrained way to call the gateway, which a bearer
key or a token is not. The decisions are [ADR 0086](../adr/0086-mutual-tls-authorities-certificate-scopes-and-mappings.md)
(and [ADR 0005](../adr/0005-data-plane-authentication.md), point 3, which it refines).

## 1. The two keys, and what is data

| What | Where | Who changes it |
|---|---|---|
| **Which authorities are trusted** | The file named by `listeners.inference.tls.client_ca_file`, read when `serve` starts | The operator, with a rolling restart. It is platform configuration because it decides who can authenticate at all, before any tenant is known |
| **The longest validity of a client certificate** | `listeners.inference.tls.client_max_lifetime` (default `0`: no bound; otherwise 1 minute to 8760 hours) | The operator |
| **Which identities belong to which tenant** | Certificate scopes: data, written by the platform | A platform administrator (`certificate_scope:write`) |
| **Which identity acts as which service account** | Certificate mappings: data, written by the tenant | A tenant administrator (`certificate_mapping:write`) |

The file is a PEM bundle of one or more authorities. `serve` refuses a file that cannot be read, holds no
certificate, holds a certificate that is not an authority, or holds one that is not valid yet or any more; it
warns 14 days before an authority expires (`client certificate authority expires soon`) and says
`client certificates accepted` (`listener`, `authorities`) when mutual TLS is on. The setting needs the listener's own
certificate and key (`cert_file`, `key_file`): there is no mutual TLS on a listener in clear text. Only the
inference listener asks for a client certificate; the administration and health listeners never do.

The listener **asks** for a certificate and does not **require** one: a caller without one connects as before and
uses a key or a token, so one listener serves all three. A caller that presents a certificate must present one that
chains to the bundle and has the client-authentication usage, or the TLS handshake fails and no request is read.

## 2. Passthrough or direct only

**TLS must end at Pandokos** for a client certificate to count. The certificate is read from the TLS connection that
the gateway terminated, and from nowhere else. No header is ever read as a certificate (`Client-Cert`,
`X-Forwarded-Client-Cert`, `X-SSL-Client-Cert` and the like are ordinary headers that are neither believed nor
forwarded to a provider): a header is safe only if the gateway could prove who set it, and with passthrough it does
not have to.

| In front of the gateway | Keys and tokens | Client certificates |
|---|---|---|
| Nothing, a layer-4 balancer (TCP), or a proxy in TLS passthrough that routes by server name | yes | **yes**: the handshake is with the gateway |
| A proxy that ends TLS and opens its own connection (the references of the [load balancer guide](load-balancer.md) as shipped) | yes | **no** |

**Warning.** If a proxy that ends TLS presents its own certificate to the gateway, that certificate is the proxy's
identity and nothing else. Do not map it: a mapping for it would make every caller behind the proxy the same
service account. A service mesh that puts its own certificate on every connection is the same case, and is
harmless as long as the callers keep using explicit credentials (section 5).

A platform that wants both an L7 entry for keys and mutual TLS runs two entry points onto the same gateways: the
ingress or the terminating frontend, and a passthrough entry on a second host. The reference edge of the
[cells guide](cells.md#5-the-bridge) has both frontends. The health check of a passthrough balancer uses the health
listener, which needs no certificate.

## 3. Identities

The identity of a certificate is read from its names, never from its subject and never from a fingerprint, so that
it survives the renewal of the certificate:

1. With **one URI name**: that name. More than one is refused (`ambiguous_identity`); a SPIFFE X.509 SVID has exactly
   one. Scheme and host are put in lower case, the path stays as it is. A URI with user information, a port, a
   query or a fragment, or longer than 2048 bytes, is refused (`identity_not_acceptable`).
2. Otherwise with **one DNS name**: that name in lower case, without a trailing dot. More than one is refused
   (`ambiguous_identity`); a wildcard name is refused (`identity_not_acceptable`).
3. Otherwise there is no identity (`no_identity`). The subject's common name is never an identity.

A SPIFFE ID is a URI identity, `spiffe://trust-domain/path`, and nothing is special about the scheme.

## 4. Scopes and mappings

Two levels, because a certificate names no audience: without the first, a tenant could claim another's workload.

**A certificate scope** is the platform's statement that a range of identities belongs to a tenant. A scope has a
`kind` (`uri` or `dns`) and a `pattern`:

- an exact identity, or
- for `uri`, a prefix that ends in `/`, which covers every URI under it, or
- for `dns`, a suffix that starts with `.`, which covers every name under it.

Patterns are lower case, with no space, no wildcard, no port, query or fragment. **Scopes cannot overlap**: the
database refuses a scope that covers an identity another scope covers, so an identity belongs to at most one tenant.
(A bare domain is not under its own suffix: the scope `.example.org` does not cover `example.org`.) The platform
disables a scope with `enabled: false`, and deletes one that has no mappings. The tenant reads the scopes it was
given and no other.

```sh
pandokos certificate-scope create --tenant 0194... --kind uri \
    --pattern spiffe://example.org/ns/payments/ --description "payments namespace"
```

**A certificate mapping** is the tenant's statement that an identity acts as one of its service accounts. It lies in
a scope of the tenant (the identity must be covered by it), names the service account, and is exact: there are no
patterns in a mapping, because patterns are the usual source of over-broad trust.

```sh
pandokos certificate-mapping scopes --tenant 0194...        # the scopes the platform gave the tenant
pandokos certificate-mapping create --tenant 0194... --scope 0195... \
    --identity spiffe://example.org/ns/payments/sa/batch --service-account batch --description "nightly batch"
```

Creating a mapping is subject to the rule against escalation, as for a subject mapping: the caller must itself
hold every permission of the service account it maps to. The identity `spiffe://example.org/ns/payments/sa/batch`
above is the SPIFFE ID of the workload `batch` of the namespace `payments`; the platform gave the tenant the
scope `spiffe://example.org/ns/payments/`, and the tenant mapped one identity of it. Both can also be written in the
[declarative document](declarative.md) (`certificate_scopes`, `certificate_mappings`) and are in the tenant
export.

## 5. Which credential wins

The request's native credential header is read as always.

| The request carries | A verified client certificate | Authenticated by |
|---|---|---|
| A key or a token | present or not | The key or the token alone. A wrong one is refused: the certificate is never a fallback |
| No credential, or the literal `client-certificate` | present | The certificate |
| No credential, or `client-certificate` | absent | Refused (`malformed`; `no_certificate` for the literal) |

An **explicit credential always wins** over an ambient one. This keeps a mesh that puts its own certificate on every
connection from changing who a key holder is, and makes the certificate path something a caller asks for. The
literal exists because the provider SDKs refuse an empty key: the whole client-side change is
`api_key="client-certificate"` with an HTTP client that holds the certificate. With the OpenAI SDK for Python:

```python
import ssl, httpx, openai

ctx = ssl.create_default_context(cafile="/etc/pandokos/ca.pem")        # the authority of the listener's certificate
ctx.load_cert_chain("/run/workload/tls.crt", "/run/workload/tls.key")   # the workload's certificate and key
client = openai.OpenAI(
    base_url="https://acme.llm.example.com/openai/v1",
    api_key="client-certificate",
    http_client=httpx.Client(verify=ctx),
)
```

The Anthropic SDK takes the same `http_client` and the same literal. In Node the SDKs take a `fetch`, which a
`https.Agent` with `cert`, `key` and `ca` can back. The test suite exercises both families in Go, Python and
TypeScript (`test/sdk`).

## 6. What is checked, and the reasons

For a request that the certificate authenticates: the validity (`NotBefore` to `NotAfter`) at this request and
`client_max_lifetime`; the identity; the scope that covers it; the pin of a [silo](cells.md); the mapping and its
service account, with the checks keys and tokens share (disabled account, not valid yet, expired). The principal is
the service account's with every one of its roles, no scope restriction, no model list and no pinned credential,
as for a token. Nothing is trusted to be done once: the validity is checked on **every request**, not only at the
handshake, so a connection kept open past `NotAfter` stops authenticating.

| Reason | Meaning |
|---|---|
| `no_certificate` | The literal `client-certificate` was sent without a verified certificate on the connection |
| `certificate_expired` | The certificate is not valid now (a connection kept open past `NotAfter`) |
| `lifetime_too_long` | The certificate's validity is longer than `client_max_lifetime` |
| `ambiguous_identity` | More than one URI name, or none and more than one DNS name |
| `identity_not_acceptable` | A name the table could not hold: a port, a query, a wildcard, a character that is not allowed |
| `no_identity` | No URI name and no DNS name |
| `scope_unknown` | No enabled scope covers the identity. No tenant is known: nothing is audited |
| `identity_not_mapped` | The scope's tenant has no mapping for the identity |
| `tenant_not_pinned` | A [silo](cells.md) was reached by an identity of another tenant |

The caller sees only `401` in the family's `unauthenticated` error, whichever the reason. The reason is in the
log line `authentication failed`, in the metric `pandokos.authn.attempts` (attributes `pandokos.authn.kind`
`certificate`, the result `failed` and the reason) and, from `identity_not_mapped` on, in the tenant's audit log as `auth.failure` on the
resource `certificate_scope`, with the reason, the listener and the identity: the tenant can see who tried. The
identity is in no log line, no metric and no span ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)).

## 7. Revocation and rotation

There is no revocation list and no OCSP: a fetch at the handshake would be a new dependency and a new way to fail.
Workload certificates are short-lived by design; what ends access is the following.

| Event | Control | Bound |
|---|---|---|
| A workload's certificate is renewed | Nothing to do: the mapping names the identity, not the certificate | None |
| A workload must lose access | Delete its mapping, or disable its service account | `cache.principal_ttl`, as for a key: the notification first, the cache lifetime at the latest |
| A tenant's whole range must stop | The platform disables the scope (`enabled: false`) | The same |
| A certificate is stolen | Its remaining life, unless the mapping is deleted; `client_max_lifetime` refuses long-lived certificates at all | The certificate's `NotAfter` |
| An authority is compromised or retired | Remove it from the bundle and restart (a rolling restart) | The restart |
| An authority is replaced | Add the new one to the bundle and restart, re-issue the certificates, remove the old one and restart | None: both are accepted in between |

The bundle is read at start, like the listener's own certificate; the chart mounts it from a Secret or a ConfigMap
(`tls.inference.clientCA`, [Kubernetes guide](kubernetes.md#7-ingress)) and a change of its content is a rolling
restart.

## 8. What is recorded where

- **The ledger.** A request authenticated by a certificate is recorded with `principal_kind` `service_account`,
  `principal_id` the service account and `key_id` the **certificate mapping's ID**. A virtual key's ID is not a
  UUID, so the two cannot be confused ([usage guide](usage.md)).
- **The tenant's audit log.** `certificate_mapping.create` and `certificate_mapping.delete`, and the `auth.failure`
  rows described above.
- **The platform's audit log.** `certificate_scope.create`, `certificate_scope.update` and `certificate_scope.delete`.
- **Logs, metrics, spans.** Reasons and counts, never an identity.

## 9. What is not there

Client certificates on the administration listener (administrators use sessions, keys and tokens); limits or model
lists of a mapping (the service account already carries them); revocation lists and OCSP; reload of the bundle
without a restart; pinning by fingerprint; a forwarded-certificate header; a principal kind of its own.

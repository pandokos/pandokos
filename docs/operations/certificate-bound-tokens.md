# Certificate-bound tokens

A workload that holds a certificate from your private authority can have its tokens **bound** to that certificate
(RFC 8705, requirement IAM-16): the identity provider puts the thumbprint of the certificate in the token, and Pandokos
accepts the token only on a connection that proves possession of that certificate. A copy of the token is then worth
nothing without the private key. This page says what that is and is not, what you need before you start, how to turn
it on, what is checked on each request, a reference configuration with Keycloak and a private authority, how to rotate
and end access, which identity providers bind tokens, and how to read a refusal. It applies from sprint 8.4
([ADR 0087](../adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md), which supersedes
[ADR 0086](../adr/0086-mutual-tls-authorities-and-identity-mapping.md)). It builds on the [tokens guide](tokens.md).

## 1. What it is and what it is not

- **A token bound to a certificate.** The token is a JWT from a trusted issuer, as in the [tokens guide](tokens.md).
  It carries `cnf`, the confirmation claim, with the member `x5t#S256`: the SHA-256 thumbprint of the DER certificate,
  base64url without padding. Pandokos still validates the token as before and then, as the last step, checks the
  connection's certificate against it.
- **The certificate is never a credential.** A request with a certificate and no key or token is refused, whatever
  the connection carries. The certificate identifies nobody to Pandokos: the token's subject does, through the subject
  mapping and the service account you already configured. No identity is read from the certificate's names, no scope or
  mapping of certificates exists, and nothing about the certificate is logged.
- **Tokens only.** A virtual key is a bearer secret issued by Pandokos and is never bound; a key presented on a
  connection with a certificate behaves as without one.
- **What it answers.** A stolen token. Without the matching private key the thief cannot complete the handshake with the
  certificate the token names, and a certificate of another workload, even of the same authority, does not match the
  thumbprint. What it does not answer: a stolen token *and* the workload's private key, and a stolen client secret at
  the identity provider (section 5 says how to narrow that).
- **Pandokos never issues certificates.** They come from your private authority (cert-manager, SPIRE, step-ca, Vault PKI
  or any other), one certificate per workload.

## 2. Before you start

1. **TLS must end at Pandokos.** The certificate is read from the TLS connection that the gateway terminated, and from
   nowhere else. No header is ever read as a certificate (`Client-Cert`, `X-Forwarded-Client-Cert`, `X-SSL-Client-Cert`
   and the like are ordinary headers that are neither believed nor forwarded to a provider).

   | In front of the gateway | Keys and unbound tokens | Bound tokens |
   |---|---|---|
   | Nothing, a layer-4 balancer (TCP), or a proxy in TLS passthrough that routes by server name | yes | **yes**: the handshake is with the gateway |
   | A proxy that ends TLS and opens its own connection (the references of the [load balancer guide](load-balancer.md) as shipped) | yes | **no**: the gateway sees the proxy's certificate, so a bound token is `certificate_missing` or `certificate_mismatch` |

   A platform that wants both an L7 entry for keys and a passthrough entry for bound tokens runs two entry points onto
   the same gateways, one that ends TLS and a passthrough entry on a second host ([load balancer
   guide](load-balancer.md#passthrough-for-certificate-bound-tokens), [cells guide](cells.md#6-certificate-bound-tokens-through-a-bridge)).
   The health check of a passthrough balancer uses the health listener, which asks for no certificate.
2. **The identity provider must bind tokens** (the table of section 7): it must put `cnf.x5t#S256` in the access token
   of the clients that present a certificate to its token endpoint.
3. **The workloads have certificates from a private authority**, with the client-authentication usage (or no
   extended key usage at all, which is accepted).
4. **The inference listener serves TLS itself** (`listeners.inference.tls.cert_file` and `key_file`, [TLS guide](tls.md)).

## 3. Turn it on

**The listener.** Set `listeners.inference.tls.request_client_certificate: true` (environment variable
`PANDOKOS_LISTENERS_INFERENCE_TLS_REQUEST_CLIENT_CERTIFICATE`, default `false`, an `installation` setting: set it on
every instance of a cell). The listener then asks callers for a client certificate and requires none: a caller without
one connects as before. The handshake proves only that the caller holds the private key; nothing about the certificate
is trusted at that point. The key is refused without the listener's own certificate and key. The log says `client certificates requested` at start. On the administration listener the same key is `listeners.admin.tls.request_client_certificate`; it also needs
`tokens.enabled` and `tokens.admin_listener` and, without it, a bound token is refused there. A bearer token on a platform
or organization account is a risk: set `require_certificate_binding` on the issuers of those accounts. In the Helm chart the
value is `tls.inference.requestClientCertificate` (`tls.admin.requestClientCertificate` for the administration listener; it needs `tls.inference.secret`;
`deploy/helm/pandokos/ci/bound-tokens.yaml` is the example; [Kubernetes guide](kubernetes.md#7-ingress)).

**The registration.** Each trusted issuer, an organization's or the platform's, has two members:

| Member | Meaning |
|---|---|
| `client_certificate_authorities` | The PEM bundle of the certificate authorities whose certificates a token of this issuer may be bound to: zero to eight, normally one, more only while an authority is rotated. Empty by default |
| `require_certificate_binding` | A token of this issuer without a certificate binding (`cnf.x5t#S256`) is refused. Default `false` |

*Command line.* The flags of `organization-issuer create`, `organization-issuer update` and `platform-issuer` are `--client-ca-file FILE`
(repeatable: the files together are the bundle), `--no-client-ca` (empty the bundle), `--require-certificate-binding` and
`--no-require-certificate-binding`:

```sh
pandokos organization-issuer update --organization acme-org --client-ca-file workload-ca.pem --require-certificate-binding ISSUER
```

`organization-issuer get` prints one `client_certificate_authority:` line per authority, with its subject, SHA-256 fingerprint
and `not_after`, and never the PEM.

*API.* `PATCH /v1/organizations/{organization}/token-issuers/{issuer}` (and `POST` to create; `PATCH /v1/platform-issuers/{issuer}`)
with `{"client_certificate_authorities": "<PEM>", "require_certificate_binding": true}`. The response carries the
bundle in a canonical form and a read-only `client_certificate_authority_info` with each authority's subject, SHA-256
fingerprint and validity. A tenant sees the flag of its organization's issuers (`getTokenIssuer`) and not their authorities.

*Declarative document.* `token_issuers` and `platform_issuers` take `require_certificate_binding` and
`client_certificate_authorities` ([declarative guide](declarative.md)); `export` writes them only when they are used.

**The rules**, each refused with a `400` (`invalid_request`) naming the member:

- the bundle holds only PEM blocks of type `CERTIFICATE`, without headers, with nothing but white space between them,
  and at most 65536 bytes and eight certificates;
- every certificate is a certificate authority (basic constraints), has a key of an accepted type and size, is valid
  now and is not a duplicate;
- `require_certificate_binding: true` needs at least one authority.

**An empty bundle trusts nothing, and no public authority is ever implied.** A bound token of a registration with no
authority is refused (`certificate_untrusted`); it never falls back to the system's trust store. Register the
authority that issues your workloads' certificates, or its intermediate: any certificate of the bundle is a trust
anchor, so an intermediate trusts only what it issued.

**Before an authority ends.** Once an hour each worker counts the enabled issuers that have an authority that ends within 30 days, and
those that have one that has ended; an issuer with one of each counts in both. Issuers of a suspended or closing organization
count too. The gauge `pandokos.issuers.authorities` (M114) has the numbers by scope, platform or organization, and the worker
logs `issuer authorities near expiry` once an hour while one is not zero. Every worker reports the whole installation, so an
alert takes the maximum and not the sum ([telemetry guide](telemetry.md)). Neither names an issuer. The platform finds its own by
`not_after` in `platform-issuer list -o json`. For an organization's, the operator sees only that there is one: the organization
reads `not_after` of its own issuers and is not notified. Add the new authority beside the old one before it ends.

The permission is the issuer's own write permission (`organization_issuer:write`, or `platform_issuer:write`); there is no new
permission. A change of either member is audited as `organization_issuer.update` or `platform_issuer.update` with the member
names and the SHA-256 fingerprints of the authorities, and takes effect within `cache.principal_ttl`.

Loosening the binding (`require_certificate_binding` set to `false`) or adding an authority to an organization issuer needs
`organization_issuer:write` and no permission of the service accounts mapped to the issuer. The change is recorded in the
organization's audit log. The audit log of a tenant whose accounts are mapped to the issuer has no row of it.

## 4. What is checked on each request

A token is validated as in [the tokens guide](tokens.md#4-what-is-checked-in-order), steps 1 to 13. Binding is step 14,
last, so that every failure names the tenant, the registration and the verified subject and is audited in the tenant's
log. The listener's connection state gives the certificate the client sent (leaf first), unverified.

| Token | Registration | Connection | Outcome |
|---|---|---|---|
| unbound (no `cnf`, or a `cnf` without `x5t#S256`) | does not require binding | anything | accepted, as before; the usage record says `certificate_bound: false` |
| unbound | requires binding | anything | `certificate_binding_required` |
| bound | any | no certificate | `certificate_missing` |
| bound | any | a certificate whose SHA-256 differs from `x5t#S256` | `certificate_mismatch` |
| bound | any | the matching certificate, not valid now (no clock skew) | `certificate_expired` |
| bound | no authority | the matching certificate | `certificate_untrusted` |
| bound | has authorities | the matching certificate does not chain to one of **that registration's** authorities for client authentication | `certificate_untrusted` |
| bound | has authorities | the matching certificate chains to one of them | accepted; `certificate_bound: true` |

In words: a bound token is verified whether or not the registration requires binding; the flag only decides about
unbound tokens. A `cnf` that is not an object, or an `x5t#S256` that is not 43 characters of unpadded base64url
decoding to 32 bytes, is refused as `malformed`: a bound-looking token never degrades to an unbound one. The chain is
verified on every request, against the authorities of the token's own registration and of no other (authorities of
different registrations are never merged), with the client-authentication usage and the current time; intermediates
come from the connection (at most eight). Nothing is checked about the names in the leaf. A leaf with an extended key
usage that does not include client authentication is refused; a leaf with none is accepted. Nothing is cached: the
check is one hash and, typically, one or two signature verifications.

On the **administration listener** (`tokens.admin_listener`) a certificate is requested only with
`listeners.admin.tls.request_client_certificate` (section 3; sprint 13.2): then the same check applies there, to the
tokens of platform, organization and tenant accounts. Without the key a bound token is `certificate_missing` there. A
bound token is never accepted as a bearer token on any listener.

The caller always receives the family's `401`, the same as for an unknown key; it cannot tell a wrong certificate from a
wrong token. The reason is in the log and the audit row.

## 5. Reference configuration: Keycloak and a private authority

What was run: **Keycloak 26.8.2 in the test rig** (`test/idp`), end to end, with an authority of the rig. The cert-manager
and step-ca fragments below are configuration examples and were **not run by the project**.

**The identity provider (Keycloak).** Start it asking for a client certificate and trusting your private authority
only (`--https-client-auth=request --https-trust-store-file=/path/to/workload-ca.pem`: `request` asks and does not
require, so the clients that do not present a certificate keep working). Its discovery document then says
`tls_client_certificate_bound_access_tokens: true` and lists `tls_client_auth`. For each client that should bind:

- turn on *OAuth 2.0 Mutual TLS Certificate Bound Access Tokens Enabled* (the client attribute
  `tls.client.certificate.bound.access.tokens` set to `true`). A client with that attribute gets a token only when its
  request to the token endpoint carries a certificate (`invalid_request` otherwise), and the token carries
  `cnf.x5t#S256` of that certificate;
- prefer the client authenticator *X509 Certificate* (`tls_client_auth`), with the subject of the workload's
  certificate and the subject of the authority that issued it. The client then has no secret, and proves itself by its
  certificate, which is the certificate the token is bound to. With the alternative, a client secret, whoever steals the
  secret can obtain a token bound to *their own* certificate, as far as Keycloak's trust store accepts it; the
  certificate must then also chain to the registration's authorities at Pandokos, which is the control that remains, and
  the reason to prefer `tls_client_auth` (TM-83).

Register the issuer in Pandokos as usual, with the authority:

```sh
pandokos organization-issuer create --organization acme-org --name keycloak --issuer https://sso.example.org/realms/acme \
    --audience https://llm.example.org --subject-claim azp --client-ca-file workload-ca.pem \
    --require-certificate-binding
pandokos subject-mapping create --tenant acme --issuer ISSUER --subject workload-a --service-account agent
```

**The authority.** One authority per customer environment, with the client-authentication usage on the workloads'
certificates. With cert-manager, a `ClusterIssuer` of kind CA backed by a secret you created, and a `Certificate` per
workload:

```yaml
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata: {name: workload-ca}
spec:
  ca: {secretName: workload-ca-key-pair}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata: {name: workload-a, namespace: agents}
spec:
  secretName: workload-a-tls
  commonName: workload-a
  duration: 24h
  renewBefore: 8h
  usages: [client auth]
  issuerRef: {name: workload-ca, kind: ClusterIssuer}
```

With step-ca, a certificate for the workload from the authority's provisioner (the `x5c` or ACME provisioner of your
deployment); its root certificate is the bundle to register:

```sh
step ca certificate workload-a workload-a.crt workload-a.key
step ca root workload-ca.pem
```

SPIRE and Vault PKI are equivalent: any source of per-workload certificates whose authority you can export as PEM.

**The workload.** Obtain the token over mutual TLS, then call Pandokos with the same certificate. With `curl`:

```sh
TOKEN=$(curl -sS --cacert idp-ca.pem --cert workload-a.crt --key workload-a.key \
    https://sso.example.org/realms/acme/protocol/openid-connect/token \
    -d grant_type=client_credentials -d client_id=workload-a | jq -r .access_token)
curl -sS --cacert pandokos-ca.pem --cert workload-a.crt --key workload-a.key \
    https://llm.example.org/openai/v1/chat/completions \
    -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
    -d '{"model":"gpt-4.1","messages":[{"role":"user","content":"hello"}]}'
```

With the SDKs, the token is the API key and the HTTP client carries the certificate. Python, with both families (the
client does not combine `verify=<file>` with `cert=`, so the authorities and the certificate go into one context):

```python
import ssl, httpx, openai, anthropic

ctx = ssl.create_default_context(cafile="pandokos-ca.pem")
ctx.load_cert_chain(certfile="workload-a.crt", keyfile="workload-a.key")
http = httpx.Client(verify=ctx)

oai = openai.OpenAI(base_url="https://llm.example.org/openai/v1", api_key=TOKEN, http_client=http)
ant = anthropic.Anthropic(base_url="https://llm.example.org/anthropic", api_key=TOKEN, http_client=http)
```

The Go SDKs take an `*http.Client` whose `tls.Config` has `Certificates`, and the TypeScript SDKs a `fetch` over a
`node:https` agent with `cert` and `key`; the suites of `test/sdk` hold working examples of both. A token lives
for the identity provider's lifetime (minutes): fetch a new one before it ends, over the same certificate.

## 6. Rotation and revocation

- **Renewing a workload's certificate.** A new certificate has a new thumbprint, so the tokens issued for the old one
  are `certificate_mismatch` with the new one. Renew, then fetch a new token (a workload that renews before the
  lifetime of its token ends fetches the next token over the new certificate).
- **Replacing an authority.** Add the new authority to the bundle (`--client-ca-file` for both files), issue the new
  certificates, then remove the old authority (`--client-ca-file` with the new one only). Both are accepted in
  between. Look at `not_after` of each authority (`organization-issuer get`) before it passes: an expired authority makes the
  chain `certificate_untrusted`, and the API refuses to save a bundle that holds an expired one.
- **Ending access.** In order of speed: delete the subject mapping, disable the service account, disable the issuer or
  remove the authority (each takes effect within `cache.principal_ttl`, at once where notifications arrive); set
  `--require-certificate-binding` to refuse every unbound token of the issuer. A token that is bound is also bounded by
  its own lifetime, and by `tokens.max_lifetime`.
- **There is no revocation list and no OCSP.** The certificate's validity is checked on every request; its revocation
  is not. Short certificate lifetimes, the controls above and the lifetime of the token are what bounds a stolen
  pair.

## 7. Identity providers

Evidence of 2026-12-05, from the test rig:

| Provider | Version | Binds tokens | Evidence |
|---|---|---|---|
| Keycloak | 26.8.4-2 | yes | discovery: `tls_client_certificate_bound_access_tokens: true`, `tls_client_auth`; verified end to end (`test/idp`) |
| Ory Hydra | v26.2.0 | no | discovery does not advertise it; mutual TLS requests closed as not planned upstream. Supported without binding |
| authentik | 2026.11.1 | no | discovery does not advertise it; feature request goauthentik/authentik#22370 is open. Supported without binding |

Hydra and authentik remain supported: their tokens are accepted as before, and refused (`certificate_binding_required`)
when their registration requires binding, which the rig tests. Any other provider that issues JWT access tokens with
`cnf.x5t#S256` works without a change in Pandokos; it is not tested by the project. A change of a provider's version
is a change of this table: the test rig checks the discovery documents.

## 8. Troubleshooting

The reason is in the log line `authentication failed` (field `reason`) and, when the tenant is known, in the tenant's
audit log (or the organization's or the platform's, for an identity that is no tenant's; `auth.failure` on `token_issuer`, detail `reason`, `listener`, `issuer_scope`, `subject`). Neither has a
thumbprint, a name or an authority of the certificate.

| Reason | Meaning | What to do |
|---|---|---|
| `certificate_binding_required` | The registration requires binding and the token has no `cnf.x5t#S256` | Make the identity provider bind the client's tokens (the client attribute, a certificate on the token request), or clear the flag |
| `certificate_missing` | The token is bound and the connection carries no client certificate: the listener key is off, TLS ended before Pandokos, the request came to the administration listener while `listeners.admin.tls.request_client_certificate` is off, or the client sent none | Set the key; pass TLS through; give the client its certificate and make its HTTP client send it |
| `certificate_mismatch` | The connection's certificate is not the one the token is bound to (a stolen token, or a certificate renewed after the token was issued) | Fetch a new token after renewing the certificate; check that the same certificate is used for both requests |
| `certificate_expired` | The connection's certificate is not valid now | Renew the certificate; check the workload's clock |
| `certificate_untrusted` | The certificate does not chain to an authority of the token's registration, for client authentication; or the registration has no authority | Register the authority (or the intermediate); send the chain; check the certificate's usage and that no authority has expired |

**Before you set the flag**, watch `pandokos.authn.attempts` ([metrics reference](../reference/metrics.md)): an accepted
token carries `pandokos.authn.binding`, `certificate` or `none`, so you can see the share of tokens that are still
unbound. The usage record of each request says `certificate_bound` ([usage guide](usage.md)).

The check costs little: 0.17 ms at the median on a kept connection, 0.34 ms with a new connection for each call. A new
connection costs far more than the check, so clients should keep theirs
([performance guide](performance.md#3-what-a-call-costs)).

## 9. What is not there

- **Bound virtual keys.** A key is never bound to a certificate.
- **DPoP**, HTTP message signatures and token exchange inside the proxy.
- **Forwarded certificates**: no header is read as a certificate, with or without a proxy.
- **A certificate as a credential on the administration listener**: it is requested for bound tokens only (section 3).
- **Revocation lists and OCSP**, and a cache of verified chains.
- **Introspection** of tokens: Pandokos validates JWTs only, so a `cnf` in an introspection response never arises.
- **Certificates as a credential.** A certificate without a token authenticates nobody, and is not mapped to an
  identity: sprint 8.3 had that, and sprint 8.4 removed it ([ADR 0087](../adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md)).

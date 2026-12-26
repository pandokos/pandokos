# 0087. Certificate-bound tokens and certificate authorities per issuer

- Status: accepted
- Date: 2026-12-05

**Supersedes** [ADR 0086](0086-mutual-tls-authorities-and-identity-mapping.md). **Refines**
[ADR 0005](0005-data-plane-authentication.md) point 3 (the sender-constrained path) and
[ADR 0045](0045-trusted-token-issuers.md) (what a registration holds). Requirements IAM-15 and IAM-16 (rewritten and
promoted); sprint 8.4.

## Context

Sprint 8.3 made a client certificate a credential of its own: platform-written scopes said which identities belong to
which tenant, tenant-written mappings said which identity acts as which service account, a literal stood in for the key
that SDKs insist on, and a rule said an explicit credential beats the certificate. One installation-wide file said
which authorities to trust. It worked, but it put a public key infrastructure in the place of the credential system
that already exists (keys and tokens, each with an owner, a mapping, a service account and an audit trail) and needed
four inventions to hold together: scopes, mappings, the literal and the precedence rule. The maintainer judged it
wrong on 2026-12-05.

What the requirement asks for is smaller and older: IAM-16, access tokens bound to the client certificate (RFC 8705).
The identity provider authenticates the workload, issues a token that names the thumbprint of the workload's
certificate, and the resource server accepts the token only on a connection that proves possession of that
certificate. Pandokos already trusts tokens through the issuer's signing keys (ADR 0045); binding adds a check, not a
credential. Nothing in it needs a scope, a mapping, a literal or a precedence rule, because the token already says who
the caller is.

## Decision

1. **A client certificate is never a credential.** The scopes, mappings, their operations, permissions, commands,
   declarative and export kinds, the literal, the precedence rule, the identity read from a certificate's names, the
   authentication reasons and the metric kind of the certificate path are removed without a trace in the product. Only
   tokens are bound; virtual keys are never bound (a key is a bearer secret held by Pandokos, and the workload that
   holds one has no identity provider to bind it).
2. **Migration `0020` drops what `0019` created and is not additive.** It declares `compatible-from 20`. That costs
   nothing: no released binary was built for schema 18 or 19, and v0.3.0 cannot roll onto any newer schema, so no
   upgrade path loses anything. Migration `0019` is not edited (ADR 0026).
3. **The trusted authorities belong to the issuer.** Each registration of a trusted issuer, tenant-bound or
   platform-level, gains `require_certificate_binding` (default off) and `client_certificate_authorities`: a PEM
   bundle of zero to eight certificate authorities, held in a column, at most 65536 bytes. Normally one; more only
   during a rotation of the authority. No public authority is ever trusted automatically, and an operator may add any
   authority explicitly. Saving the flag with no authority is refused.
4. **The listener only requests a certificate.** `listeners.inference.tls.request_client_certificate` (default off,
   needs the listener's own certificate) makes the handshake ask for a client certificate and require none, with no list
   of acceptable authorities: which authorities apply is not known before the token is read. The handshake then proves
   possession of the private key and nothing else. The chart value is `tls.inference.requestClientCertificate`.
5. **The chain is verified on every request against the authorities of the token's own registration, and is never
   cached.** Verification is one hash and, typically, one or two signature checks, the order of the token's own
   signature check. Authorities of different registrations are never merged.
6. **The binding check is the last step of the token path**, after the subject mapping and the service account, so that
   every failure names the tenant, the registration and the verified subject and is audited in the tenant's log, for
   both kinds of registration. The earlier steps answer first: an unmapped subject with a wrong certificate is
   `subject_not_mapped`. The order changes nothing about what is accepted.
7. **`cnf.x5t#S256` is enforced whenever it is present.** A malformed `cnf` is refused as `malformed`, so a
   bound-looking token never degrades to an unbound one; a `cnf` without `x5t#S256` (for instance only `jkt`) is an
   unbound token, because other confirmation methods are not implemented.
8. **The certificate is taken from the TLS connection Pandokos ended, and from nowhere else.** No header is read as a
   certificate: a header is safe only if the gateway could prove who set it, and with passthrough it does not have to.
9. **The maximum lifetime of a client certificate, a key of 8.3, is removed with the installation-wide authority file.** It bounded a credential that is
   gone. The token's lifetime bounds what a stolen token and its certificate can do, and certificate lifetimes are the
   private authority's policy.
10. **The administration listener never asks for a certificate.** A bound token is `certificate_missing` there, and a
    token of a registration that requires binding is refused as well. A bound token is never accepted as a bearer token
    on any listener. *Replaced by sprint 13.2: with `listeners.admin.tls.request_client_certificate` the listener
    requests one; see the history.*
11. **No revocation list and no OCSP.** The controls are the token's lifetime, the subject mapping, the service account,
    the registration's authorities and the flag. A fetch at the handshake would be a new dependency and a new failure
    mode.
12. **A leaf is verified for client authentication with the semantics of `crypto/x509`:** an extended key usage, when
    present, must include client authentication; a leaf with none is accepted (RFC 5280; cert-manager issues such
    certificates by default). A registered authority may be an intermediate, which then trusts only what it issued.
13. **No new permission:** the issuer's write permission writes both members. The six permissions of the certificate
    credential go.
14. **A tenant sees the flag of a platform-level registration that lists it, not its authorities.** The tenant must
    know that its tokens need binding; the authorities are the platform's configuration.
15. **The ledger gains one nullable boolean, `usage_record.certificate_bound`,** `true` or `false` for a request
    authenticated by a token and `NULL` otherwise, shown by the usage record of the API and the tenant export. A new
    principal kind would have split every report.
16. **Binding is supported and tested end to end with Keycloak 26.8.2;** Ory Hydra v26.2.0 and authentik 2026.8.7 do not
    advertise the capability (checked on 2026-12-05 with the test rig) and stay supported without binding: their tokens
    are accepted as before and refused when their registration requires binding.
17. **Nothing of a client certificate in telemetry** (ADR 0055): no log line, metric, span or error text carries a
    thumbprint, subject, name, serial number or authority. The audit log holds the reason and the subject of the token,
    and the SHA-256 fingerprints of authorities only on administrative changes. The metric of authentication attempts
    gains one attribute, `pandokos.authn.binding`, with the values `certificate` and `none`, on accepted tokens.

### What is checked, in order

The check is step 15 of the token path. `peer` is the certificate chain the client sent on the connection Pandokos
ended, unverified, leaf first.

| # | Condition | Outcome |
|---|---|---|
| 15.1 | the token is not bound and the registration does not require binding | accepted, not bound |
| 15.2 | the token is not bound and the registration requires binding | `certificate_binding_required` |
| 15.3 | the token is bound and no certificate is on the connection | `certificate_missing` |
| 15.4 | the SHA-256 of the leaf differs from the thumbprint in the token (constant-time comparison) | `certificate_mismatch` |
| 15.5 | now is before the leaf's start or not before its end | `certificate_expired` |
| 15.6 | the registration has no authority, or the chain does not verify against its authorities for client authentication | `certificate_untrusted` |
| | otherwise | accepted, bound |

A bound token is verified whether or not the registration requires binding: the flag only decides about unbound tokens.
The caller always receives the same `401` as for any other authentication failure; the reason is in the log and in the
audit row, never in the answer.

## Consequences

- TLS must end at Pandokos for a certificate to count: a proxy that ends TLS presents its own certificate, and every
  bound token behind it is refused. Unbound tokens and keys still pass through such a proxy.
- One identity provider is verified end to end (Keycloak). Another provider that issues JWT access tokens with
  `cnf.x5t#S256` works without a change in Pandokos; the project does not test it.
- A stolen bound token is worth nothing without the private key of the certificate it names. A stolen unbound token is
  still a bearer token, until the registration requires binding.
- An identity provider binds a token to whatever certificate its own trust store accepts, so a stolen client secret can
  yield a token bound to the thief's certificate. The certificate must also chain to the registration's authorities,
  which are the customer's private authority; the guide recommends client authentication by certificate at the provider.
- Migration `0020` is not additive (decision 2). The ledger has one more column.
- A change of the flag or of the authorities of a registration is an instant control (within `cache.principal_ttl`) and
  is audited with the fingerprints.
- The keys of rotation are the customer's: renewing a workload's certificate needs a new token, and replacing an
  authority is an add, a re-issue and a remove.
- Risks: an over-broad authority registered by whoever holds the issuer's write permission; the check costs one more
  signature verification on every bound request (sprint 10.1 measures it).

## Alternatives considered

**Keeping the certificate credential beside bound tokens.** Two ways to say who the caller is, with scopes, mappings, a
literal and a precedence rule to reconcile them; the certificate would have kept replacing the credential system.

**One installation-wide authority bundle.** Every issuer's workloads would be verified against the union of all the
authorities of the installation, so a certificate issued by one customer's authority could satisfy another issuer's
binding.

**Verifying the chain at the handshake with the union of all issuers' authorities.** It mixes issuers, and it leaks, by
which handshakes fail, which authorities exist. The token's issuer is known only after the request is read.

**DPoP.** A different proof-of-possession protocol, with a signed header per request, that no SDK sends and that adds a
parser and a replay cache; the workloads that want sender-constrained tokens already have certificates.

**A forwarded certificate.** Safe only with a proxy the gateway can prove, which it cannot.

**Binding keys.** A virtual key is issued by Pandokos and has no provider that could put a thumbprint in it.

## History

- 2026-12-05: proposed with sprint 8.4.
- 2026-12-10: accepted by the maintainer after review, for release v0.4.0.
- 2026-12-14: amended by sprint 13.2 ([ADR 0091](0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)): **the administration listener requests a client certificate, on request.** Decision 10 is replaced: `listeners.admin.tls.request_client_certificate` (default `false`; it needs TLS on the listener and `tokens.admin_listener`) makes the handshake of the administration listener ask for a client certificate and require none, as decision 4 does for the inference listener. A bound token of a platform or organization account (and of a tenant account, where `tokens.admin_listener` accepts it) is accepted there when the connection proves possession, verified against the authorities of the token's own issuer, last, as decision 6 says. Without the key a bound token is still `certificate_missing` on the administration listener, and a bound token is never a bearer token. Certificate binding applies to `organization_issuer` as to the other registrations. The guide states the risk of a bearer token on a platform or organization account and recommends `require_certificate_binding` for those issuers.
- 2026-12-26: the check of a bound token was measured: 0.17 ms at the median on a kept connection
  ([performance guide](../operations/performance.md#3-what-a-call-costs)).

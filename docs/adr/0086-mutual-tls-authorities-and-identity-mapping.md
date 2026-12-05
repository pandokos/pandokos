# 0086. Mutual TLS: authorities, certificate scopes and mappings

- Status: superseded by [0087](0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md)
- Date: 2026-12-04

Builds on [ADR 0045](0045-trusted-token-issuers.md) (the model the certificate tables follow) and
[ADR 0084](0084-the-pin-of-a-silo-cell-and-the-bridge.md). **Refines** [ADR 0005](0005-data-plane-authentication.md)
point 3 (mutual TLS as a third path behind the same principal). Requirement IAM-15; sprint 8.3.

## Context

ADR 0005 said callers may authenticate with keys, tokens and, for those who want it, mutual TLS, the certificate's
identity mapped to a service account. A certificate names no audience, which a token does, so which tenant an identity
belongs to has to be said somewhere; a TLS terminating proxy changes what the gateway can know; and an ambient
certificate (a service mesh) must not change who a key holder is.

## Decision

1. **Client certificates are optional on the inference listener** (`VerifyClientCertIfGiven`): one listener serves keys,
   tokens and certificates; a certificate that is presented is still verified at the handshake, against the configured
   authorities and with the client-auth usage.
2. **Trust anchors are a file named by configuration, read at start** (`listeners.inference.tls.client_ca_file`). They
   decide who can authenticate at all, before any tenant is known: platform configuration, changed by a rolling restart.
3. **The identity is the single URI name, else the single DNS name**, normalised; never the common name or a
   fingerprint. An identity must survive renewal; ambiguity is refused. A SPIFFE ID is a URI identity.
4. **An explicit credential always wins**; the certificate authenticates only a request with no credential or with the
   literal `client-certificate` (SDKs need a non-empty key). An ambient certificate never changes who a key holder is.
5. **Two levels.** The platform binds identities to a tenant (certificate scopes: exact, a URI prefix ending in `/`
   or a DNS suffix starting with `.`; the database refuses an overlap); the tenant binds an identity to a service
   account (certificate mappings: exact, in a scope of its own tenant, under the rule against escalation).
6. **The certificate comes from the TLS connection Pandokos ended; no header is read as one.** A header is safe only if
   the gateway can prove who set it; passthrough needs no such proof. The chart and the guides say where TLS must end.
7. **No revocation list and no OCSP.** Short lifetimes, instant controls (a mapping, a service account, a scope) within
   `cache.principal_ttl`, an optional `client_max_lifetime`, and the validity checked at every request. A fetch at the
   handshake is a new dependency and a new failure mode.
8. **No client certificates on the administration listener; no limits or model lists per mapping.** IAM-15 is about
   callers, and the service account already carries limits and roles.
9. **The ledger records a certificate request as `service_account` with the mapping's ID in `key_id`.** A new principal
   kind needs a check constraint replaced, which migration `0019` may not do and still roll.

## Consequences

- A workload authenticates without a bearer secret: the certificate is bound to the connection, so this is the
  sender-constrained path of the security model (TM-04).
- Passthrough or a direct connection is required; a terminating proxy supports keys and tokens only, and its own
  certificate must not be mapped.
- A tenant cannot claim another tenant's workload: the scope is the platform's.
- Rotating an authority is a rolling restart with both authorities accepted in between.
- Risks: an over-broad scope; the authority file written by the wrong person (both are the platform's).

## Alternatives considered

**Tenant self-service identities.** A tenant could claim any identity, including another tenant's workload.

**Authorities as data.** Whoever writes them decides who can authenticate at all, before any tenant is known.

**A forwarded-certificate header.** Safe only with a proxy the gateway can prove, which it cannot.

**Fingerprint pinning.** An identity would not survive renewal.

**Revocation lists and OCSP.** A new dependency and failure mode at the handshake.

**A principal kind of its own.** A check constraint would have to be replaced, which cannot roll.

## History

- 2026-12-04: proposed with sprint 8.3.
- 2026-12-05: superseded by [ADR 0087](0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md) (sprint 8.4): a client certificate is never a credential; tokens are bound to it instead.

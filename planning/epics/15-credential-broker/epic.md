---
id: EPIC-15
title: Credential broker
status: done
release: v0.6
depends_on: [EPIC-14, EPIC-13]
---

# Epic 15 — Credential broker

## Outcome

A program of a tenant calls an external API — a CRM, a SaaS service, an internal system — through
Pandokos without holding its credential. It authenticates with its own service-account key or token and
names a **connection** that the tenant admin has defined: the base address of the API and how the
credential is presented (an API-key header, a bearer token, a user and password, or a token that
expires and that Pandokos renews). Pandokos checks that
the account may use the connection, opens the credential from the broker's key domain, injects it into
the outgoing request, sends the request through the egress guard to the connection's address only, and
returns the answer. The credential never leaves Pandokos. Where the external API issues tokens that
expire (OAuth 2.0), Pandokos keeps what is needed to obtain a new one and renews the token itself: the
program never handles a token, and never notices that one was renewed.

This is the second module on the kernel of epic 14, `credential-broker` (Go package
`credentialbroker`). It keeps its connections and credentials in its own tables and uses the kernel for
everything else: the caller, the authorization check, the key domain, the sealed-value library, the
audit log, events, the egress guard and the lifecycle of a tenant's data. Its base function is
credential injection with credentials owned by the tenant, their renewal included, and nothing more; it
is also the first proof that the module contract serves a module other than `llm-gateway`.

The design is the accepted
[kernel and modules proposal](../../proposals/kernel-and-modules-high-level-design.md); section numbers
below refer to it (sections 9.1 and 11.3 above all).

**Amended on 2026-12-21 by the maintainer.** The proposal left credentials that renew themselves to a
separate decision after 1.0 (section 11.6). The first integrator needs them in this release: its
connections are to APIs that issue expiring tokens. Renewal is therefore part of this epic (sprint
15.3), and the epic is designed together with that integrator.

## Decisions it implements

The ADRs are written by the sprints: [0098](../../../docs/adr/0098-connections-of-the-credential-broker.md)
(connections), [0099](../../../docs/adr/0099-the-brokered-call.md) (the brokered call),
[0100](../../../docs/adr/0100-credentials-that-renew-themselves.md) (credentials that renew themselves) and
[0101](../../../docs/adr/0101-records-export-and-oversight-of-connections.md) (records, export and oversight). The decisions are in the proposal: P-1 (the broker
comes first, in v0.6), P-3 and K-8 (a key domain of its own), P-8 (the kernel holds the keys and the
sealed-value library, the module holds its data), K-10 (the module contract).

## Sprints

### 15.1 Connections

- The `credential-broker` module, registered in the composition root, with its own tables and its own
  migrations (K-5, K-10).
- Connections of a tenant: a name, the base address of the external API and the presentation scheme of
  the credential (an API-key header, a bearer token, a user and password).
- The credential of a connection sealed in the key domain (`credential-broker`, connection
  credentials), bound by associated data to the tenant, the record and the key version; written,
  replaced and revoked, never read back (section 9.1, P-3, P-8).
- The administration API, the permissions declared by the module (managing connections; using a
  connection), the declarative kinds without secrets, and the audit of every change.

Requirements: BRK-01, BRK-02, BRK-03 (the permissions), BRK-08 (the declarative kinds).

### 15.2 The brokered call

- The brokered call, served on the inference listener under `/-/connections/<connection>/…` and off by
  default: authenticate the program, authorize it for the named connection, record the call, open the
  credential, inject it, send the request through the egress guard to the connection's address only,
  return the answer (section 9.1, steps 1 to 5).
- Inbound credentials removed; no redirect followed; private, loopback and link-local addresses refused
  unless the connection is explicitly marked private, checked on the address actually dialled.
- Errors and timeouts: what the external API answers is returned unchanged apart from sensitive
  headers; errors raised by Pandokos have a documented shape and a stable code; the caller's disconnect
  cancels the call.
- Metrics of brokered calls without secrets and without tenant identifiers as labels; canary tests on
  every output.

Requirements: BRK-03, BRK-04, BRK-05, BRK-06, BRK-07.

### 15.3 Renewing credentials

- A credential that expires and is renewed by Pandokos, for connections to APIs that use OAuth 2.0:
  the grant in which a person of the tenant consents once and Pandokos keeps the refresh token
  (authorization code), and the grant in which the tenant's client identifier and secret are enough
  (client credentials).
- The client of the grant with a person's consent is an **OAuth application** that the tenant's
  organization registers, with the endpoint it calls and the scopes it asks. It identifies who asks and
  opens no data without that consent, so it is not a credential supplied by the organization and shared
  with tenants, which stays after 1.0.
- What is kept is sealed in the broker's key domain like every other credential, and never read back:
  the refresh token, the client secret, the current access token and its expiry.
- The consent: how a tenant admin starts it, where the provider's answer returns, and how it is tied
  to the tenant and the connection that asked for it. The design settles which listener receives the
  return and what it accepts.
- Renewal before the token expires, and after the external API refused it, for the calls that follow;
  one renewal at a time for a connection, across replicas; a refresh token replaced by the provider on use is stored
  before the old one is forgotten.
- A connection whose renewal fails (consent revoked, refresh token expired, client disabled) has a
  state the tenant admin can read; its calls are refused with a stable code, and an event tells the
  tenant that a new consent is needed or that the client was refused.
- The provider's addresses belong to the connection (client credentials) or to the organization's
  application. The token address is reached through the egress guard, under the same address rules as
  the brokered call; the authorization address is opened by the person's browser.

Requirements: BRK-10.

### 15.4 Lifecycle and proof

- Export, deletion and move of a tenant's connections through the module contract: the export has no
  secret, the deletion erases credentials cryptographically with the tenant's data key, the move carries
  them with the tenant's organization.
- The records of brokered calls (`connection_call`, written since 15.2): the operation that reads them,
  their kind in the tenant export and their retention.
- Organization and cell behaviour: connections belong to a tenant; OAuth applications belong to an
  organization; service accounts of the organization or of the platform administer and make no
  brokered call. To administer is the oversight of a tenant's connections, four operations of each
  level: list and read (`tenant_connection:read`, `organization_connection:read`), disable and revoke
  with a reason (`tenant_connection:revoke`, `organization_connection:revoke`); and, for an
  organization, the connections that use an application. None of them gives `connection:use`.
  The permission of the records of calls (`connection_call:read`) and the five new ones take the
  ranks 1190 to 1230 (15.3 took 1170 and 1180). The calls of accounts of the platform and of an
  organization are refused by name in the tests from this sprint (no earlier one did).
- From sprint 15.3: the grant's metadata in the export kind of a connection; the check of a tenant
  bundle's sealed values covers `connection_grant`; the organization's declarative member for its OAuth
  applications; the organization's view of the connections that use an application.
- End-to-end tests against real HTTP services, for every presentation scheme, and against an OAuth 2.0
  authorization server for both grants: renewal, a replaced refresh token, a revoked consent, and the
  revocation at the provider.
- Operator and user documentation: the connection, the presentation schemes, the egress rules, the
  error contract, what the broker does not do.

Requirements: BRK-09; KRN-06 (a second module).

Exit for the epic: the acceptance criteria of R6 in the requirements.

**Exit checked** (2026-12-23) against the table of R6 in [15.4](15.4-lifecycle-and-proof/sprint.md), section 9, and
its confirmation by the closing run (section 13): the seven criteria have their proofs, with the gaps the table states.

## Out of scope

Each a separate decision, after 1.0 and only when a concrete need appears (section 11.6): counters and
limits per connection (the `llm-gateway` limits are about tokens and cost and are not reused as they
are); credentials supplied by the organization or the platform and shared with tenants.
`llm-gateway` does not use the broker for its provider keys.

Also after 1.0, and only if the need is confirmed: a request for a private network that starts from a tenant and is
authorized by its organization and then by the platform. It would replace `credential-broker.private_networks`, the
one list for the whole installation that sprint 15.1 introduces as provisional and deprecated from the start
(maintainer, 2026-12-22).

## Risks

- **A general-purpose API gateway by accident.** Every extension (transformations, routing, retries,
  load balancing) would pull the broker towards a non-goal of the product. The base function is fixed:
  injection for connections the tenant defines.
- **Egress.** The broker sends tenant credentials to addresses chosen by tenants, not by the platform's
  catalogue. The egress guard and the per-connection address are the control; the threat model is
  extended in epic 10.
- **Presentation schemes.** Each scheme is a way to leak a credential (into a query string, a log, an
  echoed header). The list is closed and each scheme is tested with canaries.
- **The module contract.** It was shaped with one module; this epic is its first real test and may
  change it (it stays internal, P-2).
- **Renewal makes the broker stateful.** A static credential is written by an admin and only read by
  calls. A renewed one is written by the broker itself, concurrently, from several replicas: a lost
  update can discard the only valid refresh token and break the connection until a person consents
  again. The renewal of a connection must be serialized and its result stored atomically.
- **The return of the consent is a new entry point.** It receives a request that a provider's redirect
  brings from a browser, outside any authenticated session of Pandokos. It must be bound to the consent
  that started it and to nothing else; the threat model is extended in epic 10.

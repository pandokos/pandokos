---
id: EPIC-15
title: Credential broker
status: todo
release: v0.6
depends_on: [EPIC-14, EPIC-13]
---

# Epic 15 — Credential broker

## Outcome

A program of a tenant calls an external API — a CRM, a SaaS service, an internal system — through
Pandokos without holding its credential. It authenticates with its own service-account key or token and
names a **connection** that the tenant admin has defined: the base address of the API and how the
credential is presented (an API-key header, a bearer token, a user and password). Pandokos checks that
the account may use the connection, opens the credential from the broker's key domain, injects it into
the outgoing request, sends the request through the egress guard to the connection's address only, and
returns the answer. The credential never leaves Pandokos.

This is the second module on the kernel of epic 14, `credential-broker` (Go package
`credentialbroker`). It keeps its connections and credentials in its own tables and uses the kernel for
everything else: the caller, the authorization check, the key domain, the sealed-value library, the
audit log, events, the egress guard and the lifecycle of a tenant's data. Its base function is
credential injection with credentials owned by the tenant, and nothing more; it is also the first proof
that the module contract serves a module other than `llm-gateway`.

The design is the accepted
[kernel and modules proposal](../../proposals/kernel-and-modules-high-level-design.md); section numbers
below refer to it (sections 9.1 and 11.3 above all).

## Decisions it implements

None yet: the ADRs are written by the sprints. The decisions are in the proposal: P-1 (the broker
comes first, in v0.6), P-3 and K-8 (a key domain of its own), P-8 (the kernel holds the keys and the
sealed-value library, the module holds its data), K-10 (the module contract). Expected records: the
connection and its presentation schemes; the brokered call and its error contract.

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

- The call listener: authenticate the program, authorize it for the named connection, open the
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

### 15.3 Lifecycle and proof

- Export, deletion and move of a tenant's connections through the module contract: the export has no
  secret, the deletion erases credentials cryptographically with the tenant's data key, the move carries
  them with the tenant's organization.
- Organization and cell behaviour: connections belong to a tenant; service accounts of the organization
  or of the platform administer and make no brokered call.
- End-to-end tests against real HTTP services, for every presentation scheme.
- Operator and user documentation: the connection, the presentation schemes, the egress rules, the
  error contract, what the broker does not do.

Requirements: BRK-09; KRN-06 (a second module).

Exit for the epic: the acceptance criteria of R6 in the requirements.

## Out of scope

Each a separate decision, after 1.0 and only when a concrete need appears (section 11.6): counters and
limits per connection (the `llm-gateway` limits are about tokens and cost and are not reused as they
are); credentials supplied by the organization or the platform and shared with tenants; credentials that
renew themselves (OAuth client credentials). `llm-gateway` does not use the broker for its provider keys.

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

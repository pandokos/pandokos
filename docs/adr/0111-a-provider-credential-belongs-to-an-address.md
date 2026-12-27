# 0111. A provider credential belongs to the address it was entered for

- Status: accepted
- Date: 2026-12-26

Refines [ADR 0034](0034-credential-model-and-platform-oversight.md) and
[ADR 0037](0037-request-pipeline-and-resolution.md).

## Context

A tenant enters a provider credential and the platform keeps the catalogue, which says where the provider is. The two are
different people. AZ-08 says that no platform role can read, export or replace a tenant's secret, and GW-05 that a
credential is sent only to the host it is registered for. The tenant decides whom it trusts with its key when it enters
it, and the address of the provider is part of that decision.

## Decision

1. **A credential has an address**: the base URL of the provider's default endpoint, as the catalogue stores it, and whether
   that endpoint is private. It is the address of the moment the secret was entered or last replaced.
2. **The gateway compares before it sends.** The address of the credential and the endpoint chosen for the call must have the
   same base URL and the same `private`. When they differ, nothing is sent, the reservation is released and the caller gets
   `409 no_credential` with a message that says to replace the credential. The operator's log has
   `credential_reason: other_address`. The catalogue and the opened credentials are cached separately; each cached value
   carries its own address, so an old entry can only refuse.
3. **The database writes the address, not the program.** The trigger that guards the lifecycle of a credential takes the
   address from the catalogue when a row is inserted or its secret changes, and keeps it in every other update. What a
   statement gives for it is not taken, and no runtime role may write the columns. A process of the schema before
   it, which does not know the columns, writes rows that have their address.
4. **A provider without an endpoint has no address.** A credential entered then is sent nowhere until it is replaced.
5. **The credentials that exist** take the address their provider has when the migration runs.
6. **The tenant sees the address** in the metadata of the credential (`base_url` and `private`), in the command line and in the
   export of the tenant. The capability check gives the reason `credential_address`.
7. **A secret that is validated is stored only for the address that accepted it.** When the catalogue changes in between, the
   write is answered `502 validation_unavailable` and stores nothing.
8. **The move of an organization keeps the address of the source.** At a cell whose catalogue has another address for the
   provider, calls are refused until the tenant replaces the credential.

## Consequences

- A change of `base_url`, of `private` or of the default endpoint, and an endpoint created after the last was deleted, stop the
  calls of every tenant of that provider until each has replaced its credential, or the address is back. It is the cost of the
  decision, and it falls on installations that change an address for a good reason, such as a proxy of their own. The
  [catalogue guide](../operations/catalogue.md#2a-changing-the-address-of-a-provider) says how to do it without an
  interruption, with a second provider.
- The platform cannot count the tenants that a change concerns: its session sees no tenant's rows (ADR 0034). The answer
  and the audit row of the change do not say it.
- The comparison is of the stored text. Two spellings of one address that differ after the catalogue has normalised them (the
  case of the host, the final slash) are two addresses.
- What a name resolves to is not part of the address. Whoever controls the name service, or the proxy for outbound calls,
  is outside of this decision; TLS verifies the host of a public endpoint.
- A process of an older schema does not compare. The upgrade to v1.0.0 stops every older process (ADR 0108), so none runs
  beside it.
- A person who holds the owner role of the database can write the columns, as anything else.

## Alternatives considered

- **Ask for a confirmation by the platform, or only record the change.** The one who confirms is the one who changes. The
  tenant learns of it when its credential has already been sent.
- **Refuse a change of address while a credential exists.** The platform sees no tenant's rows, so it could not say why, and one
  tenant could keep an installation from ever correcting its catalogue.
- **Revoke the credentials when the address changes.** It destroys what a change back would make usable again, and writes in
  every tenant from a platform session.
- **Bind the credential to the ID of the endpoint.** An endpoint keeps its ID when its base URL changes, and one that is deleted
  and created again with the same address has another.
- **Compare the host only.** Two services behind one host, told apart by the path or the port, are two receivers of the key, and
  `private` decides whether TLS and a public address are required.
- **Bind the address into the encryption of the secret** (the authenticated data of the seal). It protects from someone who writes
  in the table and not in the catalogue. It needs every stored credential to be sealed again, which only the gateway could do
  as it opens them, and the binary before it could not open the result.
- **Let the program write the address.** Each writer has to remember it, and a process that does not know the columns writes rows
  without one.
- **A code of its own for the refusal.** A client that handles `no_credential` does what is right here too: the tenant has
  no usable credential for this provider. The message, the log and the capability check tell the case apart.

## History

- 2026-12-26: proposed, for release v1.0.0.
- 2026-12-26: accepted by the maintainer.

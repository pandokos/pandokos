# Epic 15 — Credential broker: record

Completed 2026-12-23 for v0.6.0, which is not released yet ([draft notes](../../releases/v0.6.0-draft.md)). Epic file
as closed: [epic.md](epic.md). The maintainer reviewed every decision of the epic
before it was closed ([decisions of the review](#decisions-of-the-review)).

## Outcome

A program of a tenant calls an external API (a CRM, a SaaS service, an internal system) through Pandokos without
holding its credential. This is the second module on the security kernel, `credential-broker`. The
[connections guide](../../operations/connections.md) is for operators and administrators, and
[building on connections](../../operations/connections-integration.md) for the authors of the programs.

**What a tenant does.** It defines a connection: a name, the address of the API and how the credential is presented (an
API-key header, a bearer token, a user and password, OAuth 2.0 with the tenant's own client, or OAuth 2.0 with the
consent of a person). It stores the credential, which nobody can read back, and admits the service accounts that may use
the connection. Its programs then call `/-/connections/<connection>/…` with their own Pandokos key or token: Pandokos
injects the credential, sends the request to that address only and returns the answer. A token that expires is renewed
by Pandokos, and a connection whose renewal fails says so in its status and raises an event. The tenant reads the records
of its calls, finds its connections in its export, and they are erased with it. Brokered calls are off until the operator
turns them on.

**What an organization does.** It registers its OAuth applications at external services, once for all its tenants, which
connect through them with the consent of their people. It reads which connections of which tenants use an application,
keeps the applications in its declarative document without their secrets, reads the connections of its tenants, and
disables one or destroys what it holds, with a reason that the tenant reads. It makes no brokered call and reads no
secret. Its connections move with it between cells.

**What an operator does.** Turns the calls on, sets the public address for the return of consents, lets the gateway
processes reach the addresses of the connections and their token endpoints, and, behind an outbound proxy, has the proxy
refuse internal destinations. The platform has the same oversight of a tenant's connections as an organization.

## Sprints

| Sprint | Design and plan | Delivered | Review |
|---|---|---|---|
| 15.1 Connections | [sprint](15.1-connections/sprint.md), [plan](15.1-connections/plan.md) | [#190](https://github.com/pandokos/pandokos/pull/190), merged as 740e2f6 | Round 1: five findings, closed. Round 2: no defect in the code, two gaps in the documents, closed |
| 15.2 The brokered call | [sprint](15.2-the-brokered-call/sprint.md), [plan](15.2-the-brokered-call/plan.md) | [#191](https://github.com/pandokos/pandokos/pull/191), merged as 81a75d5 | Round 1: one major finding (a tenant with many records of calls could not be deleted), fixed |
| 15.3 Renewing credentials | [sprint](15.3-renewing-credentials/sprint.md), [plan](15.3-renewing-credentials/plan.md) | Client credentials: [#192](https://github.com/pandokos/pandokos/pull/192), merged as 8e397b3. Applications and consent: [#193](https://github.com/pandokos/pandokos/pull/193), merged as af8a5b5 | First half: round 1, 1 major, 3 minor, 6 nits; round 2, two sentences of documents. Second half: round 1, 1 major, 5 minor, 3 nits; round 2, 1 minor and 1 nit in documents |
| 15.4 Lifecycle and proof | [sprint](15.4-lifecycle-and-proof/sprint.md), [plan](15.4-lifecycle-and-proof/plan.md) | [#194](https://github.com/pandokos/pandokos/pull/194), merged as 111e1cb | Design review: 1 blocker, 3 major, 3 minor. Code: round 1, 4 minor and 6 nits; round 2, none |

Each sprint followed the cycle of the earlier epics: a frozen design, tests committed failing before the
implementation, a review against the design, a pull request with green CI. What differs from a design is its section 13,
"As built". The renewal of credentials, which the accepted proposal had left for after 1.0, entered the epic on
2026-12-21 by the maintainer's decision (requirement BRK-10).

## Exit of the epic

The exit is the acceptance criteria of R6 ([requirements](../../requirements/README.md)). The table with the tests of
each criterion is in [15.4](15.4-lifecycle-and-proof/sprint.md), section 9, and the closing run of section 13 confirmed
it test by test. In short:

| Criterion | Gap, as the table states it |
|---|---|
| A connection and its credential, which no API returns | None |
| A call reaches the API with the credential injected, which the program never sees | The body of an answer is not searched: an API that echoes the credential in a body gives it to the caller |
| A program without the permission, another tenant's connection and another address are refused | Behind the operator's proxy the address dialled is the proxy's to refuse |
| The credential is in no log, metric, trace or audit record | None known |
| Connections are exported without secrets, erased with the tenant and moved with its organization | A private connection needs its network listed at the destination; a started consent and a queued revocation do not travel |
| An expiring token is renewed with nobody doing anything | A call answered `401` for a token the API stopped accepting early is returned as it is; a process that stops between the provider's answer and the commit can lose a replaced refresh token; one real server is proved (Keycloak), other providers' ways only on the fake |
| A revoked consent refuses the calls with the documented code and tells the tenant | An organization is told only by the mark on its application |

One citation of the table is imprecise: T-1681, listed under the first criterion, proves that writes of a credential
racing a change of address keep its destination, not that it is never returned; T-1679, T-1680, T-1738 and T-1841
prove that.

**KRN-06, a second module.** [ADR 0088](../../adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md),
"Evidence of the second module", lists what the kernel gained: eight general mechanisms in sprints 15.1 to 15.3, none
naming the module, and nothing in 15.4. The runtime shell is still edited for a module's data plane.

## Decisions recorded

[ADR 0098](../../adr/0098-connections-of-the-credential-broker.md) (connections, 15.1),
[0099](../../adr/0099-the-brokered-call.md) (the brokered call, 15.2),
[0100](../../adr/0100-credentials-that-renew-themselves.md) (credentials that renew themselves, 15.3) and
[0101](../../adr/0101-records-export-and-oversight-of-connections.md) (records, export and oversight, 15.4). All four were
accepted on 2026-12-23. Amended or annotated in their History by the epic: 0020, 0034, 0038, 0047, 0055, 0060, 0062, 0063,
0066, 0067, 0069, 0072, 0081, 0082, 0088, 0090, 0094 and 0095, and 0098 and 0099 by the later records of the epic. See
the [ADR index](../../adr/README.md).

The open points of each design and what was decided on them are in section 12 of its `sprint.md`: those of 15.1 to 15.3
record the maintainer's decisions; those of 15.4 record decisions taken so that the work could proceed, which the maintainer confirmed on 2026-12-23.

## Carried forward

- **Epic 16 (pseudonymization).** Its export kinds, its part of the move with `CheckSecrets` and `Columns` from the
  first sprint that seals a value, its jobs and its role of use need no change of the kernel. A read across the tenants
  of an organization is a definer function of the module.
- **Epic 10 (hardening).** The threat model of the broker: the entry of the brokered call, the return of a consent, the
  addresses Pandokos dials, the oversight (who may stop and destroy, and that it is not a lock), the function that reads
  across tenants, the check of a bundle and the export; the fuzz targets of the broker join the continuous fuzzing; one
  validator for base addresses shared with the catalogue; the residuals below; `info.version` of the API document moves
  with the release.
- **Issue [#189](https://github.com/pandokos/pandokos/issues/189)**, not scheduled: where the kernel still names data of
  `llm-gateway`. The designs of the sprints add items that the text of the issue does not list: the listener name in
  the line of a failed authentication of a brokered call (15.2), the functions through which a module writes the
  kernel's events and audit (15.3), and `move.Part.ExportWarnings`, declared and called by nobody (15.4).
- **Issue [#188](https://github.com/pandokos/pandokos/issues/188)**, not scheduled: groups of service accounts, which a
  connection's access list could admit.
- **Issues opened by the review**, not scheduled: a finite default for the retention of the audit logs and of the usage
  records ([#196](https://github.com/pandokos/pandokos/issues/196)); an event when something of a tenant is stopped from
  outside ([#197](https://github.com/pandokos/pandokos/issues/197)); background jobs that do not visit every tenant, low
  priority ([#200](https://github.com/pandokos/pandokos/issues/200)).
- **After 1.0, only on a need:** counters and limits per connection; credentials supplied by the organization or the
  platform and shared with tenants; a request for a private network that starts from a tenant and is authorized by its
  organization and then the platform, in place of `credential-broker.private_networks` (deprecated from the start); an
  application on a private network and extra parameters of the token request; a job that renews unused connections; an
  event for the organization; the outcome of a call in its record, a read of the records by an organization, a lock on a
  stopped connection, a stream of the records and an instrument for their retention.

## Not verified and known residuals

- The OAuth grants are proved against Keycloak and the fake provider of the test suite; no other provider was tried, and
  RFC 7009 and what each provider's revocation ends were not read again.
- The closing run of 15.4 did not run the container, Compose, kind, drill, transit, sentinel and browser suites on the
  development machine: the sprint changes nothing they prove, and they run in CI.
- A credential echoed in the body of an answer, or in a header in another encoding than plain or percent-encoded,
  reaches the caller; with `Connection: close`, the other headers that `Connection` names are returned.
- A holder of a renewal back after its lease, with a refresh token replaced on use, can cost both tokens: a person
  consents again.
- A revocation during a first consent finds nothing to revoke and the consent completes; a revocation during a refresh
  that replaces the refresh token tells the provider of the replaced one; a consent that starts or completes deletes the
  tenant's queued revocations for the application with no audit row.
- A stop from outside is not a lock and raises no event; a consent whose return is being exchanged when the stop commits
  completes if the tenant enables the connection in those seconds.
- A tenant with very many records of calls is deleted over several passes of the worker and logs
  `tenant deletion failing` until it is done.
- A caller that does not read its answer holds its place for `max_duration` + 5 s (tested on HTTP/1.1).

The guide's [section 11](../../operations/connections.md#11-what-it-does-not-do) says what the broker does not do.

## Decisions of the review

The maintainer went through these on 2026-12-23 and confirmed them all.

- The eight open points of 15.4 ([sprint](15.4-lifecycle-and-proof/sprint.md), section 12):
  - O-1: the records of calls have their own permission, `connection_call:read`, which `developer` does not hold.
  - O-2: they are removed after 90 days by default (`credential-broker.call.record_retention`).
  - O-3: the reason of a stop from outside is on the connection, where the tenant reads it.
  - O-4: the tenant may enable a stopped connection again.
  - O-5: one operation lists the connections that use an application, across the organization's tenants.
  - O-6: a declarative apply that would end consents is a conflict, while the API ends them at once.
  - O-7: the real authorization server of the proofs is the Keycloak already in CI.
  - O-8: not built: a read of a tenant's records by the platform or an organization, a metric of the retention job, a
    streamed export. The declarative member for applications is kept.
- What was also decided while building:
  - The `state` of a consent carries the tenant's identifier beside 256 random bits, so that the return finds its tenant
    without walking them all; the provider sees an opaque identifier that opens nothing. In consequence the gateway's
    database role reads and deletes started consents of the tenant it is bound to, instead of a privileged function.
  - The sender of revocations and the cleaning job still go tenant by tenant, in background work only.
  - A revocation during a first consent answers that there is nothing to revoke; a new consent empties the queued
    revocations of the application without an audit row.
  - The return of a consent for a suspended tenant answers like an unknown state.
  - A consent in flight when a stop arrives completes only if the tenant enables the connection meanwhile.
  - A stop from outside raises no event.
  - A connection stopped from outside, in a tenant document whose entry does not say `enabled: false`, is a conflict.
  - Exporting or applying an organization's document without `organization_oauth_application:read` fails, as for every
    other section: a file that silently leaves something out would look whole.
- The wording of BRK-03, BRK-09 and BRK-10 in the [requirements](../../requirements/README.md).
- ADR 0098 to 0101, accepted.

## Maintainer actions

- **Before the first real provider is used in production**, try the whole path with it by hand: a consent, a renewal and
  a revocation. Only Keycloak is proved.
- **Before the upgrade of an installation that has custom roles**, extend those that pipelines use
  ([upgrade guide](../../operations/upgrade.md)): exporting or applying a tenant document needs `connection:read`,
  exporting a tenant needs `connection_call:read` too, and exporting or applying an organization's document needs
  `organization_oauth_application:read`. A custom role named `connection-user` must be replaced before
  `pandokos upgrade complete`, and a group mapping to it changed before v0.6 starts.
- Release v0.6.0.

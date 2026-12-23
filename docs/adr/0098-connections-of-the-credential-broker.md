# 0098. Connections of the credential broker: schemes, a credential bound to its destination, access and the private mark

- Status: accepted
- Date: 2026-12-22

Refines [ADR 0007](0007-authorization-rbac.md), [ADR 0033](0033-vault-formats-and-key-identifiers.md),
[ADR 0038](0038-egress-guard-upstream-tls-and-proxy.md) and
[ADR 0088](0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md). Requirements BRK-01,
BRK-02, BRK-03 (the permission and the access list), BRK-07 (the audit of changes) and BRK-08. Design:
[sprint 15.1](../../planning/epics/15-credential-broker/15.1-connections/sprint.md), whose decision numbers are
cited below.

## Context

The `credential-broker` module keeps the credentials with which a tenant's programs reach external APIs. A tenant
defines a connection (BRK-01), writes a credential that is never read back (BRK-02), says who may use it (BRK-03)
and manages all of it through the administration API with permissions of the module (BRK-08). The difference from
a provider credential of the gateway is who chooses the destination: **the tenant chooses where its credential is
sent**, and the address may be inside the operator's network. The brokered call itself is not part of this record.

## Decision

1. **A closed list of schemes** (D-6, D-7): `api_key_header` (a header named by the connection, whose whole value is
   the secret), `bearer` (`Authorization: Bearer <secret>`) and `basic` (a user name of the connection and the secret
   as the password). No scheme puts a credential in the query string or in the body: an address with a secret in it
   is written to access logs and proxy logs along the way. A header name that frames the request, belongs to the
   connection or to a proxy, or carries cookies is refused; `authorization` is allowed, for APIs that want another
   word than `Bearer`. A secret of a header scheme holds printable ASCII only, so it cannot end a header line.
2. **One sealed value per connection, bound to a record that changes at every write** (D-3, D-4). The definition is
   the table `connection` and holds no ciphertext, so no statement that reads it for a list or a document can leak
   one. The credential is a row of `connection_credential`, sealed in the key domain
   `credential-broker/connection-credentials` and bound to the tenant, the row's identifier and the key version. A
   replacement deletes the row and inserts another: an old ciphertext put back does not open under the new record.
   The administration database role has no privilege on the column `sealed`; the worker has none on the table.
3. **A change of destination or of presentation discards the credential** (D-10). A change of `base_url`, `private`
   or any member of the scheme, compared in canonical form, deletes the stored credential in the same transaction.
   Whoever redirects a connection has to supply the credential, which is what they do not have. The database
   enforces it: a trigger refuses the change while a credential exists, and another locks the connection when a
   credential is inserted, so that the two never both commit. The name of a connection never changes.
4. **The base address** (D-8) is canonical, `https://host[:port][/path]`, with no user information, query, fragment,
   percent-encoding or `.` segments; `http` only for a private connection. A host that resolvers read as an address
   without being an address literal (`127.1`, `0x7f.1`, a single number) is refused. No name is resolved at write time.
5. **Using a connection takes a permission and the access list** (D-11, D-12): the account holds `connection:use`,
   and the connection admits it, with `all` or by name. The list names service accounts only, not roles, groups or
   people. A new connection admits nobody: the default is deny. The five permissions (`connection:read`, `write`,
   `rotate`, `delete`, `use`) are distinct, with the split of provider credentials. `connection:use` is held by the
   built-in role `connection-user` of the module ([ADR 0060](0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md)),
   besides the derived roles; `inference` does not hold it.
6. **Setting access is a grant** (D-13): a request that makes a connection admit somebody needs the caller to hold
   `connection:use`, or it is refused with `escalation_refused`. A `credential-manager` keeps custody of credentials
   and does not decide who uses them.
7. **The private mark is bounded by the operator** (D-9). Whoever may write a connection may mark it private, and a
   private connection reaches only the networks of `credential-broker.private_networks`, empty by default. Forbidden
   addresses (metadata services, multicast, the unspecified address) are never reachable. A literal address is
   checked at write time. **What the call path must enforce, on the address actually dialled:** a connection that is
   not private reaches public addresses only, through the public transport and the operator's proxy; a private one
   reaches addresses inside the listed networks only. The list is read at each check, so narrowing it takes effect on
   connections already stored.

### The list of private networks is deprecated from its first release

The maintainer confirmed the list as provisional and discouraged. One rule of the platform for every organization
and tenant is a precarious way to open a private network: the need belongs to one organization or tenant, and a rule
for all of them changes what is reachable for those that never asked for it, which nobody would expect. The shape to
evaluate instead is a **request that starts from the tenant and goes up, through its organization, to the
authorization of the platform**. Whether the need is real is itself open: an internal service of a tenant protected
by OAuth 2.0 is unusual, because such services are normally exposed to the outside. Therefore the key is empty by
default, is documented as deprecated, gives a warning at start when it is set, and nothing else is built on it. No
removal date is promised: it goes when the request workflow replaces it, or when it is established that nobody needs
private connections.

## Consequences

- **Accepted residual:** an editor of a connection can change its address and wait for a colleague to enter the
  secret again without reading the address. The discard and the guard make the editor need the secret, the audit
  record of the change holds both addresses and the answer of the write shows the address the credential is for;
  nothing stops a person from not reading it.
- Changing `username` or `header_name` means writing the credential again, although the address is the same: one
  rule without cases.
- A connection is created and given its credential with two calls, so that each operation has one permission and no
  secret is kept in an idempotency record.
- Connections are a member of the tenant's declarative document, without secrets. Applying a document never destroys
  a credential: a plan never proposes an update that discards one, it is a conflict. A credential written after the
  plan was read is discarded by the update and audited; this is accepted, and a precondition checked by the server may
  be considered in 15.3.
- Deleting a tenant removes its connections and credentials, and moving an organization carries them, sealed, from
  the first release of the module. Connections cannot be created after an upgrade until it is declared complete,
  because a worker of the previous release would not erase them. The offline re-wrapping of a move does not yet open
  them as a check.
- The call path reads the three tables with the gateway role, which has `SELECT` on them already; it checks the
  permission and then the access list, refuses a connection that is not `ready`, removes what the caller sent in the
  connection's header and enforces point 7. It is the one place of the module that may open a credential.
- A renewing credential (OAuth 2.0) keeps the client secret as the credential of the connection and what the broker
  writes itself in a table of its own, so the grants decided here stay; the discard rule extends to the addresses it
  adds.

## Alternatives considered

**The destination in the associated data of the seal.** It would make a redirected credential fail to open, but the
record of a sealed value is a canonical UUID ([ADR 0033](0033-vault-formats-and-key-identifiers.md)): it needs a
change of the kernel's format.

**A version column with `If-Match`.** The administration API has no version anywhere: a write locks the row it
changes, here too.

**A permission per connection, as a grant scoped to a resource.** The authorization model has no resource scope
([ADR 0007](0007-authorization-rbac.md)); the access list is data of the module.

**A switch instead of a list of networks.** It would let every tenant administrator reach every private address of
the cell, loopback included. **An approval of each connection by the platform** needs platform routes over a
tenant's connections, which can be added later without changing the data.

**A query-string scheme.** The secret would be part of an address.

## History

- 2026-12-22: sprint 15.2 serves the brokered call ([ADR 0099](0099-the-brokered-call.md)); since it, point 7 is enforced on the address actually dialled.
- 2026-12-22: sprint 15.3 amends this record ([ADR 0100](0100-credentials-that-renew-themselves.md)): the list of point 1 has a fourth type, `oauth2_client_credentials`; point 3 also discards what was obtained for the connection, on the same changes and on a change of the scopes, which keeps the client secret; `status` has a fourth value, `renewal_failing`.
- 2026-12-23: sprint 15.3 amends this record again ([ADR 0100](0100-credentials-that-renew-themselves.md)): a fifth type, `oauth2_authorization_code`, names an OAuth application of the tenant's organization and has no base address, secret or private mark of its own; `status` has a fifth value, `consent_required`; naming another application discards what was obtained.
- 2026-12-23: sprint 15.4 ([ADR 0101](0101-records-export-and-oversight-of-connections.md)) builds what this record left to it: the export, the check of a bundle at `rewrap`, the oversight by the platform and by an organization, and the member of an organization's document for the applications.
- 2026-12-23: accepted by the maintainer after review, for release v0.6.0.

# 0097. A transit key per organization

- Status: accepted
- Date: 2026-12-17

Records decisions D-11 to D-14 of [sprint 13.4](../../planning/epics/13-organizations/13.4-organizations-and-cells/sprint.md) and
the maintainer's answers O-2 and O-6 of that sprint; requirement ORG-25. **Reverses decision 6 of
[ADR 0073](0073-the-transit-key-provider.md) for keys under a configured prefix**, and completes
[ADR 0090](0090-a-key-encryption-key-per-organization.md) ("What is not decided").

## Context

ADR 0090 gave each organization a key-encryption key that Pandokos generates and wraps with the installation's key. With the
transit provider that is one key in the service for every organization: no organization's key opens another's data, but the
service holds no object whose destruction erases one organization, and a backup of the database opens an erased organization for
as long as the installation's key version lives. ORG-25 asks, for the transit provider, a key in the service for each
organization. ADR 0073 decided that Pandokos never creates, rotates or deletes a key in the service, because a token that could
would be the one thing an attacker with the host wants; that decision is the one to reverse, narrowly.

## Decision

1. **Opt-in (D-11).** `vault.kek.transit.organization_keys.enabled` (default `false`; needs the transit provider) and
   `vault.kek.transit.organization_keys.prefix` (default `pandokos-org-`). Off, nothing changes, and the token needs no new right.
2. **What Pandokos does in the service, and under which policy (D-11).** It makes a key named `<prefix><organization ID>`
   (`aes256-gcm96`, not exportable, not derived) the first time the organization's key is wrapped; it encrypts and decrypts under
   it; it destroys it (allow deletion, then delete) once the organization is erased. It never rotates it: a rotation is the
   operator's, and the next re-wrap wraps under the latest version. **The installation's key is still never created, rotated,
   configured or deleted.** Two policy files grant exactly this under the prefix: one for the administration and the worker, and
   one for the gateway that can only decrypt. Creation needs `update` and not `create` on the key path.
   **A limit of the policy language:** `update` on `transit/keys/<prefix>*` also lets the token rotate, trim and configure a
   key of the prefix, and a `deny` cannot take rotate and trim away: both OpenBao 2.7 and Vault 2.2 give the rule with the longest
   literal prefix the priority, and a `deny` on `<prefix>*/rotate` is no glob (`*` is only a suffix) while one on `keys/+/rotate`
   has its first wildcard earlier than the grant, so the grant wins (checked on both services). The worst case of a rotation is a
   new version that the next re-wrap uses; the worst case of a trim is that old versions become unreadable, which a restore of
   the service's backup repairs, as for a deleted key. The policy file says so.
3. **The form `0x05`, and no HMAC identifier (D-12).** The organization key's wrapped value becomes `0x05 ‖ version of the
   transit key ‖ the service's ciphertext`, with the associated data of ADR 0090 point 1 sent as the digest of ADR 0073 point 2.
   `kek_version` keeps naming the installation's active version, so its foreign key, the guard, the retirement and the listing
   are unchanged; the first byte says which key opens the row. No identifier is derived by HMAC: the name holds an organization's
   ID, which is never reused, and the associated data binds organization and version.
4. **Conversion is the rewrap pass (D-13).** The worker treats a row whose form is not the configured one as stale, so turning the
   setting on converts every organization key (making the keys) and turning it off converts them back; a key in the service that
   no row uses is listed for the operator and never destroyed. The gauge M83 counts the rows still to convert. Only after the
   completion of the upgrade.
5. **Destruction follows the erasure, is recorded and is retried (D-13).** After `organization_erase` the worker destroys the key
   and records it (`organization_transit_key.destroyed_at`; the audit action `organization_kek.transit_destroy` in the platform's
   log); a service that is away is retried at every pass. From then on no copy of the database that holds the
   organization's key in the converted form opens the organization (amended on 2026-12-26: what follows for older copies is in
   the consequences).
6. **A release destroys the source's key only when asked (D-14, O-6).** `organization-move release --destroy-transit-key`; without
   it the report names the key, so that going back stays possible until the bundle is not needed.

## Consequences

- A token with create and delete under a prefix exists: its worst case is the destruction of the keys of organizations of that
  installation, which the policy bounds to the prefix and which a restore of the key service's snapshot repairs.
- One more object in the service's backup for each organization, and erasure at once in the backups made since the
  conversion: destroying the key makes every copy wrapped under it unreadable. A copy that holds the installation's form (from
  before the setting was turned on, from a time when it was off, a move bundle, a copy of the destination of a move from before
  its worker converted the key) opens with the installation's key until that key is rotated and its old version trimmed. A
  snapshot of the key service taken before the destruction still holds the key.
- A gateway with the gateway's policy cannot make or change a key; a start check is therefore `pandokos kek check
  --organization-keys`, run by an operator, never by `serve`.
- Pandokos sends more kinds of request to the service than the seven of ADR 0073; the client of the transit package is the only
  place that does.

## Alternatives considered

- **The operator creates each key.** A step for each organization before it can be created, and no erasure by Pandokos.
- **Data keys wrapped directly by the service.** A request to the service for every tenant and lifetime on the data plane, and a
  new form of data key.
- **A derived key (the service's `derived` option).** No object to destroy: no erasure.

## History

- 2026-12-17: proposed with sprint 13.4.
- 2026-12-18: accepted by the maintainer after review, for release v0.5.0.
- 2026-12-26: point 5 and the consequences say which copies of the database the destruction of the key makes unreadable, and
  which follow the rotation of the installation's key. Nothing changes in the product.

# Administration API

The administration API is described by `api/openapi/admin.v1.yaml`, the source of truth, which is
attached to every release. The Go package `internal/kernel/adminapi` (types, router, validation and
client) is generated from it by `make generate`; never edit a generated file.

`info.version` of the document is the version of the release it is attached to. It is set by hand in
`api/openapi/admin.v1.yaml`, in the pull request that adds the release page (see
[CONTRIBUTING.md](../../CONTRIBUTING.md#releasing)); during the development of a release it already
carries that release's version. It is not the `/v1` of the base path, which changes only when the API
breaks, and it is not the version the binary reports (`internal/buildinfo`, set from the tag at build
time).

## Conventions

- Base path `/v1`. Platform resources at the top (`/v1/tenants`, `/v1/platform-keys`), tenant
  resources under the tenant, the caller at `/v1/me`. Identifiers in paths are IDs (UUIDs, or the
  key ID of a key); names are attributes found with the `name` filter. The CLI accepts names.
- Authentication: `Authorization: Bearer <key>` (a key of a platform service account, of an organization service account or of a tenant service account; with `tokens.admin_listener`
  also a token of a trusted issuer, which acts as the service account its identity is mapped onto), or the session cookie `__Host-pandokos_session` that people get by
  signing in. The four sign-in operations read no credential. A request with both uses the header and
  ignores the cookie. A session request that is not `GET` or `HEAD` also needs the header
  `X-Pandokos-Csrf: 1` and an `Origin` equal to the expected origin. The sign-in guide
  ([sign-in.md](../operations/sign-in.md)) describes the methods, the lifetimes and how to build a
  browser client.
- JSON only; members are `snake_case`; times are RFC 3339 in UTC. An absent optional member is left
  out of responses. Bodies and queries are strict: an unknown member or parameter is an error.
- Verb sub-resources (`suspend`, `reactivate`, `disable`, `enable`, `revoke`) take an optional
  `{"reason": "..."}` (required where the operation declares `x-pandokos-reason`, see below), return the resource and are idempotent.
- `PATCH` changes the members that are present (an optional member is *presence-aware*: absent leaves
  the value alone, a value sets it, and `null` is refused as `must not be null` except where the
  document allows it); `valid_from` and `valid_until` accept `null`; `roles` replaces the set. For a
  description, an empty string clears it; the CLI clears with `--flag ""`. An update that changes
  nothing returns 200 and writes no audit row. Service accounts, keys and tenants are never deleted. A credential is
  revoked and then deleted: `DELETE` on a credential removes the row and returns the deleted
  resource (its last metadata).
- Rates and amounts of money are decimal **strings** (`"2.5"`, never a JSON number): a rate is a price
  per million units with at most 12 fraction digits.
- A secret is returned by the create response of a platform key or a virtual key only; no operation
  returns a hash. A provider credential's secret is write-only: it is sent by `createCredential` and
  `replaceCredentialSecret` and never returned, not even by create. A response shows its label,
  `fingerprint` and `hint` instead. For a request body that has a `secret` member, an unknown member
  is reported as the field `body` without naming the member, because the name could be a secret.
  Only a member named `secret` makes a body count as carrying one (`carriesSecret`); in any other body
  an unknown member is named in the problem, because the name is what the caller must fix. The value of
  an unknown member is never echoed in either case.
- Every response carries `X-Pandokos-Request-Id` and `Cache-Control: no-store`.

## Collections

`limit` (1 to 200, default 50), `cursor`, `sort` and the filters of the document. A response is
`{"items": [...], "next_cursor": "..."}`; `next_cursor` is absent on the last page. The cursor is
opaque and valid only with the sort that made it.

## Problems

Errors are RFC 9457 problems (`application/problem+json`) with a fixed sentence per code:

| `code` | Status | Raised when |
|---|---|---|
| `invalid_request` | 400 | malformed JSON, an unknown or missing member, a broken rule, an unknown or repeated query parameter, a bad cursor |
| `unauthenticated` | 401 | no, malformed, unknown, revoked or expired key, or a service account that is disabled or outside its validity; the same response in every case |
| `forbidden` | 403 | the principal lacks the permission |
| `tenant_suspended` | 403 | the principal's tenant is not active |
| `not_found` | 404 | no route, a malformed identifier, or a resource that does not exist or belongs to another tenant |
| `conflict` | 409 | the name is in use |
| `invalid_state` | 409 | the resource is in a state that does not allow the operation |
| `request_too_large` | 413 | the body exceeds 1048576 bytes |
| `unsupported_media_type` | 415 | the body is not `application/json` |
| `credential_rejected` | 422 | the provider refused the secret when `validate` was asked; nothing was stored |
| `validation_unavailable` | 502 | the provider could not be asked or gave no clear answer when `validate` was asked; nothing was stored |
| `price_dataset_invalid` | 422 | `runPriceImport` with source `remote`: the downloaded price dataset could not be read; nothing was imported (fixed text, the response bytes are never quoted) |
| `price_source_unavailable` | 502 | `runPriceImport` with source `remote`: the price dataset could not be downloaded; nothing was imported (fixed text) |
| `too_many_attempts` | 429 | sign-in or a password check is delayed or locked, or there are too many sign-in transactions (`Retry-After`) |
| `password_change_required` | 403 | the session must change its password first |
| `csrf_rejected` | 403 | the checks of origin and request forgery failed |
| `sign_in_disabled` | 403 | the sign-in method is switched off, or the origin of the listener is not known |
| `escalation_refused` | 403 | the operation would give, or take, a permission the caller does not hold ([roles guide](../operations/roles.md#4-the-rule-against-escalation)) |
| `support_disabled` | 403 | `openSupportAction` while `support.enabled` is false |
| `role_in_use` | 409 | `deleteRole` for a custom role that a member or a service account still holds |
| `cell_pinned` | 409 | `createOrganization` on a pinned cell, or `createOrganizationTenant` of another organization than the pin's (`tenancy.pinned_organization`) |
| `organization_suspended` | 403 | a change in an organization that is not active (reads still work) |
| `tenant_limit_reached` | 409 | the organization has its maximum number of tenants |
| `suspended_by_platform` | 409 | the organization reactivates a tenant, or cancels a deletion, that the platform requested |
| `organization_has_tenants` | 409 | the deletion of an organization with a tenant that is not being deleted |
| `organization_state` | 409 | the organization is in a state that does not allow the change |
| `upgrade_pending` | 409 | an operation of a feature whose upgrade is not declared complete (`pandokos upgrade complete`): the key versions of an organization, its event webhook and sign-in provider, connections, and pseudonymization. A database that `migrate` of v1.0.0 accepts has recorded the completion of v0.7, so these gates are open |
| `model_not_granted` | 409 | `grantOrganizationModel` for a model the platform has not granted to the organization |
| `identity_already_mapped` | 409 | the identity (issuer and subject) is already mapped onto an account: in the organization for an organization issuer, in the installation for the platform issuer. The answer says no more |
| `issuer_in_use` | 409 | `deleteOrganizationIssuer` while a tenant holds limit rules on identities of the issuer: delete the rules first. Nothing is deleted |
| `idempotency_key_reused` | 422 | the `Idempotency-Key` was used with another request |
| `idempotency_in_progress` | 409 | the first request with the key is still running (`Retry-After`) |
| `idempotency_response_lost` | 409 | the first request succeeded and its response was not kept |
| `scope_busy` | 503 | another write holds the scope of the token vault, or it kept changing; nothing was written, repeat the request (`Retry-After`) |
| `scope_retired` | 409 | a write in a scope that was retired into another; the member `successor` names the scope to use |
| `scope_limit_reached` | 409 | the scope, or a scope with those retired into it, holds its maximum of entries, people or numbers ([limits](../operations/pseudonymization.md#12-limits-and-errors)) |
| `tenant_scope_limit_reached` | 409 | a new scope when the tenant holds its maximum number of scopes, erased ones included |
| `tokens_not_restored` | 409 | `restoreTexts` with `strict` and a token that cannot be restored: nothing is restored, `errors` gives the positions |
| `json_not_preserved` | 422 | a document inside the texts cannot be kept valid; nothing was written |
| `recognizer_not_configured` | 409 | the recognizer is needed (a policy that lists a kind) and this installation has no recognizer address |
| `recognizer_unavailable` | 503 | the recognizer is down, overloaded or answered wrongly; nothing was protected |
| `recognizer_timeout` | 504 | the recognizer did not answer in time; nothing was protected |
| `recognizer_too_large` | 413 | the recognizer refused the size of the texts; nothing was protected |
| `weakening_refused` | 403 | a change of a policy or of a binding that protects less, by a caller without `pseudonymization_policy:weaken`; nothing was changed |
| `policy_in_use` | 409 | `deletePolicy` for a policy to which service accounts are bound |
| `policy_limit_reached` | 409 | a new policy when the tenant holds its maximum number of policies |
| `policy_unusable` | 409 | the content of the account's policy cannot be opened, was lost with a key, or holds an expression this release does not accept: write the policy again |
| `internal` | 500 | an unexpected failure |
| `unavailable` | 503 | the database cannot be reached, or it ended the transaction to resolve a deadlock: nothing was written, repeat the request |

## Users, sessions and members (sprint 4.2)

A person calls the administration API with the session cookie that sign-in sets, in addition to a
key (the document's `security` lists both). Four operations need no credential: `getAuthMethods`,
`signIn`, `startOidcSignIn` and `completeOidcSignIn`. The caller's own sessions are managed with
`signOut`, `changePassword`, `listOwnSessions` and `deleteOwnSession` (permission `session:self`).
The users that the platform manages are `listUsers`, `createUser`, `getUser`, `updateUser`,
`disableUser`, `enableUser`, `unlockUser`, `resetUserPassword` and `revokeUserSessions`; the members
of a tenant are `listMembers`, `createMember`, `getMember`, `updateMember`, `deleteMember`,
`disableMember`, `enableMember`, `unlockMember`, `resetMemberPassword` and `revokeMemberSessions`.
A member that an organization manages carries the `username` of its account there, so the `username` filter of
`listMembers` can give two members.
Every operation that answers 201 takes an `Idempotency-Key` header.

A user is global, with one sign-in method and one managing side. The platform operations show the
users that the platform manages only; a tenant's members are shown by the tenant's operations, and a
user that a tenant manages is reset, disabled, unlocked or signed out by that tenant's administrators
only. A platform user is a member of no tenant. `createMember` creates tenant-managed accounts only (`account: new`);
the users of an organization become members through the memberships their organization sets
(`putOrganizationUserMembership`). A generated password is shown once, in the
response of the creation or the reset; a user cannot disable itself or remove its own last platform
role (`409 invalid_state`).

The behaviour that the schemas cannot say, and the settings behind it, are in the
[sign-in guide](../operations/sign-in.md).

## Roles and support actions (sprint 4.3)

Sixteen operations are added. `listPermissions` (`GET /v1/permissions`) and `listBuiltinRoles`
(`GET /v1/roles`) return the catalogue and the sixteen built-in roles to any authenticated caller
(`identity:read`). A tenant's custom roles are `listRoles`, `getRole` (`role:read`), `createRole`,
`updateRole`, `deactivateRole`, `activateRole` (`role:write`) and `deleteRole` (`role:delete`), under
`/v1/tenants/{tenant}/roles`, a role addressed by its name. `deleteRole` answers `204` and
`409 role_in_use` while the role is held. The platform opens and closes support actions with
`openSupportAction` and `closeSupportAction` (`tenant_support:open`) and reads them with
`listTenantSupportActions` and `getTenantSupportAction` (`tenant_support:read`), under
`/v1/tenant-support/{tenant}/actions`; the platform-side operations answer `404 not_found` for a tenant that
does not exist. The tenant reads the actions of its tenant with `listSupportActions` and
`getSupportAction` (`support_action:read`) and ends one with `endSupportAction` (`support_action:end`), under
`/v1/tenants/{tenant}/support-actions`. `createRole` and `openSupportAction` answer 201 and take an
`Idempotency-Key`. `support_disabled` is answered by `openSupportAction` only: reading and closing work
with `support.enabled` off.

`createPlatformKey` takes an optional `service_account` and no role. The bodies of
the limit-rule operations take an optional `reason`. In `Me`, each `Membership` carries `permissions` and
a platform caller's `support_actions` lists its open actions. Under a support action the platform
principal acts with the tenant's authority, within the permissions of the action, and the guard
`escalation_refused` does not apply to it.

**The construct `x-pandokos-reason: required`.** An operation of the API document may declare it. The
generator then demands a request body with a required string member `reason`, and the generated handler
refuses a reason that is empty after trimming (`400 invalid_request` on `reason`). Nine operations declare
it: `suspendTenant`, `reactivateTenant`, `disableTenantCredential`, `revokeTenantCredential`,
`openSupportAction`, `resetUserPassword`, `resetMemberPassword`, `deactivateRole` and `activateRole`.
The required reason on `suspendTenant` and `reactivateTenant` changes the v0.1 contract, as does
`tenant_setting:write` for `setTenantTimeZone` and `setActiveCurrency`
([roles guide](../operations/roles.md#10-what-changes-for-an-installation-of-v01)). The permissions and
roles are in the [permission reference](permissions.md).

## Reports, exports and audit reading (sprint 6.2)

Twelve operations ([usage guide](../operations/usage.md), [audit guide](../operations/audit.md)):

| Operation | Method and path | Permission |
|---|---|---|
| `getUsageReport` | `GET /v1/tenants/{tenant}/usage-report` | `usage:read` |
| `exportUsageRecords` | `GET /v1/tenants/{tenant}/usage-records/export` | `usage:read` |
| `getLimitUsage` | `GET /v1/tenants/{tenant}/limits/{rule}/usage` | `usage:read` |
| `getMetadataKeys` | `GET /v1/tenants/{tenant}/metadata-keys` | `usage:read` |
| `setMetadataKeys`, `clearMetadataKeys` | `PUT`, `DELETE /v1/tenants/{tenant}/metadata-keys` | `tenant_setting:write` |
| `listAuditEvents`, `getAuditHead`, `exportAuditEvents` | `GET /v1/tenants/{tenant}/audit-events`, `/audit-head`, `/audit-events/export` | `audit:read` |
| `listPlatformAuditEvents`, `getPlatformAuditHead`, `exportPlatformAuditEvents` | `GET /v1/platform-audit-events`, `/v1/platform-audit-head`, `/v1/platform-audit-events/export` | `platform_audit:read` |

No platform role reads a tenant's usage report or export ([ADR 0054](../adr/0054-usage-data-is-the-tenants.md)).

**Two constructs of the generator** ([ADR 0028](../adr/0028-admin-api-generator.md),
[ADR 0064](../adr/0064-usage-rollup-reports-and-exports.md)):

- **Streamed answers.** A `200` whose content is `application/x-ndjson`, optionally also `text/csv`, with
  the schema of one line. The server method returns `*adminapi.Stream` (content type, file name and a
  function that writes), the client method `*adminapi.StreamBody` (content type and a body to read and
  close); a `format` query parameter picks the content when there are two. The three exports use it.
  The answer is `Content-Disposition: attachment`; an error before the first byte is the usual problem,
  and after it the connection is aborted, so a client sees an incomplete transfer (a chunked response
  without its terminator).
- **Raw JSON members.** A member that holds a JSON value the server passes through without decoding it
  (the `detail` of an audit event), so that its numbers keep the text the database stores and the chain
  can be verified from the response.

An optional integer query parameter is checked against its `minimum` only when it is given
(`from_seq`, `to_seq` of the audit exports; an explicit `from_seq=0` is `400`).

## Tenant deletion and key versions (sprint 6.3)

Seven operations ([deletion guide](../operations/tenant-deletion.md), [vault guide](../operations/vault.md),
[ADR 0067](../adr/0067-tenant-deletion-stages-closed-tenants-and-kept-records.md),
[ADR 0068](../adr/0068-key-encryption-key-versions-rotation-and-erasure-in-backups.md)); the document
has 167 operations (at that sprint). The first six are under the tag `tenants`, `listKEKVersions` under the new tag
`vault`.

| Operation | Method and path | Permission | Answer |
|---|---|---|---|
| `requestTenantDeletion` | `POST /v1/tenants/{tenant}/deletion` | `tenant:delete`, reason required | `200` `TenantDeletion` |
| `getTenantDeletion` | `GET /v1/tenants/{tenant}/deletion` | `tenant:read` | `200` `TenantDeletion`; `404` when none was requested |
| `cancelTenantDeletion` | `POST /v1/tenants/{tenant}/deletion/cancel` | `tenant:delete`, reason required | `200` `Tenant` |
| `listTenantDeletions` | `GET /v1/tenant-deletions` | `tenant:read` | a page, newest request first; filter `state` |
| `getDeletedTenantAuditHead` | `GET /v1/tenants/{tenant}/deletion/audit-head` | `platform_audit:read` | `200` `AuditHead` |
| `exportDeletedTenantAuditEvents` | `GET /v1/tenants/{tenant}/deletion/audit-events/export` | `platform_audit:read` | NDJSON stream of `AuditEvent` |
| `listKEKVersions` | `GET /v1/kek-versions` | `kek:read` | every version: `id`, `provider`, `state`, `created_at`, `activated_at`, `retired_at`, `erasures_pending` |

- **`tenant:delete`** is held by `platform-admin` only; `kek:read` by both platform roles. No tenant
  role holds either, and no support action can carry them.
- **Request.** The body is `reason` (1 to 500 characters, required) and `confirm_name`, which must equal
  the tenant's name (`400 invalid_request` on `confirm_name` otherwise). An `active` tenant becomes
  `suspended`; the deletion is scheduled after `tenant_deletion.grace_period`. A tenant that is
  `provisioning`, `deleting` or `deleted` answers `409 invalid_state`. A repeated request while the
  deletion is scheduled answers `200` with the existing deletion and writes nothing; once it is running
  the tenant is `deleting`, so a request answers `409 invalid_state`.
- **Cancel** removes a `scheduled` deletion and leaves the tenant `suspended`. A deletion that started
  answers `409 invalid_state`. While a deletion is scheduled, `reactivateTenant` answers
  `409 invalid_state` with one `errors` entry on `state`.
- **`TenantDeletion`** has `tenant_id`, `state` (`scheduled`, `running`, `completed`), `step`, `reason`,
  `requested_by` (`type`, `id`, `name`), `request_id`, the times `requested_at`, `not_before`,
  `started_at` and `completed_at`, `passes`, `removed` (counts by table), `kek_versions`,
  `backup_erasure` (`state`: `not_applicable` before the step `secrets` ran, then `pending` or
  `complete`; and `pending_kek_versions`),
  `audit` (`anchor_seq`, `last_seq`, `rows`, `original_head`, `resealed_head`; absent before the step
  `audit` ran) and `completion_seq`. The salt of the pseudonyms is in no answer. `step` is the step the
  database records.
- **The kept log.** The two operations of `platform_audit:read` answer `409 invalid_state` until the
  tenant is `deleted`. They read the rewritten log, which holds pseudonyms and no detail, no price and no
  person; the schema of the export is the one of `exportAuditEvents`.
- **Writes for a closed tenant.** Every platform operation that would write a row for a tenant being
  deleted or deleted (`grantModel`, `createPlatformLimit`,
  `openSupportAction`, creating a user that tenant manages, and the others) answers `409 invalid_state`
  with one `errors` entry on `tenant` ("the tenant is being deleted or is deleted"). A principal of the
  tenant gets `403 tenant_suspended`, then `401` once its identities are removed. No new error code was added.

## Events and event destinations (sprint 6.4)

Twelve operations under the new tag `events` ([events guide](../operations/events.md),
[event reference](events.md),
[ADR 0070](../adr/0070-the-outbox-as-a-log-relay-by-destination-and-retention.md),
[ADR 0071](../adr/0071-webhook-destinations-signature-secrets-and-egress.md),
[ADR 0072](../adr/0072-event-types-the-envelope-the-external-reference-and-platform-events.md)); the document
has 179 operations.

| Operation | Method and path | Permission | Answer |
|---|---|---|---|
| `listEventDestinations` | `GET /v1/tenants/{tenant}/event-destinations` | `event_destination:read` | a page of `EventDestination` |
| `createEventDestination` | `POST /v1/tenants/{tenant}/event-destinations` | `event_destination:write` | `201` `EventDestinationCreated`: the destination and its `secret`, once; takes `Idempotency-Key` |
| `getEventDestination` | `GET /v1/tenants/{tenant}/event-destinations/{destination}` | `event_destination:read` | `200` `EventDestination` |
| `updateEventDestination` | `PATCH` the same path | `event_destination:write` | `200` `EventDestination` |
| `deleteEventDestination` | `DELETE` the same path | `event_destination:delete` | `204` |
| `rotateEventDestinationSecret` | `POST …/{destination}/rotate-secret` | `event_destination:write` | `200` `EventDestinationCreated` with the new `secret`, once; takes `Idempotency-Key` |
| `testEventDestination` | `POST …/{destination}/test` | `event_destination:write` | `202` `EventDestinationTest`: the request as recorded |
| `rewindEventDestination` | `POST …/{destination}/rewind` | `event_destination:write` | `200` `EventDestination` |
| `listEventDeadLetters` | `GET …/{destination}/dead-letters` | `event_destination:read` | a page of `EventDeadLetter`, oldest first |
| `replayEventDeadLetters` | `POST …/{destination}/dead-letters/replay` | `event_destination:write` | `200` `{replayed}` |
| `exportEvents` | `GET /v1/tenants/{tenant}/events/export` | `event:read` | `200` NDJSON, one CloudEvents document per line |
| `exportPlatformEvents` | `GET /v1/platform-events/export` | `platform_event:read` | `200` NDJSON over the platform's log |

- **Create** takes `name` (unique in the tenant), `url`, optional `description`, `event_types` (empty: every type
  of the tenant's log) and `enabled` (default `true`). The URL is `https`, at most 2048 characters, no user
  information, no fragment; `http` only for a host of `events.webhook.private_hosts`. A tenant has at most 8
  destinations. The **signing secret** `whsec_…` is generated by the server and is in the first response only; an
  idempotent replay of the request answers without it. Nothing else shows or returns it.
- **Update** takes at least one of `name`, `description`, `url`, `event_types`, `enabled`. Enabling a disabled
  destination clears its failure state.
- **`EventDestination`** has `id`, `tenant_id`, `name`, `description`, `url`, `event_types`, `enabled`,
  `secret_created_at`, `previous_secret_expires_at` (while a replaced secret still signs), `created_at`,
  `updated_at`, `delivery` and `test`. `delivery` has `state` (`idle`, `delivering`, `failing`, `disabled`),
  `cursor`, `head`, `failures`, `failing_since`, `next_attempt_at`, `last_success_at`, `last_failure_at`,
  `last_error`, `last_status`, `dead_letters` and `expired_events`. The URL is readable by every holder of
  `event_destination:read`.
- **Rotate** takes an optional `previous_valid_for_seconds` (0 to 604800, default 86400): how long the previous
  secret keeps signing beside the new one.
- **Test** records a request with a new event ID and answers `202`; it makes no request itself. The **worker**
  sends one `io.pandokos.destination.test.v1` event and records the result in `test` (`event_id`, `requested_at`,
  `completed_at`, `outcome`, `status`; no `completed_at` while it waits).
- **Rewind** takes exactly one of `after` (a sequence number) and `since` (a time); both or neither is
  `400 invalid_request`. The cursor never moves forward. Events that retention removed are not delivered again.
- **Dead letters** have `seq`, `event_id`, `type`, `state` (`dead`, `replay`), `attempts`, `reason` (a delivery
  outcome), `status`, `parked_at`, `replay_requested_at`. **Replay** takes optional `seqs` (up to 1000); absent or
  empty means every dead letter of the destination.
- **Exports** take `after` (default 0), `limit` (1 to 10000, default 1000) and `type` (repeatable, up to 16; the
  tenant's types for `exportEvents`, the platform's for `exportPlatformEvents`). The tenant export reads only the
  tenant's own log. Both are counted by `pandokos.export.kind` (`event`, `platform_event`).
- **No new error code.** An invalid URL, type or name, and a `rewind` with both or neither member, are
  `400 invalid_request`; a name already used and a ninth destination are `409 conflict`; a destination of
  another tenant is `404 not_found`; a vault that cannot seal a new secret is `503 unavailable`.
- **Audit actions**, in the tenant's chain and in the transaction of the change: `event_destination.create`,
  `event_destination.update`, `event_destination.rotate_secret`, `event_destination.rewind`,
  `event_destination.replay` and `event_destination.delete`. The detail holds the name and the host of the URL
  (never its path or query), the types and `enabled`, the cursor or the count; never a secret.
- **The external reference.** `Tenant`, `OrganizationTenantCreate` and `OrganizationTenantUpdate` gain `external_reference` (up to 255
  characters, no control character, empty by default, not unique); `TenantDeletion` carries it read-only. It is set
  with `organization_tenant:write`, by the administrator of the tenant's organization (since sprint 13.1 the
  platform creates and changes no tenant), is audited in `tenant.create` and `tenant.update` when given, and
  every event of the tenant carries it as `tenantref`.
- **Permissions.** `event_destination:read` (a support action may carry it), `event_destination:write`,
  `event_destination:delete`, `event:read` and `platform_event:read`; see [permissions](permissions.md). Events
  are the tenant's: no platform operation returns a tenant's event.

## Organizations (sprint 13.1)

Since sprint 13.1 the platform creates no tenant: it creates **organizations**, and the administrator of an
organization creates its tenants. `createTenant` and `updateTenant` are gone (`tenant:write` with them). The
operations of the platform on organizations and those of an organization on its own tenants, keys and audit log
are below.

| Operation | Method and path | Permission | Answer |
|---|---|---|---|
| `listOrganizations`, `getOrganization` | `GET /v1/organizations`, `/v1/organizations/{organization}` | `platform_organization:read` | `Organization` (with the number of tenants that are not deleted) |
| `createOrganization` | `POST /v1/organizations` | `organization:write` | `201` the organization and its first administrator, once: a service account with `organization-admin` and a key (the default), or a user with a generated password (`administrator`, sprint 13.2); takes `Idempotency-Key`; `409 cell_pinned` on a pinned cell |
| `updateOrganization` | `PATCH /v1/organizations/{organization}` | `organization:write` | `200` |
| `suspendOrganization`, `reactivateOrganization` | `POST …/suspend`, `…/reactivate` | `organization:suspend`, reason required | `200`; its tenants move with it |
| `requestOrganizationDeletion` | `POST …/deletion` | `organization:delete`, reason and `confirm_name` required | `200`; `409 organization_has_tenants` while a tenant is not being deleted |
| `createOrganizationAdministrator` | `POST …/administrators` | `organization:write` | `201`, once: a service account with `organization-admin` and a key, or a user; the way into an organization that has none, and the recovery path; takes `Idempotency-Key` (replaces `createOrganizationAdministratorKey` of sprint 13.1) |
| `listOrganizationKeyVersions`, `rotateOrganizationKey` | `GET`, `POST …/key-versions` | `kek:read`, `kek:rotate` | the versions of the organization's key-encryption key; `409 upgrade_pending` before `pandokos upgrade complete` |
| `createOrganizationTenant` | `POST /v1/organizations/{organization}/tenants` | `organization_tenant:write` (an organization key) | `201` the tenant, its service account (`admin`, or `admin_service_account_name`) and that account's key, once (`admin_key_expires_at` sets its expiry); `409 tenant_limit_reached`; takes `Idempotency-Key` |
| `updateOrganizationTenant` | `PATCH /v1/organizations/{organization}/tenants/{tenant}` | `organization_tenant:write` | `200` |
| `getOwnOrganization` | `GET /v1/organization` | `organization:read` | the organization of the caller; it names none |
| `listOrganizationTenants`, `getOrganizationTenant` | `GET …/tenants`, `GET …/tenants/{tenant}` | `organization_tenant:read` | `OrganizationTenant`: the metadata of the tenant, its `suspended_by` (`organization` or `platform`) and its `deletion`; nothing of its own data |
| `suspendOrganizationTenant`, `reactivateOrganizationTenant` | `POST …/tenants/{tenant}/suspend`, `…/reactivate` | `organization_tenant:suspend`, reason required | `200`; `409 suspended_by_platform` when the platform suspended the tenant |
| `requestOrganizationTenantDeletion`, `getOrganizationTenantDeletion`, `cancelOrganizationTenantDeletion` | `POST`, `GET`, `DELETE …/tenants/{tenant}/deletion` | `organization_tenant:delete` (read: `organization_tenant:read`); the request takes a reason and `confirm_name` | the deletion with the grace period of the installation; the organization cancels only a deletion it requested (`409 suspended_by_platform` otherwise) |
| `listOrganizationKeys`, `createOrganizationKey`, `revokeOrganizationKey` | `GET`, `POST …/keys`, `POST …/keys/{key}/revoke` | `organization_key:read`, `:write`, `:revoke` | the metadata of the keys; `201` a key of a service account of the organization (`service_account` is required; the key holds the account's roles, the account's roles that the caller holds in full: `403 escalation_refused` otherwise), once; takes `Idempotency-Key`; a key may revoke itself |
| `listOrganizationAuditEvents`, `getOrganizationAuditHead`, `exportOrganizationAudit` | `GET …/audit/events`, `…/audit/head`, `…/audit/export` | `organization_audit:read` | the log of the organization, in the form of the tenant's; `pandokos audit verify --organization` checks an export |

An organization principal that names another organization, or a tenant or a key that is not its own, gets `404`,
the answer for one that does not exist.

The platform keeps `suspendTenant`, `reactivateTenant`, `requestTenantDeletion` and `cancelTenantDeletion`; each
writes a row in the log of the tenant's organization too, and a platform suspension takes over the organization's
own. `cancelTenantDeletion` is `409 organization_state` while the organization is being deleted. `Tenant` shows
`organization_id`.

## Identity by level (sprint 13.2)

Since sprint 13.2 every credential belongs to a service account and every person to one level
([ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)). A
key and a token of the same account do the same things. `{organization}`, `{service_account}`, `{issuer}` and `{user}`
are an ID or a name (a username for a user); `{mapping}` and `{action}` are IDs. Lists take the cursor parameters of
the collections. Every `create…` answers `201` and takes an `Idempotency-Key`; a `delete…` of this section answers
`204` (the tenant's `deleteSubjectMapping` and `deleteMember` keep answering `200` with the resource, as in v0.4).
Disabling is the way to retire an account: none is deleted.

**Platform** (the permissions are platform permissions, held by `platform-admin`, and the reads by `platform-auditor`):

| Operation | Method and path | Permission | Answer |
|---|---|---|---|
| `listPlatformServiceAccounts`, `getPlatformServiceAccount` | `GET /v1/platform-service-accounts[/{service_account}]` | `platform_service_account:read` | the accounts, their roles and state |
| `createPlatformServiceAccount`, `updatePlatformServiceAccount` | `POST /v1/platform-service-accounts`, `PATCH …/{service_account}` | `platform_service_account:write` | the account (`name`, `roles` of the platform's); `403 escalation_refused` when the caller does not hold every permission of the roles |
| `disablePlatformServiceAccount`, `enablePlatformServiceAccount` | `POST …/{service_account}/disable`, `…/enable` | `platform_service_account:write` | the account; its keys and tokens are refused while disabled |
| `createPlatformKey` (changed) | `POST /v1/platform-keys` | `platform_key:write` | optional `service_account`; without it a new account `key-<key id>` with `platform-admin` is created. A key has the roles of its account and none of its own |
| `listPlatformSubjectMappings`, `getPlatformSubjectMapping` | `GET /v1/platform-subject-mappings[/{mapping}]` | `platform_subject_mapping:read` | identities of the platform issuers mapped onto platform accounts |
| `createPlatformSubjectMapping` | `POST /v1/platform-subject-mappings` | `platform_subject_mapping:write` | `201`; `409 identity_already_mapped`; `403 escalation_refused` |
| `deletePlatformSubjectMapping` | `DELETE /v1/platform-subject-mappings/{mapping}` | `platform_subject_mapping:delete` | `204` |
| `createPlatformIssuer`, `updatePlatformIssuer` (changed) | `POST /v1/platform-issuers`, `PATCH …/{issuer}` | `platform_issuer:write` | the issuer authenticates the platform's own programs only |
| `createOrganizationAdministrator` | `POST /v1/organizations/{organization}/administrators` | `organization:write` | above |

Removed in sprint 13.2: `createTokenIssuer`, `updateTokenIssuer`, `deleteTokenIssuer`,
`createOrganizationAdministratorKey` and the permissions `token_issuer:write` and `token_issuer:delete`. Removed in
v1.0.0: `listTenantPlatformIssuers`, `listPlatformIssuerTenants`, `deletePlatformIssuerTenant`, `convertPlatformIssuer`
and `listLegacyIdentities` (`404 not_found`), the member `role` of a platform key and of its creation body, the member
for the tenant claim and `tenant_count` of a platform issuer, the member `legacy` of the four issuer and mapping schemas
and the codes `issuer_legacy` and `issuer_not_convertible` ([release page](../releases/v1.0.0.md)). A request that
sends a removed member is `400 invalid_request`.

**Organization** (under `/v1/organizations/{organization}`; an organization principal that names another organization,
or a tenant, issuer, account, user or mapping that is not its own, gets `404`):

| Operation | Method and path (after the organization) | Permission | Answer |
|---|---|---|---|
| `listOrganizationServiceAccounts`, `getOrganizationServiceAccount` | `GET /service-accounts[/{service_account}]` | `organization_service_account:read` | accounts with the three organization roles |
| `createOrganizationServiceAccount`, `updateOrganizationServiceAccount` | `POST /service-accounts`, `PATCH /service-accounts/{service_account}` | `organization_service_account:write` | the account; `403 escalation_refused` |
| `disableOrganizationServiceAccount`, `enableOrganizationServiceAccount` | `POST /service-accounts/{service_account}/disable`, `…/enable` | `organization_service_account:write` | the account; a disabled account refuses its keys and tokens |
| `listOrganizationIssuers`, `getOrganizationIssuer` | `GET /token-issuers[/{issuer}]` | `organization_issuer:read` | the issuers |
| `createOrganizationIssuer`, `updateOrganizationIssuer` | `POST /token-issuers`, `PATCH /token-issuers/{issuer}` | `organization_issuer:write` | the members of v0.4's tenant issuer, binding included; a change of trust (issuer, audience, `jwks_uri`, algorithms, subject claim, required claims), a change of the binding or an enable needs this permission alone, and is recorded in the organization's audit log, not in a tenant's; `409 conflict` on a taken pair or name |
| `deleteOrganizationIssuer` | `DELETE /token-issuers/{issuer}` | `organization_issuer:delete` | `204`; deletes the issuer's mappings, the tenants' included (the count is in the organization's log); `409 issuer_in_use` while a tenant's limit rule names one of its identities |
| `listOrganizationSubjectMappings`, `getOrganizationSubjectMapping` | `GET /subject-mappings[/{mapping}]` | `organization_subject_mapping:read` | the mappings onto the organization's own accounts; never a tenant's |
| `createOrganizationSubjectMapping` | `POST /subject-mappings` | `organization_subject_mapping:write` | `409 identity_already_mapped` when the identity is mapped anywhere in the organization |
| `deleteOrganizationSubjectMapping` | `DELETE /subject-mappings/{mapping}` | `organization_subject_mapping:delete` | `204` |
| `listOrganizationUsers`, `getOrganizationUser`, `getOrganizationUserMembership` | `GET /users[/{user}]`, `GET /users/{user}/tenants/{tenant}` | `organization_user:read` | users of the organization: metadata, never a hash; the roles in a tenant |
| `createOrganizationUser` | `POST /users` | `organization_user:write` | `201` the user with a generated password, once, to be changed at first sign-in |
| `updateOrganizationUser`, `disableOrganizationUser`, `enableOrganizationUser`, `unlockOrganizationUser`, `resetOrganizationUserPassword`, `revokeOrganizationUserSessions` | `PATCH /users/{user}`, `POST /users/{user}/disable`, `…/enable`, `…/unlock`, `…/reset-password`, `…/revoke-sessions` | `organization_user:write` | the user; a reset returns a new generated password once and ends the sessions |
| `putOrganizationUserMembership`, `deleteOrganizationUserMembership` | `PUT`, `DELETE /users/{user}/tenants/{tenant}` | `organization_user:write` | the membership in a tenant of the organization, with the roles of that tenant (`put` replaces them; idempotent); `delete` answers `204`. A member that an organization manages shows `managed_by: organization` in the tenant's member list, and the tenant may remove it but not change its roles |
| `listOrganizationSupportActions`, `getOrganizationSupportAction` | `GET /tenants/{tenant}/support-actions[/{action}]` | `organization_support:read` | the actions the organization opened in a tenant of its own |
| `openOrganizationSupportAction`, `closeOrganizationSupportAction` | `POST /tenants/{tenant}/support-actions`, `POST …/{action}/close` | `organization_support:open` | `201` the action (reason required, 1 to 11 permissions of the support list, as the platform's, a duration); `403 support_disabled`; closing is idempotent |
| `listOrganizationTenantCredentials`, `getOrganizationTenantCredential` | `GET /tenants/{tenant}/credentials[/{credential}]` | `organization_credential:read` | the metadata of the tenant's provider credentials, as the platform reads them; a secret is never read |
| `disableOrganizationTenantCredential`, `revokeOrganizationTenantCredential` | `POST /tenants/{tenant}/credentials/{credential}/disable`, `…/revoke` | `organization_credential:revoke` | reason required; the same bodies and audit rows as the platform's, with the organization principal as actor |

An organization's support action is used by naming it in the request: the organization principal calls the tenant's
own routes (`/v1/tenants/{tenant}/…`) with the header `X-Pandokos-Support-Action: {action}`. Without the header it holds
no tenant permission; with it, the request runs in the organization's transaction with the tenant bound and with the
permissions of the action, and what it changes is audited in the tenant's log with the action's ID. Under the same
rule as the platform's, an action that expired, was closed, belongs to another actor or another organization, or whose
tenant or organization is not active, is the answer of no action (`403 forbidden`).

**Tenant and sign-in**:

| Operation | Change |
|---|---|
| `listTokenIssuers`, `getTokenIssuer` | read the issuers of the tenant's organization (metadata, `token_issuer:read`) |
| `listSubjectMappings`, `createSubjectMapping`, `getSubjectMapping`, `deleteSubjectMapping` | same paths and permissions; `issuer` names an issuer of the organization (an ID or a name). `409 identity_already_mapped` when the identity is mapped anywhere in the organization |
| `signIn`, `getAuthMethods` | optional `organization` (its name): with it the account is looked up in that organization; an unknown organization answers as an unknown user; `getAuthMethods?organization=` answers `local` for any name |
| `getMe` | `organization` (id, name) for organization principals and for members of its tenants; `service_account` for programs, including organization service accounts, which read their own identity with `identity:read` |

Audit actions written by these operations: in the platform's log `platform_service_account.create|update|disable|enable`,
`platform_subject_mapping.create|delete` and
`organization.administrator_create` (also in the organization's); in the organization's log
`organization_service_account.create|update|disable|enable`, `organization_issuer.create|update|delete`,
`organization_subject_mapping.create|delete`,
`organization_user.create|update|disable|enable|unlock|password_reset|sessions_revoke|membership_set|membership_remove`,
`support_action.open|close` (also in the tenant's), `auth.sign_in` and `auth.failure`; in the tenant's log what the
tenant's routes write today (`subject_mapping.*`, `support_action.*`, credential and member rows), with the organization
principal as actor. Details name identifiers, names, roles and counts, never a secret, a hash or a token. Rows written
by the conversions of v0.5 to v0.7 and by `migrate` of v1.0.0 (`identity.convert`, `identity.split_disable`,
`organization_user.split` and the like) stay in the logs. The guides are
[tokens](../operations/tokens.md), [organizations](../operations/organizations.md), [sign-in](../operations/sign-in.md)
and [upgrade](../operations/upgrade.md).

## Governance (sprint 13.3)

Grants, ceilings, usage totals and events by level ([limits guide](../operations/limits.md#18-the-three-levels), [usage guide](../operations/usage.md#17-totals-by-level), [events guide](../operations/events.md#the-webhook-of-an-organization), [ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md), [ADR 0093](../adr/0093-usage-totals-by-level.md), [ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)).
Every route under
`/v1/organizations/{organization}` answers `404` for an organization that is not the caller's, and the writes below
answer `404` for an organization or a tenant that is not `active` or `suspended` (a deleting or deleted one is not a target).

| Operation | Method and path | Permission | Answer |
|---|---|---|---|
| `listModelGrants` | `GET /v1/models/{model}/grants` | `catalog:read` | the organizations the platform granted the model to, with the tenants' grants counted (changed: it lists organizations) |
| `grantModel`, `revokeModelGrant` | `PUT`, `DELETE /v1/models/{model}/grants/{organization}` | `catalog:write` | the grant of the model to an organization; revoking it also removes the grants of its tenants in the same transaction (`tenant_grants_removed` in the audit row); idempotent. A model of availability `all` reaches every tenant and needs no grant |
| `listOrganizationModelGrants` | `GET /v1/organizations/{organization}/model-grants` | `organization_grant:read` | the models the organization holds, each with the tenants that were granted it |
| `grantOrganizationModel`, `revokeOrganizationModel` | `PUT`, `DELETE /v1/organizations/{organization}/model-grants/{model}/tenants/{tenant}` | `organization_grant:write` | the grant of a model to one of the organization's tenants; `409 model_not_granted` while the organization does not hold the model; revoking returns the grant as it was, `404` when there is none |
| `listPlatformLimits`, `createPlatformLimit`, `getPlatformLimit`, `updatePlatformLimit`, `deletePlatformLimit` | `/v1/platform-limits`, `/v1/platform-limits/{rule}` | `platform_limit:read`, `:write`, `:delete` | the platform's ceilings on **organizations** (changed: the member `organization` replaces `tenant`; absent, the rule is the default for every organization) |
| `getOrganizationLimitTimeZone`, `setOrganizationLimitTimeZone` | `GET`, `PUT /v1/organizations/{organization}/limit-time-zone` | `platform_limit:read`, `platform_limit:write` | the IANA zone in which the days and months of the organization's ceilings of level `platform` start; UTC until set |
| `listOrganizationPlatformLimits` | `GET /v1/organizations/{organization}/platform-limits` | `organization_limit:read` | the ceilings the platform set for the organization (its defaults and its own rows), read-only |
| `listOrganizationLimits`, `createOrganizationLimit` | `GET`, `POST /v1/organizations/{organization}/limits` | `organization_limit:read`, `organization_limit:write` | the organization's ceilings on its tenants; `tenant` (name or ID) on creation, absent for the default of every tenant |
| `getOrganizationLimit`, `updateOrganizationLimit`, `deleteOrganizationLimit` | `GET`, `PATCH`, `DELETE …/limits/{rule}` | `organization_limit:read`, `:write`, `:delete` | the rule; `PATCH` as `updateLimit` |
| `listTenantOrganizationLimits` | `GET /v1/tenants/{tenant}/organization-limits` | `limit:read` | what a tenant sees: the organization's defaults and its rows for the tenant (a row replaces the default of the same scope and metric); replaces `listTenantPlatformLimits`, removed |
| `getOrganizationUsageReport`, `exportOrganizationUsage` | `GET /v1/organizations/{organization}/usage-report`, `…/usage-export` | `organization_usage:read` | totals per tenant, provider, model, currency and period |
| `getPlatformUsageReport`, `exportPlatformUsage` | `GET /v1/platform-usage-report`, `/v1/platform-usage-export` | `platform_usage:read` | totals per organization, provider, model, currency and period; no row or column names a tenant; `organization` (name or ID) filters |
| `getOrganizationEventWebhook`, `putOrganizationEventWebhook`, `deleteOrganizationEventWebhook` | `GET`, `PUT`, `DELETE /v1/organizations/{organization}/event-webhook` | `organization_event:read`, `organization_event:write` | the webhook and the state of its delivery; the first `PUT` creates it and returns the signing secret once; `DELETE` returns it as it was |
| `rotateOrganizationEventWebhookSecret` | `POST …/event-webhook/rotate-secret` | `organization_event:write` | `200`, the new secret once; the previous one keeps signing for `previous_valid_for_seconds` (default 86400, at most 604800); takes `Idempotency-Key` |
| `getOrganizationSigninProvider`, `putOrganizationSigninProvider`, `deleteOrganizationSigninProvider` | `GET`, `PUT`, `DELETE /v1/organizations/{organization}/signin-provider` | `organization_signin_provider:read`, `organization_signin_provider:write` | the identity provider the users of the organization sign in with; `client_secret` is required when it is created, optional afterwards (but required when the issuer changes) and never returned; `DELETE` returns it as it was |
| `exportOrganizationEvents` | `GET /v1/organizations/{organization}/events/export` | `organization_event:read` | NDJSON, oldest first, one CloudEvents document per line; `after` (a sequence number) and `limit` (1 to 1000, default 100) |
| `getMe`, `getOwnOrganization` | `GET /v1/me`, `GET /v1/organization` | as before | `getMe` of a tenant principal gains `organization` {`id`, `name`, `display_name`} and `usage_totals_read_by: "organization"`; `getOwnOrganization` gains `usage_totals_read_by: "platform"` |

- **Cells, keys and the sign-in provider (sprint 13.4).** Audit actions: `organization_signin_provider.put` and `.delete` in the organization's log
  (the detail names the host of the issuer, the client ID, the count of rules, `enabled` and whether the secret changed, never the secret),
  `organization_signin_provider.reseal` (both logs), `auth.sign_in` with `method: oidc` and `user.create` with `source: idp` in the organization's log,
  `identity.federated_adopt` (both logs); in the platform's log `organization.export_for_move`, `organization.move_in`, `organization.move_out`,
  `organization_kek.transit_create`, `organization_kek.transit_adopt` and `organization_kek.transit_destroy`; in the organization's log `organization.move_in` and in each tenant's
  `tenant.move_in`. `startOidcSignIn` takes the query parameter `organization` (the provider of that organization; absent, the platform's);
  `getAuthMethods?organization=` also answers `oidc` with the provider's display name and `start_path` when the organization has an enabled provider;
  `OrganizationUser` gains `sign_in` (`local` or `oidc`) and its `username` is optional. No new problem code. The CLI commands are
  `organization signin-provider show|set|delete` and `organization-move`; `kek list --organization` shows the state of the organization's transit key
  and `kek check --organization-keys` proves the key service's policy ([sign-in guide](../operations/sign-in.md#9b-the-provider-of-an-organization),
  [move guide](../operations/organization-move.md), [external key guide](../operations/external-key.md#13-a-transit-key-for-each-organization)).

- **Removed at once, everywhere:** `listTenantPlatformLimits`, the member `tenant` of platform limits and the tenant in the
  path of model grants. The CLI answers a removed command with the new one.
- **Ceilings.** A rule has the members of a tenant's rule (section "Limits"), without a subject. A cost ceiling of level
  `platform` or `organization` is accepted only in the **billing currency** of the organization and refused while it has none
  (`400` on `currency`). A cost ceiling in another currency that an upgrade converted keeps working; it
  cannot be created again. The writes name only an organization or tenant that is `active` or `suspended`.
- **Totals.** `from` and `to` are RFC 3339 instants on a whole hour, at most 400 days apart; `period` is `hour`, `day`, `month`
  (UTC; default `day`) or `total`. A row holds `period_start`, `provider`, `model`, `currency`, `billing_currency` (whether the
  currency is the organization's billing currency), `requests`, `input_tokens`, `output_tokens`, `cost` (a decimal string) and
  `unpriced_requests`, and the tenant (`tenant_id`, `tenant_name`) in the organization's report or the organization
  (`organization_id`, `organization_name`) in the platform's. Nothing is converted or added across currencies. The report is a
  JSON page with `complete_until`, the lowest rollup watermark among the tenants read: totals before it are complete, those
  after it may still change. The export is the same rows as NDJSON or CSV (`format`), streamed. They read the hourly rollups
  only and never `usage_record` (a record, principal, key or request is not reachable by an organization or the platform).
  The cost of a report over thousands of tenants is in the [usage guide](../operations/usage.md#17-totals-by-level).
- **The webhook.** `PUT` takes `url` and `enabled` (default `true`). The address passes the checks of a tenant's destination
  (scheme `https`, no credentials or fragment, resolution, no private range, no redirects) at the write and at every delivery;
  `localhost` and `*.localhost` are refused at registration unless listed in `events.webhook.private_hosts`. The address is
  readable by every holder of `organization_event:read`: it carries no secret, and the audit row names its host only
  (`url_host`, `enabled`). The webhook needs the organization's key, so a write before `pandokos upgrade complete` is
  `409 upgrade_pending`. The secret
  (`whsec_…`) is shown once by the call that creates or rotates it, is sealed with the organization's key and is never in a
  later response, an audit detail, a log line, a metric or an export. The webhook's state shows `cursor_seq`, `failures`,
  `failing_since`, `next_attempt_at`, the last success and failure, `last_error`, `last_status`, `skipped_events` and
  `last_skipped_seq`.
- **Audit.** A platform write on an organization's grants or ceilings is a row in the platform's log and in the
  organization's; an organization's write on a tenant's grants or ceilings is a row in the organization's log and in the
  tenant's; the webhook's writes and the exports are rows of the organization's log. Sixteen actions are new:
  `model_grant.grant` and `model_grant.revoke` (platform and organization logs; resource `model`; `tenant_grants_removed`
  on a revoke), `organization_grant.grant` and `organization_grant.revoke` (organization and tenant logs),
  `platform_limit.create`, `platform_limit.update`, `platform_limit.delete` (platform and organization logs; the detail names the organization, not a tenant),
  `organization_limit_time_zone.set` (platform and organization logs), `organization_limit.create`, `organization_limit.update`, `organization_limit.delete`
  (organization and tenant logs), `organization_event_webhook.put`, `organization_event_webhook.rotate`,
  `organization_event_webhook.delete` (organization log; no secret),
  `organization_usage.export` (organization log), `platform_usage.export` (platform log) and `organization_event.export`
  (organization log), and `governance.convert` (platform log, once, written by the conversion with the counts). Reading
  a report is not audited, an export is.
- **CLI.** `organization grants list|grant|revoke --organization O [--tenant T] [MODEL]`;
  `organization limits list|create|get|update|delete` (as `limit …` with `--tenant` naming the tenant the ceiling is for);
  `organization platform-limits list`; `organization usage report|export` and `platform usage report|export` (`--from`,
  `--to`, `--period`, `--format ndjson|csv`, `--out`; `--organization` on the platform's);
  `organization events export [--after N] [--limit N] [--out FILE]`;
  `organization webhook show|set|rotate-secret|delete` (`set --url U [--disabled] [--secret-out FILE]`;
  `rotate-secret [--previous-valid-for SECONDS] [--secret-out FILE]`; the secret is written only to a new file of mode 0600);
  `platform-limit time-zone show|set --organization O`; `limit organization --tenant T` shows the ceilings that apply to the
  tenant. Changed: `model grant|revoke MODEL --organization O` (`revoke-grant` and `--tenant` are gone),
  `platform-limit create --organization O` (`--for-tenant` is gone) and `limit platform` is now `limit organization`.

## Pseudonymization

The token vault is under `/v1/tenants/{tenant}/pseudonymization`. The name of a scope is a member of the body,
never of the address or of a query, and every request body is marked `x-pandokos-values`. No operation takes an
`Idempotency-Key`. The thirteen operations of the vault answer `409 upgrade_pending` until an upgrade to schema 41 is
declared complete; of the nine of policies and bindings, the four that write wait for schema 43 and the five that read
do not.

| Operation | Method and path | Permission |
|---|---|---|
| `protectTexts` | `POST .../pseudonymization/protect` | `pseudonymization:protect` |
| `restoreTexts` | `POST .../pseudonymization/restore` | `pseudonymization:restore` |
| `checkTexts` | `POST .../pseudonymization/check` | `pseudonymization:protect` |
| `registerPeople` | `POST .../pseudonymization/people/register` | `pseudonymization:protect` |
| `removePeople` | `POST .../pseudonymization/people/remove` | `pseudonymization:protect` |
| `exportVaultValues` | `POST .../pseudonymization/values/export` | `pseudonymization:export` |
| `eraseValues` | `POST .../pseudonymization/erase` | `pseudonymization:manage` |
| `retireScope` | `POST .../pseudonymization/scopes/retire` | `pseudonymization:manage` |
| `configureScope` | `POST .../pseudonymization/scopes/configure` | `pseudonymization:manage` |
| `describeScope` | `POST .../pseudonymization/scopes/describe` | `pseudonymization:manage` |
| `listScopes` | `GET .../pseudonymization/scopes` | `pseudonymization:manage` |
| `getPseudonymizationSettings` | `GET .../pseudonymization/settings` | `pseudonymization:manage` |
| `updatePseudonymizationSettings` | `PATCH .../pseudonymization/settings` | `pseudonymization:manage` |
| `getPseudonymizationKinds` | `GET .../pseudonymization/kinds` | `pseudonymization:manage` |
| `getOrganizationPseudonymizationExport`, `putOrganizationPseudonymizationExport`, `deleteOrganizationPseudonymizationExport` | `GET`, `PUT`, `DELETE /v1/organizations/{organization}/pseudonymization/export` | `organization_pseudonymization:manage` |
| `listPolicies` | `GET .../pseudonymization/policies` | `pseudonymization_policy:read` |
| `getPolicy` | `GET .../pseudonymization/policies/{policy}` | `pseudonymization_policy:read` |
| `getPolicyContent` | `GET .../pseudonymization/policies/{policy}/content` | `pseudonymization_policy:write` |
| `putPolicy` | `PUT .../pseudonymization/policies/{policy}` | `pseudonymization_policy:write` |
| `deletePolicy` | `DELETE .../pseudonymization/policies/{policy}` | `pseudonymization_policy:write` |
| `listPolicyBindings` | `GET .../pseudonymization/bindings` | `pseudonymization_policy:read` |
| `getAccountPolicy` | `GET .../pseudonymization/accounts/{service_account}` | `pseudonymization_policy:read` |
| `setAccountPolicy` | `PUT .../pseudonymization/accounts/{service_account}` | `pseudonymization_policy:write` |
| `clearAccountPolicy` | `DELETE .../pseudonymization/accounts/{service_account}` | `pseudonymization_policy:write` |

`exportVaultValues` answers a stream of `application/x-ndjson`, a line for each token of each scope with its value in
clear; the body names 1 to 100 scopes in `scopes`, or is `{}` for every scope. A row of audit for each piece of at most
200 tokens is committed before its lines. A refusal comes before the first byte; a stream that fails is cut
([export guide](../operations/tenant-export.md#the-vault-on-request)).

`getPseudonymizationKinds` (`pandokos pseudonymization kinds`) answers what the recognizer of the installation finds,
and for each kind whether a policy of the tenant can list it. Its `languages` are those the recognizer knows, and
`similar_languages` those of them where the setting `similar_words` of a scope acts.

`registerPeople` looks at no form: a declared value is refused only when it is empty or too long. A name given as
`text` is one word, looked for whole; `given` and `family` are each looked for. With a recognizer each is judged where
it stands; without one every occurrence is replaced ([declared people](../operations/pseudonymization.md#6-declared-people)).

`listScopes`, `listPolicies` and `listPolicyBindings` take `limit` and `cursor`; the cursor is the `next_cursor`
of the page before, and is left out for the first page.

The settings of a tenant also hold the export of the text of protected calls over OTLP/HTTP: `export_enabled`
(off until written on), `export_endpoint` (the base address of the collector, `/v1/traces` is appended) and
`export_headers`. The headers are secrets: they are sealed, never returned, and written again whenever the
address changes (`export_headers_set` says whether some are stored). The address is `https` on a public
address, or on a host of `events.webhook.private_hosts`, with no user info, query or fragment. An organization
can set one destination for its tenants: a tenant with no address of its own uses it, and each tenant still
turns the export on. Writing these waits for schema 44.

A change of a policy or of a binding that protects less than what it replaces needs
`pseudonymization_policy:weaken` too, and is otherwise refused with `weakening_refused`. Only the content of a
policy holds its patterns, terms and allow values.

## The accepted subset of OpenAPI 3.1

`internal/apigen` accepts a deliberate subset and fails on anything else: `openapi: 3.1.0`; path
items with `get`, `post`, `patch`, `put`, `delete`; operations with a unique lower-camel-case
`operationId` and a mandatory `x-pandokos-permission` (or `x-pandokos-public: true` with `security: []` for the four sign-in operations; a `303` response with a `Location` header as the only response of a public `GET`; the header parameter `IdempotencyKey`; `x-pandokos-lenient-query: true`; `headers` on responses are accepted and ignored); exactly one tag per operation, and on every tag `x-pandokos-owner`, which is `kernel` or the name of the module (kebab case) that serves the operations of the tag; path parameters that are strings with a
pattern, query parameters that are optional strings, enumerations or integers; flat JSON request
bodies; `x-pandokos-values: true` on the schema of a request body that carries personal values (an unknown member of such a body is answered with the path of the object that holds it, never with its name); exactly one 2xx response; every other response `application/problem+json` with the schema
`Problem`; component objects with `additionalProperties: false`. A keyword it does not know is an
error, so the document cannot state a rule the generated code does not enforce.

## Commands

Every operation has one CLI command that only calls the generated client, except the public
operations and the operations on the caller's own session: the CLI authenticates with a key.
`TENANT` and `SERVICE_ACCOUNT` accept an ID or a name; a user or a member also a username (refused when two
members have it: give the ID). A
deleted tenant keeps its name and a new tenant may take it again: a name that more than one tenant
holds is refused with the IDs and states of those tenants, and the command is given the ID. The
commands that return a generated password print it once on standard output, or write it with
`--password-out FILE` to a new file of mode 0600.

| Command | Operation |
|---|---|
| `whoami` | `getMe` |
| `organization pseudonymization-export get`, `set` (`--file`, default standard input), `delete` (`--organization` defaults to the key's own) | `getOrganizationPseudonymizationExport`, `putOrganizationPseudonymizationExport`, `deleteOrganizationPseudonymizationExport` |
| `tenant list`, `create` (`--organization` required, `--time-zone`, `--external-reference`, `--admin-name`, `--admin-key-expires-at`), `get` (shows `active_currency`, `active_currency_in_force`, `active_currency_effective_from`), `suspend` and `reactivate` (`--reason` required) | `listTenants`, `createOrganizationTenant`, `getTenant`, `suspendTenant`, `reactivateTenant` |
| `tenant list`, `get`, `suspend`, `reactivate`, `delete`, `deletion get`, `deletion cancel` with the key of an organization (`--organization` defaults to its own) | `listOrganizationTenants`, `getOrganizationTenant`, `suspendOrganizationTenant`, `reactivateOrganizationTenant`, `requestOrganizationTenantDeletion`, `getOrganizationTenantDeletion`, `cancelOrganizationTenantDeletion` |
| `organization key list`, `create` (`--service-account` required, `--key-out`), `revoke`; `organization audit list`, `head`, `export`; `organization get` with the key of an organization | `listOrganizationKeys`, `createOrganizationKey`, `revokeOrganizationKey`, `listOrganizationAuditEvents`, `getOrganizationAuditHead`, `exportOrganizationAudit`, `getOwnOrganization` |
| `organization list`, `get`, `create`, `update`, `suspend`, `reactivate` (`--reason` required), `delete` (`--reason`, `--confirm-name`), `administrator` (`--name`, `--expires-at`, `--key-out`) | `listOrganizations`, `getOrganization`, `createOrganization`, `updateOrganization`, `suspendOrganization`, `reactivateOrganization`, `requestOrganizationDeletion`, `createOrganizationAdministrator` |
| `kek list`, `kek rotate` (`--organization` for the key of an organization) | `listKEKVersions`, `listOrganizationKeyVersions`, `rotateOrganizationKey` |
| `service-account list`, `create`, `get`, `update`, `disable`, `enable` | `listServiceAccounts`, `createServiceAccount`, `getServiceAccount`, `updateServiceAccount`, `disableServiceAccount`, `enableServiceAccount` |
| `key list`, `create`, `get`, `revoke` | `listVirtualKeys`, `createVirtualKey`, `getVirtualKey`, `revokeVirtualKey` |
| `platform-key list`, `create` (`--service-account`), `get`, `revoke` | `listPlatformKeys`, `createPlatformKey`, `getPlatformKey`, `revokePlatformKey` |
| `credential list`, `create`, `get`, `update`, `replace`, `disable`, `enable`, `set-default`, `revoke`, `delete` | `listCredentials`, `createCredential`, `getCredential`, `updateCredential`, `replaceCredentialSecret`, `disableCredential`, `enableCredential`, `setDefaultCredential`, `revokeCredential`, `deleteCredential` |
| `tenant-credential list`, `get`, `disable`, `revoke` (`--reason` required on the last two) | `listTenantCredentials`, `getTenantCredential`, `disableTenantCredential`, `revokeTenantCredential` |
| `provider list`, `create`, `get`, `update`, `delete` | `listProviders`, `createProvider`, `getProvider`, `updateProvider`, `deleteProvider` |
| `endpoint list`, `create`, `get`, `update`, `delete` (after `PROVIDER`) | `listEndpoints`, `createEndpoint`, `getEndpoint`, `updateEndpoint`, `deleteEndpoint` |
| `model list`, `create`, `get`, `update`, `delete`, `grants`, `grant`, `revoke` (`--organization`; replaces `revoke-grant`) | `listModels`, `createModel`, `getModel`, `updateModel`, `deleteModel`, `listModelGrants`, `grantModel`, `revokeModelGrant` |
| `price list`, `override`, `delete`, `clear-override` (after `MODEL`) | `listPriceVersions`, `createPriceOverride`, `deletePriceVersion`, `clearPriceOverride` |
| `price-import list`, `get`, `run` | `listPriceImports`, `getPriceImport`, `runPriceImport` |
| `tenant-model list` | `listTenantModels` |
| `model-restriction get`, `set`, `clear` | `getModelRestriction`, `setModelRestriction`, `clearModelRestriction` |
| `capability check` | `getCapability` |
| `usage list` | `listUsageRecords` |
| `usage report` (`--month`, `--from`, `--to`, `--period`, `--group-by`, `--provider`, `--model`) | `getUsageReport` |
| `usage export` (`--from`, `--to`, `--provider`, `--format ndjson\|csv`, `--out`; a window over 31 days is split into requests) | `exportUsageRecords` |
| `limit usage RULE` | `getLimitUsage` |
| `metadata-keys get`, `set`, `clear` (with `--tenant`; keys as arguments) | `getMetadataKeys`, `setMetadataKeys`, `clearMetadataKeys` |
| `audit list`, `head`, `export` (with `--tenant`; filters `--from`, `--to`, `--action`, `--resource-type`, `--resource-id`, `--actor-type`, `--actor-id`, `--outcome`, `--request-id`, `--support-action-id`; `--from-seq`, `--to-seq` on `export`) | `listAuditEvents`, `getAuditHead`, `exportAuditEvents` |
| `platform-audit list`, `head`, `export` (as above, without `--tenant` and `--support-action-id`) | `listPlatformAuditEvents`, `getPlatformAuditHead`, `exportPlatformAuditEvents` |
| `audit verify`, `platform-audit verify` (`--expect-head`, `--from-seq`, `--file`) | none: a composite command that reads the head and the export and checks the chain ([audit guide](../operations/audit.md)) |
| `export (--platform \| --tenant ID) [--out FILE]`, `apply --file FILE (--platform \| --tenant ID) [--dry-run]` | none: composite commands over the API ([declarative guide](../operations/declarative.md)) |
| `price-list lists`, `list`, `get`, `set`, `delete`, `currency get`, `currency set` | `listPriceLists`, `listPriceListVersions`, `getPriceListVersion`, `createPriceListVersion`, `deletePriceListVersion`, `getActiveCurrency`, `setActiveCurrency` |
| `token-issuer list`, `get` | `listTokenIssuers`, `getTokenIssuer` (`create`, `update` and `delete` are removed: the organization registers issuers, below) |
| `subject-mapping list`, `create`, `get`, `delete` | `listSubjectMappings`, `createSubjectMapping`, `getSubjectMapping`, `deleteSubjectMapping` |
| `platform-issuer list`, `create`, `get`, `update`, `delete` | `listPlatformIssuers`, `createPlatformIssuer`, `getPlatformIssuer`, `updatePlatformIssuer`, `deletePlatformIssuer` |
| `platform-service-account list`, `create`, `get`, `update`, `disable`, `enable` | `listPlatformServiceAccounts`, `createPlatformServiceAccount`, `getPlatformServiceAccount`, `updatePlatformServiceAccount`, `disablePlatformServiceAccount`, `enablePlatformServiceAccount` |
| `platform-subject-mapping list`, `create`, `get`, `delete` | `listPlatformSubjectMappings`, `createPlatformSubjectMapping`, `getPlatformSubjectMapping`, `deletePlatformSubjectMapping` |
| `organization-service-account list`, `create`, `get`, `update`, `disable`, `enable` | `listOrganizationServiceAccounts`, `createOrganizationServiceAccount`, `getOrganizationServiceAccount`, `updateOrganizationServiceAccount`, `disableOrganizationServiceAccount`, `enableOrganizationServiceAccount` |
| `organization-issuer list`, `create`, `get`, `update`, `delete` | `listOrganizationIssuers`, `createOrganizationIssuer`, `getOrganizationIssuer`, `updateOrganizationIssuer`, `deleteOrganizationIssuer` |
| `organization-subject-mapping list`, `create`, `get`, `delete` | `listOrganizationSubjectMappings`, `createOrganizationSubjectMapping`, `getOrganizationSubjectMapping`, `deleteOrganizationSubjectMapping` |
| `organization-user list`, `create`, `get`, `update`, `disable`, `enable`, `unlock`, `reset-password`, `revoke-sessions`, `set-membership`, `remove-membership` | `listOrganizationUsers`, `createOrganizationUser`, `getOrganizationUser`, `updateOrganizationUser`, `disableOrganizationUser`, `enableOrganizationUser`, `unlockOrganizationUser`, `resetOrganizationUserPassword`, `revokeOrganizationUserSessions`, `putOrganizationUserMembership`, `deleteOrganizationUserMembership` (`get --tenant T` is `getOrganizationUserMembership`) |
| `organization-support list`, `open` (`--tenant`, `--reason` required, `--permission` repeatable, `--duration`), `get`, `close` | `listOrganizationSupportActions`, `openOrganizationSupportAction`, `getOrganizationSupportAction`, `closeOrganizationSupportAction` |
| `organization-credential list`, `get`, `disable`, `revoke` (`--tenant`; `--reason` required on the last two) | `listOrganizationTenantCredentials`, `getOrganizationTenantCredential`, `disableOrganizationTenantCredential`, `revokeOrganizationTenantCredential` |
| `platform-user list`, `create`, `get`, `update`, `disable`, `enable`, `reset-password` (`--reason` required), `unlock`, `revoke-sessions` | `listUsers`, `createUser`, `getUser`, `updateUser`, `disableUser`, `enableUser`, `resetUserPassword`, `unlockUser`, `revokeUserSessions` |
| `member list`, `add`, `get`, `update`, `remove`, `disable`, `enable`, `reset-password` (`--reason` required), `unlock`, `revoke-sessions` (with `--tenant`) | `listMembers`, `createMember`, `getMember`, `updateMember`, `deleteMember`, `disableMember`, `enableMember`, `resetMemberPassword`, `unlockMember`, `revokeMemberSessions` |
| `permission list` | `listPermissions` |
| `role builtin`, `role list`, `create`, `get`, `update`, `deactivate`, `activate`, `delete` (with `--tenant`; `--permission` repeatable, on `update` it replaces the set; `--reason` required on `deactivate` and `activate`) | `listBuiltinRoles`, `listRoles`, `createRole`, `getRole`, `updateRole`, `deactivateRole`, `activateRole`, `deleteRole` |
| `tenant-support open` (`--reason` required, `--permission` repeatable, `--duration`), `list`, `get`, `close` (with `--tenant`) | `openSupportAction`, `listTenantSupportActions`, `getTenantSupportAction`, `closeSupportAction` |
| `support-action list`, `get`, `end` (with `--tenant`) | `listSupportActions`, `getSupportAction`, `endSupportAction` |
| `import-prices (--file FILE \| --embedded) [--dry-run]` | none: a host command that reads a price dataset and writes through the database ([catalogue guide](../operations/catalogue.md)) |
| `tenant delete TENANT --reason R --confirm-name NAME` | `requestTenantDeletion` |
| `tenant deletion get TENANT`, `tenant deletion cancel TENANT --reason R`, `tenant deletion list` (`--state`) | `getTenantDeletion`, `cancelTenantDeletion`, `listTenantDeletions` |
| `tenant deletion audit-head TENANT`, `tenant deletion audit-export TENANT` (`--out FILE`) | `getDeletedTenantAuditHead`, `exportDeletedTenantAuditEvents` |
| `tenant deletion verify TENANT` | none: a composite command that checks the completion record against both chains ([deletion guide](../operations/tenant-deletion.md)) |
| `kek-version list` | `listKEKVersions` |
| `tenant-export --tenant ID --out DIR` (`--usage-from`, `--with vault`), `tenant-export schema` | none: composite commands over the API (`exportVaultValues` is read with `--with vault` only and has no command of its own); the second needs no server ([export guide](../operations/tenant-export.md)) |
| `kek generate --out FILE` | none: a local command that writes a key-encryption key ([vault guide](../operations/vault.md)) |

### Credentials

The tenant operations are under `/v1/tenants/{tenant}/credentials`; they need the `credential:*`
permissions of the tenant. `PUT .../secret` (`replaceCredentialSecret`) replaces the secret; `POST`
`.../disable`, `.../enable`, `.../revoke` and `.../set-default` change the state. Revocation is final and
destroys the sealed secret. The platform operations are under `/v1/tenant-credentials/{tenant}`: they
list and read metadata and disable or revoke with a mandatory `reason`; no platform operation accepts
or returns a secret, and the audit row is written in the tenant's log.

| Operation | Method and path | Permission |
|---|---|---|
| `listCredentials` | `GET /v1/tenants/{tenant}/credentials` | `credential:read` |
| `createCredential` | `POST /v1/tenants/{tenant}/credentials` | `credential:write` |
| `getCredential` | `GET .../credentials/{credential}` | `credential:read` |
| `updateCredential` | `PATCH .../credentials/{credential}` | `credential:write` |
| `deleteCredential` | `DELETE .../credentials/{credential}` | `credential:delete` |
| `replaceCredentialSecret` | `PUT .../credentials/{credential}/secret` | `credential:rotate` |
| `disableCredential`, `enableCredential` | `POST .../{credential}/disable`, `/enable` | `credential:write` |
| `setDefaultCredential` | `POST .../{credential}/set-default` | `credential:write` |
| `revokeCredential` | `POST .../{credential}/revoke` | `credential:delete` |
| `listTenantCredentials` | `GET /v1/tenant-credentials/{tenant}` | `tenant_credential:read` |
| `getTenantCredential` | `GET /v1/tenant-credentials/{tenant}/{credential}` | `tenant_credential:read` |
| `disableTenantCredential`, `revokeTenantCredential` | `POST .../{credential}/disable`, `/revoke` | `tenant_credential:revoke` |

Connection flags: `--server`, `--key-file`, `--ca-file` (variables `PANDOKOS_CLI_SERVER`,
`PANDOKOS_CLI_KEY_FILE`, `PANDOKOS_CLI_CA_FILE`) and `-o text|json`. There is no flag or variable
that holds the key itself, and none that skips certificate verification. The CLI does not follow redirects: `--server` is the
final address, and a redirect is an error that names the address it points to. In the text output a control character of a value (a line
break, a tab, an escape sequence of a terminal) is written as an escape: `\n`, `\t`, `\x1b`. A program that needs the value as it is
reads `-o json`, where it is a JSON escape. An export (`export`, `audit export`, a CSV report) is written as the server sends it: write
it to a file. `credential create` and `replace` read the secret from `--secret-file FILE` and from nothing
else; no flag or variable holds it. `create` takes the label as an argument and `--provider`,
`--validate`, `--expires-at`, `--description`; the other credential commands take the credential ID and
`--tenant`. `tenant-credential disable` and `revoke` require `--reason` (exit 2 without it);
`credential enable` accepts an optional `--reason`. `credential update --description ""` clears the
description (an absent `--description` leaves it alone). `key create --credential ID` pins a virtual key.
List commands take
`--state`, `--sort`, `--limit`, `--cursor` and `--all`.

### Connections

A connection is the definition of an external API that a tenant calls through the credential broker. The
operations are under `/v1/tenants/{tenant}/connections`; `{connection}` is the name, which never changes.
The credential is written with its own call, is never returned by any operation, and is discarded by a change
of `base_url`, `private` or `scheme`. `createConnection` answers `upgrade_pending` until an upgrade to schema
28 is declared complete. An `access` other than nobody needs the caller to hold `connection:use`.

| Operation | Method and path | Permission |
|---|---|---|
| `listConnections` | `GET /v1/tenants/{tenant}/connections` | `connection:read` |
| `createConnection` | `POST /v1/tenants/{tenant}/connections` | `connection:write` |
| `getConnection` | `GET .../connections/{connection}` | `connection:read` |
| `updateConnection` | `PATCH .../connections/{connection}` | `connection:write` |
| `deleteConnection` | `DELETE .../connections/{connection}` | `connection:delete` |
| `writeConnectionCredential` | `PUT .../connections/{connection}/credential` | `connection:rotate` |
| `revokeConnectionCredential` | `DELETE .../connections/{connection}/credential` | `connection:delete` |
| `startConnectionConsent` | `POST .../connections/{connection}/consent` | `connection:rotate` |
| `revokeConnectionConsent` | `DELETE .../connections/{connection}/consent` | `connection:delete` |

| `listTenantOAuthApplications` | `GET /v1/tenants/{tenant}/oauth-applications` | `connection:read` |
| `listConnectionCalls` | `GET /v1/tenants/{tenant}/connection-calls` | `connection_call:read` |

`listConnectionCalls` lists the records of the brokered calls, newest first, 50 in a page by default and at most 200,
with the optional filters `from` and `to` (`from` before `to`), `connection` (a name), `service_account` (an ID) and
`request_id`; a cursor holds only with the filters it was issued for. The CLI is `pandokos connection calls`. A
connection has the optional member `stopped` (`by`, `reason`, `at`) while the platform or the organization has stopped it;
enabling it (`updateConnection`) removes it.

The CLI has a command for each operation on a connection:
`pandokos connection list|get|create|update|delete|set-credential|revoke-credential|consent|revoke-consent`;
`pandokos connection applications` lists the OAuth applications that a connection of the tenant can name.

A connection of type `oauth2_authorization_code` names an application and states no `base_url`: it shows the
application's. It has no credential (`.../credential` answers `invalid_state`): a person consents at the address
that `startConnectionConsent` answers, once, within ten minutes, and the connection is `consent_required` until
then. Starting needs `credential-broker.oauth.public_origin`
([configuration](../operations/configuration.md)).
The [connections guide](../operations/connections.md) describes the members, the rules and the errors.

An **OAuth application** is what an organization registered at an external service: one API, with one set of
scopes, for every tenant. The organization manages it under `/v1/organizations/{organization}/oauth-applications`;
`client_secret` is write-only. The CLI has
`pandokos organization oauth-application list|get|set|delete`; `set` reads the secret from
`--client-secret-file FILE` or standard input.

| Operation | Method and path | Permission |
|---|---|---|
| `listOrganizationOAuthApplications` | `GET /v1/organizations/{organization}/oauth-applications` | `organization_oauth_application:read` |
| `getOrganizationOAuthApplication` | `GET .../oauth-applications/{name}` | `organization_oauth_application:read` |
| `putOrganizationOAuthApplication` | `PUT .../oauth-applications/{name}` | `organization_oauth_application:write` |
| `deleteOrganizationOAuthApplication` | `DELETE .../oauth-applications/{name}` | `organization_oauth_application:write` |
| `listOrganizationOAuthApplicationConnections` | `GET .../oauth-applications/{name}/connections` | `organization_connection:read` |

The **oversight** of connections belongs to the platform and to the organization of a tenant. Each operation answers the
representation a tenant reads and accepts no secret; the four changes need a reason. A connection of an application
also answers `service_revocation` to a revocation (`queued`, `not_configured`, `nothing_to_revoke`, or `not_sent` when
the tenant is not active). A tenant being deleted answers `409 invalid_state` to a change, a deleted or foreign one
`404`. The CLI has `tenant-connection list|get|disable|revoke`, `organization-connection list|get|disable|revoke` and
`organization oauth-application connections`.

| Operation | Method and path | Permission |
|---|---|---|
| `listTenantConnections` | `GET /v1/tenant-connections/{tenant}` | `tenant_connection:read` |
| `getTenantConnection` | `GET /v1/tenant-connections/{tenant}/{connection}` | `tenant_connection:read` |
| `disableTenantConnection` | `POST /v1/tenant-connections/{tenant}/{connection}/disable` | `tenant_connection:revoke` |
| `revokeTenantConnection` | `POST /v1/tenant-connections/{tenant}/{connection}/revoke` | `tenant_connection:revoke` |
| `listOrganizationTenantConnections` | `GET /v1/organizations/{organization}/tenants/{tenant}/connections` | `organization_connection:read` |
| `getOrganizationTenantConnection` | `GET .../connections/{connection}` | `organization_connection:read` |
| `disableOrganizationTenantConnection` | `POST .../connections/{connection}/disable` | `organization_connection:revoke` |
| `revokeOrganizationTenantConnection` | `POST .../connections/{connection}/revoke` | `organization_connection:revoke` |

### Token issuers and subject mappings

Since sprint 13.2 an **organization** registers the identity providers whose signed tokens its programs and tenants
trust (`createOrganizationIssuer`, above), and each tenant maps identities of those issuers onto its own service
accounts; the platform registers an issuer of its own for platform programs
([tokens guide](../operations/tokens.md)). A tenant registers no issuer. The operations of the tenant, of the
platform's issuer and of the organization's issuer and mappings are:

| Operation | Method and path | Permission |
|---|---|---|
| `listTokenIssuers`, `getTokenIssuer` | `GET /v1/tenants/{tenant}/token-issuers[/{issuer}]` | `token_issuer:read` |
| `listSubjectMappings`, `createSubjectMapping` | `GET`, `POST /v1/tenants/{tenant}/subject-mappings` | `subject_mapping:read`, `subject_mapping:write` |
| `getSubjectMapping`, `deleteSubjectMapping` | `GET`, `DELETE .../subject-mappings/{mapping}` | `subject_mapping:read`, `subject_mapping:delete` |
| `listPlatformIssuers`, `createPlatformIssuer` | `GET`, `POST /v1/platform-issuers` | `platform_issuer:read`, `platform_issuer:write` |
| `getPlatformIssuer`, `updatePlatformIssuer`, `deletePlatformIssuer` | `GET`, `PATCH`, `DELETE /v1/platform-issuers/{issuer}` | `platform_issuer:read`, `platform_issuer:write`, `platform_issuer:delete` |

The operations of the organization's issuers and mappings and of the platform's mappings are in the table of
[Identity by level](#identity-by-level-sprint-132).

- `createOrganizationIssuer` and `createPlatformIssuer` take `name`, `issuer` and `audience`;
  `algorithms` defaults to `["RS256", "ES256"]`,
  `subject_claim` to `sub`, `required_claims` to `{}` and `enabled` to `true`; `enabled: false` is
  honoured. `issuer` and a non-empty `jwks_uri` are `https` URLs with a host and without user
  information or fragment (and `issuer` without a query). The names of `subject_claim` and of the
  members of `required_claims` are claim names that are not `iss`, `aud`,
  `exp`, `nbf` or `iat`. The stored size of `required_claims` is bounded (4096 bytes): a set that
  does not fit is `invalid_request` on `required_claims`.
- The pair of `issuer` and `audience` is unique in the installation, over every kind of
  registration (organization and platform). A taken pair or name is `conflict`, with the same body and nothing that
  says what holds it. A subject that is already mapped is `identity_already_mapped` (one identity, one account, in the
  organization for an organization issuer), also with nothing that says where.
- `PATCH` changes the members that are present; `algorithms` and `required_claims` replace the whole
  value; `{"enabled": false}` disables a registration and `{"enabled": true}` enables it. A
  registration has no secret, and the administration plane never fetches the documents of an issuer.
- `deleteOrganizationIssuer`, `deleteOrganizationSubjectMapping` and `deletePlatformSubjectMapping` answer `204`;
  `deletePlatformIssuer` and the tenant's `deleteSubjectMapping` return the resource as it
  was. Deleting a registration deletes its subject mappings (an organization issuer's include the tenants'; the count is in
  the organization's log), and deleting a mapping or a registration deletes the limit rules of those mappings, audited
  (see Limits), except that an organization issuer is not deleted while a tenant's limit rule names one of its
  identities (`409 issuer_in_use`).
- A mapping names an issuer (`issuer`: an ID or a name of an issuer of the organization), a `subject` of 1 to 255
  characters, compared byte for byte, and a service account (of the tenant for the tenant's operations, of the
  organization for the organization's, of the platform for the platform's). An issuer or an account of another
  scope, and an ID that exists nowhere, are the same `invalid_request` or `not_found`: the answer never says whether
  the ID exists elsewhere. A mapping cannot be changed: delete it and create it again.
- Audit: `organization_issuer.create|update|delete` and `organization_subject_mapping.create|delete` are in the
  organization's log, `subject_mapping.create|delete` in the tenant's; `platform_issuer.create|update|delete`
  and `platform_subject_mapping.create|delete` are in the platform log only. A creation records the members of the
  registration; an update records `changed` (the sorted names of the members that changed) and their new values, and
  nothing when nothing changed; a deletion records the name and `mappings_deleted`.

Flags of the issuer commands: `organization-issuer create [--organization ORG] --name N --issuer URL --audience A
[--jwks-uri U] [--algorithm X]... [--subject-claim C] [--require CLAIM=VALUE]... [--description D]
[--client-ca-file FILE]... [--require-certificate-binding] [--disabled]`; `organization-issuer update ISSUER` takes the same flags (and `--no-require`, `--no-client-ca`, `--no-require-certificate-binding`, `--enable`,
`--disable`) and sends only the flags given, an empty value clearing `--jwks-uri` and
`--description`; `organization-issuer list [--name N] [--enabled true|false]`. `--organization` is optional with the key of an
organization. `organization-subject-mapping create --issuer ID-or-name --subject S --service-account SA [--description D]`
and `list [--issuer I] [--service-account SA] [--subject S]`; `subject-mapping create --tenant T --issuer ID --subject S
--service-account SA [--description D]`, with `SA` an ID or a name. `token-issuer list|get` reads the issuers of the
tenant's organization. `platform-issuer` takes the flags of `organization-issuer`.

`--client-ca-file` (repeatable; the files together are the bundle, at most eight certificate authorities) sets the
`client_certificate_authorities` of the registration and `--no-client-ca` empties them; `--require-certificate-binding`
sets `require_certificate_binding` and needs at least one authority; `get` prints one `client_certificate_authority:`
line per authority (subject, SHA-256 fingerprint, `not_after`) and never the PEM ([certificate-bound tokens
guide](../operations/certificate-bound-tokens.md)).

### Limits

A tenant administrator writes the tenant's limit rules and reads the ceilings its organization sets for it; an organization
writes ceilings for its tenants and the platform writes ceilings for its organizations
([Governance](#governance-sprint-133)). What the rules mean and how
they are enforced is in the [limits guide](../operations/limits.md).

| Operation | Method and path | Permission |
|---|---|---|
| `listLimits`, `createLimit` | `GET`, `POST /v1/tenants/{tenant}/limits` | `limit:read`, `limit:write` |
| `getLimit`, `updateLimit`, `deleteLimit` | `GET`, `PATCH`, `DELETE .../limits/{rule}` | `limit:read`, `limit:write`, `limit:delete` |
| `listTenantOrganizationLimits` | `GET /v1/tenants/{tenant}/organization-limits` | `limit:read` |
| `listLimitEvents` | `GET /v1/tenants/{tenant}/limit-events` | `limit:read` |
| `getTenantTimeZone`, `setTenantTimeZone` | `GET`, `PUT /v1/tenants/{tenant}/time-zone` | `limit:read`, `limit:write` |
| `listPriceLists` | `GET /v1/tenants/{tenant}/price-lists` | `price_list:read` |
| `listPriceListVersions`, `createPriceListVersion` | `GET`, `POST /v1/tenants/{tenant}/prices` | `price_list:read`, `price_list:write` |
| `getPriceListVersion`, `deletePriceListVersion` | `GET`, `DELETE /v1/tenants/{tenant}/prices/{price}` | `price_list:read`, `price_list:delete` |
| `getActiveCurrency`, `setActiveCurrency` | `GET`, `PUT /v1/tenants/{tenant}/active-currency` | `price_list:read`, `price_list:write` |
| `listPlatformLimits`, `createPlatformLimit` | `GET`, `POST /v1/platform-limits` | `platform_limit:read`, `platform_limit:write` |
| `getPlatformLimit`, `updatePlatformLimit`, `deletePlatformLimit` | `GET`, `PATCH`, `DELETE /v1/platform-limits/{rule}` | `platform_limit:read`, `platform_limit:write`, `platform_limit:delete` |

- **A rule** has `id`, `subject_kind` (`tenant`, `service_account`, `key`), `subject_id`, `provider`,
  `model`, `provider_id` and `model_id` (the identifiers the rule holds; empty when it is not scoped; names
  are read through them at the time of the call), `metric` (one of the nine), `limit` (an integer; 0 for a cost metric), `amount` (a decimal
  string with at most six fraction digits; empty unless a cost metric), `currency`, `enforce`,
  `thresholds` (up to four percentages, ascending), `active` (a cost rule counts only while its currency is the
  tenant's active currency in force; `false` otherwise. On a platform ceiling the member is always present,
  `true` or `false`, in the answer of `listTenantOrganizationLimits` (the tenant's view), and always absent from
  the operations on ceilings, which compare with `active_currency_in_force` of the tenant instead), `created_at` and
  `updated_at`. A ceiling has `tenant_id` (organization rules) or `organization_id` (platform rules; empty for a default)
  in place of the subject. `listLimits` filters by `subject_kind`, `subject_id`, `metric`, `provider` and `model`;
  `listOrganizationLimits` by `applies_to` and `metric`; `listPlatformLimits` by the organization it applies to and `metric`.
- **Validation** (400 `invalid_request` naming the field; 409 `conflict` when a rule of the same
  subject, scope, metric and currency exists). A count metric needs `limit` (1 to 1,000,000,000,000) and takes no
  `amount` or `currency`; a cost metric needs `amount` (greater than 0, at most 1,000,000,000, at most
  six fraction digits) and `currency` (three capital letters) and takes no `limit`. The three metrics
  `concurrent_requests`, `requests_per_minute` and `tokens_per_minute` take `enforce: true` and no
  thresholds; `enforce: false` needs at least one threshold; a repeated threshold is refused.
  `subject_kind` `tenant` takes no `subject_id`; the other kinds need one that exists **in the
  tenant**: a service account by ID, or for `key` a virtual key by key ID (not a revoked one) or a subject
  mapping by ID. The rule stores identifiers, and the database holds them with foreign keys.
  `model` needs `provider`; the provider must exist and the model must be one the tenant can see (for
  a ceiling, one that exists). The message is the same whether an ID exists in another tenant or
  nowhere. A platform rule with an `organization` needs an existing organization, and an organization rule with a `tenant` one of its own tenants. **A budget's currency** must be one
  that has a list for its scope: for a tenant rule, a currency of the tenant's own prices or of the
  catalogue's for a model of the scope; for a ceiling of one tenant, the catalogue's or the tenant's active or
  pending currency (and, for a ceiling of the platform or of an organization, the organization's billing currency only); for a default ceiling, the catalogue's (400 on `currency`: `must be a currency the prices
  of this scope use: EUR, USD`, sorted, or `no model of this scope has a price`). The check applies to the
  creation and the update of tenant and platform budgets, and not to count metrics; it does not ask that the
  currency be the active one ([limits guide](../operations/limits.md), section 5).
- **At most 5,000 rules** per tenant: the count is checked in the transaction of the creation, under a
  lock per tenant, and the 5,001st is refused with 409 `invalid_state`.
- `PATCH` takes `limit` or `amount`, `enforce` and `thresholds` (at least one, and the result must
  satisfy the rules above; `limit: 0` counts as absent). The subject, scope, metric and currency never
  change: delete the rule and create another. `DELETE` returns the rule as it was.
- `listTenantOrganizationLimits` shows a tenant the defaults of its organization and its rows for the tenant, and nothing of
  another tenant; it shows no ceiling of the platform on the organization (those are the organization's). `listLimitEvents` returns the events of the tenant newest first, with the filters
  `kind` (`threshold_reached` or `exhausted`) and `rule`; an event holds the rule, its level, the
  subject, scope, metric, currency, the period, the value of the rule, `observed` and `percent`.
- **Audit.** Every write is audited in the transaction of the change; a refused write records
  nothing. Six actions: `limit.create`, `limit.update` and `limit.delete` in the tenant's log
  (resource `limit_rule`) and `platform_limit.create`, `platform_limit.update` and
  `platform_limit.delete` in the platform log (resource `platform_limit`; from sprint 13.3 also in the log of the organization). A create or delete
  records every field of the rule, an update the `from` and `to` of each changed field and the rule's
  subject, scope and metric; platform records also hold the `tenant`. `default_output_tokens` appears
  in the detail of `model.create` and `model.update`.
- **Rules go with their subject.** `revokeVirtualKey` and `deleteSubjectMapping` delete the rules of the subjects
  they remove, in the same transaction, one `limit.delete` audit row each with the actor of the operation, the request
  ID, the `reason` of the request when it has one and, in `detail`, `cause` (`key_revoked` or
  `subject_mapping_deleted`) and `cause_id`; the audit row of the operation gains `limit_rules_deleted`. Rows written
  before v1.0.0 may carry the cause `token_issuer_deleted` or `platform_issuer_deleted`. Their responses do not change.
  `deleteProvider` and `deleteModel` are 409
  `invalid_state` while a rule of any tenant or of the platform names the entry, with one `errors` entry
  on the field `limit_rules`. Rules removed by the upgrade carry the actor `migration 0011` and a `cause`
  `migration_subject_missing`, `migration_key_revoked` or `migration_scope_missing`.
- **The time zone of a tenant.** `getTenantTimeZone` (`limit:read`) and `setTenantTimeZone`
  (`limit:write`) read and set it: `TenantTimeZone` has `time_zone` (as set; empty for the default of
  `limits.time_zone`), `in_force` (the name of the zone in force now) and `effective_from` (RFC 3339 UTC,
  present while a change is pending); `PUT` takes `{"time_zone": "Europe/Rome"}`, an empty string is the
  default, and a name the embedded zone database does not know or whose offsets are not whole minutes is
  400 on `time_zone`. A change takes effect at the start of the next month in the zone in force; setting
  the value already set changes and audits nothing. `createOrganizationTenant` and `updateOrganizationTenant` take `time_zone`
  too (`organization_tenant:write`; on creation it is in force at once), and `Tenant` shows `time_zone`,
  `time_zone_in_force` and `time_zone_effective_from`. A tenant's key on another tenant's route gets the
  404 of a tenant that does not exist. Audit: `tenant.time_zone_update` in the tenant's log (resource
  `tenant`, detail `from`, `to`, `in_force`, `effective_from`) and, for the platform's operations,
  `tenant.update` with `time_zone` (`from`, `to`) and `time_zone_effective_from`.
- **Audit actions of sprint 5.3.** Besides the six above, `limit.delete` gains the causes listed, and two
  actions are new: `tenant.time_zone_update` (tenant log) and `limit.unlimited_traffic` (tenant log and
  platform log, resource `tenant`, actor type `platform`, actor name `gateway`, detail `day`, `time_zone`,
  `provider`, `model`), written by the gateway, once per tenant and day, for the first request that no rule
  covered ([limits guide](../operations/limits.md), section 15).
- A change reaches the gateway at once through a notification and at the latest after
  `cache.limits_ttl`; counters are not reset.
- CLI: `limit list|get|create|update|delete`, `limit organization`, `limit events` and
  `platform-limit list|get|create|update|delete`, each with `--tenant` where the route has one.
  `limit create` takes `--metric`, `--limit` or `--amount` with `--currency`, `--subject
  tenant|service-account|key` with `--service-account ID_OR_NAME` or `--key KEY_ID`, `--provider`,
  `--model`, `--soft` and a repeatable `--threshold`; `platform-limit create` takes `--organization` (absent: the default for every organization);
  `update` takes `--limit`, `--amount`, `--soft`, `--enforce`, `--threshold` and `--no-thresholds`.
  `limit events` takes `--kind` and `--rule`. `limit time-zone get --tenant T` and `limit time-zone set --tenant T ZONE|--default` call `getTenantTimeZone` and `setTenantTimeZone` (a zone and `--default` are exclusive).

### Price lists and the active currency

A tenant administrator writes the tenant's own price lists and chooses its active currency; **only the
tenant reads and writes them**, and no platform principal can: the three permissions are tenant-scoped and
no platform role holds one. What they mean is in the [catalogue guide](../operations/catalogue.md),
section 7 ([ADR 0053](../adr/0053-tenant-price-lists-and-active-currency.md)).

- `listPriceLists`: one `TenantPriceList` per currency in which the tenant has a version: `currency`,
  `versions`, `models_priced` (models with a price in force now) and `active` (its currency is the one in
  force).
- `listPriceListVersions`: newest first; filters `currency`, `provider`, `model` (needs `provider`) and `at`
  (RFC 3339: the versions in force then, one per list and model); cursor on the ID.
- `createPriceListVersion` (`provider`, `model` and `currency` required; `kind` `price` (default) or `end`,
  `rates` (as `PriceRate`; none for an end), `valid_from`, `note`): 201 with the `TenantPriceVersion` (`id`,
  `model_id`, `provider`, `model`, `currency`, `kind`, `valid_from`, `rates`, `note`, `in_force`,
  `created_at`). 400 on `model` (`must name a model available to this tenant`: the same for a model that is
  elsewhere and one that is nowhere), on `rates` (the rules of `createPriceOverride`) and on `valid_from`
  (in the past); 409 `invalid_state` for an `end` when the list has no price for the model at that start
  (field `kind`) and beyond 50,000 versions per tenant; 409 `conflict` for the same list, model and start
  twice. A new version starts now or later and never changes.
- `getPriceListVersion` reads any version, replaced ones included; `deletePriceListVersion` removes one that
  has not started (409 `invalid_state` otherwise) and returns it as it was. An ID of another tenant is the
  404 of an ID that does not exist.
- `getActiveCurrency` and `setActiveCurrency` (`PUT {"currency": "EUR"}`; `""` is the default of the
  installation): `ActiveCurrency` has `currency` (as set), `in_force` (the code in force now) and
  `effective_from` (while a change is pending); the answer to a change adds `inactive_limits` (at most 100:
  `level` `tenant` or `organization`, `rule_id`, `metric`, `currency`): the cost rules of the tenant and the
  ceilings of its organization on it that stop applying when it takes effect (the platform's ceilings are on the
  organization, in its billing currency). A currency other than the default needs a list (400 on `currency`: `no price
  list in this currency: add prices in it first`). The change takes effect at the start of the next month in
  the tenant's time zone; a second change before then replaces the pending currency and keeps the instant.
- **Audit.** Three actions in the tenant's log, written in the transaction of the change, with the tenant
  principal as actor: `tenant_price.create` and `tenant_price.delete` (resource `tenant_price_version`:
  provider, model, `model_id`, currency, kind, `valid_from`; a create adds the `rates` and
  `previous_version`) and `tenant.active_currency_update` (resource `tenant`: `from`, `to`, `in_force`,
  `effective_from`, `inactive_limits` as a number). The `note` of a version is stored with it and never
  copied into an audit record or a log line. The platform's log gets no row from these operations.
- The `Tenant` resource shows the platform `active_currency`, `active_currency_in_force` and
  `active_currency_effective_from`: a setting of the tenant, not usage and not a price, which the platform
  needs to know which of its ceilings apply. `createOrganizationTenant` and `updateOrganizationTenant` do not take it.
- `listTenantModels` also shows, per model, `tenant_price` (the version of the tenant's active list in force,
  when it is a price) and `price_source` (`tenant`, `catalogue`, or empty when no price applies in the active
  currency). A model that a tenant has priced cannot be deleted (409 `invalid_state`, field `tenant_prices`).
- CLI: `price-list lists|list|get|set|delete` and `price-list currency get|set`, each with `--tenant`;
  `set` takes `--currency`, `--model`, a repeatable `--rate category[@threshold]=amount`, `--end`,
  `--valid-from` and `--note`; `currency set` takes a code or `--default` and prints the rules that become
  inactive.

### The catalogue

The operations are described in the [catalogue guide](../operations/catalogue.md). Provider and endpoint
path parameters are names; models, price versions and imports are IDs; the CLI accepts a model
reference `provider/name` wherever it takes a model.

| Operation | Method and path | Permission |
|---|---|---|
| `listProviders`, `createProvider` | `GET`, `POST /v1/providers` | `catalog:read`, `catalog:write` |
| `getProvider`, `updateProvider`, `deleteProvider` | `GET`, `PATCH`, `DELETE /v1/providers/{provider}` | `catalog:read`, `catalog:write`, `catalog:write` |
| `listEndpoints`, `createEndpoint` | `GET`, `POST /v1/providers/{provider}/endpoints` | `catalog:read`, `catalog:write` |
| `getEndpoint`, `updateEndpoint`, `deleteEndpoint` | `GET`, `PATCH`, `DELETE .../endpoints/{endpoint}` | `catalog:read`, `catalog:write`, `catalog:write` |
| `listModels`, `createModel` | `GET`, `POST /v1/models` | `catalog:read`, `catalog:write` |
| `getModel`, `updateModel`, `deleteModel` | `GET`, `PATCH`, `DELETE /v1/models/{model}` | `catalog:read`, `catalog:write`, `catalog:write` |
| `listModelGrants` | `GET /v1/models/{model}/grants` | `catalog:read` |
| `grantModel`, `revokeModelGrant` | `PUT`, `DELETE /v1/models/{model}/grants/{organization}` | `catalog:write` |
| `listPriceVersions`, `createPriceOverride` | `GET`, `POST /v1/models/{model}/prices` | `catalog:read`, `catalog:price` |
| `deletePriceVersion` | `DELETE /v1/models/{model}/prices/{price_version}` | `catalog:price` |
| `clearPriceOverride` | `POST /v1/models/{model}/clear-price-override` | `catalog:price` |
| `listPriceImports`, `getPriceImport` | `GET /v1/price-imports`, `GET /v1/price-imports/{price_import}` | `catalog:read` |
| `runPriceImport` | `POST /v1/price-imports` | `catalog:price` |
| `listTenantModels` | `GET /v1/tenants/{tenant}/models` | `model:read` |
| `getModelRestriction`, `setModelRestriction`, `clearModelRestriction` | `GET`, `PUT`, `DELETE /v1/tenants/{tenant}/model-restriction` | `model:read`, `model:restrict`, `model:restrict` |
| `getCapability` | `GET /v1/tenants/{tenant}/capability` | `model:read` |
| `listUsageRecords` | `GET /v1/tenants/{tenant}/usage-records` | `usage:read` |

- `getCapability` answers whether a tenant can call a provider and model now (`provider` and `model` are required): `callable`, the failing `reasons` in a fixed order (`provider_unavailable`, `model_not_allowed`, `no_credential`, `credential_disabled`, `credential_revoked`, `credential_address`: the default credential was entered for another address than the provider has now), the `checks` and `budget`, which takes four values from the tenant's enforced quotas and budgets of a day or month that match the provider and model, read from the usage ledger with the worker database role, inside the tenant's session under row-level security: `not_enforced` (none matches; budgets in another currency than the active one do not count), `unpriced` (an active budget (one in the tenant's active currency) matches and the model has no price in that currency while `limits.on_unknown_price` is `refuse`; reason `no_price`), `exhausted` (the total of the current period is at or above a limit; reason `budget_exhausted`) and `available`. The two reasons follow the others in that order. Only the tenant's own rules for the whole tenant count (the check describes a key without pin or list, so rules of service accounts and keys, soft rules and rate limits are not evaluated), requests in flight are not in the total, and `available` means "not exhausted": a call whose estimate exceeds what is left is still refused. It reads committed catalogue state and credential metadata and never opens a credential, so it can differ from a call made at the same moment by at most the cache lifetimes; a key's pin and model list are not evaluated. `checks.budget` uses the calendar of the tenant (its time zone, and a change pending) and matches rules by catalogue identifier. A suspended tenant is answered 403 `tenant_suspended`. CLI: `capability check --tenant T --provider P --model M`. [ADR 0043](../adr/0043-tenant-capability-check-and-usage-list.md).
- `listUsageRecords` lists a tenant's usage records newest first, with `from`, `to`, `provider`, `limit_state` (`limited`, `unlimited`, `unverified` or `not_evaluated`), `limit` and `cursor` (rules and representation in the [usage guide](../operations/usage.md), section 9); a record shows `limit_state`, empty for one written before sprint 5.3. CLI: `usage list --tenant T [--from --to --provider --limit-state]`.
- The provider member `stream_usage_option` is `add` or `omit`; `omit` for a provider of family `anthropic` is `invalid_request` ("must be add for a provider of family anthropic").
- Collections: `listModels` filters by `provider`, `name`, `status` and `availability`. `createModel`
  takes `availability` `selected` unless told otherwise. `listPriceVersions` takes `at` (RFC 3339) and
  returns the version in force then, at most one.
- `grantModel` and `revokeModelGrant` are idempotent and name an organization (since sprint 13.3); an unknown organization is `not_found`. Setting a
  tenant's restriction needs every reference to name a model visible to the tenant; clearing a
  restriction twice, or one that does not exist, returns 200.
- `runPriceImport` takes `{source: embedded | remote, dry_run}`, runs synchronously and returns 201 with
  the import and its report. `remote` while `pricing.refresh.enabled` is false is `invalid_request` on
  `source`. The URL is operator configuration; no operation takes one. A failed remote download is
  `price_source_unavailable` (502), an unreadable dataset `price_dataset_invalid` (422); both have a
  fixed text and never quote the response. A failed run is audited (`price_import.run`, outcome
  `failure`).
- `deleteProvider` and `deleteEndpoint` are `invalid_state` while something references them (the
  default endpoint while others exist; for a provider or a model, also a limit rule of any tenant or of the
  platform, whose `errors` entry says to disable the provider, or to retire the model or remove its
  grants); `deleteModel` is `invalid_state` once a price version exists:
  retire the model instead. `clearPriceOverride` is `invalid_state` while a version of the model has not
  started; the override version stays in force until the next import creates one.
- `createVirtualKey` accepts `models` (1 to 64 unique references); `VirtualKey` returns it.
- Every write of the catalogue and of a grant, restriction or price is audited in the same transaction.
  Catalogue, grant, price and import events (`provider.*`, `endpoint.*`, `model.*`, `model_grant.*`,
  `price.*`, `price_import.run`) are in the platform log; `model_restriction.set` and `.clear` are in the
  tenant's log, and `virtual_key.create` records the `models` of a key.

Flags of the catalogue commands: `provider create NAME --family F [--display-name --description
--dataset-provider --stream-usage-option add|omit]`; `endpoint create PROVIDER NAME --base-url U [--region --private --default]`;
`model create REF [--upstream-id --availability --status --capability ...  --context-window
--max-output-tokens --default-output-tokens]`; `model grant|revoke MODEL --organization O`; `price override MODEL --currency C
--rate category[@threshold]=amount ... [--valid-from --note]`; `price clear-override MODEL --reason R`;
`price-import run [--source embedded|remote] [--dry-run]`; `model-restriction set --tenant T --model REF
...` or `--none`. Update commands clear an optional text member with `--flag ""`; booleans are set with
`--enabled=false` and `--private=false`. In the API every rate states its `threshold` (0 for the base rate);
the command sends `threshold: 0` when no `@threshold` is given.

`pandokos import-prices` (a host command, not an API client) prints one `name: value` line for each of
`models_seen`, `created`, `unchanged`, `overridden`, `unmatched` and `skipped`, then one line per item
(`provider/model: outcome (dataset model X); issue detail`), and exits 0 on success, 1 when the import
fails and 2 for wrong usage. It reads and checks the file before it opens the database.

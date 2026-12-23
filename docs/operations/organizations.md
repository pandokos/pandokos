# Organizations

An organization is a group of tenants with its own administrators, audit log and key-encryption key
([ADR 0089](../adr/0089-organizations-the-third-scope-of-isolation-and-authorization.md),
[ADR 0090](../adr/0090-a-key-encryption-key-per-organization.md)). The topology is platform, organization, tenant.
**Only an organization creates, renames, suspends, reactivates and deletes its tenants**, up to the maximum the
platform set; the platform has no permission to create a tenant (`createTenant` and `updateTenant` are gone, and so is
`tenant:write`). The platform keeps `tenant:suspend`, `tenant:delete` and reactivation as emergency controls.

An organization administers and never calls a model, and sees no tenant's data: what it reads of a tenant is
metadata (name, display name, state, external reference, time zone, timestamps, who suspended it, the state of its
deletion). A tenant of another organization answers `404`, as a tenant that does not exist.

## 1. Creating an organization

The platform creates it with its first administrator, by default a **service account** with `organization-admin` and a
key (`pdk_o…`), shown once (or a user with a generated password, through the API: `administrator` of `createOrganization`):

```sh
pandokos organization create acme-org --display-name "Acme Inc" --max-tenants 10 \
  --billing-currency EUR --administrator-key-out ./acme-org.key
```

`max_tenants` is required; the billing currency defaults to the installation's. `organization update` changes the
name, display name, maximum and currency (a maximum below the number of tenants not deleted is not refused, it only
stops new tenants). In one transaction the row, the key, the key-encryption key version 1 (once the upgrade is
complete, section 6) and rows in both audit logs are written. The operation takes an `Idempotency-Key`.

An organization key belongs to a **service account of the organization**, and holds that account's roles:
`organization-admin` (every permission of the scope), `organization-auditor` (every read) and `organization-billing`
(usage totals, ceilings and the read of grants, sprint 13.3, section 8). Whoever creates an account, a key or a user holds every permission of the roles
it gives. Keys created by v0.4 and 13.1 became accounts (the account takes the key's identifier and roles); a key and a
token mapped onto the same account do the same things (section 7).

## 2. Tenants

With its key an organization creates and administers its tenants:

```sh
export PANDOKOS_CLI_KEY_FILE=./acme-org.key
pandokos tenant create acme --organization acme-org --admin-key-out ./acme-admin.key
pandokos tenant list --organization acme-org
pandokos tenant suspend acme --organization acme-org --reason "contract paused"
pandokos tenant delete acme --organization acme-org --reason "contract ended" --confirm-name acme
```

`createOrganizationTenant` does what `createTenant` did: the data key, the tenant's service account (`admin`, or the
`admin_service_account_name` of the request; `--admin-name` on the command line) with the
role `owner` and its key, shown once (expiring at `admin_key_expires_at`, `--admin-key-expires-at`, when given), the first rows of the tenant's audit log; the tenant is counted against
`max_tenants` (a tenant not `deleted` counts; over the maximum the answer is `409 tenant_limit_reached`). The organization
must be `active`, else `403 organization_suspended`: a suspended or deleting organization still reads. Tenant names
stay unique in the whole installation for now: a `409` on a name can reveal a name of another organization.

Who suspended a tenant matters. A tenant the organization suspended is reactivated by the organization. A tenant
suspended by the platform (alone, or by suspending the organization) is not: the organization is answered
`409 suspended_by_platform`, and the platform reactivates it. Any later change of state by someone else makes a
suspension the platform's. The organization cancels a deletion it requested, with a key or as a signed-in user of the
organization, whoever of the two asks, and not one the platform requested; after a cancelled deletion the tenant stays
suspended. The deletion itself is the staged one of the
[tenant deletion guide](tenant-deletion.md).

## 3. Suspending and deleting an organization

`pandokos organization suspend|reactivate ORG --reason R` suspends every active tenant of the organization, as a
suspension of the platform; reactivation restores exactly those. While it is suspended, organization principals read and
change nothing.

`pandokos organization delete ORG --reason R --confirm-name NAME` is accepted only when every tenant is `deleting` or
`deleted` (else `409 organization_has_tenants`; the platform's `cancelTenantDeletion` answers `409 organization_state`
for a tenant of a deleting organization). The worker then waits until every tenant is `deleted`, destroys every version
of the organization key (the wrapped keys are nulled), deletes the organization's keys, writes
`organization.delete_complete` in both logs and sets the state `deleted`. The row stays, so the name can be used again,
and so does the organization's audit log until retention removes it; no API reads that log of a deleted organization.

## 4. The organization's keys and audit log

`pandokos organization key list|create|revoke` (permissions `organization_key:read|write|revoke`) administers further
keys of the organization; `organization audit list|head|export` and `pandokos audit verify --organization ID` read the
log of the organization (`organization_audit:read`), sealed in a hash chain of its own with its own retention
(`retention.audit_months`); see the [audit guide](audit.md). If an administrator key is lost, the platform issues
another with `pandokos organization administrator ORG --key-out FILE` (`organization:write`; the API can create a user
administrator instead). Before `pandokos upgrade complete` neither a user administrator nor an organization user is made
(`409 upgrade_pending`): a v0.4.1 instance would read a user without tenant as a platform-managed one.

## 5. Organizations that were adopted

A tenant that existed before v0.5, or that a v0.4 instance created during a rolling upgrade, or that a move imported,
has no organization until it is **adopted**: the migration, the worker (every pass) and the administration process (at
start) give each such tenant an organization of its own, named like the tenant (with a suffix when the name is taken),
with the tenant's display name, `max_tenants = 1` and the tenant's active currency. Nothing changes for the tenant. The
adopted organization has no administrator: hand it over with
`pandokos organization administrator ORG --key-out FILE` and give the file to the customer; raise the maximum with
`organization update` if it is to have more tenants. `pandokos upgrade status` counts the tenants not yet adopted.

## 6. The upgrade to v0.5

The upgrade rolls ([upgrade guide](upgrade.md#the-upgrade-to-v05-organizations), [ADR 0082](../adr/0082-rolling-minor-upgrades-the-mechanism.md)).
Everything of organizations works from the first v0.5 administration instance, except the key of an organization: v0.5
wraps data keys in the v0.4 form, and creates no organization key, until the operator runs `pandokos upgrade complete`
after the last v0.4 instance is gone. See the [key guide](vault.md#6b-organization-keys) for what completion changes.

Until then the issuers of tenants are mirrored as issuers of the organization, and the organization cannot change a
mirrored issuer or mapping (`409 upgrade_pending`). The mirror follows a v0.4 change within one
worker pass, **except a rename of the issuer, which the mirror does not follow**. A platform issuer that still lists
tenants and holds platform mappings (`has_platform_mappings` in `pandokos upgrade status`) stays on the v0.4 path and is
served on both listeners until it is converted ([upgrade guide](upgrade.md#identity-in-the-upgrade-to-v05)).

## 7. Programs and people of the organization

Since sprint 13.2 ([ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md))
an organization has the same kinds of identity as a tenant has, one level up:

| What | How | Permission |
|---|---|---|
| Service accounts | `organization-service-account create NAME --role organization-admin`; accounts are disabled, never deleted | `organization_service_account:read|write` |
| Keys | `organization key create --service-account NAME --key-out FILE` | `organization_key:*` |
| Issuers of tokens | `organization-issuer create ...`, available to **every tenant** of the organization; a tenant registers none ([tokens guide](tokens.md#2-who-registers-an-issuer-and-what-a-token-is-mapped-onto)) | `organization_issuer:read|write|delete` |
| Identities of the organization's own accounts | `organization-subject-mapping create --issuer I --subject S --service-account NAME`; a mapping onto a tenant's account is the tenant's to make | `organization_subject_mapping:*` |
| Users | `organization-user create|update|disable|enable|unlock|reset-password|revoke-sessions|set-membership|remove-membership`; they sign in naming the organization ([sign-in guide](sign-in.md#3b-people-of-an-organization)) | `organization_user:read|write` |
| Support actions in a tenant | `organization-support open --tenant T --reason R --permission P`; see below | `organization_support:read|open` |
| Provider credentials of a tenant | `organization-credential list|get|disable|revoke --tenant T` (a reason on the last two); metadata only, a secret is never read | `organization_credential:read|revoke` |

**One identity, one account.** An identity (an issuer of the organization and a subject) is mapped onto at most one service
account in the whole organization, a tenant's or the organization's. A tenant that tries to map an identity that is
taken elsewhere in the organization is refused with `409 identity_already_mapped`, which says no more.

**What an organization does not see.** It lists the issuers and mappings of its own accounts, never a tenant's mappings,
and it holds no tenant permission: in a tenant it acts only through a **support action** (below), a membership its
users hold, or the credential oversight above. An account of an organization never calls a model (`account_not_for_inference`).

**Support actions.** `openOrganizationSupportAction` records a reason, the permissions (the same closed list of
eleven as the platform's, [roles guide](roles.md#6-support-actions)) and a lifetime (at most `support.max_duration`), in the
tenant's log and the organization's; the tenant sees it and may end it (`support_action:end`). The organization
principal then calls the tenant's routes **with the header `X-Pandokos-Support-Action: <action>`**: the header is
required, so the action is never an ambient right; the request runs in the organization's transaction, bound to the
tenant, and what it does is audited in the tenant's log with the action's ID. `support.enabled: false` refuses the opening.
An action that expired, was closed, belongs to another actor, or whose organization or tenant is not active, is no action.
The organization closes it (`organization-support close`).

**Deleting an organization issuer** deletes its mappings, the tenants' included, and is refused with `409 issuer_in_use`
while a tenant's limit rule names one of its identities: the organization asks the tenant to delete the rule.

**Erasure.** An erased organization loses its issuers, mappings, accounts, keys and local accounts; the rows of its users
stay, disabled and emptied, so that the audit log still names an actor.

## 8. Governance: models, ceilings, totals and events

The organization governs what its tenants may use and spend, and each level sees the level below it and nothing further down
([ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md),
[ADR 0093](../adr/0093-usage-totals-by-level.md), [ADR 0094](../adr/0094-the-event-log-and-the-webhook-of-an-organization.md)).

| What | The platform | The organization | The tenant |
|---|---|---|---|
| Models | grants a model to an organization (`model grant MODEL --organization O`) | grants what it holds to its tenants (`organization grants`) | restricts further (`model-restriction`) |
| Ceilings | caps the organization as a whole, and sets its time zone (`platform-limit`) | caps each tenant (`organization limits`); reads the platform's ceilings (`organization platform-limits list`) | sets its own rules; reads the organization's ceilings on it (`limit organization`) |
| Usage | reads totals per organization (`platform usage`) | reads totals per tenant (`organization usage`) | reads its own detail; reads that the organization reads its totals |
| Events | none of the organization's | its log and one signed webhook (`organization events`, `organization webhook`) | its own |

- **Models.** An organization can grant a tenant only a model the platform granted to it (`409 model_not_granted`); taking a model back
  from an organization takes it back from its tenants. A model of availability `all` reaches every tenant and cannot be withheld.
  Grants, ceilings and the time zone are written only for organizations and tenants that are `active` or `suspended`.
- **Ceilings** are explained in the [limits guide](limits.md#18-the-three-levels): the order of the checks, the refusal of level
  `platform` that carries no limit and no remaining, currencies and time zones.
- **Totals** are explained in the [usage guide](usage.md#17-totals-by-level). `organization-billing` reads them, with the ceilings and
  the grants, and writes ceilings; `organization-auditor` reads them and the events; only `organization-admin` writes grants and the webhook.
- **Events** are explained in the [events guide](events.md#the-webhook-of-an-organization).
- Everything that writes before `pandokos upgrade complete` is `409 upgrade_pending` ([upgrade guide](upgrade.md#governance-in-the-upgrade-to-v05)).

## 9. Cells and moves

A cell belongs to whole organizations. `tenancy.pinned_organization` makes a cell a silo of one organization: it serves
the organization and all its tenants, refuses any other, creates no organization (`cell_pinned`) and lets the pinned
organization create its tenants ([cells guide](cells.md)). `tenancy.pinned_tenant` of v0.4 still starts, is read as the
organization of that tenant, and warns.

An organization moves between cells as a whole, with all its tenants, its people, programs, issuers, ceilings and grants,
its logs and its key-encryption key, with `pandokos organization-move` ([move guide](organization-move.md)). A tenant does
not move alone, and nothing of an organization is dropped at the destination for want of a counterpart: its ceilings and
grants travel with it. The organization and its tenants are suspended from before the export until the operator resumes
them at the destination.

## 10. Its own sign-in provider and its own key

An organization registers one OpenID Connect provider for its people ([sign-in guide, section 9b](sign-in.md#9b-the-provider-of-an-organization)),
and an installation with the transit provider can give it a key of its own in the key service
([external key guide, section 13](external-key.md#13-a-transit-key-for-each-organization)). Both follow the organization when it
moves, and both are erased with it.

## 11. OAuth applications

An organization registers the applications it has at external services, one for each API and set of scopes, and its
tenants connect to them with the consent of their people ([connections guide, section 2b](connections.md#2b-oauth-applications-of-an-organization)).
The client secret is sealed under the organization's key. **Every tenant of the organization sees each application's
name and may use it**; a customer that needs a registration of its own at the provider is an organization of its own.
Connections belong to a tenant and applications to the organization: they are erased with it, move with it, and
a change of their addresses or scopes ends every tenant's consents.

The organization sees which connections of which tenants use an application
(`pandokos organization oauth-application connections ORG NAME`), keeps its applications in its
[document](declarative.md) without their secrets, and, with `organization_connection:read` and `revoke`, reads the
connections of its tenants, stops one or revokes what it holds, with a reason the tenant reads
([connections guide, oversight](connections.md#5b-oversight-by-the-platform-and-by-an-organization)).

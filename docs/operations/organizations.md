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

The platform creates it with its first administrator, an **organization key** (`pdk_o…`), shown once:

```sh
pandokos organization create acme-org --display-name "Acme Inc" --max-tenants 10 \
  --billing-currency EUR --administrator-key-out ./acme-org.key
```

`max_tenants` is required; the billing currency defaults to the installation's. `organization update` changes the
name, display name, maximum and currency (a maximum below the number of tenants not deleted is not refused, it only
stops new tenants). In one transaction the row, the key, the key-encryption key version 1 (once the upgrade is
complete, section 6) and rows in both audit logs are written. The operation takes an `Idempotency-Key`.

An organization key holds organization roles directly: `organization-admin` (every permission of the scope),
`organization-auditor` (every read) and `organization-billing` (listed, no permission until sprint 13.3). Whoever
creates a key holds every permission of the roles it gives. Sprint 13.2 turns these keys into keys of the
organization's service accounts.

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
suspension the platform's. The organization cancels a deletion it requested and not one the platform requested; after a
cancelled deletion the tenant stays suspended. The deletion itself is the staged one of the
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
another with `pandokos organization administrator-key ORG --key-out FILE` (`organization:write`).

## 5. Organizations that were adopted

A tenant that existed before v0.5, or that a v0.4 instance created during a rolling upgrade, or that a move imported,
has no organization until it is **adopted**: the migration, the worker (every pass) and the administration process (at
start) give each such tenant an organization of its own, named like the tenant (with a suffix when the name is taken),
with the tenant's display name, `max_tenants = 1` and the tenant's active currency. Nothing changes for the tenant. The
adopted organization has no administrator: hand it over with
`pandokos organization administrator-key ORG --key-out FILE` and give the file to the customer; raise the maximum with
`organization update` if it is to have more tenants. `pandokos upgrade status` counts the tenants not yet adopted.

## 6. The upgrade to v0.5

The upgrade rolls ([upgrade guide](upgrade.md#the-upgrade-to-v05-organizations), [ADR 0082](../adr/0082-rolling-minor-upgrades-the-mechanism.md)).
Everything of organizations works from the first v0.5 administration instance, except the key of an organization: v0.5
wraps data keys in the v0.4 form, and creates no organization key, until the operator runs `pandokos upgrade complete`
after the last v0.4 instance is gone. See the [key guide](vault.md#6b-organization-keys) for what completion changes.

Until then the issuers of tenants are mirrored as issuers of the organization. The mirror follows a v0.4 change within one
worker pass, **except a rename of the issuer, which the mirror does not follow**. A platform issuer that still lists
tenants and holds platform mappings (`has_platform_mappings` in `pandokos upgrade status`) stays on the v0.4 path and is
served on both listeners until it is converted ([upgrade guide](upgrade.md#the-upgrade-to-v05-organizations)).

## 7. Cells and moves

A cell pinned to a tenant reaches only that tenant's organization and creates none (`cell_pinned`); the organization
pin comes with sprint 13.4. A tenant moves between cells as before ([tenant move guide](tenant-move.md#organizations)).

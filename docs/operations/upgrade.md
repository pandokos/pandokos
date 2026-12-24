# Upgrading

How a Pandokos installation moves to a newer version, what is promised, and what is checked before every
release (OPS-13). Decisions: [ADR 0075](../adr/0075-upgrade-policy-and-the-tested-upgrade.md), with
[ADR 0026](../adr/0026-schema-migrations.md), and [ADR 0082](../adr/0082-rolling-minor-upgrades-the-mechanism.md) for the rolling upgrade.

## 1. Versions

Pandokos follows semantic versioning. Before 1.0 a minor version may break compatibility, and only the latest
minor is supported ([SECURITY.md](../../SECURITY.md)). Every release page has "Breaking changes", each with what
to do, and "Upgrade notes": read the page of the version you go to before you start.

## 2. The supported upgrade

The supported upgrade is from **any patch of the previous minor** to the new minor: v0.2.x to v0.3.y. It is
tested on every pull request, from the newest patch of the previous minor, whose version, commit and image are
pinned in `test/upgrade/PREVIOUS`: a binary built from that commit is upgraded under traffic, and the released
image runs once through the same path.

The suite takes the schema versions from the binaries and the migration files, not from a fixed pair of
releases: it asserts the migrations the upgrade crosses, and when there is none (the same schema, as for a patch)
that `migrate` applies nothing and that the previous and the new binary both run on the schema.

From an older minor, upgrade through each minor in turn, running the newest patch of each. The migrations would
apply in one run, but the breaking changes and the start checks of the versions in between are not tested
together, so it is not supported.

## 3. A patch release

A patch release (v0.3.0 to v0.3.1) contains no migration, removes or renames no configuration key, changes no
default in a way that changes behaviour, and has no breaking change. It is installed by replacing the binary
and undone by putting the previous patch back. Every patch of a minor therefore has the same schema, which is
what makes "any patch" in section 2 true.

## 4. The procedure of a minor upgrade

A minor upgrade is **stop, migrate, start** unless the release says it rolls (the rolling procedure follows this one;
the upgrade from v0.3 to v0.4 is stop, migrate, start; instances of one minor may run together, section 5): there is no window in which two minors run together, and
the installation does not serve between the stop and the start. On the machine of the test (one instance, a local database, small
data) the interval from the signal to the old instance to the readiness of the new one, with the migration of
v0.2.0 to v0.3.0 in between, was **1.0 s** (stop 0.6 s, `migrate` 0.1 s, start 0.4 s): labelled indicative, it
grows with the number of migrations and with the size of what they rewrite.

1. **Read** the release page: breaking changes, upgrade notes.
2. **Back up** the database, the key file of every `active` or `retiring` version (or, with a key service, its
   snapshot) and the configuration, and keep the heads of the audit chains with their `seq`
   ([backup and restore guide](backup-and-restore.md)). The backup is also how you go back (section 6).
3. **Check the configuration with the new binary**: `pandokos config check` run with the **new** binary against
   the **current** configuration must exit 0. A removed or renamed key is named here, before anything stops.
4. **Stop every instance.** They drain: streams in flight complete and the process exits 0.
5. **Migrate** with the new binary: `pandokos migrate` prints `applied <NNNN>_<name>` for each migration and
   `schema is at version <N>`. With the container image:

   ```sh
   docker run --rm --read-only --cap-drop ALL --security-opt no-new-privileges \
     -v "$PWD/secrets:/run/secrets:ro" \
     -e PANDOKOS_DATABASE_ADDRESS=db.internal:5432 \
     -e PANDOKOS_DATABASE_OWNER_USER=acme_owner \
     -e PANDOKOS_DATABASE_OWNER_PASSWORD_FILE=/run/secrets/db_owner \
     ghcr.io/pandokos/pandokos:<version> migrate
   ```

6. **Start** the new version with the same configuration.
7. **Check:** `pandokos migrate status` exits 0; `/readyz` answers 200 on both listeners; `vault ready` in the log
   names the same `kek_version` with `kek_activation: unchanged` (an upgrade re-wraps no data key); a call with a
   tenant's key reaches the provider; both audit chains verify, and the export up to a kept `seq` verifies
   against the head you kept.

A Compose installation does the same with `docker compose stop`, a one-off `migrate` container and
`docker compose up -d` ([container guide](container.md)).

### The rolling procedure

When the release page says that the upgrade rolls (every migration it adds declares that the previous minor's binary
keeps working, section 5), the installation keeps serving throughout. It needs several instances and a load balancer
that stops sending to an instance whose `/readyz` fails ([load balancer guide](load-balancer.md)), or a cluster
([Kubernetes guide](kubernetes.md#9-upgrading)).

1. Steps 1 to 3 above: read, back up, check the configuration with the new binary.
2. **Migrate while the old instances serve**, with the new binary and the flag that makes the command safe for that:
   `pandokos migrate --rolling-only`. It applies the pending migrations only if every one of them allows the schema
   the database has now. Otherwise it applies nothing, logs `migration refused` naming the migration, and exits
   **3**: this upgrade does not roll, and you stop the instances as in the procedure above. The old instances log
   `schema ahead of this binary` and stay ready.
3. **Replace the instances one at a time**: start a new one, wait until its `/readyz` answers 200, stop an old one
   (it drains). On Kubernetes the Deployments' rolling update does this.
4. Step 7 above.

The counter layout is shared by the two versions during the roll-out (a minor that changes it says so, section 5), so
limits hold across it; a test holds that a quota admits exactly its value while the processes are replaced.

### The upgrade to v0.5 (organizations)

v0.5 adds organizations ([organizations guide](organizations.md)) and identity by level
([ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)). Its
migrations `0021` and `0022` roll (section 5), but the new
form of a data key (wrapped by the key of an organization) cannot be opened by a v0.4 instance. So the upgrade has one
step more, which you take when no v0.4 instance runs any more:

1. Steps 1 to 3 of the procedure above, then `pandokos migrate --rolling-only` and the replacement of the instances one
   at a time. While v0.4 and v0.5 run together, v0.5 writes data keys in the v0.4 form, creates no organization key, and
   everything else of organizations works. A tenant that a v0.4 instance creates meanwhile has no organization, and works
   as before; it is **adopted** (given an organization of its own) within one worker interval.
2. `pandokos upgrade status` shows where it stands: the schema version, the upgrade completed (`none` until step 4), the
   tenants without an organization and the data keys still in the installation form. The gauge
   `pandokos_upgrade_pending` (M78) is 1 until step 4.
3. **Back up** again (step 2 above): after the next step there is no way back but a restore.
4. **When the last v0.4 instance is stopped, run `pandokos upgrade complete`.** It records the completion and an audit
   event (`upgrade.complete`, in the platform's log); run twice it changes nothing. Pandokos keeps no list of running
   instances: the command trusts you. **It is a point of no return for the v0.4 binary**: from now on v0.5 wraps new data
   keys under the key of the tenant's organization, creates the missing organization keys, and the worker wraps every
   existing data key; a v0.4 instance cannot open such a key and must never be started again. Going back is a
   restore of a backup taken before completion ([ADR 0075](../adr/0075-upgrade-policy-and-the-tested-upgrade.md)).
   What this step also does to identity is in [the identity upgrade](#identity-in-the-upgrade-to-v05) below, and to grants and
   ceilings in [governance in the upgrade](#governance-in-the-upgrade-to-v05).
5. Wait until `pandokos_vault_installation_data_keys` (M79) reaches 0, and `upgrade status` shows no data key in the
   installation form and no tenant without an organization.

#### Identity in the upgrade to v0.5

The order is **roll out, complete, then manage identities**. v0.5 converts what v0.4 holds with one idempotent function,
`identity_convert`, called by migration `0022`, by every pass of the worker's job for organizations, by the
administration process at start and by `pandokos upgrade complete`.

*While v0.4 and v0.5 instances run together:*

- Every platform key gets a **platform service account** `key-<key id>` with the key's role (`platform_service_account.adopt`);
  a key a v0.4 instance issues meanwhile is adopted within a pass and, until then, authenticates with its role. A
  tenant's issuers and their subject mappings are **mirrored** as issuers and identities of the tenant's organization,
  under the same identifiers, and what a v0.4 instance adds, changes or deletes is followed within one worker pass. **A v0.4
  rename of an issuer is not followed**: the mirror keeps its name; rename it on the organization after the completion.
  A tenant whose conversion raises is rolled back alone (the worker logs `identity conversion skipped tenants`) and its
  not yet mirrored issuers show as `mirror_conflict`.
- v0.4 instances see their own rows, untouched. They do not know what v0.5 creates (organization issuers, mappings of
  platform and organization accounts): a token created through v0.5 is refused by a v0.4 instance, which fails closed,
  until that instance is replaced. An organization user is an `app_user` without tenant, which v0.4.1 would read as a
  platform-managed user: v0.5 makes none (`createOrganizationUser`, an administrator of kind `user`) before the completion,
  `409 upgrade_pending`.
- A support action opened with a platform key before the upgrade, or on a v0.4 instance, is not seen by v0.5 for that key
  (the actor of v0.5 is the key's service account): reopen it after the upgrade. A request retried with the same
  `Idempotency-Key` across the upgrade is not replayed.
- v0.5 **refuses** (`409 upgrade_pending`) to change or delete a mirrored issuer or mapping and to **disable a platform
  service account**: a v0.4 instance would not follow, so a revocation would not reach it. Create new things freely;
  change the old ones after the completion.
- A tenant administrator can no longer register an issuer. A tenant reads the issuers of its organization, mirrors
  included; they become the organization's own at completion.

*At `pandokos upgrade complete` and in every pass after:*

- The mirrored issuers and mappings become the organization's own and the v0.4 rows are deleted; a limit rule that
  named a mapping keeps its identifier and names the identity.
- A **platform issuer that lists the tenants of one organization**, holds no platform mapping and maps no identity in
  two tenants, becomes an issuer of that organization (the mappings keep their identifiers; the platform issuer is
  deleted). `convertPlatformIssuer` (`pandokos platform-issuer convert ISSUER`) does it for one that became convertible
  later.
- **Platform-managed local users with memberships are split** by organization (one organization user each, same username
  and password hash); the original is disabled unless it holds a platform role ([sign-in guide](sign-in.md#3b-people-of-an-organization)).
- It then **prints** what it did and what stays: `upgrade <result>: schema version N`, then
  `converted: T tenant issuers, P platform issuers, U users split` (or that a worker already converted identity), then
  `legacy: nothing stays in the model of v0.4`, or `legacy: N entries stay in the model of v0.4` with one line each:
  the kind, the issuer or subject, the reason and the counts of tenants and organizations.

*What stays, until v1.0.0.* The reasons, and what to do:

| Entry | Reason | What to do |
|---|---|---|
| a platform issuer that lists tenants | `several_organizations`: tenants of more than one organization | remove tenants from its list (`platform-issuer remove-tenant`) until one organization's remain, or register one issuer per organization with its own audience |
| | `identity_in_several_tenants`: an identity is mapped in more than one tenant | delete the mapping in the other tenants |
| | `has_platform_mappings`: it holds platform mappings | it stays on the v0.4 path, **served on both listeners**; delete or remap its platform mappings, then convert it |
| | `tenant_without_organization`, `tenant_closing`, `pending` | wait for adoption or the deletion of the tenant; `pending` converts at the next pass |
| a mirrored issuer or mapping (`tenant_issuer`, `identity`) | `mirror_conflict`: its place in the organization was taken (the name, the pair or the identity); after completion also `pending` | rename or remove the other one; the worker retries every pass |
| a user | `username_taken`: the organization has a local account of that name | the user is not split there; rename one of them |
| federated platform users that are members of tenants | `platform_provider` | they keep their memberships through the platform provider; adopted by an organization when it registers a provider with the platform provider's issuer and all their memberships are in its tenants ([sign-in guide](sign-in.md#9b-the-provider-of-an-organization)); the others stay legacy |

What stays is served as in v0.4 (a legacy platform issuer maps its tokens to tenants by the tenant claim), counted by the
counter M81 `pandokos_authn_legacy_tokens_total`, listed by `pandokos upgrade status` and `pandokos platform-issuer
legacy` (`GET /v1/identity/legacy`), shown by the gauge M80 `pandokos_identity_legacy{kind}` and warned about in the
log (`legacy identity remains`) at the first pass and whenever the counts change; **it is refused from v1.0.0**.
`pandokos upgrade status` prints, after the lines of 13.1, `N mirrored issuers`, `N legacy platform issuers`, `N identities
in several tenants`, `N federated members` and `N users to split`.

*After the completion, to manage identities:* an organization has no administrator until someone issues one
(`pandokos organization administrator ORG --key-out FILE`, or an administrator user through the API); the organization
then registers issuers (`organization-issuer create`), maps identities, and creates service accounts and users. A token
of an organization or platform account is accepted on the administration listener only, behind `tokens.admin_listener`;
see [tokens](tokens.md#14-bearer-tokens-on-platform-and-organization-accounts).

`pandokos migrate` on an empty database records the completion itself: a new installation has no older instance. Before
this release a Helm hook does not run the step; you do. The upgrade to v0.5 is also the one that removes `createTenant`,
`updateTenant` and the permission `tenant:write`, and the issuer operations of tenants and `putPlatformIssuerTenant`
(with `token_issuer:write` and `token_issuer:delete`); see the [release notes](../releases/v0.5.0.md).

### Governance in the upgrade to v0.5

Sprint 13.3 moves grants and ceilings to the organization level
([ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md), [limits guide](limits.md#18-the-three-levels)). Its
migrations (`0023` of the kernel, `0024` and `0025` of the gateway) roll, and need no step of yours besides the completion above.
What happens:

- **Before completion** the new tables (`model_organization_grant`, `platform_organization_limit`, `organization_limit_setting`) are a
  **mirror** of the old ones (`model_tenant_grant`, `platform_limit_rule`), filled by the migration and followed by the worker at every
  pass, so that a v0.4.1 instance that still grants a model to a tenant or writes a platform limit is followed within a pass. Each
  organization holds every model one of its tenants holds, the platform's rule on a tenant is the ceiling on the tenant's organization
  (same identifier), the platform's default for tenants is the default for organizations, and an organization counts days and months in
  the time zone of its first tenant. v0.5 enforces the mirrored ceilings and reads the new tables; **every governance write answers
  `409 upgrade_pending`** (grants of an organization, ceilings, the time zone, the webhook); reads work.
- **The rolling window (R-1).** While v0.4.1 and v0.5 gateways run together, day and month ceilings agree, because both count from
  the same ledger: v0.4.1 on the tenant's counters, rebuilt from the tenant's ledger, v0.5 on the organization's, rebuilt from the
  ledgers of its tenants. **Per-minute and concurrency ceilings of the platform are counted separately by the two groups of instances**
  (v0.4.1 on the tenant's counter, v0.5 on the organization's), so for the length of the roll-out such a ceiling can admit up to
  **twice** its value. It stops when the last v0.4.1 instance stops; roll out promptly, or lower those ceilings for the window.
- **Roll out a worker first.** The counters of an organization are loaded, folded and rebased only by a v0.5 instance with the worker
  role: the organization's loads go on a queue of their own and its owners on an index of their own in the counter store, which a
  v0.4.1 worker does not read ([ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md) point 12), so a
  v0.4.1 worker never replaces the organization's usage with nothing. A v0.5 gateway without the worker role, while no v0.5 worker
  runs, waits the 5 s of a load for an organization's day and month counters and then applies `limits.on_store_failure` to those
  ceilings ([replicas guide](replicas.md)). Upgrade one worker (or one instance with every role) before the gateways.
- **An organization with several tenants created during the roll-out (R-3).** If its tenants carried the same old platform rule, the
  organization gets the **lowest** of them as its ceiling, tighter than before. The audit row of the conversion records counts only
  (grants, limits, time zones), not which rules were merged. Create multi-tenant organizations after completion.
- **`pandokos upgrade complete`** adopts the tenants that have no organization, completes the conversion of identity
  and then **converts governance**: the last mirror, then it records the conversion as final (`governance_state`)
  and writes the audit row `governance.convert` with the counts. The conversion runs up to **five passes** (a tenant created while it runs
  needs another) and prints a line `governance: <what was converted>` for each pass that converted something, or `governance: nothing
  left to convert`; if a tenant still holds a ceiling or a grant without an organization after five passes the command fails and says
  so, and running it again continues. From then on governance writes open and `platform_limit_rule` is never read again (`model_tenant_grant` stays the
  table the gateway reads: it is now the grant of an organization to its tenant). As with the rest of completion, a v0.4.1 instance
  must not run again.
- **`pandokos upgrade status`** prints `governance: mirrored` until the conversion is final and `governance: converted` after, and
  `N cost ceilings in a currency other than the billing currency of their organization`. Such a converted ceiling keeps working;
  the API does not create another like it (a cost ceiling of the platform or of an organization is in the organization's billing
  currency), so list them, and replace them when convenient. The worker logs `governance converted` when a pass converts something.
- **Tenant names stay unique in the installation** through v0.5 (a v0.4.1 binary finds tenants by name); the first non-rolling migration
  decides whether they become unique per organization.
- **A tenant is moved with its organization** ([move guide](organization-move.md)): the organization's grants and ceilings travel with it,
  and nothing is dropped at the destination for want of a counterpart. The tool of v0.4 that moved a tenant alone is removed.

### Deprecated in v0.5

What v0.5 deprecates keeps working, with a warning, and goes on the date of the table. Nothing of the schema of v0.4 is
dropped in v0.5; the list below is the published one, and the same list is in the [release notes](../releases/v0.5.0.md).

| What | Since | Until | Seen through |
|---|---|---|---|
| `tenancy.pinned_tenant` (use `tenancy.pinned_organization`) | v0.5.0 | refused in v1.0.0 | the start line, `pandokos config check` |
| A platform issuer that lists tenants (`platform_issuer_tenant`, `tenant_claim`, `listTenantPlatformIssuers`, the v0.4 path in authentication) | v0.5.0 | v1.0.0 | M80, M81, `pandokos upgrade status` |
| An identity mapped in several tenants | v0.5.0 | v1.0.0 | `pandokos upgrade status` |
| Memberships of platform users; `tenant:` rules of `auth.oidc.group_mappings` (give such a person an organization user and a sign-in provider of the organization instead) | v0.5.0 | v1.0.0 | the start line, `pandokos upgrade status` |
| `PlatformKey.role` (the member of the API and the column) | v0.5.0 | v1.0.0 | the [API reference](../reference/admin-api.md) |
| `tenant-move` (use [`pandokos organization-move`](organization-move.md)) | removed in v0.5.0 | | the command's answer (exit code 2 and one line) |

`tenant-move` is not released in v0.5: it existed in v0.4 only. Run on v0.5 it answers `tenant-move was replaced by
organization-move` with exit code 2, and `organization-move` refuses a bundle of format `pandokos-tenant-move`: export the
organization again. A silo of v0.4.1 upgrades with `tenancy.pinned_tenant` in place.

**What the first migration that is not rolling will drop** (v1.0.0, with epic 10; nothing of it is dropped in v0.5):
`trusted_issuer`, `subject_mapping`, `platform_issuer_tenant`, `platform_issuer.tenant_claim`, `platform_key.role`,
`organization_key.roles`, `platform_limit_rule`, `governance_state`, the owner policies of migrations 0022 and 0025 on the
tables of v0.4, the mirror functions and `upgrade_pending`; `organization_tenant` becomes a mandatory link, and tenant
names may become unique per organization instead of per installation.

### The upgrade to v0.6 (connections)

v0.6 adds the `credential-broker` module ([connections guide](connections.md)). Its migrations `0028` and `0030` and
the kernel's `0029` roll (section 5). Follow the procedure of a minor upgrade, then, **when the last v0.5 instance is stopped, run
`pandokos upgrade complete`**:

- Until then `createConnection` answers `409 upgrade_pending`: a v0.5 worker does not erase connections with a tenant.
- v0.6 adds the built-in role `connection-user`. A tenant that has a custom role of that name keeps it through the
  migration, but `pandokos upgrade complete` records nothing and exits with an error that names each tenant and role;
  `pandokos upgrade status` lists them (`custom roles with the name of a built-in role: N`). The tenant creates a role
  with another name, moves the assignments and deletes the old one (the name of a role never changes, and the old row
  can only be deleted). Meanwhile v0.6 assigns the name `connection-user` to nobody in that tenant, and whoever takes
  the old role away from an account holds the permissions of both roles, its own and `connection:use`. Then run the
  command again. Until the completion an account that holds the old role keeps its
  permissions and also reads as holding `connection:use`, which admits to nothing, since no connection exists.
- Before the upgrade, look at `auth.oidc.group_mappings`: a rule `tenant:<name>:connection-user` that meant a custom
  role is refused by v0.6 at start ("names a role that a user cannot hold in that scope"), because the name is now the
  built-in one, for programs only. Replace the custom role with one of another name, and change the rule, on v0.5.
- A custom role used to export or apply a tenant document needs `connection:read`.
- **Brokered calls are off.** To serve them, set `credential-broker.call.enabled` on the processes with the gateway
  role **once no v0.5 instance runs**: a v0.5 instance answers them `404`, and a v0.5 worker does not erase the records
  of calls. Before that: with `upstream.proxy.url` set, make the proxy refuse internal destinations; let the gateway
  processes reach the addresses of the connections (firewall, network policy); decide whether `/-/` on the inference
  listener is to be filtered in front ([connections guide](connections.md#10-calling-through-a-connection)).

- **Connections with client credentials** (schema 32): the kernel's migration `0031` and the module's `0032` roll,
  `compatible-from 27`. `0031` lets a destination name the event type of the module; the administration of a v0.5
  instance refuses to update a destination that already names it, so create or change such destinations once no v0.5
  instance runs. The gateway processes must also reach the token addresses of these connections.
- **OAuth applications and consents** (schema 34): the kernel's migration `0033` and the module's `0034` roll,
  `compatible-from 27`. An application cannot be created before `pandokos upgrade complete` (`409 upgrade_pending`).
  Before the first consent: set `credential-broker.oauth.public_origin` (no default) on the processes with the
  administration role, publish `/-/oauth/callback` of the inference listener to browsers (the only path under `/-/` to
  publish to them), have the organizations register that address at their providers, and let the gateway processes
  reach the token and revocation addresses of the applications
  ([connections guide](connections.md#2b-oauth-applications-of-an-organization)).

- **Lifecycle of connections** (schema 35): the module's `0035` rolls, `compatible-from 27`. It adds the stop of a
  connection from outside its tenant, the index of the records of calls and the read across the tenants of an
  organization; nothing is to be done. Set `credential-broker.call.record_retention` before the first call if the
  records must be kept longer than 90 days. A custom role used to export a tenant needs `connection_call:read` too, and
  one that exports or applies an organization document needs `organization_oauth_application:read`.
- **Corrections for organizations** (schema 36): the kernel's `0036` rolls, `compatible-from 27`. It replaces four
  functions; nothing is to be done. The deletions already scheduled by a user of an organization can be cancelled by the
  organization as soon as it is applied.
- **Connections of an application** (schema 37): the module's `0037` rolls, `compatible-from 27`. It replaces the function
  by which an organization lists the connections that use an application; nothing is to be done.
- **Methods of a brokered call** (schema 38): the module's `0038` rolls, `compatible-from 27`. It admits `PROPFIND` and
  `REPORT` in the records of calls; nothing is to be done.
- **Moves of an organization**: `organization-move rewrap` and `import` now need `--manifest-sha256`, the digest that the
  command before printed ([move guide](organization-move.md#4-the-five-commands)). Both cells are at one version during a
  move, so finish a move that has begun before upgrading, or start it again after.

`pandokos migrate` on an empty database records the completion itself.

## 5. If you forget to stop an instance

An instance of the old version that is still running when `migrate` runs does not break, but what it does depends
on what the migration declares (below). When the migration does **not** allow the old binary, the instance cannot
keep up: its `/readyz` turns `503` with the check `not_ready` and a log line that says the schema changed,
`/healthz` stays `200`, and calls that its caches can still answer are answered (it keeps serving what it already
holds, with the old code, against a schema it does not know). Stop it. Started again it refuses with `the database
schema is newer than this binary`. A new binary started on a schema that is not yet migrated refuses with `run
"pandokos migrate"`. No binary ever migrates a schema newer than its own, and none serves a schema its own
migrations do not allow.

### Versions that may run together

With several instances ([replicas guide](replicas.md), [ADR 0079](../adr/0079-replicas-behind-a-load-balancer.md),
[ADR 0082](../adr/0082-rolling-minor-upgrades-the-mechanism.md)):

1. **Instances of one minor may run together**, whatever their patches. A patch release has no migration (section 3)
   and, from v0.4, it does not change the **counter layout** (the layout version in the key prefix of the counter
   store) or the contract of a script of the counter store either. So a restart instance by instance, and a patch
   upgrade instance by instance, are supported with replicas: nothing is dropped but what a load balancer retries
   by its own rule. A test runs a rolling restart with traffic.
2. **The upgrade from v0.3 to v0.4 is stop, migrate, start**: v0.3 refuses a schema newer than its own, and it has no
   shared counter store, so its instances would count alone beside the new ones. The upgrade to v0.4 of an
   installation that will run several instances is: stop the instance, migrate, set the `limits.store.*` keys and
   `shutdown.readiness_delay` identically on every instance, start them all. A test runs that path from the pinned
   previous release and checks that the counters of the new instances equal the ledger of the old one.
3. **From v0.4 on, a minor may roll, and the migrations say so.** The rule: a migration that a minor adds must leave
   the schema usable by the binaries of the previous minor: add, never rename or drop, in the same minor. The
   mechanism holds it:
   - **The header.** From migration `0018` on, the first line of a migration file is
     `-- pandokos:compatible-from <K>`: the lowest schema version a binary may have been built for and still run
     on a database that has this migration. `K` equal to the migration's own version means only binaries that
     embed it run on it: that upgrade does not roll. A lower `K` promises that binaries built for schema `K` up to
     the one before keep working. The migrator records it in the ledger (`schema_migration.compatible_from`, added
     by migration `0018`; earlier rows are `NULL` and mean "none older"). A migration without the header, or with a
     `K` outside 1 to its version, fails to load.
   - **Acceptance.** A binary that finds the database schema newer than its own continues, logs `schema ahead of
     this binary` (with its own schema version and the database's) and sets the gauge
     `pandokos_database_schema_versions_ahead`, when every migration beyond its own declares `K` at most its own
     schema version. One that does not declare it is refused as before (`the database schema is newer than this
     binary`). `/readyz` applies the same rule each time the ledger grows: an instance stays ready when a
     compatible migration is applied under it and turns not ready when an incompatible one is. `migrate` itself is
     strict: a binary never migrates a schema newer than its own.
   - **`migrate --rolling-only`.** It applies nothing and exits **3** (`migration refused`) when the schema exists
     and any pending migration has a `K` above the schema version the database has now. The Helm chart runs it on
     `helm upgrade`, so an upgrade that cannot roll stops before any pod changes.
   - **How a release says whether it rolls.** Its page has a line for it (the release test reads the headers): an
     upgrade rolls when every migration it adds declares a `K` below its own version, and does not when one
     declares its own.
   - **How a migration is held to its header.** Lint rule L-24 rejects, in a migration with a `K` below its version,
     the statements an older binary cannot survive (a drop or rename of what an earlier migration created, a type
     change, `SET NOT NULL`, a new constraint or trigger on an existing table, a `REVOKE`, a changed function
     signature, a `DELETE`, `UPDATE` or `TRUNCATE` of existing rows). What a migration above `K` created counts as not
     existing for a binary built for `K` (migration `0022` changes `organization_key`, which `0021` created), and a foreign key may
     give way to constraint triggers of its name (the gateway's `0023`), and a test runs the older binary as gateway,
     administration and worker on the newer schema with traffic and fails on any error. Until the pinned previous
     release has the mechanism (v0.3 does not), the tests run on a pair built from this tree: the binary against a
     copy of the tree with one more migration, one that declares the current version and one that declares its own.
   - **A minor policy.** A repository test holds that a `K` is either the migration's own version or at least the
     schema version of the release pinned in `test/upgrade/PREVIOUS`: a minor promises one release back.

   **The pseudonymization of model calls (v0.7, migrations `0040` and `0043`).** They only add (grants, triggers, two
   columns of the policy with defaults `all` and `false`, two functions, five nullable columns of the usage record): the
   previous release reads and writes the same rows. The writes of policies and bindings wait for `pandokos upgrade
   complete` (schema 43); until then they answer `409 upgrade_pending`, so while a gateway that does not know the
   protection can still run, no account can be bound and no call can be served in clear by an old replica. An import of
   an organization with policies or bindings is refused unless the destination has a completed upgrade at schema 43 or
   later, and one with a vault unless it has one at schema 41 or later. **A door that opens one way:** after the first binding, a binary older than v0.7 must not serve traffic for that
   deployment: it would forward a bound account in clear. A rollback after `upgrade complete` is not supported, as for
   every gated schema.

   **The export of the text of protected calls (migration `0044`)** only adds columns, a table and triggers; writing
   its settings waits for `pandokos upgrade complete` (schema 44).

4. **Migrations `0019` and `0020` (sprints 8.3 and 8.4) do not roll.** `0020` drops what `0019` created and declares
   `compatible-from 20`, so only binaries that embed it run on that schema; v0.3.0 is stopped, the schema is migrated
   and v0.4.0 is started ([database guide](database.md#23-migration-0020-certificate-bound-tokens)). A cell pinned to a
   tenant and a listener that asks for client certificates are settings of the new binary: set them on every instance
   of a cell at once (`tenancy.*` and `listeners.inference.tls.request_client_certificate` are installation settings).

   A minor that changes the counter layout uses a new layout version in the prefix, and during such an upgrade each
   version counts in its own keys: limits are approximate by a factor of two at most until the old instances are
   gone, and period counters reload from the ledger.

## 6. Going back

There are no down migrations: migrations are forward-only. Going back from a minor is a **restore** of the backup
taken before `migrate`, run by the old binary, into an empty database ([backup and restore
guide](backup-and-restore.md)). What was written after the upgrade is lost, as in any restore. The upgrade suite
runs this path: a dump taken before `migrate`, restored into an empty database, is served by the old release with
every credential opening, while the upgraded database is untouched. Going back **within** a minor (a patch) is
putting the previous binary back.

Going back **inside a rolling window** is a roll-out of the old image, with no restore: the old binary accepts the
schema it already accepted (`schema ahead of this binary`), and the test of the rolling upgrade ends with it. Two
things do not come back. The migrations stay applied: the schema is not rolled back, and a later `migrate --rolling-only`
finds nothing to do. And rows that the new version wrote into columns or tables the old version does not read stay
where they are, unread by the old version until the new one returns. A change that the old version must not meet
is not a rolling one: restore, as above. On Kubernetes, `helm rollback` runs no migration job for the old revision
and rolls the Deployments back ([Kubernetes guide](kubernetes.md#9-upgrading)). A `helm upgrade` to the old image
(a GitOps revert) does run the job, with the old binary, whose `migrate` is strict: it exits 1 on the longer ledger and
the upgrade fails at the hook; pass `--set migration.enabled=false` for that upgrade.

## 7. Formats that leave the installation

These are versioned by themselves and grow by addition within their version: the declarative document
(`pandokos: v1`), the tenant export (`v1`), the events (`.v1` types), the audit encoding (`pandokos-audit-v1`)
and the administration API (`/v1`). A document written by the previous minor is accepted by the new one.

## 8. PostgreSQL

The minimum is PostgreSQL 16, and every major from 16 to the latest stable, 19, is supported
([ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md)): CI runs the whole suite on 16 and on 19 on
every change, and on 17 and 18 every night and in each pull request that updates them. A move to a later major is the database's own procedure; the audit
chains stay verifiable across it (the drill restores a dump of 16 into the latest major and verifies both; the
[drill record](restore-drill-2026-12c.md) names the majors it ran on). The Compose reference deployment runs
PostgreSQL 19 from v0.4.0 (18 in v0.3, 16 before). **An installation made with an earlier reference must move its
database before `docker compose up` with the new files**: from 18, the
[procedure of the Compose guide](compose.md#moving-an-installation-from-postgresql-18-to-19); from 16, the
[procedure from 16](compose.md#moving-an-installation-from-postgresql-16-to-18), which goes straight to 19. The
reference moves to a new major by a decision, at a minor release and with such a guide.

## 9. What is checked at every release

- The `upgrade` and `drill` jobs are green on the commit of the release, and the last nightly `suite` is green on
  every supported major of PostgreSQL and Valkey (or a major is excluded by a decision,
  [ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md)).
- The threat model was reviewed and a record file exists for the release
  (`docs/architecture/threat-model-review-YYYY-MM.md`, with a letter after the month for a second one in a
  month, short when nothing changed).
- The release page links that record and the drill record in force, and says when the drill record is the
  previous one.
- The upgrade tests are green: `TestUpgradeWithTraffic` (stop, migrate, start from the pinned release, or the rolling
  procedure when the pinned release has the mechanism), `TestOldBinaryOnNewSchema`, `TestRollingUpgradeWithTraffic` and
  `TestIncompatibleNextIsRefused` on the pair built from the tree (and on the real pair when it exists), and, on a
  cluster, the rolling upgrade of the chart under traffic and its refusal of an upgrade that cannot roll
  ([Kubernetes guide](kubernetes.md#9-upgrading)).
- After a minor is released, `test/upgrade/PREVIOUS` moves to it in the first pull request on `main`, and after
  each of its patch releases to that patch ([CONTRIBUTING](../../CONTRIBUTING.md#releasing)).

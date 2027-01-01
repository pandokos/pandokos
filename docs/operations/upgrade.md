# Upgrading

How a Pandokos installation moves to a newer version, what is promised, and what is checked before every
release (OPS-13). Decisions: [ADR 0075](../adr/0075-upgrade-policy-and-the-tested-upgrade.md), with
[ADR 0026](../adr/0026-schema-migrations.md), [ADR 0082](../adr/0082-rolling-minor-upgrades-the-mechanism.md) for the rolling upgrade, and
[ADR 0112](../adr/0112-what-1-0-keeps-stable.md) for what 1.x keeps stable.

**You run v0.7 and want v1.0.0?** Start from [the checklist](#the-upgrade-to-v100-step-by-step).

## 1. Versions

Pandokos follows semantic versioning. Within 1.x a minor version removes and renames nothing of what
[the page on stability](../reference/stability.md) lists. The same page says how something is removed, and for how long a version gets
corrections. Every release page has "Breaking changes", each with what to do, and "Upgrade notes": read the page of the version you
go to before you start.

## 2. The supported upgrade

The supported upgrade is from **any patch of the previous minor** to the new minor: v0.2.x to v0.3.y, v0.7.x to v1.0.0, and
v1.0.x to v1.1.y. From v1.0.0 on, the upgrade to the next minor rolls ([stability](../reference/stability.md#upgrades)). It is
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
what makes "any patch" in section 2 true. The one exception to "no breaking change" is the correction of a weakness that has no
other way ([stability](../reference/stability.md#how-something-is-removed)): the page of the patch says it first.

## 4. The procedure of a minor upgrade

Up to v1.0.0 a minor upgrade is **stop, migrate, start** unless the release says it rolls. From v1.0.0 on it rolls unless the
release says that it does not (the rolling procedure follows this one;
the upgrades from v0.3 to v0.4 and from v0.7 to v1.0.0 are stop, migrate, start; instances of one minor may run
together, section 5). In this procedure there is no window in which two minors run together, and
the installation does not serve between the stop and the start. On the machine of the test (one instance, a local database, small
data) the interval from the signal to the old instance to the readiness of the new one, with the migration of
v0.2.0 to v0.3.0 in between, was **1.0 s** (stop 0.6 s, `migrate` 0.1 s, start 0.4 s): labelled indicative, it
grows with the number of migrations and with the size of what they rewrite.

1. **Read** the release page: breaking changes, upgrade notes.
2. **Back up** the database, the key file of every `active` or `retiring` version (or, with a key service, its
   snapshot) and the configuration, and keep the heads of the audit chains (the platform's, each organization's, each
   tenant's) with their `seq`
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
7. **Check:** `pandokos migrate status`, run with the owner's user as in step 5, exits 0; `/readyz` answers 200 on both listeners; `vault ready` in the log
   names the same `kek_version` with `kek_activation: unchanged` (an upgrade re-wraps no data key); a call with a
   tenant's key reaches the provider; the audit chains verify, and the export up to a kept `seq` verifies
   against the head you kept.

With the [Compose reference](compose.md), in its directory, the steps are these. Take the audit heads before the stop:
they are read from the running installation.

```sh
NEW=ghcr.io/pandokos/pandokos@sha256:<digest>
PANDOKOS_IMAGE=$NEW docker compose run --rm --no-deps pandokos config check               # step 3
docker compose exec -T postgres pg_dump -U postgres -d pandokos -Fc > pandokos.dump       # step 2, with a copy of secrets/
docker compose stop pandokos                                                              # step 4
export PANDOKOS_IMAGE=$NEW
docker compose run --rm migrate                                                           # step 5
docker compose up -d --wait                                                               # step 6
docker compose run --rm migrate migrate status                                            # step 7
echo "PANDOKOS_IMAGE=$NEW" >> .env                                                        # at the end; keep one such line
```

Compose reads `.env` in this directory, so a later `docker compose up` from another shell keeps the new image. Without that line it
starts the image that the files name: with the files of v0.7 that is v0.7, which does not run on the new schema.

`upgrade status` and `upgrade complete` run in the container that serves: `docker compose exec pandokos /pandokos upgrade status`.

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

### The upgrade to v1.0.0, step by step

From any patch of **v0.7**. The upgrade does **not roll**: you stop every instance, migrate and start. Do the phases in this order. A line that
does not concern your installation is done when you have checked that it does not. "Operator" is who runs the installation,
"organization" and "tenant" are their administrators, "developer" is who writes the programs that call Pandokos.

#### A. Decide, any day before

| | What to do | Who | Detail |
|---|---|---|---|
| A1 | **Decide how long usage and audit rows are kept.** v1.0.0 deletes rows older than 24 months, for good, unless you say otherwise. To keep everything, write `retention.usage_months: 0` and `retention.audit_months: 0` in the configuration before the first start of v1.0.0 (v0.7 takes them already). With the chart they go under `config.retention` | operator, with who answers for the data | [release page](../releases/v1.0.0.md#usage-and-audit-rows-are-kept-for-24-months-by-default), [how to write it](#the-upgrade-to-v100) |
| A2 | Read what was assessed before this release, what was not, and the limits that are known. Decide if you accept them | who answers for the risk | [release page](../releases/v1.0.0.md#the-security-assessment-and-its-limits) |
| A3 | Plan a window without service, and tell the people and the programs that call Pandokos. The way back is a restore of the backup | operator | [section 4](#4-the-procedure-of-a-minor-upgrade), [section 6](#6-going-back) |

#### B. Change on v0.7, while it serves

On Kubernetes, the commands `upgrade status` and `upgrade complete` run in a pod of the administration role: the
[Kubernetes guide](kubernetes.md#9-upgrading) has them.

| | What to do | Who | Detail |
|---|---|---|---|
| B1 | Run `pandokos upgrade status`. It must say `completed upgrade: schema version 44`, and 0 for everything that is left to convert. If it does not, resolve what it lists, run `pandokos upgrade complete` and look again | operator | [Before v1.0.0](#before-v100) |
| B2 | Remove the `tenant:` targets of `auth.oidc.group_mappings`: the group rules of an organization's own sign-in provider take their place. Replace the pin of a cell to a tenant by `tenancy.pinned_organization` | operator, organization | [release page](../releases/v1.0.0.md#configuration), [sign-in guide](sign-in.md#9b-the-provider-of-an-organization) |
| B3 | Behind a proxy, set `listeners.admin.trusted_proxies` on every process with the administration role | operator | [Before v1.0.0](#before-v100) |
| B4 | Read the endpoints of every provider (`pandokos provider list`, `pandokos endpoint list PROVIDER`) and correct a wrong one. At the migration, each provider credential is tied to the address that its provider has at that moment. A provider that has credentials needs an endpoint | operator | [release page](../releases/v1.0.0.md#changing-the-address-of-a-provider), [catalogue guide](catalogue.md#2a-changing-the-address-of-a-provider) |
| B5 | Look for link-local addresses, and names that resolve to them, in everything that is configured. v1.0.0 never connects to them. Give the service a routable or a loopback address | operator, organization, tenant | [release page, with the commands](../releases/v1.0.0.md#outbound-connections) |
| B6 | Finish every move of an organization: import the bundles that v0.7 exported, and release them | operator | [release page](../releases/v1.0.0.md#tenant-export-moves-and-backups), [move guide](organization-move.md) |
| B7 | **If you use pseudonymization, remove its data on v0.7**: restore first what you need, stop the calls of the protected accounts, then clear the bindings, delete the policies and erase the scopes. v1.0.0 does not upgrade a database that still holds a policy or a stored value, and no token of 0.x is restored afterwards. Keep the policy files | operator, tenant | [how to do it](#pseudonymization-data-of-0x), [release page](../releases/v1.0.0.md#pseudonymization) |

#### C. Change what calls Pandokos

| | What to do | Who | Detail |
|---|---|---|---|
| C1 | In programs, and in the settings of their SDKs, find the members that let another model answer, such as `fallbacks` and `models`. Remove them | developer | [release page](../releases/v1.0.0.md#model-calls), [gateway guide](gateway.md#3-what-pandokos-changes-in-a-request) |
| C2 | For accounts with a pseudonymization policy: write the JSON of tools with an encoder that leaves `<` and `>` as they are, put markers in texts only, and send as strings the numbers that look like a personal value | developer | [release page](../releases/v1.0.0.md#protected-calls), [protected calls](protected-calls.md#8-protecting-only-what-you-mark) |
| C3 | Clients of the administration API: stop using the operations, members and codes that are removed | developer | [release page](../releases/v1.0.0.md#administration-api) |
| C4 | Scripts of the command line: replace the commands and flags that are removed. Give `--server` the final address, because redirects are not followed. Give `organization-move release` the digest of the receipt with `--receipt-sha256`. Take a text of several lines from `-o json`. A script that installs Pandokos sets the endpoint of a provider before the credentials | operator, developer | [release page](../releases/v1.0.0.md#command-line) |
| C5 | Programs that call with a token: a tenant's program needs an issuer of its organization and a mapping in its tenant. An issuer of the platform serves the platform's accounts only | operator, organization | [release page](../releases/v1.0.0.md#authentication), [tokens guide](tokens.md) |
| C6 | Declarative documents: remove the members that are refused. Look for `roles: []`, which takes every role away from an account of a tenant, and `capabilities: []`, which clears those of a model | operator, organization, tenant | [release page](../releases/v1.0.0.md#declarative-documents), [declarative guide](declarative.md#3-apply-and-its-rules) |
| C7 | Dashboards and alerts: remove `pandokos.identity.legacy` and `pandokos.authn.legacy_tokens`. An alert on the rate of `pandokos.events.relay.passes` needs a new value | operator | [release page](../releases/v1.0.0.md#metrics) |
| C8 | Programs that read a tenant export: do not expect the file `platform_issuers.ndjson` | developer | [release page](../releases/v1.0.0.md#tenant-export-moves-and-backups) |
| C9 | Programs that start a person's consent: start a new one when none comes back in ten minutes. `expired` is not an `error` of the return | developer | [connections guide](connections.md#the-return) |
| C10 | Programs whose own timeout is shorter than the answer of the provider: raise it, set an output limit, or stream. A call that its caller leaves is counted. Set `max_output_tokens` on every model | developer, operator | [limits guide](limits.md#7-how-a-request-ends) |

#### D. Prepare v1.0.0, without applying it

| | What to do | Who | Detail |
|---|---|---|---|
| D1 | Get the image by digest and verify it. In a script of your own, `gh attestation verify` needs `--cert-identity` | operator | [container guide](container.md#verifying-a-release) |
| D2 | Run `pandokos config check` of v1.0.0 against the current configuration. It must exit 0. Read its warnings too. On Kubernetes, run it in a copy of a pod of each role | operator | [configuration](configuration.md#checking-a-configuration), [Kubernetes guide](kubernetes.md#checking-with-a-new-version) |
| D3 | With the chart, render v1.0.0 with your values (`helm template`). An egress rule needs `to`, with at least one peer. The rule for the internet leaves out `100.64.0.0/10`. Secrets that you mount need `defaultMode: 0440`. With the administration Ingress, set `config.listeners.admin.trusted_proxies` | operator | [release page](../releases/v1.0.0.md#helm-chart), [Kubernetes guide](kubernetes.md#8-network-policies), [secret files](configuration.md#secret-files) |
| D4 | Compare the pools with `max_connections` of PostgreSQL and with the pooler. The ledger can use up to four connections of the gateway pool, and never more than half: look at a `database.gateway.max_connections` below 8 | operator | [database guide](database.md#how-large-the-pooler-must-be) |
| D5 | If the administration listener serves TLS itself and the same host name also serves plain HTTP, set `listeners.admin.tls.hsts_max_age: 0s` | operator | [sign-in guide](sign-in.md#8-authpublic_origin-reverse-proxies-and-hsts) |
| D6 | Look at what stands beside Pandokos. The proxy of `upstream.proxy.url` must refuse internal destinations. The access log of your load balancer must not hold the query of a request; the HAProxy references leave it out, so a program that reads their lines needs a change | operator | [gateway guide](gateway.md#7-tls-and-proxy), [load balancer guide](load-balancer.md#1-the-ten-requirements) |

#### E. The window

| | What to do | Who | Detail |
|---|---|---|---|
| E1 | Back up the database, the keys and the configuration, and keep the heads of the audit chains (platform, organizations, tenants) with their `seq`. What is written after the backup is lost if you go back: with a longer window, take the backup of the database after E2 | operator | [backup guide](backup-and-restore.md#1-what-to-back-up) |
| E2 | Stop **every** instance of v0.7. On Kubernetes, scale the Deployments to zero | operator | [section 4](#4-the-procedure-of-a-minor-upgrade), [Kubernetes guide](kubernetes.md#9-upgrading) |
| E3 | Run `pandokos migrate` of v1.0.0. It must end with `schema is at version 57`. With the chart, the upgrade does it when `migration.rollingOnly` is `false` | operator | [what it changes](../releases/v1.0.0.md#database), [Kubernetes guide](kubernetes.md#9-upgrading) |
| E4 | If `migrate` refuses with a list of items of v0.4, nothing was changed: start v0.7 again, resolve each item, run `pandokos upgrade complete` of v0.7, and repeat from E1. If it stops on pseudonymization data of 0.x, the schema is already past v0.7: it needs the restore of the backup of E1, then B7, then E1 again. For any other error, read "What can go wrong" | operator | [each item](#before-v100), [pseudonymization data](#pseudonymization-data-of-0x), [what can go wrong](#the-upgrade-to-v100), [on Kubernetes](kubernetes.md#9-upgrading) |
| E5 | Start v1.0.0 with the configuration of D2. With the chart, the upgrade has done it, but for a gateway with the autoscaler: scale it up from zero yourself | operator | [section 4](#4-the-procedure-of-a-minor-upgrade), [Kubernetes guide](kubernetes.md#9-upgrading) |
| E6 | Run `pandokos upgrade complete`. It records that the upgrade is finished; there is nothing left to convert | operator | [the upgrade to v1.0.0](#the-upgrade-to-v100) |
| E7 | If you removed policies at B7: before the gateway of v1.0.0 serves those accounts, set the language and the country of each tenant, apply its policies and bind the accounts. Then wait for `cache.principal_ttl`, or check that a call answers `X-Pandokos-Protection: protected`. Until then keep their calls stopped: without a policy a model call is not changed and not refused | operator, tenant | [step 6](#pseudonymization-data-of-0x) |
| E8 | Do the checks of step 7 of the procedure: `migrate status`, `/readyz`, `vault ready`, a call with a tenant's key, the audit chains. `migrate status` needs the owner's user, as `migrate` does; with the chart only the migration job has it, and `upgrade status` says the schema version | operator | [section 4](#4-the-procedure-of-a-minor-upgrade) |

#### F. After

| | What to do | Who | Detail |
|---|---|---|---|
| F1 | Going back stays possible for as long as you have the backup of E1, its keys and the v0.7 image. It is a restore, and it loses everything that was written since. Decide from which hour you correct v1.0.0 instead | operator | [section 6](#6-going-back) |
| F2 | On the first day, watch the metrics `pandokos.upgrade.pending` (0 after E6), `pandokos.egress.blocked` with the reason `forbidden_address`, `pandokos.gateway.first_reads.refused` and `pandokos.pseudonymization.gateway.refusals` | operator | [metrics](../reference/metrics.md) |
| F3 | On the first day, look in the log for `retention default in force` (A1 was not decided), `invalid_reason: other_model` (C1), `credential_reason: other_address` (B4), `ledger: tenant_share` and `ledger records held` | operator | [logs](../reference/logs.md), [gateway guide](gateway.md#5-limits) |
| F4 | Before the first `apply` of each declarative document, run it with `--dry-run` and read what it would change | operator, organization, tenant | [declarative guide](declarative.md#3-apply-and-its-rules) |
| F5 | From now on, plan a change of a provider's address with its tenants. After it, a tenant's calls to that provider are refused until the tenant replaces its credential | operator | [catalogue guide](catalogue.md#2a-changing-the-address-of-a-provider) |
| F6 | Add to your restore procedure the script `advance-event-sequences.sql`, before the first start. Use the scripts of `deploy/postgres` of the version that you run | operator | [backup guide](backup-and-restore.md#step-5-f) |
| F7 | New, if you want it: the role `platform-metrics` for the key of a scraper, and `security.strict_secret_files`, which the chart already turns on | operator | [telemetry guide](telemetry.md#10-the-scrape-endpoint), [secret files](configuration.md#secret-files) |

### Before v1.0.0

This is the detail of phase B of [the checklist](#the-upgrade-to-v100-step-by-step): what must be true **while v0.7 still runs**.
v1.0.0 upgrades from v0.7 only, and only when `pandokos upgrade complete` of v0.7 is recorded. It removes what v0.5 deprecated
([the list](#removed-in-v100), [ADR 0108](../adr/0108-the-removal-of-what-v0-5-deprecated.md)).

**The state.** `pandokos upgrade status` of v0.7 must print `completed upgrade: schema version 44` and 0 on the
lines `tenants without an organization`, `mirrored issuers`, `legacy platform issuers`, `identities in several
tenants`, `federated members` and `users to split`. Resolve what is not 0 with the table below. A local user still to
split is converted by v0.7, or by `migrate` itself; a split makes one account for each organization, so tell the
person. `migrate` also converts what v0.7 could convert and has not yet, such as a platform issuer that lists the
tenants of one organization and has no platform mapping, and writes the same audit events.

**The proxies of the administration listener.** `listeners.admin.trusted_proxies` holds the addresses of every proxy between the browsers and
the administration listener (v0.7 takes it already). v1.0.0 counts the sign-ins through an identity
provider that are under way by source address, and one address has at most 500. Without the setting everybody has the
proxy's address, so 500 sign-ins that were started and not finished within ten minutes stop the sign-in through a provider for all.
The proxy must send `X-Forwarded-For` ([sign-in guide](sign-in.md#6-throttling-and-locks)).

**The refusal.** `pandokos migrate` of v1.0.0 checks the database before it changes anything. When something is left, it **refuses and
changes nothing**: the schema stays at 44 and v0.7 runs on it as before. The message is

```
error: migration 0045_removal_of_v04_identity: ERROR: this installation is not ready for v1.0.0: N item(s) of v0.4 are left (SQLSTATE 55000)
```

then one line for each item, indented by two spaces, then

```
hint: Nothing was changed. Start v0.7 again, resolve each item (docs/operations/upgrade.md, "Before v1.0.0"), run "pandokos upgrade complete", then migrate.
```

and the exit code is 1. At most 20 tenants, 40 identity items and 20 users are listed for each kind of item; N is the
number of lines. The lines, and what to do on v0.7:

| Line | What to do, on v0.7 |
|---|---|
| `the upgrade to v0.7 is not complete: "pandokos upgrade complete" of v0.7 is not recorded (schema version 44)` | follow the upgrade guide of v0.7 to its last step. A new installation with no tenant and no organization does not get this line |
| `tenant NAME (ID) has no organization` | start an administration process of v0.7, which gives the tenant an organization, then `pandokos upgrade complete`, which wraps its data key with the organization's |
| `platform issuer NAME (ID) lists N tenants: REASON` | `pending`: `pandokos upgrade complete`. `several_organizations`: register the provider in each organization with an audience of its own, map the identities there and remove the tenants from the platform issuer. `has_platform_mappings`: the same, and the issuer stays the platform's. `identity_in_several_tenants`: keep the identity in one tenant. `tenant_without_organization`: see the line above. `tenant_closing`: wait for the deletion to end, or remove the tenant from the list |
| `subject S of issuer NAME (ID): REASON` | keep the mapping in one tenant and give the others an identity of their own; for `mirror_conflict`, rename or remove what holds its place in the organization |
| `tenant issuer NAME (ID) is not converted: REASON` | `mirror_conflict`: rename or remove the issuer of the organization that holds its name or its pair of issuer and audience, then `pandokos upgrade complete` |
| `platform user WHO (ID, sign-in KIND) is a member of a tenant` | a local user: remove the membership, or free the username in the organization and run `pandokos upgrade complete`, which splits the user. A federated user: **first** remove the `tenant:` rules of `auth.oidc.group_mappings` (a sign-in makes the membership again), then let the organization register the provider (the user is adopted) or remove the membership |
| `tenant NAME (ID) still has N rows of v0.4 issuers and mappings` | resolved by the lines above. This line does not depend on their reasons: no row of a tenant that is not being deleted is ever dropped |
| `N issuers of organizations still mirror an issuer of v0.4` | resolved by the lines above |

What belongs to a tenant whose deletion has begun is not an item: a deletion cannot be undone, and the migration removes
those rows.

**Backups and moves.** A backup taken on v0.7 restores to schema 44, and `pandokos migrate` of v1.0.0 checks it like a
live database. A bundle of `organization-move` carries the schema of its source, and v1.0.0 refuses one of v0.7 with
`schema differs: upgrade both cells to the same version`: finish the move on v0.7, or export again after both cells are
upgraded.

### Pseudonymization data of 0.x

**v1.0.0 reads no pseudonymization policy, stored value or token of 0.x. It converts nothing.** `pandokos migrate` stops on a database
that holds a policy or a stored value, of any tenant. Remove them with v0.7 before the window. The policies you write again with v1.0.0;
the stored values are gone, and every token that 0.x wrote is no longer restored, by any version.

Do this, in this order.

1. **Before the window**, ask the database. Run the query as a superuser of the database: row security hides the rows from every other
   user.

   ```sql
   SELECT (SELECT count(*) FROM pandokos.pseudonymization_policy) AS policies,
          (SELECT count(*) FROM pandokos.pseudonymization_entry) AS stored_values;
   ```

   Two zeros: there is nothing to do here. Go on with the checklist.

2. **Restore first** every protected text that you still need, with `pandokos pseudonymization restore` of v0.7. After step 4 no token
   can be restored.
3. **Stop the traffic of the accounts that are protected**, before the next step. Once a policy is gone, v0.7 lets their calls pass in
   clear.
4. **Remove the data**, tenant by tenant, with v0.7 and a key of an administrator of that tenant. A platform or organization
   administrator gets `403`.

   ```sh
   export PANDOKOS_CLI_KEY_FILE=/path/to/tenant-admin-key     # the key of an administrator of this tenant
   pandokos pseudonymization account list --tenant TENANT_ID --all
   pandokos pseudonymization account clear --tenant TENANT_ID SERVICE_ACCOUNT_ID    # each bound account
   pandokos pseudonymization policy list --tenant TENANT_ID --all
   pandokos pseudonymization policy delete --tenant TENANT_ID NAME                  # each policy
   pandokos pseudonymization scope list --tenant TENANT_ID --all
   echo '{"scope":"NAME","all":true}' | pandokos pseudonymization erase --tenant TENANT_ID --file -   # each scope not retired
   ```

   A policy that is still bound answers `409 policy_in_use`; clear the binding first. Erase each scope that is not retired: that also
   erases the scopes retired into it. Keep your policy files: you write them again at step 6, with the names of v1.0.0. The restore of
   step 2 takes `{"scope":"NAME","texts":["..."]}` the same way.

   **A suspended tenant refuses all of these commands**, `restore` too, with `tenant_suspended`, and so does a tenant in the grace
   period of its deletion. With a key of the organization, cancel the deletion if there is one (`pandokos tenant deletion cancel`) and
   reactivate the tenant (`pandokos tenant reactivate`), with its traffic still stopped, and do steps 2 and 4. Or, for a tenant that you
   are deleting, wait for the worker of v0.7 to finish the deletion.

5. Run the query of step 1 again: it must give two zeros. Then the window of the checklist: backup, stop, `migrate`, start.
   Stop every process of v0.7 before `migrate`: one left running on schema 57 refuses model calls and `protect`, but can
   still write declared people.
6. **Before the gateway of v1.0.0 serves those accounts**, write the protection again. Without a policy a model call is not changed and
   not refused. For each tenant: set its language and country (`pandokos pseudonymization settings update`), apply each policy with
   `kinds` in [the names of v1.0.0](pseudonymization.md#the-kinds) (`pandokos pseudonymization policy apply`), and bind the accounts
   (`pandokos pseudonymization account bind`). Every kind is found by the [recognizer](recognizer.md): install it before.
   After the last bind, wait for `cache.principal_ttl` (30 s by default), or check that a call of the account answers with the
   header `X-Pandokos-Protection: protected`, before its traffic opens.

**If `migrate` stops on the data**, it prints

```
v1.0.0 does not read the pseudonymization data of release 0.x: N tenant(s) hold some
```

then one line for each tenant, at most 20, with its name, its ID and the two counts, and a hint. The step that stops changes nothing, but
the migrations before it are applied: **the database is left at schema 56, where neither v0.7 nor v1.0.0 starts**. The way on is a restore
of the backup that you took before `migrate`, then v0.7, steps 2 to 4, and the upgrade again. The query of step 1 is what spares you this.

### The upgrade to v1.0.0

The detail of phases A and E of [the checklist](#the-upgrade-to-v100-step-by-step).

**The rows that are kept.** Nothing is removed at the upgrade: the first public release is of 17 November 2026, so the first rows
that can go are those of November 2026, on 1 December 2028 (UTC). To keep everything, set both keys before the first start of v1.0.0:

```yaml
retention:
  usage_months: 0
  audit_months: 0
```

or `PANDOKOS_RETENTION_USAGE_MONTHS=0` and `PANDOKOS_RETENTION_AUDIT_MONTHS=0`. An installation that sets them already
changes nothing. Check the clock of the database: it decides what is old
([audit guide](audit.md#6-retention-of-the-logs)).

**The migration.** `pandokos migrate` of v1.0.0 either refuses with [the list above](#before-v100), stops on
[pseudonymization data of 0.x](#pseudonymization-data-of-0x), or applies `0045` to
`0057` and says `schema is at version 57`. Besides changing the schema, `0057` moves on the numbers of the pseudonymization scopes that
used `IBAN` or a label of their own, so numbers jump in some scopes
([database guide](database.md#48-migration-0057-no-pseudonymization-data-of-0x)). From here on each provider credential belongs to the address that its provider
has at this moment.

**The completion.** `pandokos upgrade complete` records that the upgrade is finished; nothing is left to convert. The gauge
`pandokos_upgrade_pending` (M78) is 1 until then. `pandokos upgrade status` prints the schema version, the completed
upgrade, the data keys still in the installation form and the custom roles that have the name of a built-in role.

**Moves.** Both cells are at one version during a move, so finish a move that has begun before upgrading, or start it again after
([move guide](organization-move.md#4-the-five-commands)).

What can go wrong:

- With the chart, a migration job that runs past `migration.activeDeadlineSeconds` (600) is killed and `0057` is rolled
  back: run the upgrade again with a longer one.
- An instance of v0.7 that still holds a lock stops `migrate` after 10 s with a lock timeout. Nothing was changed: stop
  every instance and run it again. A deadlock (SQLSTATE `40P01`) is possible for the same reason, with the same
  outcome: nothing changes; stop the old instance and run `migrate` again.
- A failure of `0046` after `0045` was applied (a lost connection, a lock) leaves the schema at 45, where no binary
  starts. Run `pandokos migrate` again: it applies `0046` to `0057`.
- `pandokos migrate --rolling-only`, which the Helm chart runs on an upgrade, exits 3 and applies nothing: follow the
  [Kubernetes guide](kubernetes.md#9-upgrading) for a minor that does not roll.
- Going back is a restore of the backup taken before `migrate` (section 6).

<a id="deprecated-in-v05"></a>

### Removed in v1.0.0

What v0.5 published as "Deprecated in v0.5" and kept working with a warning until v0.7.

| What | Deprecated since | In v1.0.0 | Use |
|---|---|---|---|
| `tenancy.pinned_tenant` | v0.5.0 | refused at start and by `pandokos config check`, also when it is empty | `tenancy.pinned_organization` |
| A platform issuer that lists tenants (the table `platform_issuer_tenant`, the member `tenant_claim`, `listTenantPlatformIssuers`, the v0.4 path in authentication) | v0.5.0 | removed; `migrate` refuses while one is left | an issuer of the organization, and mappings in its tenants ([tokens guide](tokens.md)) |
| An identity mapped in several tenants | v0.5.0 | refused by `migrate` | one identity is one account of the organization |
| Memberships of platform users; `tenant:` rules of `auth.oidc.group_mappings` | v0.5.0 | refused: a member of a tenant is a user of the tenant or of its organization | an organization user, and the sign-in provider of the organization ([sign-in guide](sign-in.md)) |
| `PlatformKey.role` (the member of the API and the column) | v0.5.0 | removed; a key has the roles of its service account, and a key without an account is refused | `platform-key create --service-account NAME` ([keys guide](keys.md)) |
| `tenant-move` | removed in v0.5.0 | the command still answers that it was replaced | [`pandokos organization-move`](organization-move.md) |

With them go:

- the API operations `convertPlatformIssuer`, `listLegacyIdentities`, `listTenantPlatformIssuers`,
  `listPlatformIssuerTenants` and `deletePlatformIssuerTenant`, the members `role`, `tenant_claim`, `legacy` and
  `tenant_count`, the problem codes `issuer_legacy` and `issuer_not_convertible`, the matching CLI commands and flags,
  and the metrics M80 and M81 ([release page](../releases/v1.0.0.md));
- the tables `trusted_issuer`, `subject_mapping`, `platform_issuer_tenant`, `platform_limit_rule` and
  `governance_state`, the columns `platform_issuer.tenant_claim` and `platform_key.role`, the marks of the mirrors of
  v0.4, the functions of the conversion and the owner's policies that served them ([database guide](database.md));
- the file `platform_issuers.ndjson` of the tenant export.

A tenant without an organization no longer exists: the database refuses one. Tenant names stay unique in the whole
installation.

**Also removed, of pseudonymization**, with no deprecation before. The policies and the stored values of 0.x are
[removed before the upgrade](#pseudonymization-data-of-0x); what is below concerns what you write or configure after it
([guide](pseudonymization.md#14-policies)).

| What | In v1.0.0 | Do |
|---|---|---|
| the policies, stored values and tokens that 0.x wrote | not read; `migrate` stops while a policy or a stored value is left | [remove them with v0.7](#pseudonymization-data-of-0x); write the policies again |
| the members `ordinary_words` and `labels` of a policy, in the API, the command and a declarative document | refused as unknown members | leave them out; the labels follow the [language](pseudonymization.md#language-and-country) |
| a policy with no `kinds` | refused, naming `kinds` | list the kinds, or `[]` |
| the kinds `name` and `iban` of a policy | refused when the policy is written | `person` and `bank_account` |
| the member `detect` of `protect` | refused as an unknown member | leave it out; under no policy only known values are replaced |
| `pseudonymization.recognizer.model_digest` | refused at start | `pseudonymization.recognizer.digest`, with the digest of the recognizer, not of its model |
| the recognizer of v0.7 and its variables `RECOGNIZER_PART_CHARS`, `RECOGNIZER_PART_OVERLAP` | not used | run the recognizer of the same release, with 1,000 MB of memory |

### The upgrade to v0.5 (organizations)

v0.5 added organizations ([organizations guide](organizations.md)) and identity by level
([ADR 0091](../adr/0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)). The
upgrade from v0.4 rolls and ends with `pandokos upgrade complete`, after the last v0.4 instance is stopped. That step is
a point of no return for the v0.4 binary, which cannot open a data key wrapped by the key of an organization. An
installation on v0.4 goes through v0.5, v0.6 and v0.7 before v1.0.0; see the [release page](../releases/v0.5.0.md) and
the guide of that release.

#### Identity in the upgrade to v0.5

v0.5 to v0.7 convert what v0.4 holds (issuers of tenants, platform issuers that list tenants, members that are platform
users) into the objects of organizations, and list what they cannot convert. What is left must be resolved before
v1.0.0: see [Before v1.0.0](#before-v100).

### Governance in the upgrade to v0.5

v0.5 moved grants and ceilings to the organization level
([ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md), [limits guide](limits.md#18-the-three-levels)).
`pandokos upgrade complete` of v0.5 to v0.7 makes that conversion final. The migration `0046` of v1.0.0 runs it once
more when it never was.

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

4. **Migrations `0045` and `0046` (v1.0.0) do not roll.** Each declares its own version, so only a binary of v1.0.0
   runs on that schema: see [the upgrade to v1.0.0](#the-upgrade-to-v100). They remove what v0.5 deprecated, and `0045`
   refuses, changing nothing, while something is left ([Before v1.0.0](#before-v100)). Migration `0047`, of the same version,
   rolls from schema 46 ([database guide](database.md#38-migration-0047-the-claim-of-the-event-relay-in-turn)), `0048` from
   schema 47 ([database guide](database.md#39-migration-0048-the-authorities-of-the-issuers-for-the-worker)), and `0049` to
   `0055` from schema 48 ([database guide](database.md#40-migration-0049-whom-a-changed-issuer-or-identity-is-told-to) and the sections after it).
   `0056` and `0057` of that version do not roll.

5. **Migrations `0019` and `0020` (sprints 8.3 and 8.4) do not roll.** `0020` drops what `0019` created and declares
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

What 1.x keeps of them is on [the page on stability](../reference/stability.md#files). They are versioned by themselves and grow by
addition within their version: the declarative document
(`pandokos: v1`), the tenant export (`v1`), the events (`.v1` types), the audit encoding (`pandokos-audit-v1`)
and the administration API (`/v1`). A document written by the previous minor is accepted by the new one.

v1.0.0 itself removes what v0.5 deprecated from the declarative document, the tenant export and the API
([Removed in v1.0.0](#removed-in-v100)). A document of v0.7 that holds nothing of it is accepted.

## 8. PostgreSQL

The minimum is PostgreSQL 16, and every major from 16 to the latest stable, 19, is supported
([ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md)): CI runs the whole suite on 16 and on 19 on
every change, and on 17 and 18 every night and in each pull request that updates them. A move to a later major is the database's own procedure; the audit
chains stay verifiable across it (the drill restores a dump of 16 into the latest major and verifies both; the
[drill record](restore-drill-2026-12d.md) names the majors it ran on). The Compose reference deployment runs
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

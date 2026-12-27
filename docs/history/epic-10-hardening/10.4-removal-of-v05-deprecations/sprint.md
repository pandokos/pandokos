---
id: SPRINT-10.4
title: Removal of what v0.5 deprecated
epic: EPIC-10
release: v1.0
status: done
design: draft 2026-12-25
---

# Sprint 10.4 — Removal of what v0.5 deprecated

- Epic: [10 — Hardening](../epic.md), sprint 10.4 (the first of the five).
- Implementation plan: [plan.md](plan.md)
- Plan of record, not reopened here: the table "Deprecated in v0.5" of the
  [upgrade guide](../../../operations/upgrade.md#deprecated-in-v05), "Carried forward" of the record of
  [epic 13](../../epic-13-organizations/README.md), sprint 13.4 §5.10, ORG-28.
- Base: branch `sprint/hardening-s4` at `5c6c8b1`, which holds the content of v0.7.0. The schema is at version
  **44**. "§n" refers to this document.
- Risk class: **high**. The first migration that does not roll; it drops tables that authenticated callers in
  v0.4; it changes the administration API by removal.
- Records: **new ADR 0108**, "The removal of what v0.5 deprecated: the first migration that does not roll and
  its check". History lines in ADR 0045, 0056, 0075, 0082, 0088 (decision 13 amended), 0089, 0091, 0092, 0095.
- One pull request.

## 1. Outcome

v1.0.0 has one way to do each thing that v0.5 left with two.

1. A token is accepted through an issuer of an organization or an issuer of the platform. The path of v0.4
   (an issuer of a tenant, a platform issuer that lists tenants by a claim) is gone from the code and from the
   schema.
2. A member of a tenant is a user of that tenant or a user of the tenant's organization. A user of the platform
   is a member of no tenant, and `auth.oidc.group_mappings` gives platform roles only.
3. A cell is pinned to an organization. `tenancy.pinned_tenant` is refused with the name of the key to use.
4. A platform key belongs to a service account of the platform and has no role of its own.
5. Every tenant has an organization, and the database refuses one that has none.
6. The schema loses 5 tables, 6 columns, and, net, 13 functions and 22 policies (109 to 104 tables, 218 to 205
   functions (as built: 200, net 18), 253 to 231 policies: counted on a database migrated by the v0.7 binary, before and after the two
   migrations of this sprint, §15).
7. `pandokos migrate` of v1.0.0 **refuses, changing nothing**, an installation that v0.7 has not finished
   converting, and names each item that is left. Nothing is dropped that only an old table holds for a caller
   that still works.

## 2. Scope

### In scope

- Two migrations that do not roll: `0045` (kernel) and `0046` (llm-gateway), §6.2 and §6.3.
- The check before the removal, inside `0045` (§6.1), and how `migrate` prints its refusal.
- The code that read or wrote what goes (§4): the authentication path of v0.4, the legacy halves of the
  administration API, the conversions, the two gates, the pin to a tenant, `tenant:` group rules, two metrics.
- The administration API (§6.4), the CLI, the configuration (§6.5), declarative documents (§6.6), the tenant
  export and the move (§6.7), the chart.
- The fixtures and tests that built their data through old tables (§4.3).
- `test/upgrade/PREVIOUS` moves to v0.7 (§6.8) and the upgrade tests state what a release that does not roll
  does.
- The documents: upgrade guide, configuration, tokens, sign-in, organizations, limits, cells, tenant export,
  telemetry, data model, security model, the draft page of v1.0.0, ADR 0108.

### Not in scope, and said so that nobody looks for it

- **Tenant names unique per organization.** Not in v1.0.0 (D-9, §6.9).
- **Renaming what keeps a v0.4 name but is live**: the API resource `SubjectMapping` and the column
  `limit_rule.subject_mapping_id` name an identity of `identity_mapping`. They stay.
- **Gates of v0.6 and v0.7 features** (`gateSchema` of the credential broker, schema 43 and 44 of
  pseudonymization, `organizationSchema` of the vault). After this sprint they are always open (O-2).
- `organization_signin_adopt_users` (0027) stays: after §6.1 it finds nobody to adopt. `model_tenant_grant`
  stays: it is the live table of the grants of a tenant.
- `organization_key.roles`: the plan of record lists it; **migration 0022 dropped it already**
  (`0022_identity.sql:229`, and the catalog of schema 44 shows the dropped attribute). Nothing to do.
- A flag to accept a loss. There is none (D-3).

## 3. Requirements claimed

| ID | Meaning (quoted from `docs/requirements/README.md`) | Here |
|---|---|---|
| ORG-28 | "What the model deprecates keeps working with a warning until v1.0.0 and is refused from v1.0.0: the pin of a cell to a tenant, read as the organization of that tenant; a platform issuer whose identities map into tenants of different organizations; an identity mapped in several tenants" | the removal (R8): §6.1 to §6.6 |
| OPS-13 | "Releases follow semantic versioning with upgrade notes, and upgrading from the previous minor version is supported (the policy: upgrade guide; the path is tested on every pull request)" | the upgrade from v0.7 is supported and does not roll: §6.8, §9 |
| ORG-02 | "Every tenant belongs to exactly one organization. There is no shared default organization and no tenant without one" | held by the database from this sprint: §6.2 step 8 |

## 4. What exists, counted on the code

Counted on `5c6c8b1` with `git grep`, outside `local/` and `docs/history/`.

### 4.1 What is live only in an old table (question 2)

Read on a database migrated by the v0.7 binary, and from the functions of 0022, 0024, 0025 and 0027.

| Old structure | Primary store of something that works in v0.7? | After `upgrade complete` on v0.7 |
|---|---|---|
| `trusted_issuer`, `subject_mapping` (issuer of a tenant) | Yes until converted: `identity_convert()` mirrors each into `organization_issuer` and `identity_mapping`, and once the upgrade is complete deletes the v0.4 rows and clears the mirror marks | Rows are left only for a tenant whose deletion has begun (`tenant_closed`; cannot be undone, and its tokens are refused) or for a `mirror_conflict` (a name or pair taken) |
| `platform_issuer_tenant`, `platform_issuer.tenant_claim`, `subject_mapping.platform_issuer_id` | **Yes.** A platform issuer that lists tenants authenticates through `authn/legacy.go` until `platform_issuer_move()` converts it. It is not converted when its tenants are in several organizations, an identity is mapped in several tenants, it also has platform mappings, or a tenant is closing | **Can still be live.** This is the one caller that would stop authenticating: §6.1 refuses |
| memberships of users of the platform | Yes. A local user is split by `identity_convert()` into one user per organization unless the username is taken there; a federated user is adopted only when its organization registers the same provider (0027) | **Can still be live**, and a federated sign-in with a `tenant:` rule creates new ones at any time: §6.1 refuses |
| `platform_limit_rule` | Only until `governance_convert()` marks the conversion; then `platform_organization_limit` is read and this table is a stale copy | A database that no worker of v0.7 served is **not** converted (`pandokos upgrade status` on a new v0.7 database prints `governance: mirrored`): §6.3 converts it |
| `governance_state` | One row, the record of that conversion | not needed once converted |
| `platform_key.role` | No: `platform_key_account_sync` copies the role of the account into it | a key without an account exists only if no admin of v0.5 or later ever started: §6.1 adopts it |
| `organization_tenant` as optional link | A tenant created by v0.4 has none until adopted; adoption runs at each admin start and `upgrade complete` needs the data keys rewrapped | A tenant without one: §6.1 refuses (the keys cannot be rewrapped in SQL) |

### 4.2 Non-test files that change (question 1)

73 files. `[-]` removed whole, `[~]` edited. Line numbers are of `5c6c8b1`.

| Area | Files |
|---|---|
| Authentication | `[-] internal/kernel/authn/legacy.go` (64 lines, the whole v0.4 path); `[~] authn/tokens.go:78-81,185-186,217-218`; `token.go:59-64,76,397-400`; `authn.go:67-68,84-87,100`; `stats.go`; `reasons.go:25,69` (`tenant_claim_missing`, `tenant_not_listed`); `[~] internal/kernel/authz/authz.go:569-579` and `testdata/roles*.golden` |
| Administration API | `[-] admin/identity_legacy.go` (86); `[~] admin/issuer_fields.go:87-412` (`TenantClaim`); `platform_issuers.go:213-270` and the sentinel `noTenantClaim`; `subject_mappings.go:20-320` (legacy half); `token_issuers.go`; `convert.go:113-144`; `organization_issuers.go:30,177,232`; `platform_keys.go` (`Role`); `platform_subject_mappings.go:18-19,148` (`errIssuerLegacy`); `problem.go:62,69,107`; `members.go:246-285` (`checkAddable`); `auth.go:249-315` (tenant rules); `organizations.go:223,428`; `organization_users.go:233,578-590`; `platform_service_accounts.go:223-230`; `account/federated.go` (`TenantRoles`, `reconcileTenants`) |
| Conversions and gates | `[~] internal/kernel/orgjob/job.go`; `internal/kernel/store/identity.go` (`IdentityComplete`, `IdentityPending`, `ConvertIdentity`, `IdentitySplitUsers`), `db.go:145`, `cells.go:24`; `internal/kernel/module/module.go:46-48` (`Lifecycle.Convert`); `cmd/pandokos/upgrade.go` (identity and governance output), `serve_admin.go:85-95`, `serve.go:300-309`, `people.go:67`, `cellpin.go:99-137`, `migrate.go:58-111` (prints detail and hint) |
| Queries | `[~] internal/kernel/store/queries/sql/issuers.sql` (31 queries today; those on the three tables go), `identity.sql` (5 queries and `337-339`), `organizations.sql` (adoption), `tenants.sql:5,104-109`; generated `*.sql.go` and models by `make generate` |
| Configuration, pin | `[~] internal/config/tenancy.go`, `config.go:591`, `auth.go:331-356,463-467`, `load.go`; `[~] internal/kernel/tenant/pin.go` (`PinTenant`); `internal/kernel/oidc/groups.go` |
| CLI | `[~] internal/cli/identity.go:305`, `issuers.go:223,385,422,442,459`, `commands.go:655` (`--role`) |
| Declarative | `[~] internal/kernel/declare/declare.go:75-102`, `identity_sections.go:111-118,402`, `kernel_sections.go:313-365`, `state.go:196`, `parse.go`, `document.go`, `sections.go`, `testdata/platform.golden.yaml:70` |
| Export and move | `[~] internal/kernel/tenantexport/tenantexport.go:50`, `writer.go:98`, `tenant-export.v1.schema.json`; `internal/kernel/move/inventory.go:94-95,284-300,469,510,527,533`, `import.go:396,603-604`, `export.go` |
| Telemetry | `[-] internal/telemetry/identity.go` (33); `[~] instruments.go:45-48,192-196`, `request.go` (M80 `pandokos.identity.legacy`, M81 `pandokos.authn.legacy_tokens`) |
| llm-gateway | `[-] governance/convert.go` (124), `governance/gate.go` (34); `[~] governance/job.go` (the purge stays), `gwadmin/governance_support.go`, `convert_catalog.go:206-208`, `limits.go`, `limit_subjects.go`, the 11 calls of `requireConverted` (`model_grants.go:62,103,235`; `organization_limits.go:125,221,270`; `platform_limits.go:132,219,270,368`), `gwmove/tables.go:24,31,50-54`, `module.go:34,43,106,116`, `limits/rules.go`, `queries/sql/governance.sql:9-15`, `limits.sql:267-269`, `gwdeclare/*` |
| API and chart | `[~] api/openapi/admin.v1.yaml` (§6.4); `deploy/helm/pandokos/values.schema.json:329`, `ci/silo.yaml:25`, `templates/_config.tpl`; `docs/architecture/ownership.yaml` |
| Test support | `[~] test/dbtest/{dbtest.go:557,identity.go,governance.go,limits.go,lifecycle.go,organization.go,seeds.go,upgrade.go}`, `test/apitest/{calls.go:214,identity.go,issuers.go}`, `test/isolation/{spec.go,lint.go:790}`, `test/topology/cell.go` (13 files) |

`deploy/postgres/recover-lost-kek.sql` and the Compose files name nothing that goes (grep: no match).

### 4.3 Tests and fixtures

1,185 test files in the repository. **117** name something that goes (same patterns as §4.2):

| Where | Files | What happens |
|---|---|---|
| `internal/kernel/store` and below | 21 | 7 are tests of migrations 0011 to 0022 (`MigrateTo` an old version, then seed old tables): they stay as they are, because they stop below 45. The rest lose the cases on old tables |
| `internal/kernel/admin` | 16 | the files of the legacy half go (`platform_issuers_db_test.go`, `identity_platform_db_test.go`, `identity_review_db_test.go`, `issuer_audit_db_test.go` in part); the others move to organization issuers |
| `internal/kernel/authn` | 13 | `legacy_revocation_db_test.go` goes; `tokens_db_test.go` and helpers move to an organization issuer |
| `test/isolation` | 12 | fixtures and the specification lose the five tables; the tests of their isolation go |
| llm-gateway | 15 | 4 are tests of migrations 0024 and 0025 (stay); `governance_convert_db_test.go` moves to the test of 0046 |
| others | 40 | `declare` 5, `test/idp` 4, `config` 4, `telemetry` 3, `test/e2e` 3, `test/repo` 3, `cmd/pandokos` 3, the rest one or two each |

Helpers and how many call them (calls / files):

| Helper | Calls | Becomes |
|---|---|---|
| `dbtest.SeedTenant` | 382 / 145 | **creates the tenant inside an organization of its own with the tenant's name**, as adoption did (D-10). One change moves all callers |
| raw `INSERT INTO pandokos.tenant` in Go | 50 / 20 | each gains the link in the same statement, or calls the helper |
| `SeedTrustedIssuer`, `SeedPlatformIssuer(…tenants)`, `SeedSubjectMapping`, `SeedLegacy*` | 10/9, 17/9, 18/15, 52/12 | removed with their callers' cases; a case that proves something still true is rewritten on `SeedOrganizationIssuer` (11/5) and `SeedTenantIdentityMapping` (11/6) |
| `SeedPlatformLimit` | 4 / 3 | `SeedOrganizationCeiling` |
| `apitest.SeedTokenIssuer`, `SeedPlatformIssuerTenant`, `SeedSubjectMapping`, `SeedPlatformLimit` | 3/3, 15/7, 5/4, — | `SeedIssuerOfTenant` (7/4), `SeedTenantMapping` (5/4) |

## 5. Repository layout

```
internal/kernel/store/migrations/sql/0045_removal_of_v04_identity.sql        new, kernel
internal/kernel/store/migrations/upgrade_0045_db_test.go                     new
internal/modules/llmgateway/migrations/sql/0046_removal_of_platform_limit_rules.sql   new, llm-gateway
internal/modules/llmgateway/migrations/upgrade_0046_db_test.go               new
internal/config/removed.go                                                   new: the removed keys and what to use
test/probe/sql/0045_probe.sql  ->  0047_probe.sql                            renamed: the probe is always last
test/upgrade/realpair_test.go                                                new (§6.8)
docs/adr/0108-the-removal-of-what-v0-5-deprecated.md                         new
docs/releases/v1.0.0-draft.md                                                new: the breaking changes
```

Both `migrations.sum` are regenerated with `make migrations-sum`.

## 6. Architecture

### 6.0 The shape, and why two migrations

A migration is one transaction and one owner's file (T-R140). The kernel's tables and the gateway's tables go
in two files, so two transactions. If the second could refuse after the first had committed, the database would
stop at version 45, where neither v0.7 (it needs 44) nor v1.0.0 (it needs 46) runs. So:

- **`0045` (kernel) holds the whole check.** Everything that can make the removal lose something is checked
  there, before its first change. It either applies whole or changes nothing.
- **`0046` (llm-gateway) refuses nothing.** The only thing it depends on is a conversion that only ever adds
  (`governance_convert()`), which it runs itself when v0.7 never did. After `0045` every tenant has an
  organization, so that conversion drops no ceiling and no grant.
- A failure of `0046` for a reason outside the data (lock timeout, lost connection) leaves version 45; running
  `pandokos migrate` again applies it. The guide says so (§8).

The rule used for both: **a conversion of v0.7 that only adds is run once more by the migration; a state that
needs a person's decision is refused.**

### 6.1 The check (question 3)

**Where.** The first statements of `0045`, in the migration's own transaction, as `pandokos_owner` in platform
scope. A refusal is a `RAISE EXCEPTION`: the transaction rolls back, the ledger is not touched, the schema stays
at 44. There is no separate command and no flag: what a separate check would read can change before the
migration runs.

**Race.** The first statement takes `SHARE ROW EXCLUSIVE` on the fourteen tables the checks read. A writer of
v0.7 that is still running waits; the migration waits at most `lock_timeout` (10 s, set by the migrator) and
then fails with nothing changed. Tried (§15).

**From which state.** v1.0.0 upgrades from v0.7 with `pandokos upgrade complete` recorded: a row of
`upgrade_completed` with `schema_version >= 44`. Without it the check refuses with one item. An installation
with no tenant and no organization is exempt from that one item (a new database: `migrate` applies 0001 to 0046
in order and records the completion itself afterwards, `cmd/pandokos/migrate.go:114-124`).

v0.7 `upgrade complete` does **not** refuse what it cannot convert: it prints the list and exits 0
(`cmd/pandokos/upgrade.go:123-146`). So the check of `0045` is the first place where what is left stops an
upgrade.

**What it does, in order.**

1. `platform_keys_adopt()`: a key without an account gets one with its role (what every admin start of v0.5 to
   v0.7 does).
2. If the completion is recorded (or the installation is empty): `identity_convert()`, the pass of v0.7, once
   more. It converts what a stopped worker had not reached yet.
3. Collect the items. Each is one line:

| Item | Found by | Line in the refusal | What the operator does, on v0.7 |
|---|---|---|---|
| the upgrade to v0.7 is not complete | no `upgrade_completed >= 44` and the installation is not empty | `the upgrade to v0.7 is not complete: "pandokos upgrade complete" of v0.7 is not recorded (schema version 44)` | follow the upgrade guide of v0.7 to its last step |
| a tenant without an organization | `tenant.state <> 'deleted'` and no `organization_tenant` | `tenant NAME (ID) has no organization` | start an admin of v0.7 (adoption), then `pandokos upgrade complete` (rewraps the data key) |
| a platform issuer that lists tenants | `identity_legacy()`, kind `platform_issuer`, any reason | `platform issuer NAME (ID) lists N tenants: REASON` | `pending`: `pandokos upgrade complete`. `several_organizations`: register the provider in each organization with an audience of its own, map the identities there, remove the tenants from the platform issuer. `has_platform_mappings`: the same, the issuer stays the platform's. `tenant_closing`: wait for the deletion to end, or remove the tenant from the list |
| an identity mapped in several tenants | kind `identity`, `several_tenants` or `mirror_conflict` | `subject S of issuer NAME (ID): REASON` | keep the mapping in one tenant; give the others an identity of their own |
| an issuer of a tenant not converted | kind `tenant_issuer`, reason other than `tenant_closing` | `tenant issuer NAME (ID) is not converted: REASON` | `mirror_conflict`: rename or remove the issuer of the organization that holds its name or pair, then `upgrade complete` |
| a user of the platform who is a member of a tenant | `membership_directory` of a user with no `tenant_id` and no `organization_user`, in a tenant that is not closing | `platform user WHO (ID, sign-in KIND) is a member of a tenant` | local: remove the membership, or free the username in the organization and run `upgrade complete` (the split). Federated: remove the `tenant:` rules from `auth.oidc.group_mappings` **first** (a sign-in recreates the membership), then let the organization register the provider (the user is adopted) or remove the membership |
| **the last guard**: any row of the three old tables of a tenant that is not closing | a loop over the tenants, in each tenant's scope (the owner sees these tables one tenant at a time) | `tenant NAME (ID) still has N rows of v0.4 issuers and mappings` | covered by the rows above. It does not depend on the reasons `identity_legacy` knows: it is what makes "nothing live is dropped" a property of the migration and not of a list |
| a mirror that is still a mirror | `organization_issuer.legacy_source` set, tenant not closing | `N issuers of organizations still mirror an issuer of v0.4` | covered by the rows above; a count, in case none of them explains it |

   At most 20 tenants, 40 identity items and 20 users are listed per kind; the message gives the number of lines.
   The operator can see the same things **before stopping v0.7**: `pandokos upgrade status` of v0.7 must print
   `completed upgrade: schema version 44` and zero on the lines "tenants without an organization", "mirrored
   issuers", "legacy platform issuers", "identities in several tenants", "federated members", "users to split".
4. If there is an item:

```
ERROR: this installation is not ready for v1.0.0: N item(s) of v0.4 are left
  SQLSTATE 55000 (object_not_in_prerequisite_state), CONSTRAINT removal_preflight
  DETAIL: one line per item
  HINT: Nothing was changed. Start v0.7 again, resolve each item (docs/operations/upgrade.md, "Before v1.0.0"),
        run "pandokos upgrade complete", then migrate.
```

**What is dropped with rows in it, and why it is not a loss.** After the check, an old table can hold rows of
one kind only: issuers, mappings and listed tenants of a tenant whose deletion has begun. `deleting` cannot be
undone (`docs/operations/tenant-deletion.md:49`), a closed tenant's tokens are refused, and the erasure would
delete the same rows. Their mirrors (`identity_mapping.legacy`, `organization_issuer.legacy_source`) are deleted
by the migration, so that no mirror becomes a real issuer of the organization by losing its mark.
`platform_limit_rule` is a stale copy once converted. Nothing else is in them.

**How `migrate` prints it.** Today it prints `error: %v`, and the text of a PostgreSQL error has no detail.
`cmd/pandokos/migrate.go` prints, for an error that carries them, each line of the detail indented by two
spaces and then `hint: …`. Exit code 1, as any failed migration. Nothing of this is specific to `0045`.

### 6.2 Migration `0045_removal_of_v04_identity.sql` (kernel)

Tried as written on four databases (§15). Statements are given in full where they are new; "the body of schema
44 without …" means the function is re-created from `pg_get_functiondef` with exactly those lines removed.

```sql
-- pandokos:compatible-from 45

-- 1. Nothing changes under the checks.
LOCK TABLE pandokos.tenant, pandokos.organization_tenant, pandokos.trusted_issuer, pandokos.subject_mapping,
           pandokos.platform_issuer, pandokos.platform_issuer_tenant, pandokos.organization_issuer,
           pandokos.identity_mapping, pandokos.membership, pandokos.app_user, pandokos.organization_user,
           pandokos.platform_key, pandokos.platform_key_account, pandokos.upgrade_completed
    IN SHARE ROW EXCLUSIVE MODE;

-- 2. The conversions that only add, once more; then the checks. A refusal rolls both back.
SELECT pg_catalog.set_config('app.scope', 'platform', true);
SELECT pg_catalog.set_config('pandokos.erasure', 'on', true);
SELECT pandokos.platform_keys_adopt();

DO $$
DECLARE
    v_empty boolean := NOT EXISTS (SELECT 1 FROM pandokos.tenant) AND NOT EXISTS (SELECT 1 FROM pandokos.organization);
    v_items text[] := ARRAY[]::text[];
    v_n     bigint;
    v_left  integer := 0;
    r       record;
BEGIN
    IF NOT v_empty AND NOT EXISTS (SELECT 1 FROM pandokos.upgrade_completed c WHERE c.schema_version >= 44) THEN
        v_items := v_items || 'the upgrade to v0.7 is not complete: "pandokos upgrade complete" of v0.7 is not recorded (schema version 44)'::text;
    ELSE
        PERFORM pandokos.identity_convert();
    END IF;
    FOR r IN SELECT t.id, t.name FROM pandokos.tenant t
              WHERE t.state <> 'deleted'
                AND NOT EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = t.id)
              ORDER BY t.name LIMIT 20 LOOP
        v_items := v_items || pg_catalog.format('tenant %s (%s) has no organization', r.name, r.id);
    END LOOP;
    FOR r IN SELECT l.kind, l.issuer_id, l.issuer_name, l.subject, l.tenants, l.reason FROM pandokos.identity_legacy() l
              WHERE l.kind IN ('platform_issuer', 'identity') OR (l.kind = 'tenant_issuer' AND l.reason <> 'tenant_closing')
              LIMIT 40 LOOP
        v_items := v_items || CASE r.kind
            WHEN 'platform_issuer' THEN pg_catalog.format('platform issuer %s (%s) lists %s tenants: %s', r.issuer_name, r.issuer_id, r.tenants, r.reason)
            WHEN 'tenant_issuer' THEN pg_catalog.format('tenant issuer %s (%s) is not converted: %s', r.issuer_name, r.issuer_id, r.reason)
            ELSE pg_catalog.format('subject %s of issuer %s (%s): %s', r.subject, r.issuer_name, r.issuer_id, r.reason) END;
    END LOOP;
    FOR r IN SELECT DISTINCT au.id, au.sign_in, COALESCE(a.username, au.email, '') AS who
               FROM pandokos.membership_directory d
               JOIN pandokos.app_user au ON au.id = d.user_id
               LEFT JOIN pandokos.local_account a ON a.user_id = au.id
              WHERE au.tenant_id IS NULL
                AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou WHERE ou.user_id = au.id)
                AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = d.tenant_id)
              ORDER BY 3, 1 LIMIT 20 LOOP
        v_items := v_items || pg_catalog.format('platform user %s (%s, sign-in %s) is a member of a tenant', r.who, r.id, r.sign_in);
    END LOOP;
    SELECT pg_catalog.count(*) INTO v_n FROM pandokos.organization_issuer i
     WHERE i.legacy_source IS NOT NULL
       AND NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = i.legacy_tenant_id);
    IF v_n > 0 THEN
        v_items := v_items || pg_catalog.format('%s issuers of organizations still mirror an issuer of v0.4', v_n);
    END IF;
    -- The last guard, whatever the reasons above: no row of v0.4 of a tenant that is not being deleted.
    FOR r IN SELECT t.id, t.name FROM pandokos.tenant t
              WHERE NOT EXISTS (SELECT 1 FROM pandokos.tenant_closed x WHERE x.tenant_id = t.id) ORDER BY t.name LOOP
        PERFORM pg_catalog.set_config('app.tenant_id', r.id::text, true);
        v_n := (SELECT pg_catalog.count(*) FROM pandokos.trusted_issuer) + (SELECT pg_catalog.count(*) FROM pandokos.subject_mapping)
             + (SELECT pg_catalog.count(*) FROM pandokos.platform_issuer_tenant pt WHERE pt.tenant_id = r.id);
        IF v_n > 0 THEN
            v_left := v_left + 1;
            IF v_left <= 20 THEN
                v_items := v_items || pg_catalog.format('tenant %s (%s) still has %s rows of v0.4 issuers and mappings', r.name, r.id, v_n);
            END IF;
        END IF;
    END LOOP;
    PERFORM pg_catalog.set_config('app.tenant_id', '', true);
    IF pg_catalog.cardinality(v_items) > 0 THEN
        RAISE EXCEPTION 'this installation is not ready for v1.0.0: % item(s) of v0.4 are left', pg_catalog.cardinality(v_items)
            USING ERRCODE = 'object_not_in_prerequisite_state', CONSTRAINT = 'removal_preflight',
                  DETAIL = pg_catalog.array_to_string(v_items, E'\n'),
                  HINT = 'Nothing was changed. Start v0.7 again, resolve each item (docs/operations/upgrade.md, "Before v1.0.0"), run "pandokos upgrade complete", then migrate.';
    END IF;
END
$$;

-- 3. The mirrors of what is left: rows of tenants whose deletion has begun.
DELETE FROM pandokos.identity_mapping m WHERE m.legacy;
DELETE FROM pandokos.organization_issuer i WHERE i.legacy_source IS NOT NULL;
DELETE FROM pandokos.issuer_directory d WHERE d.scope = 'tenant';
SELECT pg_catalog.set_config('pandokos.erasure', '', true);
SELECT pg_catalog.set_config('app.scope', '', true);

-- 4. Functions of v0.4 and of the conversion.
DROP FUNCTION pandokos.identity_convert();
DROP FUNCTION pandokos.identity_legacy();
DROP FUNCTION pandokos.identity_split_pending();
DROP FUNCTION pandokos.platform_issuer_convert(uuid);
DROP FUNCTION pandokos.platform_issuer_move(uuid);
DROP FUNCTION pandokos.platform_issuer_mapping_count(uuid, uuid[]);
DROP FUNCTION pandokos.platform_issuer_tenant_lookup(uuid, text);
DROP FUNCTION pandokos.delete_platform_issuer_limit_rules(uuid, uuid[], text, text, text, text);
DROP FUNCTION pandokos.issuer_lookup(text, text[]);
DROP FUNCTION pandokos.platform_keys_adopt();
DROP FUNCTION pandokos.organization_adopt_tenants();
DROP TRIGGER platform_key_account_sync ON pandokos.platform_key_account;
DROP TRIGGER platform_service_account_sync ON pandokos.platform_service_account;
DROP FUNCTION pandokos.platform_key_account_sync();
-- Added in review: left without a caller by this sprint. 0046 drops organization_time_zones for the same reason,
-- after the last run of the conversion that calls it. The schema then has 200 functions, not 205.
DROP FUNCTION pandokos.platform_key_role(text[]);
DROP FUNCTION pandokos.platform_user_lookup(uuid, text);

-- 5. Tables and columns. One DROP TABLE per statement (test/ownership reads them so).
DROP TABLE pandokos.subject_mapping;
DROP TABLE pandokos.platform_issuer_tenant;
DROP TABLE pandokos.trusted_issuer;

ALTER TABLE pandokos.platform_issuer DROP COLUMN tenant_claim;
DROP POLICY platform_key_identity_select ON pandokos.platform_key;
DROP POLICY platform_key_identity_update ON pandokos.platform_key;
ALTER TABLE pandokos.platform_key DROP COLUMN role;

DROP POLICY platform_issuer_identity ON pandokos.platform_issuer;
CREATE POLICY platform_issuer_owner_read ON pandokos.platform_issuer FOR SELECT TO pandokos_owner USING (true);

DROP POLICY organization_issuer_mirror ON pandokos.organization_issuer;
DROP POLICY organization_isolation ON pandokos.organization_issuer;
ALTER TABLE pandokos.organization_issuer DROP COLUMN legacy_source, DROP COLUMN legacy_tenant_id;
CREATE POLICY organization_isolation ON pandokos.organization_issuer FOR ALL TO pandokos_admin
    USING ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()))
    WITH CHECK ((SELECT pandokos.organization_scope()) AND organization_id = (SELECT pandokos.current_organization_id()));

DROP POLICY identity_mapping_mirror ON pandokos.identity_mapping;
DROP POLICY identity_mapping_tenant ON pandokos.identity_mapping;
ALTER TABLE pandokos.identity_mapping DROP CONSTRAINT identity_mapping_one_account;
ALTER TABLE pandokos.identity_mapping DROP COLUMN legacy;
ALTER TABLE pandokos.identity_mapping ADD CONSTRAINT identity_mapping_one_account CHECK (
    (tenant_id IS NOT NULL AND service_account_id IS NOT NULL AND organization_service_account_id IS NULL)
    OR (tenant_id IS NULL AND service_account_id IS NULL AND organization_service_account_id IS NOT NULL));
CREATE POLICY identity_mapping_tenant ON pandokos.identity_mapping FOR ALL TO pandokos_admin
    USING (tenant_id = (SELECT pandokos.current_tenant_id()))
    WITH CHECK (tenant_id = (SELECT pandokos.current_tenant_id()));

ALTER TABLE pandokos.issuer_directory DROP CONSTRAINT issuer_directory_scope_tenant, DROP CONSTRAINT issuer_directory_scope_valid;
ALTER TABLE pandokos.issuer_directory DROP COLUMN tenant_id;
ALTER TABLE pandokos.issuer_directory ADD CONSTRAINT issuer_directory_scope_valid CHECK (scope IN ('platform', 'organization'));

-- 6. The owner writes to the platform's log only what its functions still write.
DROP POLICY platform_audit_event_identity_insert ON pandokos.platform_audit_event;
CREATE POLICY platform_audit_event_identity_insert ON pandokos.platform_audit_event FOR INSERT TO pandokos_owner
    WITH CHECK (action = 'auth.failure');
-- Added in review: no function writes organization.adopt any more.
ALTER POLICY platform_audit_event_organization_insert ON pandokos.platform_audit_event
    WITH CHECK (action IN ('organization.delete_complete', 'organization_kek.retire', 'upgrade.complete'));
```

**Step 7, functions re-created** (each keeps its language, `SECURITY DEFINER` or not, `search_path`, owner and
grants; `CREATE OR REPLACE` unless said):

| Function | Change against the body of schema 44 |
|---|---|
| `issuer_directory_sync()` | the `INSERT` names `(issuer, audience, scope, issuer_id)` and no `tenant_id` |
| `organization_issuer_directory()` | the two conditions `… AND OLD.legacy_source IS NULL`, `… AND NEW.legacy_source IS NULL` go; the `INSERT` has no `tenant_id` |
| `issuer_resolve(text, text[])` | **`DROP` then `CREATE`** (the result loses the column `legacy`): `RETURNS TABLE (scope text, organization_id uuid, issuer_id uuid)`; the second branch selects `'platform', NULL::uuid, d.issuer_id`; then `REVOKE ALL … FROM PUBLIC; GRANT EXECUTE … TO pandokos_gateway, pandokos_admin` (the grants of schema 44) |
| `identity_mapping_guard()` | the `IF NOT NEW.legacy AND EXISTS (… legacy_source IS NOT NULL)` block goes (constraint `identity_mapping_issuer_mirrored`) |
| `membership_guard()` | the last check becomes the one below |
| `tenant_erasure_access()` | without the three statements on `subject_mapping`, `trusted_issuer`, `platform_issuer_tenant` and without `DELETE FROM pandokos.issuer_directory d WHERE d.tenant_id = t` |
| `tenant_residue()` | the array without `'subject_mapping'`, `'trusted_issuer'`, `'issuer_directory'`, `'platform_issuer_tenant'`, `'platform_limit_rule'` |

```sql
-- membership_guard(): replaces the check "a user of an organization is a member of its tenants only".
    IF home IS NULL AND NOT EXISTS (SELECT 1 FROM pandokos.organization_user ou
                                      JOIN pandokos.organization_tenant l ON l.organization_id = ou.organization_id
                                     WHERE ou.user_id = NEW.user_id AND l.tenant_id = NEW.tenant_id) THEN
        RAISE EXCEPTION 'a member of a tenant is a user of the tenant or of its organization'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'membership_user_of_the_organization';
    END IF;

-- 8. Every tenant has an organization: checked when the transaction that creates the tenant commits.
CREATE FUNCTION pandokos.tenant_has_organization() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_linked   boolean;
BEGIN
    v_linked := EXISTS (SELECT 1 FROM pandokos.organization_tenant l WHERE l.tenant_id = NEW.id);
    PERFORM pandokos.definer_settings_restore(v_settings);
    IF NOT v_linked THEN
        RAISE EXCEPTION 'a tenant belongs to an organization'
            USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'tenant_organization', TABLE = 'tenant', SCHEMA = 'pandokos';
    END IF;
    RETURN NULL;
END
$$;
REVOKE ALL ON FUNCTION pandokos.tenant_has_organization() FROM PUBLIC;
CREATE CONSTRAINT TRIGGER tenant_organization AFTER INSERT ON pandokos.tenant
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION pandokos.tenant_has_organization();
```

A check at insert is enough: `organization_tenant_guard` refuses every `DELETE` of a link ("a tenant never
leaves its organization") and every change of its two columns.

**Locks and size.** No statement rewrites a table: `DROP COLUMN` and `DROP TABLE` change the catalog only. The
one scan is the new `CHECK` on `identity_mapping`, a table of configuration (one row per mapped identity). No
statement touches the ledger, the audit tables or the outbox.

**Added in review: who can still give a user of the platform a membership.** `createMember` makes a new account that
the tenant manages; the memberships of an organization (the API, the CLI through it, the sign-in of an organization)
take users of that organization only; no declarative document holds a membership; `membership_guard` refuses the insert
for every role, and `user_id` of a membership and `tenant_id` of a user never change. `organization-move import` turns
the triggers off, so it checks the same rule itself before it commits and refuses the bundle. What stays outside are the
rows that a tenant under deletion held before `0045`: `guardMemberships` stays as a second line. The filter of the
import stays too: it drops the memberships of a user that nobody holds, before the check.

### 6.3 Migration `0046_removal_of_platform_limit_rules.sql` (llm-gateway)

```sql
-- pandokos:compatible-from 46

SELECT pg_catalog.set_config('app.scope', 'platform', true);
SELECT pandokos.governance_convert();   -- returns at once when the conversion is recorded; else converts
SELECT pg_catalog.set_config('app.scope', '', true);

DROP FUNCTION pandokos.governance_convert();
DROP FUNCTION pandokos.governance_wanted();
DROP TABLE pandokos.platform_limit_rule;
DROP TABLE pandokos.governance_state;

DROP FUNCTION pandokos.limit_rule_identity(uuid, uuid);
CREATE FUNCTION pandokos.limit_rule_identity(p_tenant_id uuid, p_id uuid) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    v_settings text[] := pandokos.definer_settings_off();
    v_prev     text   := COALESCE(pg_catalog.current_setting('app.tenant_id', true), '');
    v_found    boolean;
BEGIN
    PERFORM pg_catalog.set_config('app.tenant_id', p_tenant_id::text, true);
    PERFORM 1 FROM pandokos.identity_mapping m WHERE m.tenant_id = p_tenant_id AND m.id = p_id FOR KEY SHARE;
    v_found := FOUND;
    PERFORM pg_catalog.set_config('app.tenant_id', v_prev, true);
    PERFORM pandokos.definer_settings_restore(v_settings);
    RETURN v_found;
END
$$;
REVOKE ALL ON FUNCTION pandokos.limit_rule_identity(uuid, uuid) FROM PUBLIC;
```

- `limit_rule_identity_check()` is re-created: on `limit_rule` it raises the same foreign-key error when
  `NOT limit_rule_identity(NEW.tenant_id, NEW.subject_mapping_id)`; on `identity_mapping` it raises the same
  error when a rule names the row and `NOT limit_rule_identity(OLD.tenant_id, OLD.id)`. The branch for
  `subject_mapping` goes (the trigger on that table went with the table in `0045`). Messages, SQLSTATE and
  constraint name `limit_rule_subject_mapping_fkey` do not change, so the API answers as before.
- `tenant_erasure_configuration()`: the body of schema 44 without the statement on `platform_limit_rule`.
- `governance_convert()` on a database that was already converted returns before it touches a row: the stale
  copy in `platform_limit_rule` is never applied over newer ceilings (T-2104).
- The policies `platform_limit_rule_governance` and `governance_state_owner` go with their tables.
  `model_tenant_grant_governance` **stays**: `organization_grant_set`, `organization_tenant_grants` and
  `platform_grant_revoke` read and write that table as the owner.

**Between 45 and 46** `limit_rule_identity` names a table that is gone. No binary serves at 45. The `DELETE`
of mirrors in `0045` fires the gateway's trigger on `identity_mapping` while `subject_mapping` still exists
(the trigger is not deferred): tried with a rule that names a mirrored mapping of a closing tenant (§15).

**Ownership rules (question 4).** `tenant_erasure_access` names `limit_rule`, a table of the gateway, and is
re-created by a kernel file; `tenant_erasure_configuration` names tables of both owners and is re-created by a
gateway file. Both are in the closed list of eight shared functions of ADR 0088 decision 13, which says they
are "kept as they are". They cannot be: they would fail on a table that does not exist. **Decision 13 is
amended** (D-6): a shared function may be re-created by a later migration only with a body that names a
**subset** of the tables its body of 0001 to 0020 named. `test/repo/contract_test.go` gains the literal

```go
// sharedShrunk: the shared functions that a migration above 0020 re-creates without the tables that went.
var sharedShrunk = map[string]string{"tenant_erasure_access": "0045", "tenant_erasure_configuration": "0046"}
```

T-R140 skips, in file 0045, the references inside the body of `tenant_erasure_access`; T-R144 accepts the two
functions in those two files and asserts the subset. `delete_platform_issuer_limit_rules` is dropped: the list
of shared functions that exist becomes seven, and the test says which one went and where.
`docs/architecture/ownership.yaml` loses the five tables; `moduleMayRead` loses `subject_mapping`.

Other rules, checked against the text of the two files: L-24 (`LintRollingMigration`) returns nothing for a
file whose header is its own version (`test/isolation/lint.go:1054`); T-R114 accepts the header and asks for the
two `upgrade_00NN_db_test.go`; the probe file is renamed to `0047_probe.sql`; both `migrations.sum` change by
one line each, and no earlier line changes (no existing file is edited).

### 6.4 The administration API (question 5)

`api/openapi/admin.v1.yaml` has 318 operations today and **313** afterwards. `info.version` becomes `1.0.0`.
The path prefix stays `/v1`: the operations that go were marked deprecated since v0.5.

| Removed | Line today | An old client gets |
|---|---|---|
| operation `convertPlatformIssuer` | 1178 | `404 not_found` (no route) |
| operation `listLegacyIdentities` | 1202 | `404 not_found` |
| operation `listTenantPlatformIssuers` | 3860 | `404 not_found` |
| operations `listPlatformIssuerTenants`, `deletePlatformIssuerTenant` | 4871, 4892 | `404 not_found` |
| member `role` of `PlatformKey` and of the create body | 9888 | absent in answers; **`400 invalid_request`** naming the member when sent (bodies are decoded strictly, `adminapi/runtime.go:119`). The role of a key is the role of its service account |
| member `tenant_claim` of the platform issuer (answer, create, update) | 10076 | the same |
| member `legacy` of four schemas (issuers and mappings) | 10012, 10181, 10204, 10227 | absent in answers (it would always be `false`) |
| codes `issuer_legacy`, `issuer_not_convertible` | `admin/problem.go:62,69` | never answered; removed from the enumeration |
| `MemberCreate`: a user of the platform as member | `members.go:246-285` | `409 conflict`, "a member of a tenant is a user of the tenant or of its organization" (today refused only once the upgrade is complete, with another text) |

Kept: `409 upgrade_pending` and the operations of `pandokos upgrade` (the mechanism is general, D-7);
`TenantRef.organization_id` (line 9457) loses "Absent while the tenant has none" and becomes required.

CLI: the commands `platform-issuer convert`, `platform-issuer legacy`, `platform-issuer tenants`,
`platform-issuer remove-tenant` and `token-issuer platform` (`internal/cli/identity.go:291,305`,
`issuers.go:223,442,459`), the flag `--tenant-claim` (`issuers.go:81`) and the flag `--role` of the creation
of a platform key (`commands.go:655`, already "superseded by --service-account") go. A removed command or flag is an ordinary usage
error (exit 2) of the flag parser; the release page lists each with what to use.

`pandokos upgrade status` prints: schema version, completed upgrade, data keys in the installation form,
custom roles with the name of a built-in role. The eight lines about identity and governance go.
`pandokos upgrade complete` records the completion and converts nothing: nothing is left to convert.

Metrics M80 `pandokos.identity.legacy` and M81 `pandokos.authn.legacy_tokens` go from the catalogue and from
`docs/operations/telemetry.md`. M78 `pandokos.upgrade.pending` stays.

**Added during implementation** (the table above is unchanged):

| Also changes | Why |
|---|---|
| mode `existing` of `createMember` (`MemberAccountKind` keeps `new`; `account` stays required), member `user_id` of `MemberCreate`, the CLI flag `--user-id` of `member add` | it could only fail; 1.0 does not freeze it |
| member `tenant_count` of the platform issuer goes | it could only be 0; 1.0 does not freeze an empty member |
| member `limit_rules_deleted` leaves the audit detail of `platform_issuer.delete` | it could only be 0 |
| a tenant document whose limit names a mapping subject of an issuer of scope `platform` is refused by `Validate`: `limit subject SUBJECT: a tenant maps identities of an issuer of its organization` | the same rule as for a subject mapping (§6.6) |

### 6.5 Configuration: a removed key says what to use (question 4)

Today an unknown key of the file is `file: line N: unknown key K` (`load.go:169`) and an unknown variable is a
warning. A key that existed must not look like a typing mistake. New file `internal/config/removed.go`:

```go
// removedKeys are keys of earlier versions. A file or an environment that sets one is refused with this text.
var removedKeys = map[string]string{
    "tenancy.pinned_tenant": "removed in v1.0.0: set tenancy.pinned_organization to the organization of the tenant",
}
```

- The field stays in the struct that the YAML decoder fills (so the decoder does not answer "unknown key"),
  out of the key registry, the documentation table and `config show`. `validate` adds
  `Problem{Key: "tenancy.pinned_tenant", Message: removedKeys[...]}` when the file or
  `PANDOKOS_TENANCY_PINNED_TENANT` sets it, **also when it is empty** in the environment.
- `auth.oidc.group_mappings` with a target `tenant:…`: problem `auth.oidc.group_mappings`, message
  `mapping N: tenant: targets were removed in v1.0.0: an organization gives roles to its own people; a platform
  mapping is platform:<role>=<group>`. `parseGroupMappings` accepts `platform:<role>` only.
- `pandokos config check` and every command that loads the configuration exit as for any problem. The process
  does not start: starting unpinned a cell that was pinned would serve every organization of the database.
- Chart: `config.tenancy.pinned_tenant` leaves `values.schema.json`; `_config.tpl` gains a `fail` with the same
  text, beside the existing ones (`_config.tpl:67`), because the schema's own message names no replacement.
  `ci/silo.yaml` pins an organization. Compose files and `recover-lost-kek.sql` are unchanged.

### 6.6 Declarative documents (question 4)

The format stays `pandokos: v1`. A document that worked on v0.7 and holds something removed is refused by
`Validate`, before any call, with these texts (the types keep the members so that the decoder reaches
`Validate` instead of answering "field not found"):

| In the document | Error |
|---|---|
| `tenant_claim` on an issuer of `platform_issuers` | `platform issuer NAME: tenant_claim was removed in v1.0.0: a platform issuer authenticates service accounts of the platform; an organization registers the issuers of its tenants (token_issuers of a document of kind organization)` |
| `tenants` on an issuer of `platform_issuers` | the existing refusal (`declare.go:95-98`), with "removed in v1.0.0" |
| a subject mapping with issuer scope `platform` in a tenant document | `subject mapping SUBJECT: a tenant maps identities of an issuer of its organization` |

An export never writes them. `testdata/platform.golden.yaml` loses line 70. T-1135
(`TestPreviousDocumentsApply`) keeps applying the documents that v0.7 exports from a converted installation.

### 6.7 Backups, the move, the tenant export (question 4)

- **Backup and restore.** A backup of v0.7 restores to schema 44; `pandokos migrate` of v1.0.0 then runs the
  check on it like on a live database. Going back from v1.0.0 is restoring the backup taken before `migrate`
  (upgrade guide §6, unchanged). The restore drill gains nothing: no file format changes.
- **Organization move.** A bundle carries the schema version of its source, and the import refuses one from
  another version: `schema differs: upgrade both cells to the same version` (`move/import.go:384`). So a bundle
  of v0.7 is refused by a cell of v1.0.0 with that text, and the guide says: import it on v0.7, then upgrade.
  The inventory loses its rows for the five tables (`inventory.go:94-95,284-300`), and the import inserts each
  tenant and its link in one transaction (it does today; T-2110 holds it against the new trigger).
- **Tenant export.** The kind `platform_issuer` (file `platform_issuers.ndjson`, listed from
  `listTenantPlatformIssuers`) goes from the writer and from `tenant-export.v1.schema.json`. An export of
  v0.7 stays readable: the manifest names the files it holds. Recorded as a breaking change of the export in
  the release page (O-4).

### 6.8 The upgrade path test (question 7)

**The pin.** `test/upgrade/PREVIOUS` today: `version=v0.6.0`, commit `c25544b8…`, image by digest. It moves to
v0.7, because v1.0.0 upgrades from v0.7 only: with the pin at v0.6.0 the check of §6.1 refuses (correctly) and
T-1130 cannot pass.

```
version=v0.7.0-rc.1
commit=62ecc124af5a0ea6ff97124ab7c61ed9360480a6
image=ghcr.io/pandokos/pandokos@sha256:<digest>
```

The commit is the one the signed tag `v0.7.0-rc.1` points at (`git ls-remote --tags origin`, read on
2026-12-25). The digest is read with

```
docker buildx imagetools inspect ghcr.io/pandokos/pandokos:0.7.0-rc.1
```

**Read on 2026-12-25: the registry answers `not found` for `0.7.0-rc.1`, `0.7.0` and `0.7`; `0.6.0` and
`latest` answer with the digest of v0.6.0.** No image of v0.7 is published yet. The digest is never invented.
What to do is O-1.

The test of the pin's form (T-R102, `test/repo/operability_test.go:554-591`) changes in two ways: it computes
"the release before the one in development" by order of versions instead of `minor-1` (which gives `v1.-1` for
a draft of v1.0.0), and it accepts a `-rc.N` suffix on the pin **only while no page `docs/releases/v1.0.0.md`
exists**: v1.0.0 cannot be cut with a release candidate as its previous release.

**What exists against the pin, and what it becomes.**

| Test | Today | For a crossing that does not roll |
|---|---|---|
| T-1129 `TestPreviousBinary` | version, commit, schema of the pin | unchanged (schema 44, crosses 45 and 46) |
| T-1130 `TestUpgradeWithTraffic` | the guide's procedure under traffic; derives the crossing | unchanged in shape: it follows the procedure for a crossing that does not roll. Its world is built through the API of v0.7 on a new database, so it is converted; it runs `upgrade complete` on v0.7 before the stop |
| T-1131 `TestVersionsDoNotMix` | old instance turns not ready under a newer schema; refuses to start | unchanged: this is the case it was written for |
| T-1132, T-1133, T-1135, T-1195, T-1398, T-1929 | restore, canary, documents, replicas, ledger, vault | unchanged in shape; fixtures that seed old tables through SQL move to the API of v0.7 |
| T-1262 `TestOldBinaryOnNewSchema`, T-1263 `TestRollingUpgradeWithTraffic` | run on the synthetic pair (this tree and the next-schema build) and, **when `pairs()` finds one, on the real pair** | `pairs()` finds no real pair and only logs it (`compat_test.go:76-78`). The synthetic pair keeps both tests. **New T-2112** states the real pair's behaviour so that the absence is an assertion, not a log line |
| T-2090 `TestPersonalCanaryAcrossVersions` | calls `migrate --rolling-only` on the real pair and serves with both versions | would fail (exit 3). Its first half becomes: the previous release serves, is stopped, `migrate`, this release serves, with the same canary; the two-versions-together half runs on the synthetic pair, where it already ends |
| T-1134 `TestUpgradeFromPreviousImage` (`test/container`) | pulls the pin's image by digest | unchanged; needs the digest (O-1) |

**T-2112, `TestRealPairDoesNotRoll`** (`test/upgrade/realpair_test.go`): on a world of the previous binary,
this tree's `migrate --rolling-only` exits **3**, prints `migration refused` naming `0045`, and the ledger and
the catalog are unchanged; the list of migrations above the pin whose header is their own version equals the
literal `{45, 46}`; `pairs()` has no real pair **for that reason** (the pin has the mechanism, schema >= 18).
When a later release adds a rolling migration above a new pin, the literal becomes empty and the real pair is
back: the test fails until someone says so.

CI: the job `upgrade` (`.github/workflows/ci.yml:367-395`) is unchanged; `make previous-binary` builds the new
pin from `git archive`.

### 6.9 Tenant names per organization (question 6)

**Confirmed: not in v1.0.0.** Evidence:

1. Uniqueness is one partial index, `tenant_name_key ON tenant (name) WHERE state <> 'deleted'`. `tenant` has no
   organization column; the link is in `organization_tenant`. Per-organization uniqueness needs the
   organization on the row, or a trigger with a lock: a change of the model, not of an index.
2. A bare name still addresses a tenant: `pandokos … --tenant NAME` with a platform key lists all tenants and
   matches the name (`internal/cli/cli.go:290-306`); `pandokos apply --tenant demo`
   (`docs/operations/declarative.md:12`); the move refuses a bundle when "the name is taken"
   (`move/import.go:454-459`). Each would need a rule for two tenants with one name.
3. ADR 0089 (consequences), 0092 (O-4) and 0095 record the leak (a `409` reveals that a name exists in another
   organization) as a known residual and say the non-rolling migration "may" change it: an option, not a promise.
4. Relaxing later is compatible: every installation valid under the installation-wide rule is valid under the
   per-organization rule, and no client breaks by getting a `201` where it got a `409`. Tightening later would
   not be. So nothing is lost by waiting, and v1.0.0 promises less.

The residual stays in the security model, with "decided for v1.0.0: unchanged".

### 6.10 Isolation: what changes and what proves it (question 8)

Policies, before and after (catalog of schema 44 against the prototype):

| Table | Policy | Change |
|---|---|---|
| `platform_key` | `platform_key_identity_select`, `_update` (owner, all rows) | **dropped**. Only `platform_key_account_sync` and `platform_keys_adopt` used them; both go |
| `platform_issuer` | `platform_issuer_identity` (owner, `ALL`) | **replaced** by `platform_issuer_owner_read` (owner, `SELECT`): `record_organization_token_failure` reads the table to tell a platform issuer; nothing writes it as owner any more |
| `platform_audit_event` | `platform_audit_event_identity_insert` | **narrowed** from five actions to `auth.failure` |
| `platform_audit_event` | `platform_audit_event_organization_insert` | **narrowed**: without `organization.adopt` |
| `organization_issuer` | `organization_isolation`, `organization_issuer_mirror` | the first loses `AND legacy_source IS NULL` in `WITH CHECK`; the restrictive one goes. The rows they protected (mirrors) no longer exist |
| `identity_mapping` | `identity_mapping_tenant`, `identity_mapping_mirror` | the same for `legacy` |
| `subject_mapping`, `trusted_issuer`, `platform_issuer_tenant`, `platform_limit_rule`, `governance_state` | all (18 policies) | gone with the tables |
| `app_user`, `user_session`, `signin_throttle`, `platform_role_assignment` (0022) and `model_tenant_grant_governance` (0025) | owner policies | **stay**: live functions of organization users, sign-in and grants use them (§4.1, §6.3) |

No policy is widened. Every change removes a permission of the owner role or a predicate that no row can meet.
The proofs:

- **The lint on the migrated schema** (`test/isolation/lint.go`, L-01 to L-26) with the specification updated:
  five tables leave `Spec` and the privilege matrix (L-12); `tenant_has_organization` joins
  `Spec.SecurityDefiner` (L-14); the definer functions that go leave it; `rowGuardTables` (`lint.go:790`) loses
  two names; the fixtures of the five tables leave (L-16).
- **T-2106**: as `pandokos_owner` outside any function, `SELECT` on `platform_key` returns no row and `UPDATE`
  or `INSERT` on `platform_issuer` is refused; an insert of a platform audit event with action
  `identity.convert` is refused.
- **T-2105, the comparison** (below).

**Nobody loses access: the comparison on an upgraded database.** One world is built on the v0.7 binary through
its API (so it is what an installation holds), `upgrade complete` is run, a list of observations is taken,
the two migrations are applied, the observations are taken again with this tree's code:

| Caller | Observation that must be equal before and after |
|---|---|
| a token of an issuer of an organization, mapped to a service account of a tenant | principal (tenant, service account, roles); the call is served |
| the same token on a tenant of another organization | refused, same reason |
| a token of an issuer of the platform mapped to a platform service account | principal and roles |
| a platform key created on v0.4 style (`role`), adopted | authenticates; its permissions are those of `role` (now of its account) |
| an organization key; a virtual key | authenticate; same principal |
| a user of an organization, member of a tenant; a user managed by a tenant | sign in; same memberships and roles |
| a ceiling of the platform on an organization, a rule of a tenant that names an identity | `LoadOrganizationCeilings` and the rules of the tenant return the same rows; a call over the ceiling is refused |
| counts | rows of `identity_mapping`, `organization_issuer`, `limit_rule`, `membership`, `platform_organization_limit`, `model_tenant_grant` |

The same list is in T-2098 at the level of the database and in T-1130 at the level of the two binaries.

## 7. Security

- **A caller that stops authenticating.** The only callers whose path goes are tokens of a platform issuer that
  lists tenants and tokens of a tenant issuer that was never converted. Both are items of §6.1: the migration
  refuses while one exists. There is no state in which the table is dropped and the caller was working.
- **A caller that gains access.** A mirror row that lost its mark would become a real issuer of the
  organization. The migration deletes mirrors before dropping the columns, and the check has refused every
  mirror that is not of a closing tenant (T-2101).
- **A cell that loses its pin.** `tenancy.pinned_tenant` set is a start-up error, not a warning (§6.5).
- **The owner role** loses read and write on `platform_key` and write on `platform_issuer` (§6.10).
- **The check itself** runs as the owner in platform scope and writes nothing but what `identity_convert` and
  `platform_keys_adopt` write in v0.7, with their audit events. Its message names tenants, issuers, subjects
  and usernames: it is printed to the operator who runs `migrate` with the owner's credentials, and is not
  logged elsewhere.
- **Threat model.** TM entries about v0.4 issuers (TM-05 and the residual "until the non-rolling migration,
  every tenant has an organization is held by functions and adoption", `security-model.md:580-584`) are
  rewritten as facts of the schema.

## 8. Failure modes

| What happens | Result | What the operator does |
|---|---|---|
| an item of §6.1 is left | `migrate` exits 1, prints the items; schema 44, nothing changed | start v0.7 again, resolve, `upgrade complete`, `migrate` |
| an instance of v0.7 holds a lock for more than 10 s | `0045` fails with `lock timeout`; nothing changed | stop the instances (the procedure says so), run again |
| `0046` fails after `0045` committed | schema 45; no binary starts on it | run `migrate` again; it applies `0046` only |
| an instance of v0.7 is left running | it turns not ready ("schema ahead"), as for any migration that does not roll (T-1131) | stop it |
| `migrate --rolling-only` (the chart's default hook) | exits 3 and applies nothing | the chart's procedure for a minor that does not roll (`kubernetes.md`, section 9): `migration.rollingOnly=false` |
| the configuration still has a removed key | the new binary does not start; `config check` says what to use | change the key before the upgrade (the guide lists it first) |
| going back | restore the backup taken before `migrate` | upgrade guide §6 |

## 9. Upgrade

The procedure in `docs/operations/upgrade.md`, new section "Before v1.0.0" and the v1.0.0 steps:

1. On v0.7: `pandokos upgrade status` shows the completion at schema 44 and zero on the six lines of §6.1.
   Resolve what is not zero (the table of §6.1 is copied there). Remove `tenant:` group mappings and
   `tenancy.pinned_tenant` from the configuration (`pinned_organization` works on v0.7 already).
2. Back up. Stop every instance of v0.7.
3. `pandokos migrate` with the v1.0.0 binary. It either refuses with the list or reaches schema 46.
4. Start v1.0.0. `pandokos upgrade complete` (O-3).

The table "Deprecated in v0.5" becomes "Removed in v1.0.0" with the same rows and what replaced each. §5 of
the guide keeps the words that T-R114 looks for and gains the sentence that 0045 and 0046 are the first
migrations whose header is their own version.

## 10. Decisions

- **D-1. Two migrations, the kernel's first, the whole check in the first.** §6.0.
- **D-2. The check is SQL inside the migration's transaction**, under table locks. No separate command.
- **D-3. No flag to accept a loss.** Every item has a resolution on v0.7. An operator who wants to drop a v0.4
  issuer deletes it on v0.7, where the deletion is audited.
- **D-4. Conversions that only add are run once more by the migration** (`platform_keys_adopt`,
  `identity_convert`, `governance_convert`); states that need a decision are refused. A tenant without an
  organization is refused, not adopted: its data key must be rewrapped, which SQL cannot do.
- **D-5. The mirror marks go too**: `organization_issuer.legacy_source`, `legacy_tenant_id`,
  `identity_mapping.legacy`, the API member `legacy`, and `issuer_directory.tenant_id` with the scope `tenant`.
  They are not in the table of v0.5, but after the removal each is a constant, and a column can only be dropped
  by a migration that does not roll: v1.0.0 is the last cheap moment.
- **D-6. ADR 0088 decision 13 is amended**: a shared function may be re-created with a subset of its tables.
- **D-7. The gate stays as a mechanism** (`upgrade_completed`, `upgrade_complete()`, `upgrade_is_complete()`,
  `409 upgrade_pending`, M78, `pandokos upgrade status|complete`). The plan of record's "`upgrade_pending`" is
  read as the constraint of that name raised by `platform_issuer_convert` (`0022_identity.sql:779`), which goes
  with the function. The gates that go are the two about what this sprint removes: `IdentityComplete`
  (`requireUpgradeComplete`, 4 call sites) and the gateway's `requireConverted` (11 call sites), with
  `Lifecycle.Convert`.
- **D-8. `migrate` prints the detail and the hint of a database error**, for every migration. Exit code 1.
- **D-9. Tenant names stay unique in the installation.** §6.9.
- **D-10. `dbtest.SeedTenant` creates the tenant in an organization of its own, named after it**: what adoption
  made of a v0.4 tenant, so tests that modelled "a tenant" keep modelling the same thing. The tests of
  migrations below 45 use a new `SeedTenantBare`, which only they may call (T-R195).
- **D-11. A removed configuration key is a problem with its replacement**, in one table (§6.5).
- **D-12. `model_tenant_grant_governance` and the 0022 owner policies on user tables stay** (§6.10): the plan of
  record says "owner policies of 0022 and 0025 on v0.4 tables"; those that live functions use are not v0.4's.

## 11. Open points

- **O-1. The image of the previous release does not exist** (§6.8, read on 2026-12-25).
  *Recommendation:* the release of v0.7.0 is in progress on `main`. If `0.7.0` is published before this sprint
  is merged, pin `version=v0.7.0` with the commit of its tag and its digest, and T-R102 needs no `-rc` rule. If
  not: pin the release candidate's version and commit now (every test of `test/upgrade` builds from the commit
  and needs no image), and leave the merge blocked on the `image=` line. Do not weaken T-1134 and do not keep
  the digest of v0.6.0 under a v0.7 version. Sprint 10.3 moves the pin to the final v0.7.0 in any case.
- **O-2. The gates of v0.6 and v0.7 features are always open after §6.1.** *Recommendation:* leave them in
  this sprint (they are in the broker, pseudonymization and the vault, three modules this sprint does not
  otherwise touch); remove them in 10.1 with the review of dead code, where a test can prove each is dead.
- **O-3. Should `migrate` record the completion itself when nothing is left to convert?** *Recommendation:*
  no. `upgrade complete` stays the operator's explicit last step, as since v0.5; in v1.0.0 it converts nothing
  and M78 is 1 until it is run. One procedure for every release is worth more than one command saved.
- **O-4. The tenant export loses a kind inside format v1.** *Recommendation:* remove it and say so in the
  release page. Keeping an always-empty file to honour "formats grow by addition" would document an object that
  no longer exists.
- **O-5. `identity_convert()` inside the migration** splits local platform users into organization users, as
  v0.7 does at every worker pass. *Recommendation:* keep (D-4). The alternative, refusing and sending the
  operator back to v0.7 to wait for a worker pass, is the same result with a longer outage.

### Maintainer decisions on the open points (2026-12-25)

Taken by the orchestrator on the maintainer's mandate, to be reviewed (see [decisions.md](../../../../planning/epics/10-hardening/decisions.md)).

| # | Decision |
|---|---|
| O-1 | As recommended: v0.7.0 final if it is published before the merge; otherwise the version and commit of `v0.7.0-rc.1` with the digest of its image, read from the registry. No digest is invented. The merge into `epic/hardening` waits for a digest |
| O-2 | The gates stay in this sprint, and are **not** given to 10.1, which measures. They are proposed as a clean-up after 1.0: always open, they protect nothing and break nothing |
| O-3 | As recommended: `upgrade complete` stays the operator's explicit last step |
| O-4 | As recommended: the kind goes, and the release page says it |
| O-5 | As recommended: `identity_convert()` runs once more inside the migration |

## 12. Tests

Numbers continue from T-2097 and T-R192. "DB" tests use `dbtest`; `MigrateTo(44)` then seed, then apply.

| ID | Where | What it proves |
|---|---|---|
| T-2098 | `store/migrations/upgrade_0045_db_test.go` | a converted world (two organizations, issuers, identities, a rule, users, keys) migrates; the observations of §6.10 are equal before and after; the catalog has lost exactly the objects of §6.2 |
| T-2099 | same | each of the eight items alone: refusal with its line; all together: every line; `SQLSTATE 55000`, constraint `removal_preflight`; afterwards the ledger is at 44 and a digest of catalog and rows is unchanged, including what `platform_keys_adopt` and `identity_convert` wrote before the refusal |
| T-2100 | same | completion: not recorded and a tenant exists, refused; empty installation, passes; from nothing, `migrate` reaches 46 and records the completion |
| T-2101 | same | a closing tenant with a v0.4 issuer, mapping, mirror and a rule that names the mirror: migrates; the mirrors are gone; no row of `issuer_directory` has scope `tenant`; the tenant's erasure then ends with an empty residue |
| T-2102 | same | a transaction that holds a row of `membership`: the migration fails with a lock timeout and changes nothing; released, it passes |
| T-2103 | same | after: a tenant without a link is refused at commit (`23503`, constraint `tenant_organization`); with its link in the same transaction it is accepted; a platform user or a user of another organization as member is refused (`membership_user_of_the_organization`); `organization_tenant_create` still works |
| T-2104 | `llmgateway/migrations/upgrade_0046_db_test.go` | ceilings never converted are converted (value, currency, thresholds); ceilings converted and then changed are **not** overwritten by the stale copy; a rule naming an identity survives; deleting a named identity and inserting a rule that names none raise `limit_rule_subject_mapping_fkey` as before |
| T-2105 | `test/isolation` | the comparison of §6.10 through this tree's code on a database migrated from 44 |
| T-2106 | `test/isolation` | the owner outside a function: no row of `platform_key`, no write on `platform_issuer`, no audit action other than the allowed ones; the lint has no finding on the migrated schema |
| T-2107 | `internal/kernel/admin`, `adminapi` | the five operations answer `404`; `role` and `tenant_claim` in a body are `400` naming the member; no answer holds `legacy`, `role`, `tenant_claim`; the document has 313 operations and `info.version` 1.0.0; a platform user cannot be added as member (`409`) |
| T-2108 | `internal/config` | `tenancy.pinned_tenant` in the file, in the environment, empty in the environment: the problem with its text; a `tenant:` mapping: the problem with its position; `platform:` mappings still parse |
| T-2109 | `internal/kernel/declare` | the three documents of §6.6 are refused with their texts before any call; the golden export has no removed member |
| T-2110 | `internal/kernel/move`, `tenantexport` | export and import of an organization between two databases at 46 (tenant and link in one transaction); a bundle marked schema 44 is refused with "schema differs"; a tenant export has no `platform_issuers.ndjson` and validates against the schema |
| T-2111 | `cmd/pandokos` | `migrate` on a database with an item prints each line indented and the hint, exits 1; `upgrade status` prints the four lines of §6.4; `upgrade complete` at 46 records and converts nothing |
| T-2112 | `test/upgrade/realpair_test.go` | §6.8 |
| T-2113 | `test/chart`, `test/kind` | `config.tenancy.pinned_tenant` fails the render with the text; the silo example pins an organization |
| T-R193 | `test/repo/contract_test.go` | `sharedShrunk`: the two functions, in those files, name a subset of their tables of 0001 to 0020; the shared functions that exist are seven; no other migration above 0020 re-creates one |
| T-R194 | `test/repo` | no non-test Go file, query file, OpenAPI document, chart file or living document names `trusted_issuer`, `platform_issuer_tenant`, `platform_limit_rule`, `governance_state`, `pinned_tenant`, `tenant_claim`, `legacy_source`; allowed: migrations up to 0046 and their tests, `internal/config/removed.go`, the declare refusals, `docs/history`, `docs/adr`, release pages, the "Removed in v1.0.0" section |
| T-R195 | `test/repo` | `SeedTenantBare` is called only by tests of migrations below 45; the upgrade guide has "Before v1.0.0" with the eight items and "Removed in v1.0.0"; ADR 0108 exists and ADR 0088 has the history line |

### Changed tests of earlier sprints

T-R102 (the pin: order of versions, `-rc` rule), T-R114 (unchanged code; two new files satisfy it), T-R140 and
T-R144 (`sharedShrunk`), T-1130 and T-2090 (§6.8), the catalogue tests of telemetry (M80, M81), the role golden
files, `TestEveryStatement` of both query packages (queries removed). Tests of the removed behaviour are
deleted with it, and the pull request lists each deleted test with the sentence of this document that removes
its subject. **No test of something that still holds is deleted or weakened.**

## 13. Definition of done for this sprint

- `make check` and the full suite pass; `make test-upgrade` passes with the new pin; the chart tests pass.
- T-2098 to T-2113 and T-R193 to T-R195 exist and pass; none is skipped except T-1134 without an image
  variable, as today.
- A database built by the v0.7 binary with data upgrades with the v1.0.0 binary and passes §6.10.
- T-R194 finds nothing.
- ADR 0108 and the history lines are written; the upgrade guide, the configuration table and the release
  draft say what was removed and what to use.
- O-1 is closed with a real digest, or the pull request is open and says it waits for it.

## 14. Consequences for later sprints

- **10.1 (performance and review of the code).** Measures a code base without the v0.4 path; O-2 leaves it the
  three dead gates. `SeedTenant` now makes an organization per tenant: benchmarks that seed many tenants seed
  as many organizations.
- **10.5.** The threat model and the security model are written against the final schema: no "until the
  non-rolling migration" sentence is left.
- **10.2 (the independent assessment).** Assesses two issuer scopes and one membership rule. The check of §6.1
  and the three conversions it runs as the owner are in its scope.
- **10.3 (release).** Moves `PREVIOUS` to the final v0.7.0 (T-R102 refuses a release candidate once the page
  of v1.0.0 exists); turns `v1.0.0-draft.md` into the release page with the breaking changes of §6.4 to §6.7;
  tries the procedure of §9 on the reference installation.

## 15. Risks, and what was verified

### Verified while designing (2026-12-25)

On PostgreSQL of the test environment, databases of my own, schema built by the binary of this tree
(`pandokos migrate`: "schema is at version 44"), the two files applied as the migrator does (one transaction
each, `SET LOCAL ROLE pandokos_owner`, `lock_timeout` 10 s):

- A new v0.7 database: both apply. Catalog before and after: 109 and 104 tables, 253 and 231 policies, 218 and
  205 functions (as built: 200, net 18). No function body left names a dropped object (search of `prosrc`).
- A converted world (two organizations, three tenants, an issuer, an identity, a rule naming it, an
  organization user and a tenant user as members, a platform issuer, a platform ceiling never converted):
  both apply; `issuer_resolve`, the counts of mappings, rules and memberships are equal before and after; the
  ceiling appears in `platform_organization_limit` with its value.
- The same world plus a platform issuer listing tenants of two organizations with one subject in both, a
  tenant without organization, a federated and a local platform user as members: refused with one line each;
  the observations are byte-equal before and after; the adoption done before the refusal is rolled back. The
  local user is not an item: `identity_convert` splits it inside the transaction.
- Completion not recorded: refused with that one line.
- A closing tenant with issuer, mapping, mirrors and a rule naming the mirror: both apply; mirrors and the
  `tenant` scope of the directory are gone.
- A session holding row locks on `membership`: the migration gives up after 10.1 s, nothing changed.
- **The design was attacked once.** Data loss: a v0.4 row of a live tenant that no reason names; fixed by the
  last guard (R-1). A caller that stops authenticating: the same rows, the same guard. A lock on a big table:
  no statement rewrites or scans a table that grows with traffic (§6.2, "Locks and size"); the loops of the
  check are per tenant (not measured, below).
- After the migrations: the six refusals and acceptances of T-2103 and T-2104 behave as written.
- **A first version of the check failed** on `text[] || 'literal'` (PostgreSQL reads the literal as an array):
  the cast in §6.2 is needed. Found by running, not by reading.
- `dbtest.SeedTenant` changed as D-10 in a throwaway worktree, schema 44, 9 packages run: 4 pass unchanged
  (`kernel/admin`, `gwadmin`, `lifecycle`, `store/migrate`); 20 tests fail in the other 5 (`store`,
  `store/migrations`, `store/queries`, `authn`, `test/isolation`), of four kinds: tests of old migrations
  (no `organization` table yet: `SeedTenantBare`), tests of "a tenant without an organization" (go), tests
  that add the link themselves (use `SeedOrganizationTenant`), counts and names of organizations.
- The registry: §6.8.

### Not verified

- The Go changes: nothing was compiled against the new schema. The lint was not run on the migrated schema.
- `identity_convert` and `governance_convert` on a large installation: each loops over tenants; the cost
  inside the migration is that of one worker pass of v0.7, not measured.
- That the import of a move inserts a tenant and its link in one transaction was read, not run against the
  new trigger (T-2110).
- The erasure of a tenant after the migration was run only as far as calling the three functions without error.

### Risks

- **R-1. An item the check does not know.** The reasons come from `identity_legacy` and four queries. A state
  outside them would have been dropped silently. *Fixed in the design:* the last guard of §6.1 counts the rows
  themselves, tenant by tenant, and refuses any that is not of a closing tenant (tried: it fires on the world
  with a legacy platform issuer and is silent on the converted world and on the closing tenant). What it does
  not cover is `platform_limit_rule`: by the time `0046` runs, `0045` has guaranteed every live tenant an
  organization, which is the only condition under which `governance_convert` keeps a ceiling out.
- **R-2. The fixture move is larger than the sample says.** 9 packages of about 80 were tried.
  *Mitigation:* part C1 does only this, on schema 44, with the whole suite, before anything is removed.
- **R-3. The image (O-1)** blocks the merge, not the work.
- **R-4. A v0.7.0 that differs from rc.1 in a migration.** Then schema 44 is not v0.7's and the numbers 45 and
  46 move. *Mitigation:* T-1129 derives the pin's schema; part A checks `main` before anything else.
- **R-5. The two shared functions drift.** A copy of a long body minus lines is easy to get wrong.
  *Mitigation:* T-R193 compares table sets; T-2101 runs the erasure to an empty residue.

## 16. As built (2026-12-25)

Verified on commit `0602a65`, by an agent that wrote none of the parts.

### 16.1 What differs from the design, and why

**The schema.**

- `0045` drops five functions more than §6.2, which nothing calls any more: `cell_other_tenants` and
  `cell_organization_of` (a cell pins an organization), `platform_user_lookup` and `platform_key_role`.
  `organization_time_zones` goes in `0046`, a module migration, because `governance_convert` still runs there.
  So 200 functions remain, not 205. The cases of the cell tests that still hold count for a pinned organization.
- **§9 is wrong in one sentence.** `0045` and `0046` are not the first migrations whose header is their own
  version: `0018` and `0020` declare their own too. Among the migrations above the pinned release they are the
  only ones (T-2112).

**The API, the CLI and authentication**, decided in review ([decisions.md](../../../../planning/epics/10-hardening/decisions.md)):

- `tenant_count` of a platform issuer (always 0) leaves the API, and `limit_rules_deleted` (always 0) leaves the
  audit detail of `platform_issuer.delete`.
- `createMember` loses the mode that adds an existing account (`account: existing`, `user_id`, the CLI flags): it
  could only fail, since a user of the platform is a member of no tenant and an organization sets the memberships
  of its users.
- A platform key without a service account is refused with `unknown_key`. The first key of an installation gets
  an account of its own, and `platform_key.bootstrap` records it.
- A limit subject that names a mapping of a platform issuer in a tenant document is refused, like the mapping of
  §6.6.
- The import of an organization refuses a bundle with a tenant that is not linked to the organization, or with a
  membership of a user of another directory: no trigger runs during an import.
- The parameter `reason` of `FailureAuditable`, the queries left without a caller and the query that wrote a
  tenant alone are removed.

**Configuration and chart.** The chart schema lets `config.tenancy.pinned_tenant` through and `_config.tpl`
refuses it: the schema is checked before the templates, and its refusal could not say what to use. An empty value
is refused too.

**Tests.**

- T-R194 allows, beyond the list of §12: `test/dbtest/upgrade.go` (support of the tests of old migrations), the
  refusal in the chart's `_config.tpl`, the planning tree, and test files in general.
- T-2090 and T-1929 changed with the procedure that does not roll: the previous release serves alone and is
  stopped before `migrate`. Two assertions that v0.7 cannot produce went. The previous release creates its own
  schema in these tests.
- `dbtest.SeedTenantBare` is left to tests of migrations below 45. Older upgrade tests stop at schema 44.
- 36 test functions of the base are gone or renamed (`TestKeycloakPlatformIssuer` to the organization issuer,
  `TestCellOtherTenants` to `TestCellOutsideEveryState`); each tested something this sprint removes. What still
  holds in them moved: the 409 of a platform user added as member, the tier line of the pin, the table matrix of
  T-585.
- The check of an organization's pin asks the database, so T-1286 no longer proves that another tenant is refused
  before a connection is taken.

### 16.2 What the run by hand showed

Two binaries (v0.7.0 and this tree), two databases, the upgrade guide followed step by step.

- A v0.7 installation (an organization, two tenants, an issuer, a mapping, a key, a ceiling) migrated to schema
  46. The same key and the same token were served; the audit chains verified with the heads kept before.
- A platform issuer listing tenants of two organizations: `migrate` exited 1 with three items, and `migrate status`
  of v0.7 still said 44.
- The guide and the program differed in two places; the guide was corrected afterwards:
  - the message is printed as `error: migration 0045_removal_of_v04_identity: ERROR: this installation is not
    ready for v1.0.0: N item(s) of v0.4 are left (SQLSTATE 55000)`; the guide showed only the middle part;
  - a platform issuer that lists one tenant and has no platform mapping is not refused: `upgrade status` counts it
    as `1 legacy platform issuers`, and `migrate` converts it and succeeds (D-4). The guide said to resolve what
    is not 0 first, and did not say that `migrate` converts this one itself.

### 16.3 What was not run, and where it runs

Run here: build, vet (every build tag), lint, format, `tidy`, `generate-check`, `vuln`, `secrets`, the whole suite
with `-race` on PostgreSQL 16 (`limits` on its own), `test/sdk`, `make test-upgrade`, `test/chart` with Helm 4 and
Helm 3.

Not run: the cluster suite (`test-kind`, with the kind half of T-2113), the container tests (T-1134, the released
image of v0.7.0 through the upgrade), Compose, browser, identity providers, key service, Sentinel, restore drill,
recognizer, the Python and TypeScript SDK suites, fuzzing, `docker build`, and the suite on the other PostgreSQL
majors. They belong to the workflows in `.github/workflows`; none of them has run on this commit.

### 16.4 O-1

Closed. `test/upgrade/PREVIOUS` pins v0.7.0 (commit `62ecc12`) with the digest of its image, read from the
registry on 2026-12-25.

### 16.5 Expected values, final

| What | Value |
|---|---|
| Schema version | 46 (`0045` kernel, `0046` llm-gateway) |
| Probe | `test/probe/sql/0047_probe.sql` |
| Tables, policies, functions of the schema | 104, 231, 200 |
| Operations of the administration API; `info.version` | 313; 1.0.0 |
| Shared functions | 7 |
| Instruments | 108 (M80 and M81 gone) |
| Removed configuration keys | 1 (`tenancy.pinned_tenant`) |
| Tests | to T-2113 and T-R195 |
| ADR | 0108 |
| `test/upgrade/PREVIOUS` | v0.7.0 |

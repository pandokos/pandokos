# 0088. Kernel, modules and runtime shell; the import rule and the ownership map

- Status: accepted
- Date: 2026-12-10

Records decisions K-1 to K-10 and the maintainer's answers P-2, P-3, P-4 and P-7 of the accepted
[kernel and modules proposal](../../planning/proposals/kernel-and-modules-high-level-design.md); requirements KRN-01 to KRN-11 (KRN-01, KRN-02 and KRN-03 in sprints 14.1 and 14.2; KRN-03 to KRN-10 in sprint 14.3);
sprints 14.1, 14.2 and 14.3.

## Context

Pandokos is one product today: 53 Go packages in one flat directory under `internal/` and `cmd/`, 59 tables in one
schema. The security packages (tenancy, identity, authorization, keys, audit, events, egress) already do not import the
packages of the gateway, with one exception, the administration handlers. Two more verticals are coming (epics 15 and
16), and the proposal that describes them is accepted. Nothing enforces a boundary yet: a new import from a security
package into the gateway, or from one vertical into another, would pass every check.

## Decision

1. **Kernel, modules, runtime shell (K-1).** The *kernel* holds tenancy, identity and authentication, authorization,
   keys and encryption, the audit log, events, the egress guard and the lifecycle of a tenant's data. A *module* is one
   vertical: `llm-gateway` today, `credential-broker` and `pseudonymization` in epics 15 and 16. The *runtime shell* is
   the rest: starting the binary, configuration, listeners, metrics and logs, the CLI, the generators, and
   `cmd/pandokos`, the composition root.
2. **A modular monolith (K-2).** One binary, one database, every module compiled in. No microservices, and no plugin
   loaded at run time, before 1.0.
3. **Three areas and two spellings (K-3, P-4, P-7).** Since sprint 14.2 the kernel lives under `internal/kernel/...`, a
   module under `internal/modules/<package>/...`, and the shell stays elsewhere under `internal/` and in
   `cmd/pandokos`. A module has a name in kebab case, used wherever a person or a tool sees it, and a Go package, the
   name without its hyphens:

   | Name | Go package | Directory |
   |---|---|---|
   | `llm-gateway` | `llmgateway` | `internal/modules/llmgateway` |
   | `credential-broker` | `credentialbroker` | `internal/modules/credentialbroker` |
   | `pseudonymization` | `pseudonymization` | `internal/modules/pseudonymization` |

   Only `llm-gateway` is in the map today; the epics that create the others add them.

   A package kept its name; only its prefix changed. Older records name the flat paths:

   | Before 14.2 | Since 14.2 |
   |---|---|
   | `internal/<kernel package>` | `internal/kernel/<package>` |
   | `internal/certbundle` | `internal/kernel/internal/certbundle` |
   | `internal/<gateway package>` | `internal/modules/llmgateway/<package>` |
   | `internal/valkey/limitsadapter` | `internal/modules/llmgateway/limitsadapter` |
   | `internal/vault` (the opener, the validator) | `internal/modules/llmgateway/credentials` |
   | `internal/vault` (everything else) | `internal/kernel/vault` |
4. **The ownership map.** [`docs/architecture/ownership.yaml`](../architecture/ownership.yaml) gives every Go package
   under `internal/` and `cmd/`, and every table of the schema `pandokos`, exactly one owner: the kernel, a module or,
   for packages only, the shell. The shell owns no table. A table is a relation of kind table or partitioned table; a
   partition has the owner of its parent; views, functions, sequences and types are not listed, they move with their
   table. A package that holds code of two owners has one owner, the side that keeps its mechanism after the split,
   and a `mixed` entry that says what leaves and in which sprint; since sprint 14.3 no package is mixed.
   `internal/kernel/adminapi` is one OpenAPI document, each tag labelled with its owner (`x-pandokos-owner`), and
   `internal/kernel/store/migrations` holds the shared history (decision 13); neither is mixed. The map keeps exact
   paths: a test keeps the tree and the owners equal: a package is under `internal/kernel/` exactly when the kernel
   owns it, under `internal/modules/<package>/` exactly when that module does. `metadata_key_policy`
   is owned by `llm-gateway`, unlike section 5.5 of the proposal: it is the gateway's policy of accepted request
   metadata keys.
5. **The import rule (K-4).** The kernel never imports a module. A module never imports another module (it uses a
   port, K-6). A module imports a kernel package only if it is not marked internal, where "marked internal" is a Go
   `internal` directory below the kernel. The shell may import anything, but it is no bypass: the packages reached
   from a kernel or module package through a chain of shell packages are checked as if imported directly. Test files
   are outside the rule. The rule is checked on the owners of the map by a repository test, and by depguard rules on
   the moved tree (`internal/kernel/**`, `internal/modules/<package>/**`) that match the moved tree since sprint 14.2;
   the kernel rule has no exclusion. The map has two lists, `mixed` and the known
   exceptions to the import rule, and a test fails on an entry that no longer holds and holds the lists so that they can
   only shrink. **The lists are empty since sprint 14.3**; an entry in either needs an amendment of this record. The
   keys stay in the file so that a later entry shows as a change of it. **Marked internal.** A
   kernel package is marked when nothing outside the kernel needs it. The compiler lets only code under
   `internal/kernel/` import it, which excludes the composition root, the shell and the test helpers; so one
   package is marked, `internal/kernel/internal/certbundle`. No further package is marked (D-14): the composition
   root builds the key providers from the configuration and the test helpers build them and the migrator, and a Go
   `internal` directory shuts both out; a kernel constructor that hides them would be a refactoring of
   `cmd/pandokos` with no user. A repository test (T-R143) forbids the code of a module the names that would give
   it a key or the migrator, which protects what the directory would.
6. **No module identity in the process (K-7).** A module's name is a label (key domains, audit, permissions), never a
   credential. Workload identity comes with the first module run in a separate process, after 1.0.
7. **Keys in the kernel, credentials in the module (P-8; KRN-08, KRN-10).** `internal/kernel/vault` holds the
   key-encryption key providers and versions, the wrapped data keys, the envelope, the self-test, and the sealed-value
   library: `Sealer` seals a value under the data key of a tenant, `Unsealer` opens one and keeps the data keys in a
   bounded cache. It is the only package that imports `crypto/aes`, `crypto/cipher` and `crypto/hkdf` (ADR 0033; the
   linter rule moved with it). The provider credentials (the table `provider_credential`, the choice and the cache of
   the credential of a call, the validator against the provider) are `internal/modules/llmgateway/credentials`, which
   receives secrets and never a key. Formats, labels and associated data did not change; a fixture sealed by v0.4
   opens (sprint 14.2, T-1373, T-1374). The sealer and the unsealer are bound to a key domain (decision 10).

8. **The module contract (K-10; KRN-06).** `internal/kernel/module` declares what a module is: its name, the
   permissions, event types, tables, migrations, sections of the declarative documents, kinds of the tenant export,
   the parts of the move between cells and of the administration API, its eraser and its jobs, and one `Register`
   that receives the kernel's services. A module value is cheap and static, so the command line, the generators and
   the tests can read it without a database. The contract is internal and is not promised by 1.0 (P-2). The
   composition root still wires what needs the shell's configuration: the list of modules in
   `cmd/pandokos/modules.go`, the inference listener and the gateway's existing jobs (D-20); only a new job uses
   `Registrar.Job`. A function that changed owner kept its body. An eraser is called in the transaction of each step
   of a deletion once it has begun, and a deletion does not complete while one reports rows. *Amended by sprint 15.2:
   when the last step finds rows left, and is rolled back, the erasers also run alone, batch after batch, each in a
   transaction that commits, within the time a pass gives the tenant; then the step is asked for again. A module
   can so hold any number of rows of a tenant ([ADR 0099](0099-the-brokered-call.md)).*
9. **Table ownership, statements and migrations per owner (K-5; KRN-04, KRN-09).** Migrations 0001 to 0020 stay in
   `internal/kernel/store/migrations/sql/` as the shared history; the kernel's later ones go there. A module has
   `internal/modules/<package>/migrations/sql/` with a `migrations.sum` of its own files. There is **one ledger and
   one sequence** of versions: the number in a file name is the schema version, whichever directory holds the file,
   and the merged list has no gap and no repeated number. "The kernel's first, then each module's in the order of
   the composition root" is a rule on the numbers: among the migrations added since the previous release, the
   kernel's have the lowest, then each module's. A kernel file names no table of a module, and a module's file
   creates, alters or drops only tables the map gives to that module. Statements are generated per owner, in
   `internal/kernel/store/queries` and `internal/modules/llmgateway/queries`: the kernel names no table of a module,
   a module writes only its own tables, and it reads only its own and the kernel tables its rows point at (`tenant`,
   `virtual_key`, `subject_mapping`, `identity_mapping`; adding to this list is a decision). *Amended by sprint 13.2: the
   list gained `identity_mapping`, and a module's migration may put constraint triggers on kernel tables its rows point
   at; see the history.* A statement that only calls a function
   belongs to the owner of the package that calls it. The schema check (OPS-09) runs over the merged list.
10. **Key domains and mode A (K-8, K-9, P-3; KRN-07, KRN-08).** A key domain is a module and a purpose, with a label
    `pandokos/<module>/v1/<purpose>`; its encryption subkey is derived with the label and `/encryption`, its
    fingerprint subkey with `/fingerprint`, and the associated data of a value are the label, the tenant, the record
    and the data key version. A module asks the kernel to seal, open or fingerprint in its domain and never receives
    a key (mode A only); every domain derives from the tenant's one data key, so destroying it erases every domain.
    The two domains that exist since v0.2 keep their labels:

    | Domain | Encryption subkey | Fingerprint subkey | Label of the associated data |
    |---|---|---|---|
    | `llm-gateway/provider-credentials` | `pandokos/vault/v1/credential-encryption` | `pandokos/vault/v1/credential-fingerprint` | `pandokos/credential/v1` |
    | `kernel/webhook-secret` | `pandokos/vault/v1/credential-encryption` | none | `pandokos/webhook-secret/v1` |

    Said plainly: **the two domains of v0.4 share one encryption subkey and differ by their label alone**, which is
    the format of v0.2 to v0.4; changing it would re-encrypt every secret (KRN-10). A value of one domain does not
    open in the other, and that is tested. Every new domain has a subkey of its own. A new domain cannot take a
    module name that would make its label equal one of v0.4.
11. **Ports (K-6; KRN-05).** A port is an interface declared by the consumer, with a null implementation in the
    consumer, taken as an option; the provider builds an adapter and the composition root connects them. A module
    never imports another module. The rule is fixed before the first port so that epic 16 does not choose it.
12. **The order of declared lists (D-3).** The permission catalogue, the declarative documents, the tenant export
    and the bundle of a move are lists that installations see in a fixed order, mixed across owners in v0.4. Each
    item carries a number unique across owners, and the order is that of v0.4; fixtures written from the v0.4 code
    hold it. A new item takes a number of its own.
13. **The shared history (D-18).** Four groups of columns of the gateway on kernel tables (`tenant.time_zone*`,
    `tenant.active_currency*`, `virtual_key.credential_id`, `virtual_key.models`) and the eight functions of
    migrations 0001 to 0020 whose body names tables of both owners (`delete_platform_issuer_limit_rules`,
    `deleted_tenant_retention`, `platform_retention`, `tenant_erasure_access`, `tenant_erasure_configuration`,
    `tenant_erasure_secrets`, `tenant_outbox_retention`, `tenant_retention`) are kept as they are. They are two
    closed lists that no later migration may extend (T-R144), and they are neither exceptions to the import rule
    nor mixed packages. They are why "only the owner writes a table" is claimed for what is written from now on. The
    administration API reaches the gateway from the kernel's own operations through four hooks (`CheckVirtualKey`,
    `VirtualKeyDetail`, `SubjectRemoving`, `SubjectRemoved`) and one port (`Zones`); a fifth is a decision.

## Consequences

- A new package or table needs an owner in the same pull request; a package or table without one, or listed twice,
  fails the tests. The map is a second place to edit when adding a package, which is cheap and checked.
- A cross-owner import fails the build: through the repository test and, since the move, through the linter.
- No exception and no mixed package is left. What the shared history keeps is in decision 13.
- The contract (decision 8) has one user. It is expected to change in epics 15 and 16, when the second and the third
  module show what it lacks; it is internal and promised to nobody.
- The boundary is against mistakes, not against malicious code inside the binary (K-7).

## Alternatives considered

**Microservices or plugins now.** K-2: they add deployment, versioning and identity problems that nothing asks for
before 1.0.

**A Go map in test code instead of a file.** Hidden from the people who add packages.

**A Markdown table parsed by the test.** Fragile: the format is for readers, not for a parser.

**A "mixed" owner.** It breaks "exactly one owner" and says nothing about the target of the split.

**Depguard rules over today's flat paths.** The 28 kernel packages against the 14 module packages would be a second,
hand-kept copy of the map.

**Introducing the rule only after the move.** The code would be unprotected during the largest change of the epic.

**Path rules in the map instead of exact paths.** A second form to parse and test; the mixed entries and the
exceptions need exact paths anyway.

**A validator interface declared in `admin`**, to avoid the fourth exception: code written for one sprint, deleted by
the split of `admin`.

**The whole opener in the kernel**, or **in the module with the data keys**: the first puts the gateway's choice of
credential in the kernel, the second puts keys in a module.

**A ledger per owner.** It needs a migration of the ledger and a second dimension in the rule of rolling upgrades,
which counts schema versions (D-15).

**A zero domain for the gateway**, with labels derived by the general rule. It would re-encrypt every credential.

**One label per operation instead of per tag** for the owner of the administration API: 179 lines instead of 26.

**An instance of the catalogue passed to every caller instead of `Declare`.** `authz` is consulted by package
functions in twenty packages; a catalogue built at `init` needs no set-up.

**Rewriting the erasure in Go**, to split the functions of the shared history. It needs a migration and puts the
grace period of a deletion at risk.

**Marking the key providers internal.** See decision 5 (D-14).

**A separate PostgreSQL schema and role per module.** Section 5.5 of the proposal: kept for a module run in a
separate process.

## Evidence of the second module (KRN-06)

*2026-12-23, amended by [ADR 0101](0101-records-export-and-oversight-of-connections.md).* KRN-06 says that adding a
module changes no other module and not the kernel. The `credential-broker` module is the second one, so what epic 15
changed in the kernel is the evidence. It is read from the non-test files under `internal/kernel` changed since v0.5.0
(`git diff v0.5.0 -- internal/kernel`); besides the generated files (the API's, the queries', the tenant export's
schema and `migrations.sum`), this table explains each of them.

| What the kernel gained | Why the broker needed it | Sprint | Names the module? |
|---|---|---|---|
| The contract's tenth method, `Roles()`, with `authz.DeclareRoles`, `RolesOf`, `Role.Owner` (`module/module.go`, `module/check.go`, `authz/authz.go`, `authz/roles.go`) | A role of use is the module's data; `inference` moved to the gateway the same way | 15.1 | No |
| Kernel migration 0029 and `store.DB.UpgradeCompleted` (`store/identity.go`, with `ListTenantRoleNames` for the upgrade's check of custom role names) | A new built-in role name must be reserved by a migration that rolls; what the role allows waits for the completed upgrade | 15.1 | No (a role name in a list of reserved names) |
| `admin.Base.GuardGrant` exported (`admin/grant.go`) | The rule against escalation for an access list | 15.1 | No |
| The decoder of an optional object refuses unknown members (`adminapi/runtime.go`) | An update with an object member | 15.1 | No |
| A transport bounded by a list of networks in the egress guard (`egress/guard.go`) | Connections marked private | 15.2 | No |
| The deleter runs the erasers alone, in committed rounds, when the last step leaves rows (`lifecycle/deleter.go`) | A tenant with many records of calls could not be deleted (found in review of 15.2) | 15.2 | No |
| Kernel migration 0031: the list of event types of a destination becomes a check of form | A second module's event type would have needed a kernel migration | 15.3 | No |
| Kernel migration 0033, `organization_secret`, with its code in the vault, the rotation and the move (`vault/orgrecord.go`, `vault/orgsecret.go`, `vault/rewrap.go`, `move/conn.go`, `move/inventory.go`, `move/rewrap.go`, `queries/sql/organizations.sql`) | The first secret of an organization that a module owns | 15.3 | No (a purpose that is data) |
| **Nothing** | Two export kinds, a check of a bundle, a section of an organization's document, five permissions of three scopes, ten operations, one worker job | 15.4 | - |

- **What it shows.** The contract had been shaped with one module. Eight changes were needed, each a general mechanism
  that the next module uses as it is, and a repository test keeps the kernel from naming the broker or its tables. The
  three questions epic 14 left for decision 8 were answered "no" (sprint 15.2). A whole sprint of lifecycle and
  administration then needed no kernel change, which is what KRN-06 asks: the export, the move, the declarative
  documents and the administration routes walked the list of modules and found it.
- **What it does not show.** The shell is still edited for a module's data plane (`cmd/pandokos/serve_broker.go`,
  `internal/server/server.go`, `internal/config/broker.go`, `internal/telemetry/broker.go`), by the decision of 15.2
  not to move that wiring behind `Register`; tests of the kernel that enumerate the binary's modules were adjusted in
  every sprint; and issue 189 still lists where the kernel names data of `llm-gateway`, with one item added by 15.4:
  `move.Part.ExportWarnings` is declared and called by nobody.
- **The third test** is the next module of the plan (epic 16), with a port (`Pseudonymizer`) that this epic did not
  exercise.

## History

- 2026-12-10: proposed with sprint 14.1.
- 2026-12-11: amended by sprint 14.2: the move, the package marked internal, the split of vault (decision 7), the fourth known exception.
- 2026-12-11: amended by sprint 14.3: the module contract, key domains, migrations and statements per owner, ports; no exception and no mixed package left.
- 2026-12-14: sprint 13.1: `Kernel.Keys` is a keyring (`vault.Keyring`); new kernel packages (`organization`, `orgjob`) and tables, owned by the kernel ([ADR 0090](0090-a-key-encryption-key-per-organization.md), [ADR 0089](0089-organizations-the-third-scope-of-isolation-and-authorization.md)).
- 2026-12-14: amended by sprint 13.2 ([ADR 0091](0091-identity-by-level-service-accounts-organization-issuers-and-one-identity-one-account.md)): **the module reads `identity_mapping`, and its constraint triggers sit on kernel tables.** A limit rule of the gateway names an identity of the tenant: a mapping of v0.4 (`subject_mapping`) or, from 13.2, an identity of an organization issuer (`identity_mapping`), which takes the identifier of the mapping it converts. The gateway's first migration, `internal/modules/llmgateway/migrations/sql/0024_limit_identity.sql` (compatible from 20), replaces the foreign key `limit_rule_subject_mapping_fkey` by constraint triggers of the same name on `limit_rule` and on the two kernel tables it points at, `subject_mapping` and `identity_mapping`, as a foreign key puts its own triggers on the table it references. This is the one case of decision 9's "a module's file creates, alters or drops only tables the map gives to that module": the triggers belong to the module (the table of the rows that point), the helper functions name only kernel tables and the trigger function only `limit_rule`, so no function names tables of two owners, and `docs/architecture/ownership.yaml` is unchanged (`identity_mapping` stays the kernel's). `identity_mapping` joins `subject_mapping`, `tenant` and `virtual_key` in the list of kernel tables a module reads (`moduleMayRead` of `test/repo`). The kernel's functions (`identity_convert`, `identity_legacy`, `platform_issuer_move`) read no `limit_rule`: an organization issuer that tenant rules still name is refused by the administration API (`issuer_in_use`), not by the kernel reading the module's table. The probe module's migration is 0026.
- 2026-12-16: amended by sprint 13.3 ([ADR 0092](0092-ceilings-by-level-and-the-counters-of-an-organization.md), [ADR 0094](0094-the-event-log-and-the-webhook-of-an-organization.md)): **the kernel's functions are the contract of a module's migrations.** Kernel migration `0023_organization_events` defines `organization_of_tenant`, `organization_tenant_links`, `organization_state`, `organization_time_zones`, `upgrade_is_complete`, `tenant_organization_id` and `organization_limit_event_append`, and the gateway's `0025_governance` calls them and names no table of the kernel (T-R144); the kernel also names the organization's event types, because the literal `io.pandokos.organization.…` in a module's function would read as the table `pandokos.organization`. The gateway's constraint-trigger migration of 13.2 is `0024_limit_identity.sql` (renumbered from `0023`, and the probe module's migration is `0026`).
- 2026-12-18: accepted by the maintainer after review, for release v0.5.0.
- 2026-12-22: amended by sprint 15.1, the second module ([ADR 0098](0098-connections-of-the-credential-broker.md)).
  - **The list of modules is one package of the runtime shell**, `internal/composition` (`Modules(Options)`, and
    `Declared()` with zero options); it replaces `cmd/pandokos/modules.go` as the place a module is added to, and it is
    the one non-test caller of a module's `New`.
  - **The kit gains `admin.Base.GuardGrant`** (the rule against escalation for a module), **the store gains
    `DB.UpgradeCompleted`**, and a module's configuration section is its name (`credential-broker.…`; a hyphen is an
    underscore in the variable).
  - **The contract gains `Roles()`**, its tenth method. A module declares its built-in roles in its `perm` package as
    its permissions, and `module.Check` verifies both directions ([ADR 0060](0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md)).
    The other nine methods, the kit's other parts, the generator, the migration merge, the deleter and the move took
    the second module as they were.
  - **Data of `llm-gateway` that the kernel still names**, known exceptions that no rule catches, to be decided one by
    one (issue 189): the list of its audit actions whose price detail is withheld; its problem codes and the text of
    `issuer_in_use`; the constraint `limit_rule_subject_mapping_fkey` and the audit member `limit_rules_deleted`;
    `credential_id` and `models` of a virtual key; the retention of its limit events in the janitor; the listener name
    `inference`; the description of `developer`; and the lists of the shared history that name its tables and roles,
    among them the reserved role names.
- 2026-12-22: sprint 15.2 answers, for decision 8, the three questions epic 14 left ([ADR 0099](0099-the-brokered-call.md)): the kernel offers no cache of opened values (it already caches the data key); the wiring of a data-plane entry and of jobs does not move behind `Register`, which runs before the gateway role's components exist, and the composition root wires the broker as it wires the gateway; two unsealers of one tenant do not share an unwrap.
- 2026-12-22: amended by sprint 15.3 ([ADR 0100](0100-credentials-that-renew-themselves.md)): **a module's migration may write the event log through a definer function of its own**, listed in the schema lint (L-22). `connection_grant_event` of the module's migration `0032` inserts into the kernel's `outbox_event` and calls the kernel's functions; it is the one exception to "a module's function names no table of the kernel" that the repository test allows.
- 2026-12-23: sprint 15.3 amends this record again ([ADR 0100](0100-credentials-that-renew-themselves.md)): the definer functions `connection_consent_record` and `connection_revocation_finish` of the module's migration `0034` insert into the kernel's `audit_event`, listed in the schema lint (L-22).
- 2026-12-23: amended by [ADR 0101](0101-records-export-and-oversight-of-connections.md) (sprint 15.4): the section "Evidence of the second module (KRN-06)".
- 2026-12-23: sprint 16.1 enters the third module, `pseudonymization`, in the ownership map and the composition, empty until sprint 16.2: a name, no permission, table, route, job or migration ([ADR 0102](0102-the-recognizer-a-second-container-its-contract-the-model-and-how-it-was-chosen.md)).
- 2026-12-23: sprint 16.2 gives the third module its six tables, permissions, built-in role, migration and lifecycle, and `module.Kernel` gains the meter and tracer of the process ([ADR 0103](0103-the-token-vault-scopes-tokens-per-word-the-register-and-erasure.md)).
- 2026-12-25: amended by sprint 10.4 ([ADR 0108](0108-the-removal-of-what-v0-5-deprecated.md)): **decision 13 is amended**: a shared function may be re-created with a subset of its tables. `delete_platform_issuer_limit_rules` is dropped, so the list holds seven functions; `tenant_erasure_access` and `tenant_erasure_configuration` are re-created without the removed tables. Migration `0046` (a migration of the module) drops the kernel function `organization_time_zones` because its only caller, `governance_convert`, ran there for the last time; this is an exception, not a rule.
- 2026-12-26: sprint 10.2 re-creates three shared functions of decision 13 in the kernel's migration `0050`, with the same tables: `platform_retention`, `tenant_retention` and `deleted_tenant_retention`. The seven functions stay the closed list. The migrations of the release keep the order of decision 9 among those that this sprint adds: the kernel's `0049` and `0050`, then each module's.

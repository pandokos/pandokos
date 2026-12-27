---
id: SPRINT-10.3
title: Documentation and 1.0
epic: EPIC-10
release: v1.0
status: done
design: frozen 2026-12-27
---

# Sprint 10.3 — Documentation and 1.0

- Epic: [10 — Hardening](../epic.md), sprint 10.3, the last of the five. Decisions of the epic: [decisions.md](../decisions.md).
- Implementation plan: [plan.md](plan.md). "§n" refers to this document.
- Base: `main` at `1d502ff`, with 10.4, 10.1, 10.5 and 10.2 merged. Schema 55, 313 operations, 112 instruments, 49
  administration error codes. Read on 2026-12-27.
- Risk class: **pattern**, but for the release workflow (§7), which is a trusted path: it signs what people run. It has a part
  and a reviewer of its own.
- Records: one new decision record, `0112`, for the stability promise; history lines in ADR 0075 and 0083. A drill record and a
  short threat model record.
- One pull request into `main`. The tags are the maintainer's.
- **No change of behaviour of the product**, unless a drill or an upgrade finds a defect. The help text of the CLI and the
  comments of the chart change; what they do does not.

## 1. Outcome

After this sprint:

1. The restore drill and the upgrade test have run on the tree that becomes v1.0.0, with connections, a vault and a key in the key
   service for each organization. A dated record says so.
2. An operator of v0.7 has **one checklist** for the upgrade, in the order in which the steps are taken.
3. The release workflow publishes the Helm chart as an OCI artifact, signed and with a provenance, and a second run of an older
   release moves nothing.
4. One page says what 1.0 keeps stable, for how long, and how something is removed. A test fails when a name that was promised is gone.
5. Every operation, key, metric, log line, command, chart value, event and error code has its reference, and tests hold it.
6. The README, the release page and SECURITY speak of 1.0, say who assessed the code and what was not assessed, before anything
   that praises it.
7. The maintainer has a release day written as a checklist. Epic 10 is closed.

## 2. Scope

### In scope

§5 to §13. From the earlier records: the publication of the chart (epic 8), the drill with a key for each organization
(epic 13), the drill and the upgrade on the candidate (epic 12), `performance.md` in the index (10.1), the promise on
`security.strict_secret_files` and on retention (10.5), the short record after the assessment, the README's words and F-69
(10.2).

### Not in scope

- An assessment by a person or a firm, and of identity and sessions. After 1.0.
- The proposals of 10.1 §18.4 and what 10.5 moved after 1.0.
- A documentation site with a search or versions. The index is the README and the site that `_config.yml` builds.
- Descriptions for the 134 operations that have only a summary: each has its reference and its schema (§10).
- A comparison of two OpenAPI documents, member by member (O-6).
- What belongs to the advisories. This text and the plan call it **the steps of the advisories**; they are kept outside the repository.

## 3. Requirements claimed

| ID | Meaning (quoted) | Here |
|---|---|---|
| OPS-10 | "Backup and restore, including keys, are documented, and a restore is tested" | Tested again on the candidate, with the keys of the organizations (§5) |
| OPS-13 | "Releases follow semantic versioning with upgrade notes, and upgrading from the previous minor version is supported" | In force for 1.0: the promise (§8), the checklist and the upgrade with the data of the modules (§6) |
| OPS-04 | "A supported Kubernetes deployment covers configuration, secrets, probes and rolling updates" | The chart comes from a registry, by digest (§7) |

R8 is accepted on the release page (§11), with the amendments of 10.2 as they stand in the requirements.

## 4. What exists

Verified on the code. It is reused, not designed again.

| What | State |
|---|---|
| `test/drill`, `make test-drill`, a CI job | 26 cases: logical and physical restore, a later major, the counter store, the key as a file and in OpenBao (kept, trimmed, lost), connections (static, machine, a person's consent), vaults, no personal value in a backup. **No case has a key for each organization**: `service.go` creates one key, the installation's |
| Drill record in force | `restore-drill-2026-12c.md`, made for v0.7.0 on schema 44. None on schema 55 |
| `test/upgrade`, a CI job | From the pinned v0.7.0 (`PREVIOUS` is already the final release): traffic, the refusal of `--rolling-only`, going back by a restore, the vault with a policy and a bound account, replicas, the ledger, documents of v0.7. **No connection, no consent and no key service** in the world that is upgraded |
| `upgrade.md` | Says that v1.0.0 does not roll, which migrations are the cause (`0045`, `0046`) and what each refusal means. The steps before the upgrade are in three places: "Before v1.0.0" (4 steps), "The upgrade to v1.0.0" (6), the release draft (6 and thirteen sections of changes) |
| `release.yml` | Runs on a tag `v*` only, in this repository only; checks that the tag is annotated, signed by a listed key and on `main` or `release/*`; two images, signed, with SBOM and provenance, verified by digest, then the release |
| `release_steps_test.go` | Runs the scripts of the workflow in a sandbox with a stub `gh`. The model for every test of §7 |
| The chart | `version: 0.8.0`, `appVersion: 0.7.0`, installed from a checkout. CI renders it with Helm 4 and 3 and installs it in kind on the oldest and the newest Kubernetes |
| Tests that hold documents | operations, configuration keys, metrics and log lines against their reference; the newest release page against README, Compose and SECURITY; drill and review records |

**What is stale.** `CONTRIBUTING.md` says "early design phase" and names two modules of three. `SECURITY.md` says "not yet at
1.0". `deployment.md` and `kubernetes.md` say "not ready for production yet". The epic and the roadmap speak of a branch
`epic/hardening`. `recognizer/app/server.py` reports `0.7.0`, and the image defaults of `deploy/compose/recognizer/`,
`deploy/compose/replicas/`, `replicas.md`, `deployment.md` and `Chart.yaml` name 0.7: **no test compares these with the
release**, so nothing would have failed.

## 5. The restore drill

One new test, `TestRestoreWithOrganizationKeys`, on the OpenBao of the drill with `vault.kek.transit.organization_keys.enabled`
and the two policies of `deploy/transit/pandokos-organization-keys*.hcl`. The world has two organizations, each with a tenant, a
provider credential, a signing secret and a connection. Before the backup, `pandokos.vault.organization_keys_pending` is 0.

| Case | What is lost | What must be true |
|---|---|---|
| O1 | Nothing: database and key service restored from their backups | Every credential opens; calls and brokered calls reach the double; nothing is entered again |
| O2 | The installation's key; the organizations' keys are kept | After `recover-lost-kek.sql`: the organizations' credentials open; the script prints the count of organization keys kept; what was sealed for the platform is entered again |
| O3 | The key service, with no snapshot | The script with `organization_keys_lost=yes`: credentials are gone, everything else serves; new ones work after they are entered |
| O4 | An organization created after the snapshot | Its key is missing in the restored service: its tenant's calls fail with the documented error, the other organization's work, and the guide's step for this case brings it back |

- The recovery of these cases is already in the [key guide](../../../../docs/operations/external-key.md) ("lost organization keys").
  The drill follows that text. Where the text does not work, the text or the script is corrected and the record says it.
- `backup-and-restore.md` gets one line for this kind of installation in the step that saves the key service, with the link. Its
  step IDs do not change (`TestDrillFollowsTheGuide`).
- **The record** is `restore-drill-YYYY-MM[letter].md` with the date of the run, all cases, the tree that was read (a commit), the
  schema and the measured times. It is made by part V, on the final tree, not by the part that writes the cases. No figure is
  copied from the record before.
- Not covered by an assertion today and added here: an export destination of protected text comes back after a restore, still
  sealed, and paused or active as the guide says.

## 6. The upgrade from v0.7

### 6.1 The world that is upgraded

`TestUpgradeWithConnectionsAndOrganizationKeys` (new file, tag `upgrade`). The v0.7.0 binary, with the double of the key service of
`internal/kernel/vault/transittest` and organization keys on, creates two organizations, each with: a provider credential; a
connection with a static credential, one with client credentials, one with a person's consent (against the double of an identity
provider and of an API that the drill already uses); an event destination with its signing secret. Then the procedure of the guide:
stop, `migrate`, start, `upgrade complete`. After it:

- each brokered call reaches the double with the credential of its own tenant, and the machine and the person's tokens are renewed;
- each organization key still opens under its own key of the service, and `organization_keys_pending` is 0;
- a credential of a provider is bound to the address that the catalogue had at the migration;
- a dump taken before `migrate` restored under v0.7.0 serves the same calls (going back);
- no value of a credential is in the output of any command (the canaries of the suite).

### 6.2 On Kubernetes

The guide tells an operator to scale to zero and run `helm upgrade` with `migration.rollingOnly=false`. No test runs that path.
**Should:** a case in `test/kind` that installs the chart with the image that `PREVIOUS` pins by digest, follows
[upgrading](../../../../docs/operations/kubernetes.md#9-upgrading) for a minor that does not roll, and checks readiness and
one call. If it does not fit the time of the job it runs in the nightly one, on one Kubernetes. If it is not built, the release page
says that the path was not run on a cluster.

### 6.3 One checklist

`upgrade.md` gets the section **"The upgrade to v1.0.0, step by step"**, which replaces "Before v1.0.0" and "The upgrade to
v1.0.0" as the place to start; their anchors stay, because the migration's hint names the title "Before v1.0.0". The table of
refusals, "What can go wrong" and "Removed in v1.0.0" stay behind it. Each line of the checklist is one action, for whom it is, and a
link to the detail. **Order:**

| Phase | Lines |
|---|---|
| **A. Decide, any day before** | Retention: 24 months from now on, or 0 to keep everything (the first line, because it deletes). Who reads the limits of the release page. The maintenance window: it does not roll |
| **B. Change on v0.7, still serving** | `upgrade status` says 44 and zeros, then `upgrade complete`. Group rules with `tenant:` and the pin of a tenant replaced. `listeners.admin.trusted_proxies` set behind a proxy. Endpoints of every provider read: their addresses become part of the credentials. Link-local and other refused addresses in what is configured. Move bundles of v0.7 imported |
| **C. Change what calls Pandokos** | Programs that name another model in a call. Protected calls: the markers and the JSON encoder. Scripts: removed operations, commands and flags, `--receipt-sha256`, redirects of the CLI, platform keys. Declarative documents: removed members, empty `roles` and `capabilities`. Dashboards: the two metrics that are gone |
| **D. Prepare 1.0, not applied** | `config check` with the **new** binary against the current configuration. The chart's values: the egress rules, `strict_secret_files` and the modes of the files. The pool sizes against `max_connections` |
| **E. The window** | Back up the database, the keys and the configuration, and keep the audit heads. Stop **every** instance. `migrate`. On a refusal: start v0.7 again, resolve, repeat. Start. `upgrade complete`. The checks of section 4 |
| **F. After** | How long going back is possible, and what it loses. What to watch the first day (metrics and log lines). New: what can now be turned on |

The final lines come from the release draft, section by section: part E makes a table in its hand-back with every bullet of
"Breaking changes" and "Upgrade notes" and the line of the checklist that answers it, or "nothing to do". **T-R268** holds that every
section of "Breaking changes" of the release page is linked from the checklist.

Section 1 of the guide ("Before 1.0 a minor version may break") is replaced by the rule of 1.x with a link to §8's page.

## 7. The release workflow

A trusted path: whoever controls it controls what people run. Its triggers do not change: tags `v*`, in this repository. A
branch or a fork cannot start it. No new secret, no new permission at the level of the workflow, no new action that is not pinned.

### 7.1 The chart

| Question | Answer |
|---|---|
| Where | `oci://ghcr.io/pandokos/charts/pandokos`. `helm push` adds the chart's name to the path, so `oci://ghcr.io/pandokos` would write into the repository of the image |
| Version | `version` and `appVersion` are the version of the release, from 1.0.0 on. The numbers 0.x of the chart end. A change of the chart alone is a patch release of Pandokos |
| In the tree | `Chart.yaml` says `1.0.0` twice. For a final release the job compares both with the tag and **refuses** when they differ. For a pre-release it packages with `--version` and `--app-version` of the tag, and compares the part before the `-` with the tree |
| The image it runs | The tag defaults to `appVersion`, as today. So the job starts **after** the images are verified: a chart never points at an image that is not |
| Tags | Its version and nothing else. Helm finds the newest version by itself and ignores pre-releases unless told `--devel` or a version |
| Signature | `cosign sign` keyless and a build provenance pushed to the registry, both on the digest, as the images. No SBOM: it is text of this repository, and what it runs has its own |
| README of the package | Its three relative links become absolute: in the package they lead nowhere |

**Jobs.** `chart` (needs `check-tag` and `verify`; `contents: read`, `packages: write`, `id-token: write`, `attestations: write`;
timeout): checkout without credentials, the pinned Helm 4 by `make chart-tools` (checksums), refusal of §7.2, package, lint of the package, login,
push, digest from the output of `helm push`, sign, attest. The digest must match `sha256:` and 64 hexadecimal digits, or the job fails.
`verify-chart` (needs `chart`; read permissions only): pull **by digest**, `cosign verify` and `gh attestation verify` with the identity of
this workflow and tag, `helm show chart` says the version of the tag twice, `helm template` names the image of the release and no other
version. `publish` also needs `verify-chart`, and its fixed text gets one more line with the chart's address and digest.

Tried on 2026-12-27 with the pinned Helm and a local registry: packaging twice gives the same bytes, pushing twice gives **two digests**
(Helm writes the time in the manifest) and the second push moves the version **without an error**; both Helm versions pull by digest. So a
published version is protected by §7.2 and not by the registry.

**First push.** A new package of the registry is private. The maintainer makes it public once, after the release candidate (§12).

### 7.2 A second run of an older release (F-69)

Today a second run builds again and moves `X.Y`, and only then `publish` fails because the release exists. The limit was put before the
maintainer and has no answer. **The correction is about twenty lines of shell that the chart needs anyway, so it is made** (D-4).

One script, `.github/scripts/release-tags.sh`, called by the three jobs that push, **in the job itself and just before the push**. Not in
`check-tag`: when one job is run again, the outputs of the earlier jobs are taken from the first run and are old by then.

1. The release list cannot be read: fail.
2. A release for this tag is published: fail, "already published". A run that failed half way has none, so it can be repeated.
3. Print the version. For a final version, print `X.Y` only if the tag is the highest of the published final releases of `X.Y` with itself
   added, and `latest` only if it is the highest of all.

`publish` calls it too, for `--latest`. A `concurrency` group of the workflow, without cancelling what runs, makes two releases
wait for each other: without it both could be "the highest". GitHub keeps one waiting run for a group and cancels the
one before it, so the guide keeps saying one tag at a time.

**What stays:** the workflow of a tag is the one in its commit, so this holds for tags from v1.0.0 on. A run for a tag before
that is not to be repeated; the guide says "do not run the workflow of a published release again". And `X.Y` still moves before `verify` has
read the image, as today (O-7).

### 7.3 How it is tested without a tag

| Where | What |
|---|---|
| `test/repo`, the default suite | The scripts of the workflow in the sandbox, with stubs of `gh`, `helm` and `cosign`: every row of T-R260 to T-R265 |
| `ci.yml`, job `chart` (read permission only, no secret, so also for a fork) | Packages the chart as a release candidate and as a final version, lints both, pushes to a **registry in a container on the runner**, pulls by digest, renders the pulled package with both Helm versions and compares it with the render of the directory |
| A release candidate | `v1.0.0-rc.1`: the whole path, with the real registry, signatures and provenance (§12). What only this shows: the permission to create the package, the login, and `gh attestation verify` on a chart |

`supplychain_test.go` is extended, not loosened: every `cosign` and `gh attestation` command names one of the **three** digests, each has its
command in the [container guide](../../../../docs/operations/container.md#verifying-a-release), and only the jobs listed there have a write permission.

### 7.4 Documents

`container.md`: "Verifying a release" gets the chart, by digest. `kubernetes.md`: install and upgrade from the registry **by digest or
exact version**, the checkout as the second way; "not published" goes. The security model: the row of the image tags (F-57) also covers
the chart, in its words; a new identifier only if the reviewer of part G finds that no row covers it.

## 8. What 1.0 keeps stable

One page, `docs/reference/stability.md`, with ADR 0112. The upgrade guide (section 1 and 7), CONTRIBUTING ("Before 1.0, minor versions may
break compatibility"), SECURITY (supported versions), the README and the chart's README link it and repeat nothing.

**The rule.** Within 1.x, what is listed as stable is not removed, renamed or given another meaning. It can grow. A removal waits for 2.0.

| Surface | Stable | Can change in a minor |
|---|---|---|
| Administration API `/v1` | Paths, operation IDs, members and their meaning, error codes and their status, permission names, built-in roles and what they may do today | New operations, optional members, members of an answer, codes, values of a list: a client ignores what it does not know. The text of a message |
| Model calls, brokered calls, pseudonymization | Paths, the headers of Pandokos, its error codes, how a caller is authenticated. What is forwarded is forwarded as it is | What a provider or an API changes. Which members of a request are refused because they get around a limit or the protection |
| Events | Type and schema of `.v1`, the envelope, the signature, delivery at least once with a stable `id` | New types, new members. A new meaning is a `.v2`, sent beside `.v1` |
| Declarative document, tenant export, audit encoding | A file written by an earlier 1.x is read by a later one | New members: a file of a later version may be refused by an earlier one. The bundle of a move: only between cells of the same version |
| Configuration | Keys, environment variables, their meaning and format. **A default that deletes, opens or locks out does not change in a minor**: `security.strict_secret_files` stays off, the 24 months of retention do not get shorter | New keys. Another default changes only with a line in "Upgrade notes". `credential-broker.private_networks` is deprecated from its first release and is excluded |
| Helm chart | Names and meaning of values, names of what it creates, selectors | New values, other templates, labels. Kubernetes versions as below |
| Metrics | Names, units, kinds, names and listed values of attributes | New instruments, attributes and values. The buckets of a histogram |
| Logs | The message and the names of the fields of every line in the reference, level `warn` and above | Lines of `info` and `debug`; new fields |
| Command line | Commands, flags, exit codes, JSON output | The text for people; new commands and flags |
| Database | An upgrade from any patch of the previous minor, without loss | The schema itself: it is **not an interface**. Nobody but Pandokos reads or writes it |
| Upgrades | A minor of 1.x **rolls** from the one before. If one cannot, the release page of the minor **before it** says so and the new one says it first | |
| Recognizer | Contract version 1 | Which text is found: a new model changes it, and the release page says so |
| Platforms | PostgreSQL, Valkey and Kubernetes versions stay supported while their own project supports them | A version whose project ended it is dropped in a minor, announced one minor before |
| Go code | Nothing. Every package is internal | |

**Deprecation.** Announced on a release page and in `stability.md`, with what to use. It keeps working, with a warning in the log or in the
answer where that is possible, until 2.0, and for at least six months after the announcement, whichever is later.

**The exception.** A correction of a weakness can break something in a minor or a patch when there is no other way. The release page says what
stops working and what to do, first.

**Supported versions.** The latest minor of 1.x gets every correction. The one before gets corrections of security for **90 days** after the next
one. 0.7 and earlier end with 1.0.0 (O-2, O-3).

**What holds it.** `test/repo/testdata/stable-1.0.txt`: one name on a line (operation and path, error code, permission, configuration key and
variable, metric with unit, log message from `warn`, command, chart value, event type), written from the code by the test with a flag.
`TestStableNames` fails when a line of the file is not in the code. Additions pass. It holds names, not meaning: the page says so, and the
review of a pull request looks at the rest. The file is not changed before 2.0 but to add the names of a new minor.

## 9. README, index and requirements

The README was rewritten after the epic's draft, so most of the draft is overtaken. What 1.0 changes:

- **The warning** (O-1). "Not for production" goes from the README and is replaced, at the same place and with the same weight, by:

  > **Read this before you rely on it.** Pandokos 1.0 was assessed by an automated reviewer that wrote none of the code. No person and no
  > firm outside the project has assessed it. Identity and sessions were not assessed at all, and three limits of medium
  > severity or above are accepted ([what that covers](…#limitation)). Local accounts have no second factor: for people, use your identity
  > provider and its own. If your organization needs an independent assessment first, wait for one or make one.

  `deployment.md` and `kubernetes.md` get one sentence with the link in place of "not ready for production". The release pages before 1.0
  and "for a first trial, not for production" of the Compose reference stay.
- Positioning: the draft's sentence on the **security boundary** and "who it is for", short, if they do not repeat what is there.
- "An upgrade does not stop you" is not true from v0.7 to v1.0.0: it says "within 1.x" and links the upgrade guide.
- The current release, the clone, the image, the roadmap row, the drill record and its number of cases.
- **The documentation index** (section "Documentation"): grouped by reader: install, operate, integrate, secure, reference. Every page of
  `docs/operations`, `docs/reference` and `docs/architecture` that is not a dated record is reachable from it in one step or from a guide it names.
- `docs/requirements/README.md`: the draft's non-goals (content moderation, a general API gateway) if they are not there; the status of OPS-10 and OPS-13.

`TestReleaseR1` asks the README for "not for production". That line is replaced, for the README only, by a stronger check (T-R267): the README does
**not** have the words, and has, before its first section, the phrase on the reviewer, the link to the limitation and the words "Identity
and sessions were not assessed". The page of v0.1.0 is still asked for the old words.

## 10. Completeness of the reference

Counted on 2026-12-27 on the base.

| What | Total | Without a reference | Held by a test today |
|---|---|---|---|
| Operations in `admin-api.md` | 313 | **0** | yes |
| Configuration keys and variables | all | **0** | yes |
| Metrics | 112 | **0** | yes |
| Log lines | all | **0**, both directions | yes |
| Event types in `events.md` | 18 | **0** | no |
| Codes of model calls in `gateway.md` | 21 | **0** | no |
| Codes of brokered calls in `connections.md` | 16 | **0** | no |
| Codes of the administration API in the table of `admin-api.md` | 49 | **14**, all of pseudonymization; each is in `pseudonymization.md` | no |
| Commands in the help text | 304 | **24**: `organization key` (3), `audit` (3), `signin-provider` (3) and `pseudonymization-export` (3), `limit time-zone` (2), `pseudonymization policy` (5) and `account` (5) | only the first word |
| Commands in a guide | 304 | 14 that no line names with their group, to be read one by one | no |
| Chart values with a description in `values.schema.json` | 176 | **176** | no |
| Chart values that `values.yaml` shows | 176 | **35**: 33 of `kek.perRole`, `gateway.autoscaling.targetMemoryUtilizationPercentage`, `networkPolicy.egress.internet.except`. The chart's README says every value is there | no |

**Added:** the 14 rows; the 24 commands in the help; the missing commands in the guides; the 35 values, commented, in `values.yaml`.
The schema gets no descriptions: `values.yaml` is the reference, and two would drift. **One new test file**, `test/repo/reference_test.go`, holds
the rows marked "no". For commands, a line of the help or of a table may name several (`list|create|get`, or `` `x list`, `create` ``): the reader of the
test expands both forms, and has cases of its own that must be refused.

The integration guides, installation and operations exist: `connections-integration.md`, `pseudonymization-integration.md`, the gateway and Compose
guides. Part F reads them as a new operator and a new integrator would, following each command of the quick start; a gap is
corrected or listed.

## 11. The release page

`v1.0.0-draft.md` becomes `v1.0.0.md` (`git mv`). At 42 KB it is a reference and not a page to read first. **Order:**

1. **Read this first**, half a screen: the upgrade does not roll and has [one checklist]; rows older than 24 months are deleted unless you say
   otherwise; who assessed this release and what was not assessed; the next section is the limits.
2. **The assessment and its limits**: the fixed words, identity and sessions, the table of findings, the accepted limits. As in the draft; F-69
   leaves the list of limits (§7.2).
3. What 1.0 is, in ten lines, and what it promises to keep (link to §8's page).
4. Breaking changes, one section each: **what you must do**, one line of why, the link to the guide. What the guides already say is cut, not moved twice.
5. What is in; behaviour under load and on failure (figures with a link to `performance.md`); security of the installation.
6. Acceptance of R8, criterion by criterion, with where it was verified and what was **not** met or was amended.
7. Known limits: the privacy ones of epic 6 (O-5), what was not run on a cluster, what only a test double showed.
8. Dependencies and CI. Upgrade notes: the checklist's link and six lines. How to verify the images and the chart. Push the signed tag
   `v1.0.0`. Maintainer actions.

Target: under 32 KB, the size of v0.7.0's page. Links to `v1.0.0-draft.md` in `upgrade.md`, `admin-api.md` and the closed designs are changed; the
closed designs only in the link. The page says what 1.0 does. It says nothing on the withheld findings beyond the record.

### The short threat model record

`threat-model-review-YYYY-MM[letter].md`: the changes after the commit that closed 10.2: the workflow, the chart as a published artifact, no code
of the product. Read by an automated reviewer that wrote none of it. Its form today asks for a status for each of the 180 identifiers and at least one finding. It
becomes: a record with the line `- Continues: <record>` has rows only for the identifiers it read again, and "Findings: none" where it has none; the
test then asks that the record it continues has a row for every other identifier. **The form of a full record is not changed.** F-69 is stated there as
corrected; the assessment's own row is dated and stays.

**The assessment stays the record of 10.2.** The tests take it by its name, and the README and the page link it, not the short one. 10.2 wrote that "the
newest record" is completed after the advisories: it is **the assessment's record**, whatever is newer.

## 12. The release day

For `CONTRIBUTING.md` "Releasing", in general terms, in place of steps 4 to 7. For the maintainer; nobody else tags or pushes to `main`.

| # | Step | Done when |
|---|---|---|
| 1 | The pull request is merged. CI, code scanning and a run of `scheduled` started by hand on that commit are green; no open advisory of a dependency | all green |
| 2 | A major or a minor release: the candidate `vX.Y.0-rc.N` on **that commit**, signed | `release.yml` is green to the end |
| 3 | Try what was published: verify images and chart by digest with the commands of the guide; install the chart from the registry in a test cluster; upgrade a copy of an installation. The first time: make a new package public | the commands of the guide work as written |
| 4 | The final tag on **the same commit**. If the candidate failed: a correction by pull request, then `rc.N+1`; never the same tag again | the workflow is green |
| 5 | Verify by digest again. Paste the release page as the text of the release | the digests are those of the run |
| 6 | If findings were withheld until this release: publish the advisories, now that a corrected version exists that they can name | they are public |
| 7 | The **first commit after them** completes the record of the assessment (rows, tables by area, the line of what is withheld), the counts of the release page and the links | `TestAssessmentRecord` passes in the form for published advisories |
| 8 | The branch `release/X.Y` from the tag, with the commit of step 7 | the ruleset covers it |
| 9 | The first pull request of the next minor: its draft page, and `test/upgrade/PREVIOUS` moved to this release | `make test-upgrade` |

Steps 4 to 6 on one day: between 1 and 4 the README names a tag that does not exist. The order of 6 is fixed on one side: **never before the images of
the corrected version are public**. The steps of the advisories have their own list, kept outside the repository.

`TestLatestReleaseIsPinned` runs on the merge commit and is green, because the page exists.

## 13. Dependencies

**#248, `tokenizers` 0.23.3 to 1.0.0: after 1.0** (D-9). It is a major of the library that splits the text for the model. In the CI of that pull request the
three groups of the recognizer fail (`coverage`, `image`, `long-texts`) and everything else passes. Taking it means finding out why, measuring coverage
again and deciding on text that is split in another way, for no gain that 1.0 needs. No fix of a vulnerability in it is known to this design: part G runs
the scan on the candidate, and if there is one the decision is taken again. The pull request stays open; the reason is in the history of the epic.

It is the only open pull request of dependencies on 2026-12-27. Before the candidate, part G: runs `make vuln` and the image scans, lists the newest patch of Go,
the base images, PostgreSQL, Valkey, Helm and the Kubernetes nodes against the pins, and takes **patches only**. No minor and no major in the last week.

## 14. Decisions

| # | Decision | Why |
|---|---|---|
| D-1 | The drill gets the cases of a key for each organization; the rest of it is run, not changed | 26 cases exist and hold the guide |
| D-2 | The upgrade world with connections and organization keys uses the double of the key service | The real one is in the drill and in `test/transit`; the job of the upgrade has no container of it |
| D-3 | One checklist, in the upgrade guide; the release page links it | Three lists exist and they differ |
| D-4 | F-69 is corrected, in the job that pushes | The chart needs the same check, because a push over a version succeeds. A limit costs a line in each release page forever |
| D-5 | The chart has the version of the release | Two numbers must be explained and mapped; the chart defaults to one image. The cost: a correction of the chart is a release |
| D-6 | The chart is pushed after the images are verified, and verified by a job that cannot write | A chart that names an unverified image would be public before the check |
| D-7 | The registry path is `charts/pandokos` | The other is the image's repository |
| D-8 | The words "not for production" are replaced by who assessed the code and what was not | They say less than the truth does. A reader decides on facts, and 1.0 with "not for production" is not a 1.0 |
| D-9 | `tokenizers` 1.0.0 after 1.0 | §13 |
| D-10 | A test on names holds the stability promise | A promise nobody checks breaks in the first refactoring |
| D-11 | `values.yaml` is the reference of the chart's values | One place |
| D-12 | A short record continues a full one | 180 rows copied say nothing and hide the three that changed |
| D-13 | A candidate and the final tag on the same commit | The workflow has jobs that no test can run. What is tagged is what was tried |

## 15. Open points

| # | Point | Recommendation |
|---|---|---|
| O-1 | The words that replace "not for production" (§9). They are the maintainer's: 1.0 says the project stands behind production use, with no outside assessment and identity not assessed | The text of §9 |
| O-2 | How long the minor before is supported: 90 days, security only | 90 days. Longer costs a branch and its CI; none leaves operators with one day |
| O-3 | v0.7 after 1.0.0. The upgrade needs a window and does not roll | It ends with 1.0.0, as the rule before 1.0 says. A period for it means a second line of releases to build and test |
| O-4 | F-69: corrected here and not accepted (D-4) | Agree. If not, §7.2 keeps only its rule 2, which the chart needs |
| O-5 | The three privacy limits that 10.5 (O-6) put before the maintainer have no answer | State them on the page as limits. Nothing in 1.0 makes a later correction harder |
| O-6 | The promise is held on names only; a member that changes type in the OpenAPI document is not seen | Enough for 1.0. A comparison of documents in 1.1, with a pinned tool |
| O-7 | `X.Y` and `latest` move when the image is pushed, before `verify`. Moving them after it is cleaner | After 1.0: it changes how both images are published in the week of the release. The guide says to run by digest |
| O-8 | A release candidate for 1.0 | Yes (D-13). Without it the first run of the chart's jobs is the final release |
| O-9 | Logs are stable from `warn` | Yes: alerts are written on them. The rest would freeze every message |

### Decisions on the open points (2026-12-27)

Taken while the maintainer was away. The maintainer reviews them before the tag; each can be changed in the pull request or after it.

| # | Decision |
|---|---|
| O-1 | The text of §9. The maintainer decided on 2026-12-26 that 1.0 is released with identity and sessions declared as not assessed; the exact words are for the maintainer to confirm |
| O-2 | 90 days, corrections of security only |
| O-3 | v0.7 ends with 1.0.0 |
| O-4 | F-69 is corrected, as §7.2 |
| O-5 | The three privacy limits are stated on the page as limits, without the word "accepted": the maintainer was asked and has not answered yet |
| O-6 | Names only. A comparison of the OpenAPI documents is a proposal for 1.1 |
| O-7 | After 1.0 |
| O-8 | Yes: `v1.0.0-rc.1` first. The maintainer pushes it |
| O-9 | Logs are stable from `warn` |

No comment is written on the pull request #248.

## 16. Tests

New unless said otherwise. **(−)** marks a negative one.

| ID | What |
|---|---|
| T-2700 | O1: with a key for each organization, database and key service restored, everything opens |
| T-2701 | O2: the installation's key lost, the organizations' kept: the script counts them and their credentials open |
| T-2702 | **(−)** O3: everything of the key service lost: no credential opens, the rest serves, new ones work |
| T-2703 | **(−)** O4: one organization's key missing: its calls fail as documented and the other's do not |
| T-2704 | An export destination of protected text after a restore |
| T-2710 | The upgrade with connections of the three kinds and keys by organization (§6.1) |
| T-2711 | Going back: the dump of T-2710 under v0.7.0 |
| T-2712 | **(−)** After the upgrade a connection of one organization is not usable by the other |
| T-2713 | should: the upgrade that does not roll, with the chart, in kind (§6.2) |
| T-R260 | The tags script: a new patch, an older minor's patch, a candidate, the first release, versions with two digits; `X.Y` and `latest` as §7.2 |
| T-R261 | **(−)** The tags script refuses a published tag, prints no tag then, and fails when the list cannot be read. An older patch that was never published gets its own version only |
| T-R262 | Every job that pushes calls the script in itself, before its first push; the workflow has its concurrency group and does not cancel |
| T-R263 | The chart's job: a final version equal to the tree is packaged; a candidate is packaged with the tag's version |
| T-R264 | **(−)** The chart's job refuses: the tree says another version, `appVersion` differs, the output of the push has no digest or a malformed one. Nothing is signed then |
| T-R265 | The shape: triggers and repository condition unchanged; permissions of each job from a closed list; `chart` needs `verify`, `publish` needs `verify-chart`; every signature and check names one of three digests; each check has its command in the guide |
| T-R266 | Every place that names the current version names that of the newest page: `Chart.yaml` twice, the four Compose files, the recognizer's `ENGINE`, the guides of §4 "stale". Extends `TestLatestReleaseIsPinned` |
| T-R267 | The README's warning (§9). **(−)** a text without the phrase, without the link or with the words after the first section is refused |
| T-R268 | The checklist links every section of "Breaking changes" of the page, and its phases are in the order A to F |
| T-R269 | `TestStableNames`. **(−)** with one name taken out of each kind, it fails and names it |
| T-R270 | The five documents link `stability.md`, and none of them says how long a version is supported in words of its own |
| T-R271 | Codes, events, commands (help and guides), chart values: the "no" rows of §10. **(−)** a made-up name of each kind is reported |
| T-R272 | A record that continues another. **(−)** an identifier in neither, a missing base, no findings and no line that says so |
| T-R273 | Every page of the three directories is reachable from the README (§9) |
| CI `chart` | Package, push to a local registry, pull by digest, render, compare (§7.3) |

**Changed tests:** `TestReleaseR1` (README), `TestLatestReleaseIsPinned`, `TestReleaseVerifiesWhatItPublishes`, `TestReleaseWorkflowShape`, `TestLatestNamesTheHighestVersion`
(the same cases, on the script), `TestThreatModelReview` (T-R272), the chart's comparison with `before-13.4` (the label `helm.sh/chart` carries the version). None is
weakened; each is listed in §20 with the old and the new expectation.

## 17. Definition of done

- T-2700 to T-2712 and T-R260 to T-R273 pass; T-2713 passes or its absence is on the release page.
- The drill (all cases), the upgrade suite, the default suite with the databases, the chart suite, `make generate-check`, `make secrets` and the linter pass
  on the final tree. The CI of the pull request is green.
- The drill record and the short threat model record are dated, name the tree they read, and the release page links them.
- `docs/releases/v1.0.0.md` exists, the draft does not, and no document links it.
- No document says "not ready for production", "early design phase" or "not yet at 1.0".
- Part V followed the quick start and the checklist by hand on a clean directory, from v0.7.0, and wrote what it saw.
- Nothing in the diff, the commits or the pull request says what an earlier version allowed or which change answers a finding.
- Epic 10 is closed: `docs/history/epic-10-hardening`, roadmap, epic, decisions, index of history.
- **Not part of it, because only the maintainer can do it:** the tags, the release text, the advisories, the public package, the branch `release/1.0`.

## 18. Closing the epic

`docs/history/epic-10-hardening/README.md` on the model of epic 16: outcome, sprints in the order they ran with their pull requests, decisions of the maintainer,
what was measured, decision records, known limits, what is carried forward (an outside assessment, identity first; IAM-17; the proposals of 10.1 and 10.5; O-6 and O-7 here;
#248), maintainer actions. The designs and the epic are copied as they stand. `docs/history/README.md` gets its row. `planning/roadmap.md`: v1.0.0 is
"complete, released with the tag" and what comes next has no promise of a date. `epic.md`: status done, and its sentence on the branch `epic/hardening` corrected.
`decisions.md`: the rows F-69, O-4 of 10.2 and the points above with their answers. `readme-presentation-draft.md` says that it was used, and stays.

## 19. Consequences and risks

**Consequences.** The next migration is still 0056 and the next decision record 0113. From 1.0.0 every pull request that removes a name fails T-R269: the way is a deprecation. Every
minor should roll: a migration whose header is its own version needs a line on the page of the minor before. A change of the chart alone needs a patch release.

**Not verified at design time**

- That `GITHUB_TOKEN` of this repository may create a package at `charts/pandokos`, that Helm reads the login of the action, and that `gh attestation verify` takes a chart: the candidate shows it.
- For how long GitHub lets a run be repeated. The correction does not depend on it.
- That v0.7.0 with the double of the key service starts as in the tests of the tree.
- Whether the 14 commands of §10 are really missing from the guides or are written in a form that the count did not read.
- Drill, upgrade, chart and kind suites were not run for this design. The default tests of `test/repo` were: one fails, because it needs a database.

| # | Risk | What is done |
|---|---|---|
| R-1 | A mistake in the workflow shows on the release day | The scripts run in tests, the chart's path in CI, then a candidate |
| R-2 | The correction of §7.2 blocks a legitimate repetition | Only a **published** release blocks it. T-R261 has the half-finished run |
| R-3 | The promise is too wide for a project with one maintainer | It lists what can change beside what cannot; O-2 and O-9 are the two that cost |
| R-4 | A drill finds a defect late | Its cases are written first (plan, order). A defect in the product is corrected with a test; if it is large, the maintainer decides between the release and a stated limit |
| R-5 | The page or the record says too much on what is withheld | A rule for every part, and part V reads the whole diff for this alone |
| R-6 | Documents drift while seven parts write | One owner for each file |
| R-7 | The first installation of 1.0 deletes old rows | The first line of the checklist and of the page; the start line of the log that 10.5 built |

## 20. As built

Written on 2026-12-27, on the branch of the sprint, before its pull request was opened.

### 20.1 What was built

- **The drill** (§5): the cases O1 to O4, in the [record](../../../../docs/operations/restore-drill-2026-12d.md): 31 cases, all passed,
  645 s, schema 55, tree `f33b1db`.
- **The upgrade** (§6.1, §6.2): `TestUpgradeWithConnectionsAndOrganizationKeys`, and `TestChartUpgradeThatDoesNotRoll` (T-2713) in the
  cluster suite.
- **The checklist** (§6.3), the [promise](../../../../docs/reference/stability.md) with ADR 0112, the chart in the registry and the
  script of the tags (§7), the completeness of the reference and the stable names (§10), the [release page](../../../../docs/releases/v1.0.0.md),
  the README, and the [short record](../../../../docs/architecture/threat-model-review-2026-12f.md), with no new finding.
- **Pins:** the Go of the lint job and of the oldest leg of the tests 1.26.12; Helm 4.3.3 and 3.22.2. kubectl and cosign stay.
- **ADR 0112** is accepted with the merge of this sprint, and ADR 0080 has its history line.

### 20.2 What differs from the design

- **§7.1:** `check-tag` compares the tag with `Chart.yaml` too, before any image is pushed. In the job `chart` alone, a wrong version
  would be refused only after both images were published and `X.Y` and `latest` had moved.
- **§5:** the cases run in the order O1, O2, O4, O3, because O3 destroys the key service. In O2 nothing had been sealed for the
  platform, so the script's counts for it are zero. The guides got three additions.
- **§6.2:** the case of the cluster was built, in the job of the cluster suite. The token renewals of the upgrade tests are forced with
  tokens that live one second.
- **§8:** some cells of the promise are narrower than the table of the design, where the wider words were not true:
  - a Kubernetes version can be dropped before its own project ends it, since the range is three minor versions;
  - delivery of an event at least once holds within the configured attempts and retention;
  - the published schema of a `.v1` event type gets the new members;
  - outside `internal`, the Go code is commands, examples, experiments and tests, and none of it is made to be imported;
  - the scripts of `deploy/postgres` belong to the version they come with;
  - a move needs both cells on the same schema.
- **§10:** the counts of the design were too high. 4 commands were in no guide, not 14, and `values.yaml` lacked 33 values, not 35.
- **§11:** criterion 3 of R8 is met in part, and the release page says so. The page also links the short record, for what changed after
  the assessment and for the base image of the recognizer. The assessment stays the record of the release.
- **The walk by hand** from v0.7.0 passed. It led to seven corrections of the guides.

### 20.3 Changed tests

None is removed without another in its place, and none is skipped.

| Test | Expected before | Expected now |
|---|---|---|
| `TestReleaseR1` | the README has "not for production" | not asked of the README; `TestReadmeWarning` asks for the stronger words and refuses the old ones |
| `TestLatestReleaseIsPinned` | the workflow pushes `${IMAGE}:${VERSION%.*}` | the workflow pushes the tags that `release-tags.sh` prints |
| `TestLatestNamesTheHighestVersion` | the steps of `check-tag` and of the image jobs; `X.Y` for every final version | the script, alone and from its steps; `X.Y` only for the highest patch of its minor version; more cases, drafts and two pages of releases included |
| `TestCheckTagNeedsTheSignedName` | a tag signed under another name is refused | also candidates: a number with a leading zero is refused |
| `TestReleaseVerifiesWhatItPublishes` | every command names the digest of one of the two images | the digest of one of the images or of the chart, which has its three commands |
| `TestReleaseWorkflowShape` | the jobs up to `verify` | also `chart` and `verify-chart` |
| `TestReleasePipelineHasNoChart` | no release workflow names Helm or the chart | gone; `TestReleasePublishesTheChart` asks for the opposite, with the pinned Helm and the scripts that CI runs |
| `TestThreatModelReview` | the newest record, with one reviewed commit, and a row for every identifier | the assessment's record and the newest one, each with its commit; a record that continues another has rows for what it read again, and may say that it found nothing |
| `TestAssessmentRecord`, `TestAssessmentLinks` | the newest record is the assessment's | the assessment's record, by its name |
| `TestRetentionDefaultIsOneText` | the texts are in the draft page | in the release page |
| `TestAutoscalerOffIsTheChartOfBefore` | the whole render equals that of before | the image tag of then is set, and the label with the chart's version is left out of both |
| `TestFiguresAndReport` (drill) | 17 cases awaited | also O1 to O4 |
| the restore assertions (drill) | the audit chains of a fixed list of tenants | of the tenants of the world of the case |

The doubles of the key service's neighbours moved to `test/brokerstub`, and the cluster suite's `upgrade` takes flags. Neither changes
what a test expects.

### 20.4 The review

- **The release workflow** (part C), a reader of its own: two rounds. The first had 5 findings (1 high, 1 medium, 3 low), all corrected.
  The second had none.
- **The documents and the tests:** two rounds. The first had 8 findings (2 medium, 6 low), the second 6 (1 medium, 5 low), all in documents
  and corrected.

### 20.5 What was run, and what was not

Run: the drill, all 31 cases; the walk by hand from v0.7.0 with Compose; by hand, the chart of 1.0 installed by digest from a local
registry on the newest Kubernetes; T-2713 on the oldest and the newest Kubernetes, with an image put together from the binary of the
tree; the commands that check a configuration in a cluster, on the newest Kubernetes, with v0.7.0 installed by its own chart.

Not run:

- **The release workflow.** Only a candidate shows the permission to create the chart's package, the login of Helm and the provenance of
  a chart.
- **By hand:** the oldest Kubernetes; step D1 of the checklist (the image by digest, which does not exist yet); the refusal of
  `migrate` of step E4; the lines for things that the installation of the walk did not have.
- The images of the two Dockerfiles were not built or scanned on this machine; CI does both.
- A run of every suite on the final tree and the CI of the pull request: not done when this was written.
- **A gap of the drill:** no case verifies the audit chain of an organization after a restore.

### 20.6 The open points

All nine are as the table under §15 decides; the candidate of O-8 is still to be pushed. The maintainer has not reviewed these decisions. The words of O-1 wait
for an answer. The three privacy limits of O-5 were accepted by the maintainer on 2026-12-27, after the design was frozen, and the release
page says so.

### 20.7 Proposals for 1.1

- A nightly scan of the older minor version that is still supported.
- A comparison of the OpenAPI documents, member by member (O-6).
- Move `X.Y` and `latest` after the images are verified (O-7).
- A case of the drill that verifies the audit chain of an organization.

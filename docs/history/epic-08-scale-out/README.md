# Epic 8 — Scale-out and deployment: record

**This record was written on 2026-12-23, after the release.** The last sprint was merged on 2026-12-05 and v0.4.0 was
released on 2026-12-10 ([release page](../../releases/v0.4.0.md)), but the epic was never closed: its file still said
`in-progress` and nothing was copied here. The facts below come from git, the pull requests, the sprint files, the ADRs
and the release page. What none of them says is listed under [Not recorded](#not-recorded), not reconstructed. Epic
file as closed: [epic.md](epic.md).

## Outcome

Pandokos runs as several replicas with consistent limits, installs on Kubernetes, and can dedicate a cell to a tenant;
a token can be bound to the caller's client certificate. This is the epic as v0.4.0 delivered it; what later releases
changed is under [Carried forward](#carried-forward).

**Shared counters (8.1).** With `limits.store.kind: valkey`, instances behind a load balancer enforce a tenant's limits
together, with one round trip to Valkey to reserve and one to settle. PostgreSQL stays the source of truth, and Valkey
can lose everything at any moment. When the store fails, `limits.on_store_failure` refuses, or continues with counters
per instance and stated bounds. A single primary or Sentinel is supported. The Compose reference runs three replicas
behind HAProxy or Traefik ([replicas](../../operations/replicas.md), [load balancer](../../operations/load-balancer.md)).

**Kubernetes and split roles (8.2).** `serve --role` runs the gateway, the administration API and the worker as separate
processes, each opening only what its roles need; the worker alone loads the period counters, folds and sweeps. A
migration declares the oldest schema version whose binary can run on it, which lets a minor upgrade roll from v0.4 on.
A Helm chart installs the system on Kubernetes 1.35 to 1.37 ([Kubernetes guide](../../operations/kubernetes.md),
[upgrade guide](../../operations/upgrade.md)).

**Cells (8.3).** `tenancy.pinned_tenant` made a cell a silo that refuses every other tenant, at start and while running;
a reference edge routes tenants to cells; `pandokos tenant-move` moved a tenant between cells, with an offline re-wrap
of its data keys ([cells](../../operations/cells.md), [move guide of v0.4](../../operations/tenant-move.md)). The sprint
also made a client certificate a credential of its own, which 8.4 removed before any release.

**Certificate-bound tokens (8.4).** A token of a trusted issuer can be bound to the caller's client certificate (RFC
8705). The certificate is verified, on every request, against the authorities registered on that issuer, and an issuer
can refuse unbound tokens. A certificate is never a credential on its own
([guide](../../operations/certificate-bound-tokens.md)).

## Sprints

| Sprint | Design and plan | Delivered | Review, as the pull request reports it |
|---|---|---|---|
| 8.1 Shared counters | [sprint](8.1-shared-counters/sprint.md), [plan](8.1-shared-counters/plan.md) | [#102](https://github.com/pandokos/pandokos/pull/102), merged 2026-12-01 as 27dae99 | 10 rounds: round 1, 4 major and 7 minor; rounds 2 to 9 refined the bounds of the heartbeat and the clock-skew decision and fixed a flaky test (findings not counted); round 10, none |
| 8.2 Kubernetes and split roles | [sprint](8.2-kubernetes-and-split-roles/sprint.md), [plan](8.2-kubernetes-and-split-roles/plan.md) | [#125](https://github.com/pandokos/pandokos/pull/125), merged 2026-12-02 as de18fe2 | 4 rounds: round 1, 2 major and 9 minor; rounds 2 and 3, test determinism (not counted); round 4, none |
| 8.3 Cells and mutual TLS | [sprint](8.3-cells-and-mutual-tls/sprint.md), [plan](8.3-cells-and-mutual-tls/plan.md) | [#126](https://github.com/pandokos/pandokos/pull/126), merged 2026-12-05 as c9551e4 | 2 rounds: round 1, 7 minor; round 2, none |
| 8.4 Certificate-bound tokens | [sprint](8.4-certificate-bound-tokens/sprint.md), [plan](8.4-certificate-bound-tokens/plan.md) | [#127](https://github.com/pandokos/pandokos/pull/127), merged 2026-12-05 as 3f9f35c | 2 rounds: round 1, 1 major (loosening an issuer's binding was not guarded by the permissions of the mapped accounts); round 2, none |

The pull requests report the cycle of the other epics: a design, tests before the implementation, an independent review
repeated until it had no findings. The reviews are known only from these summaries: GitHub holds no review of them.

Tests had to be corrected on `main` after two of the merges: [#117](https://github.com/pandokos/pandokos/pull/117), [#118](https://github.com/pandokos/pandokos/pull/118) and [#119](https://github.com/pandokos/pandokos/pull/119) after 8.1;
[#128](https://github.com/pandokos/pandokos/pull/128), [#130](https://github.com/pandokos/pandokos/pull/130) and [#131](https://github.com/pandokos/pandokos/pull/131) after 8.4. The release ([#152](https://github.com/pandokos/pandokos/pull/152), merged 2026-12-10 as dfd6e6a) added the threat
model review of the epic, with its fixes. The `ci` run of that commit on `main` was green.

Two parts of v0.4.0 are not sprints of this epic: the supported majors of PostgreSQL and Valkey (ADR 0080,
[#120](https://github.com/pandokos/pandokos/pull/120), [#121](https://github.com/pandokos/pandokos/pull/121)), with the reference deployments on PostgreSQL 19 ([#124](https://github.com/pandokos/pandokos/pull/124)), and the deployment guide
([#122](https://github.com/pandokos/pandokos/pull/122)).

### Which text of the documents is here

- **The `sprint.md` and `plan.md` of 8.1 to 8.4** are those of the tag `v0.4.0`. Each was committed once, by the pull
  request of its sprint, and the current files under `planning/` are identical to the tag, so there was no choice to
  make. Only link targets changed in the copies, in each `sprint.md`, where the relative path led nowhere from this
  directory: the link to `planning/README.md` and, in 8.1, the link to sprint 12.3.
- **`epic.md`** is the current file, not the one of the tag: at `v0.4.0` it still had the status `in-progress`. The
  status and the paragraph "*State:*" were written on 2026-12-23; the rest is the text of the tag.

Read in the copies as they are: the front matter of 8.3 says `release: v1.0`, the plan before 8.4 brought it into
v0.4.0; every design is marked `draft` with its date; no box of the four definitions of done is ticked.

## Exit of the epic

The exit is the acceptance of R4 ([requirements](../../requirements/README.md)). The
[release page](../../releases/v0.4.0.md#acceptance-of-release-r4) has the evidence test by test; in short:

| Exit | Tests | Where they ran for the release |
|---|---|---|
| Three replicas enforce one tenant's limits as one instance would; a revocation reaches all of them within the bound | T-1184, T-1173, T-1185; through each load balancer T-1207, T-1209, T-1212 | Local and CI; the Compose tests in CI only |
| The chart installs a working system; a rolling upgrade drops no stream that ends within the drain deadline | T-1278, T-1279, T-1280; between processes T-1263 | CI only, the cluster on Kubernetes 1.35 and 1.37 |
| A silo refuses another tenant's valid credential; a moved tenant keeps identifiers, configuration and usage history | T-1290, T-1293; T-1312 | Local and CI |
| A bound token is refused without its certificate, with another one, or with one of an authority its issuer does not name | T-1356, T-1343; Keycloak T-1363; the flag T-1364 | Local and CI; the identity providers and the SDKs in CI only |

Requirements claimed: LIM-10, OPS-03 and OPS-14 (8.1); OPS-04 and OPS-05, separate processes (8.2); OPS-06 and OPS-07
for a tenant (8.3); IAM-15 as rewritten, and IAM-16 for JWT access tokens (8.4). The release page found no requirement
of R4 left undelivered.

## Decisions recorded

| ADR | Sprint | Accepted |
|---|---|---|
| [0078](../../adr/0078-the-shared-counter-store.md) the shared counter store, [0079](../../adr/0079-replicas-behind-a-load-balancer.md) replicas behind a load balancer | 8.1 | 2026-12-02 ([#123](https://github.com/pandokos/pandokos/pull/123)) |
| [0081](../../adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md) separate roles, [0082](../../adr/0082-rolling-minor-upgrades-the-mechanism.md) rolling minor upgrades, [0083](../../adr/0083-the-helm-chart-and-the-supported-kubernetes-versions.md) the Helm chart | 8.2 | 2026-12-10 |
| [0084](../../adr/0084-the-pin-of-a-silo-cell-and-the-bridge.md) the pin and the bridge, [0085](../../adr/0085-moving-a-tenant-between-cells.md) moving a tenant | 8.3 | 2026-12-10 |
| [0086](../../adr/0086-mutual-tls-authorities-and-identity-mapping.md) mutual TLS and identity mapping | 8.3 | Never: superseded by 0087 on 2026-12-05 |
| [0087](../../adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md) certificate-bound tokens | 8.4 | 2026-12-10 |

The four sprint pull requests also edited earlier records: 0003, 0005, 0012, 0016, 0018, 0019, 0026, 0027, 0029, 0030,
0045, 0047, 0048, 0051, 0055, 0062, 0066, 0067, 0069, 0075, 0076, 0077 and 0080. See the [ADR index](../../adr/README.md).

The maintainer's decisions on the open points are in section 12 of each `sprint.md`. What differs from the design is in
section 13 of 8.1 (revisions), at the end of section 13 of 8.2 (5 deviations) and at the end of section 12 of 8.3 (17).

## How the copies differ

In the copy of the design of 8.4, the two regular expressions of the migration write the five hyphens of the PEM
armour as `-{5}`: the repository's tests refuse a file that holds the armour of a certificate outside `planning/`.

## Carried forward

What the epic left to others, with its state on 2026-12-23.

**Taken up since:**

- The pin and the move are of an organization since v0.5 ([epic 13](../epic-13-organizations/README.md), sprint 13.4,
  [ADR 0095](../../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md));
  `pandokos tenant-move` is removed.
- The administration listener can request a client certificate for bound tokens (8.4, O-1), since sprint 13.2.
- The upgrade test starts from v0.4.0 since [#153](https://github.com/pandokos/pandokos/pull/153), and v0.5 was the first minor to roll.
- A defect of the chart of 8.2, a rolling update of `topology: single` on the memory store that could admit twice a
  quota, was fixed by [#157](https://github.com/pandokos/pandokos/pull/157) and released in [v0.4.1](../../releases/v0.4.1.md).

**Assigned to [epic 10](../../../planning/epics/10-hardening/epic.md), still open:**

- 10.1: the figures (requests per second with three replicas, Valkey memory per active tenant, the cost of a load
  through the worker, of a move and of the binding check).
- 10.2: the scrape key that reads more than metrics (F-20). The authentication of the manifest of a move bundle (F-30),
  assigned here too, was closed in v0.6.0 by the digest that `rewrap` and `import` require.

**Open, named by no epic of the plan until the maintainer assigned them to [epic 10](../../../planning/epics/10-hardening/epic.md#open-points-carried-from-epic-8) on 2026-12-23:**

- The publication of the Helm chart in a registry. 8.2 left it to the release of v0.4.0, which did not do it.
- The reload of the listener certificate without a restart (8.2, O-7). The decision defers it to epic 10, whose file
  does not list it.
- Kubernetes authentication to the key service (8.2, O-8).
- Valkey Cluster (8.1, O-11). The decision asks for an issue for after 1.0; none was found on GitHub.
- A warning before a certificate authority of an issuer expires, and `certificate_bound` in the usage events and reports
  (8.4, O-5 and O-4); a move with the tenant in service, and revocation lists (8.3, section 11).

## Known limits

The [release page](../../releases/v0.4.0.md#known-limits) lists them all. Those that come from this epic:

- Until v0.6.0, which closed F-30, the integrity of a move bundle between `export` and `import` was the operator's custody.
- Cells exchange a tenant only if they share the catalogue's identifiers, and the tenant is out of service meanwhile.
- With `limits.store.kind: memory`, the default, each instance counts alone. With `limits.on_store_failure: allow` an
  outage of the store has the same effect on rates and concurrency.
- Certificate-bound tokens are proved with Keycloak only, need TLS to end at Pandokos, and have no revocation list.
- Every role holds the key-encryption key.
- The upgrade from v0.3 did not roll: migrations `0018` to `0020` need stop, migrate, start.
- The restore drill of December ([record](../../operations/restore-drill-2026-12.md)) ran on the tree of 8.1: it does
  not cover a silo cell or a counter store behind Sentinel.
- The [threat model review](../../architecture/threat-model-review-2026-12.md) of the epic was made by the maintainers,
  and read the suites that need containers or a cluster without running them.

## Not recorded

- **The deviations of 8.4.** The pull request says that they are "listed in the sprint progress notes", and the plan asks
  for them at the end of `sprint.md`. They are not there, and no progress notes are in the repository.
- **The findings of the reviews** beyond the summaries above: how many in rounds 2 to 9 of 8.1 and 2 and 3 of 8.2, and
  the text of any round.
- **Whether two conditional tests ran.** T-1206 (a Sentinel failover that loses data) and T-1282 (the chart's network
  policies) skip themselves when the runner cannot produce the case. Their jobs passed on the release commit, but the
  suites do not run in verbose mode and no document says whether they ran or were skipped.
- **The maintainer's answer to making `kind`, `chart`, `limits` and `sentinel` required checks.** On 2026-12-23 the
  rules of `main` that GitHub returns name none of them.
- **Why the epic was not closed with the release.**

## Maintainer actions

- Done: the ADRs reviewed, the tag `v0.4.0` and the release published on 2026-12-10, the branch `release/0.4` created.
- To decide: where the items above that no epic names belong, and whether the four jobs become required checks.

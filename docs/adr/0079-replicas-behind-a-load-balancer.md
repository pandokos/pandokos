# 0079. Replicas behind a load balancer

- Status: accepted
- Date: 2026-12-01

**Amends** [ADR 0075](0075-upgrade-policy-and-the-tested-upgrade.md) (point 5: "no two versions at once" now allows
instances of one minor together) and [ADR 0026](0026-schema-migrations.md) ("Consequences": the rule that a rolling
minor upgrade will need is written; its mechanism is not built). Builds on [ADR 0003](0003-single-binary-with-roles.md),
[ADR 0077](0077-an-instance-defined-by-configuration-alone.md) and [ADR 0078](0078-the-shared-counter-store.md).
Requirements OPS-03, OPS-12, OPS-13 and OPS-14; sprint 8.1.

## Context

With a shared counter store (ADR 0078) several instances can serve the same tenants. What was left: what a load balancer
must do for a product whose responses are streams that last minutes, what each instance does when it is stopped, which
jobs of the worker are safe with several instances, how an installation notices that its instances disagree, and which
versions may run together. There is no roles key yet; separate processes are the next sprint of the epic.

## Decision

1. **Identical instances, each with every role.** The reference runs three instances from one image and one
   environment; every goroutine `serve` starts is in an inventory in the failure reference with a column "With
   several instances" and a test with two instances, held equal to the code by a repository test. A job found unsafe
   is fixed in the sprint that finds it. (D-17)
2. **Ten requirements on a load balancer**, the guide's contract: fewest in flight; an active check on `/readyz`
   over TLS; no response buffering; timeouts never shorter than the product's; retry only when the connection could
   not be opened; drain; its own stop lets requests finish; the administration API on its own entry point on an
   internal network; no affinity; forwarded headers, and no access log of headers or bodies. **Two configurations
   are supported and tested in CI**, HAProxy 3.5 (3.4 when this was decided) and Traefik v3.8, pinned by digest, and a repository test reads
   both against the table. **Traefik has no least-connections strategy**: it balances by `p2c`, two servers drawn
   at random and the one with fewer active connections wins, which never picks the busiest of a pair and balances
   slightly worse than `leastconn` under a long run of streams; `leasttime` weighs the model's speed, not the
   instance's load, and `wrr` piles streams. The guide says so. (D-18)
3. **No affinity.** No cookie, no stick table, no `sticky`, no `hrw`; a test shows that consecutive requests of one
   client connection reach more than one instance and that nothing needs the same instance twice. (D-19)
4. **`shutdown.readiness_delay`**: after a termination signal `/readyz` answers 503 and the listeners keep
   accepting for this long, then close and the drain starts. Default `0s` (nothing changes for one instance), at
   most `60s`, scope `instance`; the reference sets `5s`, above the load balancers' time to notice (two checks of 2 s).
   (D-14)
5. **Readiness and the store.** The check `counter-store` fails while the breaker is open and the behaviour is
   `refuse`, and in both behaviours at a clock skew of 60 s or more; with `allow` the instance serves by design.
   (D-23)
6. **The worker's jobs** are declared safe with several instances in the inventory of point 1, each by a lock, a
   lease, a unique key or an idempotent step, each with a test. (D-17)
7. **The agreement on `installation` settings** is checked through the member registry of the counter store: each
   instance publishes a fingerprint of its `installation` keys (a 64-bit FNV-1a hash per key, never a value), and a difference is the warning
   `installation settings differ` with the names of the keys and the gauge `pandokos.installation.settings_mismatch`.
   It warns and does not refuse, because a rolling change of an installation setting, such as the step 0 of a key
   rotation, makes instances differ for minutes by design. It sees only instances that reach the same store with the
   same prefix. (D-15)
8. **Versions together.** Instances of one minor may run together, whatever their patches: a patch release has no
   migration, and from this release it does not change the counter layout or a script's contract. A minor upgrade
   stays stop, migrate, start in v0.4, because the previous release refuses a schema newer than its own and has no
   shared store. **The rule a rolling minor upgrade will need** is written now: a migration of minor N+1 must leave
   the schema usable by the binaries of minor N (add, never rename or drop, in the same minor); a binary accepts the
   schema versions of its own minor and of the next; a minor that changes the counter layout uses a new layout
   version in the prefix and each version counts in its own keys meanwhile. Its **mechanism** and the rolling
   traffic test are sprint 8.2. (D-16)
9. **The reference's Valkey** is one primary with TLS, an ACL user, `maxmemory-policy noeviction` and no
   persistence: nothing is lost that the ledger does not rebuild, and eviction would reset a counter in silence.
   Sentinel is documented and tested but not shipped as a Compose file. (D-25)

## Consequences

- An operator can run three identical instances behind HAProxy or Traefik with the files of `deploy/compose/replicas`,
  and judge another load balancer by the ten requirements.
- `kind: memory` with several instances is not a supported configuration: each instance counts alone.
- A new background job needs a row in the inventory and a test with two instances; a new key needs a scope.
- Two load balancers double the surface to keep working: one requirement table, one test file run twice, each image
  pinned and under Dependabot.
- A rolling minor upgrade, separate roles and the Kubernetes probes and ingress are sprint 8.2, which carries the
  requirements of point 2 as the ingress's.

## Alternatives considered

- **One load balancer only:** HAProxy balances best; Traefik is what many Compose installations already run.
- **Session affinity:** it would make the balance worse and a drain slower, and no state needs it.
- **Refusing to start when installation settings differ:** it forbids the rolling changes the guides prescribe;
  revisit when sprint 8.2 has a rollout controller.
- **A readiness delay above zero by default:** it would change the behaviour of one instance with no load balancer.
- **Valkey with persistence in the reference:** harmless, but it suggests the store is a source of truth.

## History

- 2026-12-01: proposed with sprint 8.1.
- 2026-12-02: accepted by the maintainer after review.
- 2026-12-02: amended by sprint 8.2 ([ADR 0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md), [ADR 0082](0082-rolling-minor-upgrades-the-mechanism.md)): the inventory of jobs has a role, and the rule of point 8 has a mechanism: "the next minor" is a newer schema that declares this binary's version.
- 2026-12-26: the rule on the access log names the query too: the log of the references holds the method and the path.

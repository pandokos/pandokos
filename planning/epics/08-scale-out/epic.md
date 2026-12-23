---
id: EPIC-8
title: Scale-out and deployment
status: done
release: v0.4
depends_on: [EPIC-12]
---

# Epic 8 — Scale-out and deployment

*State:* done. Sprints 8.1 to 8.4 are part of release [v0.4.0](../../../docs/releases/v0.4.0.md). The epic is complete;
its record, written on 2026-12-23 after the release, is in [docs/history](../../../docs/history/epic-08-scale-out/README.md).

## Outcome

Pandokos runs as several replicas with consistent limits, installs on Kubernetes, and can dedicate
a cell to a tenant.

## Decisions it implements

ADR 0012 (Valkey store), 0003 (separate roles), 0016, 0005 (mutual TLS), 0087 (certificate-bound tokens).

## Sprints

### 8.1 Shared counters

- Valkey counter store with atomic reserve and settle scripts.
- Compose reference with replicas behind a load balancer.
- Multi-instance tests: limits, revocation and cache invalidation across replicas.
- Failure tests for the counter store, in both configured behaviours.

Requirements: LIM-10, OPS-03, OPS-14.

Exit: three replicas under load enforce one tenant's limits as one instance would; a revocation
reaches all replicas within the bound.

Delivered by [sprint 8.1](8.1-shared-counters/sprint.md): the shared counter store
([ADR 0078](../../../docs/adr/0078-the-shared-counter-store.md)), the Compose reference with three
replicas behind HAProxy or Traefik and the requirements on any load balancer
([ADR 0079](../../../docs/adr/0079-replicas-behind-a-load-balancer.md)), the guides
([replicas](../../../docs/operations/replicas.md), [load balancer](../../../docs/operations/load-balancer.md)).
Valkey Cluster stays unsupported; a rolling minor upgrade is 8.2.

### 8.2 Kubernetes and split roles

- Gateway, admin and worker as separate processes with their own database credentials.
- Helm chart: configuration, secrets, probes, rolling updates, migration job, network policies.
- Upgrade test: rolling from the previous release with traffic.
- Handed over by 8.1: the mechanism of rolling minor upgrades (the binary's acceptance of the next schema, the
  compatibility test of every migration, the traffic test turned into the rolling one; the rule is written in the
  [upgrade guide](../../../docs/operations/upgrade.md#versions-that-may-run-together)); which role loads period
  counters from the ledger (a gateway without the worker role cannot read it), which folds and sweeps; the chart
  carries `limits.store.*` and `shutdown.readiness_delay`, with the requirements of the
  [load balancer guide](../../../docs/operations/load-balancer.md) as the ingress's; the member information gains
  the role.

Requirements: OPS-04, OPS-05 (separate).

Exit: the chart installs a working system on a test cluster; a rolling upgrade drops no stream
that ends within the drain deadline.

Delivered by [sprint 8.2](8.2-kubernetes-and-split-roles/sprint.md): `serve --role` and the health listener, with
each process opening only what its roles need, and the worker loading the period counters, folding and sweeping
([ADR 0081](../../../docs/adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md));
the mechanism of rolling minor upgrades, `compatible_from`, `migrate --rolling-only` and the rolling traffic test
([ADR 0082](../../../docs/adr/0082-rolling-minor-upgrades-the-mechanism.md)); the Helm chart and the supported
Kubernetes versions 1.35 to 1.37 ([ADR 0083](../../../docs/adr/0083-the-helm-chart-and-the-supported-kubernetes-versions.md),
[Kubernetes guide](../../../docs/operations/kubernetes.md)). The chart is not published in this sprint.

### 8.3 Cells and mutual TLS

- Pinned cell: refuses any tenant but its own at start-up and on every request.
- Bridge guide: routing tenants to cells at the edge.
- Procedure and tooling to move a tenant between cells.

Requirements: OPS-06, OPS-07.

Exit: a silo cell rejects a valid credential of another tenant; a tenant moved from pool to silo
keeps its identifiers, configuration and usage history.

Delivered by [sprint 8.3](8.3-cells-and-mutual-tls/sprint.md): the pin of a silo cell at four places, with a start
check and a running one ([ADR 0084](../../../docs/adr/0084-the-pin-of-a-silo-cell-and-the-bridge.md), [cells
guide](../../../docs/operations/cells.md)) and a reference edge for the bridge; the `tenant-move` tool, with an
offline re-wrap of the data keys ([ADR 0085](../../../docs/adr/0085-moving-a-tenant-between-cells.md), [move
guide](../../../docs/operations/tenant-move.md)); client certificates on the inference listener, mapped to service
accounts through scopes and mappings ([ADR 0086](../../../docs/adr/0086-mutual-tls-authorities-and-identity-mapping.md); removed by sprint 8.4). The epic's risk is answered: the offline step is checked
twice (when the bundle is written and again by the import, which opens every sealed value in memory), and re-entry by
the tenant (`import --without-secrets`) stays the documented fallback, not the procedure, because it loses identifiers.

### 8.4 Certificate-bound tokens

- The certificate as a credential of sprint 8.3 is removed: certificate scopes and mappings, their operations,
  commands and permissions, the installation-wide authority bundle (migration `0020`).
- Tokens of trusted issuers bound to the caller's client certificate (RFC 8705, `cnf.x5t#S256`): the inference
  listener requests a certificate, the handshake proves possession of its key, and the chain is verified against
  the certificate authorities of the token's own issuer.
- Each trusted issuer gains its client certificate authorities and a flag that refuses unbound tokens.
- Verified end to end with Keycloak; Ory Hydra and authentik stay supported without binding.

Requirements: IAM-15 (rewritten: a certificate is never a credential on its own), IAM-16.

Exit: a bound token is accepted with its certificate and refused without it, with another certificate, or with
a certificate of an authority its issuer does not name; an issuer that requires binding refuses an unbound token;
nothing of the certificate credential remains outside the history.

Design: [sprint 8.4](8.4-certificate-bound-tokens/sprint.md).

Delivered by [sprint 8.4](8.4-certificate-bound-tokens/sprint.md): the certificate credential of sprint 8.3 is gone
(two tables, the ten operations, six permissions, the literal `client-certificate` and the precedence rule), and a
token of a trusted issuer can be bound to the caller's client certificate (RFC 8705): each registration has the flag
that refuses unbound tokens and its own certificate authorities, the chain is verified against those only, on every
request, and the listener only requests the certificate (`listeners.inference.tls.request_client_certificate`, chart
0.6.0). Verified end to end with Keycloak 26.8.2; Ory Hydra and authentik do not advertise binding and stay supported
without it ([ADR 0087](../../../docs/adr/0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md),
[guide](../../../docs/operations/certificate-bound-tokens.md)).

## Risks

- Moving credentials between cells with different keys needs an offline step. If it proves
  error-prone, the documented path is re-entry by the tenant.

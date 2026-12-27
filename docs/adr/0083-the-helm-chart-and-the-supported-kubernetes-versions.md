# 0083. The Helm chart and the supported Kubernetes versions

- Status: accepted
- Date: 2026-12-02

Builds on [ADR 0081](0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md),
[ADR 0082](0082-rolling-minor-upgrades-the-mechanism.md), [ADR 0079](0079-replicas-behind-a-load-balancer.md) and
[ADR 0080](0080-supported-majors-of-postgresql-and-valkey.md). Requirements OPS-04 and OPS-05; sprint 8.2.

## Context

Epic 8 asks for a supported Kubernetes deployment: configuration, secrets, probes, rolling updates, a migration job and
network policies, installed and upgraded by a controller and not by an operator with a script. The Compose reference
already made the choices of timeouts, secrets as files and the load balancer's requirements; the chart reuses them.

## Decision

1. **One chart, no dependency, prerequisites outside.** `deploy/helm/pandokos`, chart API v2, no CRD and no operator.
   PostgreSQL, Valkey, the ingress controller and the key service are the operator's; the chart installs Pandokos.
2. **The chart renders no Secret.** A Secret is a reference (a name and a key) to one the operator created, mounted
   read-only as a file under `/run/pandokos/secrets/<volume>/<key>` (mode 0440, `fsGroup` 65532), and a pod mounts only
   the secrets of its role (the owner's password only in the job's pod). The configuration already takes files, so no
   secret is in a values file or in a release record.
3. **Topologies.** `topology: split` (the default: gateway 2 replicas, administration 1, worker 1, `serve --role`) or
   `single` (`serve`, the identical replicas of ADR 0079, two by default). A PodDisruptionBudget exists for a component
   with more than one replica.
4. **Probes, roll-out and the delay.** Every pod serves the health listener (ADR 0081) on 8082: a startup probe on
   `/healthz` that allows `startup.allowanceSeconds` (150), a liveness probe on `/healthz`, a readiness probe on
   `/readyz` every 2 s. Gateway and administration roll with `maxSurge: 1`, `maxUnavailable: 0`, `minReadySeconds: 5` and
   a grace of readiness delay + drain + ledger flush + 10 s; there is no `preStop` hook (the image has no shell) and
   `shutdown.readinessDelay` is the same wait inside the process, `10s` because the removal of an endpoint travels from
   the kubelet through the API server and the controller's watch with no bound the chart controls. The security context
   (non-root 65532, read-only root file system, no privilege escalation, no capability, `RuntimeDefault` seccomp, no
   service account token) cannot be made weaker by values.
5. **The chart manages paths, addresses and the delay only.** It mounts and names every `*_file` key, sets the three
   listener addresses and `shutdown.readiness_delay`, and refuses them in `config` (`config.<key> is set by the chart`);
   everything else is the configuration file as it is, so the chart cannot drift from keys it does not name. It derives
   `auth.public_origin` from the first administration host and sets `listeners.admin.allow_plaintext` only when no
   administration TLS Secret is given.
6. **The migration is a Helm hook:** `pre-install` runs `migrate`, `pre-upgrade` runs `migrate --rolling-only` (ADR 0082)
   unless `migration.rollingOnly: false`, with its own copy of the ConfigMap as a hook of lower weight,
   `backoffLimit: 0`, deletion before the next and on success, and its own network policy. A refused upgrade fails
   before any pod changes.
7. **Ingress as generic objects with pass-through annotations,** two independent ones, off by default. Each controller
   has its own annotations, and the ten requirements of the load balancer guide are the controller's to meet; the
   chart holds 2, 6, 8 and 9. **Traefik is the controller CI runs**, with the Kubernetes Ingress provider: it balances
   by round robin and cannot set `p2c` or the flush interval, and it reaches the pods through a transport that does not
   verify their certificates. The guide says so; the suite proves that traffic survives a roll-out through it, not
   requirement 1 or the certificate check.
8. **`init` is not a job:** its output is a key and a job's output is a pod log. The guide gives `kubectl exec
   deploy/<release>-admin -- /pandokos init`, which prints to the operator's terminal.
9. **Supported Kubernetes versions: the three newest minors, 1.35, 1.36 and 1.37** (the stable release on 2026-12-02 is
   1.37.3). The chart uses only APIs that are `v1` in all three, with `kubeVersion: ">=1.35.0-0"`. CI runs the cluster
   suite on the oldest and the newest, with the node images `kindest/node:v1.35.8` and `v1.37.0` of kind 0.33.0 pinned by
   digest; the matrix moves when a kind release ships a node image of a newer minor, in one pull request that changes the
   lock, `kubeVersion`, the guide and this record's history together (`TestSupportedKubernetes`). Helm 4 (4.3.2) is the
   tool for everything and Helm 3 (3.22.1) also lints and renders; kubeconform 0.8.0; kubectl of the newest minor.
10. **The tools are downloaded by a script against a lock** (`test/kind/tools.lock`, `tools.sh`) with checksums of both
    architectures; the same script serves CI and a developer, and no new GitHub Action is added, because action pins
    could not be verified.
11. **The chart is not published in this sprint** and the release pipeline is untouched: the OCI push, the chart version
    and the image digest in `values.yaml` belong to the release that publishes it.

## Consequences

- The release of v0.4.0 publishes the chart, sets the digest and moves `test/upgrade/PREVIOUS`; its notes say that the
  upgrade from v0.3 does not roll.
- Every later configuration key that names a secret file is mounted and managed by the chart (the render tests fail until
  it is); every later job has a role.
- Cells and mutual TLS (sprint 8.3) are a release of the chart with its own database and store prefix, and client
  certificates reach the gateway through an ingress that passes TLS through.
- The cluster suite runs only in CI (kind needs a node); the render tests run anywhere with the pinned Helm.

## Alternatives considered

- **Kustomize bases:** no values schema, no hooks, no way to refuse a managed key.
- **Secrets from values:** the contents would be in a values file and in the release record.
- **A `preStop` sleep:** the image has no shell; the same wait is inside the process.
- **An operator:** a controller of our own for a Deployment, a hook and a few objects.
- **One Ingress object for both APIs:** the administration API is not for the networks the inference API is for.

## Amendment (sprint 13.4)

The chart can create a `HorizontalPodAutoscaler` for the gateway: `gateway.autoscaling` (`enabled`, default `false`; `minReplicas` 2;
`maxReplicas` 6; `targetCPUUtilizationPercentage` 70; `targetMemoryUtilizationPercentage`; `behavior`), in the `split` topology only. When it is
on, the gateway's Deployment carries no `replicas` and the disruption budget counts `minReplicas`; rendering fails for the `single`
topology, an inverted range and a target without its request. The chart still installs no metrics server. With it off the render is
byte for byte the chart of before. The supported Kubernetes versions are not changed.

## Amendment (sprint 10.3)

Point 11 ends: from release v1.0.0 the release workflow publishes the chart at `oci://ghcr.io/pandokos/charts/pandokos`.

- **One version.** `version` and `appVersion` are the version of the release; the numbers 0.x of the chart end. The workflow refuses a tag
  that differs from `Chart.yaml` before it pushes anything; for a candidate it compares the part before the `-` and packages with the version of the tag. A change of
  the chart alone is a patch release. Two numbers would have to be explained and mapped.
- **After the images.** The chart names the images of its `appVersion`, so it is pushed after they were verified, by a job of its own, and
  read back by digest by a job that cannot write.
- **Signature and provenance, no SBOM.** Both are on the digest, as those of the images. The chart is text of this repository, and what it runs
  has its own SBOM.
- **No tag that moves.** The registry accepts a second push over a version, so each job that pushes an image or the chart, and the one that
  creates the release, first reads the list of releases and stops when the version is already published.
- `image.digest` stays empty in `values.yaml`: the operator sets it, as the guide says.

## History

- 2026-12-02: proposed with sprint 8.2.
- 2026-12-04: sprint 8.3: a value that mounted the authorities of client certificates (removed by sprint 8.4); `ci/silo.yaml` is a cell as a release; the chart is version 0.5.0 ([ADR 0084](0084-the-pin-of-a-silo-cell-and-the-bridge.md), [ADR 0086](0086-mutual-tls-authorities-and-identity-mapping.md)).
- 2026-12-05: sprint 8.4: `tls.inference.requestClientCertificate` sets the listener key that asks for a client certificate and mounts nothing; `ci/bound-tokens.yaml`; the chart is version 0.6.0 ([ADR 0087](0087-certificate-bound-tokens-and-certificate-authorities-per-issuer.md)).
- 2026-12-10: accepted by the maintainer after review, for release v0.4.0.
- 2026-12-17: sprint 13.4: the autoscaler values of the gateway, off by default; the chart still installs no metrics server ([ADR 0095](0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md)).
- 2026-12-27: sprint 10.3: the release publishes the chart, with the version of the release.
- 2026-12-27: sprint 10.3: the tests use Helm 4.3.3 and 3.22.2, the newest patches; the rest of the lock does not change.

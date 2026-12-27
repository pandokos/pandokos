# Running Pandokos on Kubernetes

This page is for an operator who runs a cluster and installs Pandokos with its Helm chart:
what the chart installs and what you bring, the Secrets, the values, the three roles as separate Deployments or one,
probes and metrics, the ingress, network policies, upgrades, and what to do when a role is not running. The decisions
are in [ADR 0081](../adr/0081-separate-roles-what-each-process-opens-the-role-of-every-job-the-worker-loads-the-counters.md),
[ADR 0082](../adr/0082-rolling-minor-upgrades-the-mechanism.md) and
[ADR 0083](../adr/0083-the-helm-chart-and-the-supported-kubernetes-versions.md). Each release
publishes the chart at `oci://ghcr.io/pandokos/charts/pandokos`, with the version of the release; its source is
`deploy/helm/pandokos`. Before you rely on Pandokos, read who assessed it and what was not assessed
([limitation of the assessment](../architecture/threat-model-review-2026-12e.md#limitation)).

## 1. What the chart installs, and what it does not

For a release named `R` the chart renders:

| Object | Name | Notes |
|---|---|---|
| ConfigMap | `R-config` | `config.yaml`: your `config` values merged with the keys the chart manages |
| Deployments (`topology: split`, the default) | `R-gateway`, `R-admin`, `R-worker` | `serve --role gateway`, `--role admin`, `--role worker`: two, one and one replicas |
| Deployment (`topology: single`) | `R` | `serve` with every role: the identical replicas of the [several-instances guide](replicas.md) |
| Services | `R-inference`, `R-admin` | ClusterIP by default, `sessionAffinity: None`, ports 8080 and 8081; none for the worker, none for the health port |
| Ingress, each off by default | `R-inference`, `R-admin` | Two independent objects, never one for both |
| Job, a Helm hook | `R-migrate` | `pre-install`: `migrate`; `pre-upgrade`: `migrate --rolling-only` (section 9); its own copy of the ConfigMap |
| NetworkPolicy | one per component and one for the job | On by default (section 8) |
| PodDisruptionBudget | one per component with more than one replica | `maxUnavailable: 1` |
| ServiceAccount | `R` | No token is mounted in any pod |
| ServiceMonitor, off by default | `R` | Scrapes the health port with the scrape token (section 6) |

**The chart creates no Secret** (section 3). It has no dependency and no CRD (the ServiceMonitor is created only when
you turn it on, and needs the Prometheus Operator's definition), and there is no operator.

**What you bring.**

- **PostgreSQL 16 to 19** with the four roles and a login user each, and the database, as the
  [database guide](database.md) says. The cluster does not need to host it; the chart does not install it.
- **Valkey 8 or 9**, with the ACL user of the [several-instances guide](replicas.md#2-the-counter-store): required with
  `topology: split` (a gateway without the worker role needs the shared counter store) and with any topology that runs
  more than one replica.
- **An ingress controller** that meets the ten requirements of the [load balancer guide](load-balancer.md) (section 7).
- **A key-encryption key**: a file made with `pandokos kek generate`, or a transit key in a key service
  ([vault guide](vault.md), [external key guide](external-key.md)).
- **The Secrets** of section 3, created before you install.
- A **CNI that enforces NetworkPolicy**, if you keep the policies on (section 8).

## 2. Supported versions, and how they move

| | |
|---|---|
| Kubernetes | The three newest minors: **1.35, 1.36 and 1.37**. The chart's `kubeVersion` is `>=1.35.0-0` and it uses only APIs that are `v1` in all three (`apps/v1`, `batch/v1`, `networking.k8s.io/v1`, `policy/v1`) |
| Helm | **4** (4.3.3 is the version the tests install with) and **3** (3.22.2, which the tests lint and render with, not install with) |
| What CI runs | The chart's render and lint tests on Helm 4 and Helm 3, and the cluster suite on kind with the oldest and the newest node image (1.35 and 1.37). 1.36 lies between the two and has no cluster of its own |

The tools and the node images are pinned in `test/kind/tools.lock` with checksums and digests, and
`sh test/kind/tools.sh` (`make chart-tools`) downloads them into `local/tools` and verifies them (section 11).

**How the range moves.** When kind ships a node image of a newer minor, one pull request moves the lock, the chart's
`kubeVersion`, this section and the history of ADR 0083 together; a repository test (`TestSupportedKubernetes`) fails
until it does. A minor leaves the range when it is no longer one of the three newest.

## 3. Secrets

The chart never renders a Secret: a values file would hold the contents and so would the release record that Helm
keeps. Every secret is a **reference**, the name of a Secret you created and the key in it, and the chart mounts it
read-only as a file under `/run/pandokos/secrets/<volume>/<key>` (mode 0440, group 65532) and names that path in the
configuration. A pod mounts **only the secrets of its role**: the owner's password exists only in the migration job's
pod. The `*_file` keys the chart mounts, the three listener addresses and `shutdown.readiness_delay` are managed by the
chart, and `helm template` fails with `config.<key> is set by the chart` when your `config` sets one.

The chart sets `security.strict_secret_files: true`: a process does not start when users other than the owner and the group
of a secret file can access it. The Secrets that the chart mounts pass. Give a Secret that you mount with `extraVolumes`
`defaultMode: 0440`, or turn the check off with `config.security.strict_secret_files: false`
([configuration reference](configuration.md#secret-files)).

| Secret (values) | Keys | Mounted in |
|---|---|---|
| `database.passwords.gateway`, `.admin`, `.worker` | `password` | the role of the same name |
| `database.passwords.owner` | `password` | the migration job only |
| `database.ca` (a Secret or a ConfigMap) | `ca.crt` | every role and the job |
| `kek.local` (`secret`, `key`; `unwrapKeys` for replaced versions) or `kek.transit` (token, or AppRole's role ID and secret ID, and a CA) | the key file, or the token files | every role; `kek.perRole.<role>` replaces the common values for a role, field by field: a common secret of another kind stays mounted, so clear it when a [move](external-key.md#5-moving-to-the-key-service) is over |
| `counterStore.password`, `.sentinelPassword`, `.ca` | `password`, `ca.crt` | gateway, worker (and `single`) |
| `tls.inference`, `tls.admin` | `tls.crt`, `tls.key` (a `kubernetes.io/tls` Secret) | gateway, admin |
| `auth.oidcClientSecret` | `client-secret` | admin |
| `telemetry.otlpHeaders` | `headers` | every role |
| `telemetry.scrapeToken` | `token` | every role (it is the health listener's token) |

Create each as a Secret from a file, so that no value appears on a command line or in a shell history:

```sh
kubectl create namespace pandokos
for r in gateway admin worker owner; do
  kubectl -n pandokos create secret generic pandokos-db-$r --from-file=password=./secrets/db_$r
done
kubectl -n pandokos create secret generic pandokos-db-ca --from-file=ca.crt=./pg-ca.pem
kubectl -n pandokos create secret generic pandokos-kek --from-file=kek=./secrets/kek
kubectl -n pandokos create secret generic pandokos-valkey --from-file=password=./secrets/valkey_password
kubectl -n pandokos create secret generic pandokos-valkey-ca --from-file=ca.crt=./valkey-ca.pem
kubectl -n pandokos create secret tls pandokos-tls-inference --cert=./inference.crt --key=./inference.key
(umask 077; openssl rand -hex 32 | tr -d '\n' > ./secrets/scrape_token)   # at least 32 bytes
kubectl -n pandokos create secret generic pandokos-scrape --from-file=token=./secrets/scrape_token
```

Keep a copy of the key-encryption key apart from the cluster and the database backups ([vault guide](vault.md)): the
Secret is a copy of it, not a backup. A change of a Secret does **not** roll the pods (section 9).

## 4. Installing

Write a values file. The smallest one for the default topology (the chart's `ci/split.yaml` is this, with the names
of its tests):

```yaml
database:
  passwords:
    gateway: {secret: pandokos-db-gateway, key: password}
    admin: {secret: pandokos-db-admin, key: password}
    worker: {secret: pandokos-db-worker, key: password}
    owner: {secret: pandokos-db-owner, key: password}
  ca: {secret: pandokos-db-ca, key: ca.crt}
kek:
  local: {secret: pandokos-kek, key: kek}
counterStore:
  password: {secret: pandokos-valkey, key: password}
  ca: {secret: pandokos-valkey-ca, key: ca.crt}
tls:
  inference: {secret: pandokos-tls-inference}
telemetry:
  scrapeToken: {secret: pandokos-scrape, key: token}
config:
  database: {address: postgres.example.internal:5432, name: pandokos}
  limits:
    store:
      kind: valkey
      valkey: {addresses: ["valkey.example.internal:6379"]}
```

`config` is the [Pandokos configuration file](configuration.md) as YAML, validated by Pandokos and not by the chart; the
schema of the other values is `deploy/helm/pandokos/values.schema.json`, which `helm install` and `helm lint` apply
(`additionalProperties: false` at every level but `config`, the resources and the scheduling fields). Every value is
commented in `values.yaml`. Then:

```sh
helm install pandokos oci://ghcr.io/pandokos/charts/pandokos@sha256:<digest> \
  --namespace pandokos --values values.yaml --wait --timeout 10m
```

**Which chart.** The chart has the version of the release that it runs: chart 1.2.3 runs the images 1.2.3. Take its digest
from the release page and verify it first ([container guide](container.md#verifying-a-release)). In place of the digest you can
name an exact version, `oci://ghcr.io/pandokos/charts/pandokos --version <version>`; the digest names one content, a version is a
tag. Without either, Helm takes the highest version that is not a pre-release. The second way is a checkout of the signed tag of the
release: `./deploy/helm/pandokos` in place of the address, here and in every command below.

**Run by digest.** Without `image.digest` the chart names the image by the tag of its `appVersion`, and a tag can be
moved. In production take the digest from the release page, verify it as the [container guide](container.md#verifying-a-release)
says, and set it: `image: {digest: "sha256:<digest>"}`. The digest then wins over the tag in every pod and in the
migration job.

**The migration job.** Before anything else is created, Helm runs the job `R-migrate` (hook `pre-install`): `pandokos
migrate` with the owner's password, which creates the schema. It has `backoffLimit: 0`, is deleted when it succeeds and
before the next one, and its pod has its own network policy that allows the database and DNS only. A job that fails
fails the install, and its log says why; fix it and install again. `migration.enabled: false` leaves the migration to
you.

**`init` is not a job.** Its output is a key, and a job's output is a pod log. Run it once with `kubectl exec` in the
administration pod, and the key is printed to your terminal only:

```sh
kubectl --namespace pandokos exec deploy/pandokos-admin -- /pandokos init
```

(with `topology: single` the Deployment is `deploy/pandokos`; `--admin-username` and the other flags are those of
[`init`](keys.md#first-run)). It connects with the administration role's credentials, as `init` does everywhere. The
chart's notes print the same command. Then create a tenant, a credential and a virtual key with the CLI as the
[keys guide](keys.md) says, through the administration Service or an ingress (section 7).

`pandokos config check --role gateway` (or `admin`, `worker`) validates a configuration as that process would, and the
chart's tests give the configuration of every `ci/` values file to it.

<a id="checking-with-a-new-version"></a>
**Checking the configuration of a cluster with a new version**, while the present one serves: copy a pod of the role, with the new
image and the check in place of `serve`, then read the log of the copy and delete it.

```sh
POD=$(kubectl -n pandokos get pod -l app.kubernetes.io/instance=pandokos,app.kubernetes.io/component=admin -o name | head -n 1)
kubectl -n pandokos debug "$POD" --copy-to=pandokos-config-check --profile=restricted --container=pandokos \
  --set-image=pandokos=ghcr.io/pandokos/pandokos@sha256:<digest> --attach -- /pandokos config check --role admin
kubectl -n pandokos logs pandokos-config-check --container pandokos
kubectl -n pandokos delete pod pandokos-config-check
```

Do it again with `gateway` and with `worker` in the two places. With `topology: single` the component is `single`, and there is no `--role`.
**The log must say `configuration OK`**; read its warnings too. `--attach` waits for the copy, but it can print nothing, and the exit status of
`kubectl debug` is not the one of the check. The copy has the mounts and the environment of the pod and none of its labels, so no Service sends it a call. The
check opens no connection. Kubernetes starts it again and again until you delete it. It reads the ConfigMap of the present chart: what the new
chart writes is in `helm template`.

## 5. Topologies: split and single, replicas, two workers

| | `topology: split` (the default) | `topology: single` |
|---|---|---|
| Deployments | `R-gateway` (2 replicas), `R-admin` (1), `R-worker` (1) | `R` (2 replicas): every role in each |
| Database credentials in a pod | One: the role's | The three runtime roles' |
| Counter store | Required: the gateway has no worker role, so `limits.store.kind: valkey` (`a gateway without the worker role needs the shared counter store` otherwise) | Valkey for more than one replica, as in the [replicas guide](replicas.md), and for an upgrade without an outage (with the memory store the Deployment is `Recreate`, section 6) |
| Network policies | One per role | One |
| Use it for | A cluster: scale the data plane alone, keep the administration API on its own, least privilege | The identical replicas of the previous guide, or one replica with the defaults |

Set `replicas` per component (`gateway.replicas`, `admin.replicas`, `worker.replicas`, `single.replicas`). Each
component takes `resources`, `nodeSelector`, `tolerations`, `affinity`, `topologySpreadConstraints`, extra volumes and
labels. A PodDisruptionBudget (`maxUnavailable: 1`) exists for a component with more than one replica.

**Two or more workers.** They share the work of the counters: every worker folds and rebases every tenant of an index that the
counter store keeps, under a lease per tenant, and serves the gateways' load requests, at most four at a time. Run one
worker to start; a second adds availability, not a different result. Each worker also passes over **every** tenant once a
minute for the usage rollup and over every organization for its job, so more than two only load the database
([performance guide](performance.md#7-sizing)). The gauge `pandokos_limits_workers` (reported by
every process that uses the counter store) is the number of live workers a process sees: alert on it at 0, because
then a request that needs its period counters loaded cannot be served ([section 10](#10-when-a-role-is-not-running)).
A gateway under `limits.on_store_failure: refuse` is not ready at its start until it has seen a worker, so start the
worker first or together.

### Autoscaling the gateway

In the `split` topology the chart can create a `HorizontalPodAutoscaler` for the gateway, off by default:

```yaml
gateway:
  resources:
    requests: {cpu: 500m}
  autoscaling:
    enabled: true
    minReplicas: 2
    maxReplicas: 6
    targetCPUUtilizationPercentage: 70
    # targetMemoryUtilizationPercentage: 80
    behavior: {}   # as autoscaling/v2 writes it, for example scaleDown.stabilizationWindowSeconds
```

The autoscaler targets the gateway's Deployment, which then carries no `replicas` (the autoscaler owns them, and a
`helm upgrade` does not reset them); `gateway.replicas` is not used. The budget of section 5 counts `minReplicas`. The
chart installs no metrics server: the cluster needs the metrics API, and a CPU target needs `gateway.resources.requests.cpu`
(a memory target, `gateway.resources.requests.memory`). The render fails, with a message that says why, for `topology:
single` (that process also runs the worker, which does not scale this way), for a `minReplicas` below 1 or above
`maxReplicas`, and for a target without its request. Only the gateway scales: the administration process and the worker
keep their replicas ([scaling a cell](cells.md#8-scaling-a-cell)).

**Behind a pooler, count the pods.** Each gateway pod can use 10 connections of the gateway user, each admin pod 10 of the
admin user and each worker pod 5 of the worker user (`database.<role>.max_connections`). With an autoscaler, count
`maxReplicas`, and one pod more during a roll-out. A pooler that is too small shows as `503 unavailable`
([database guide](database.md#how-large-the-pooler-must-be)).

**The administration process is not a member of the counter store**: it holds no connection to it, no credential for
it and no place in the registry ([replicas guide](replicas.md#11-roles)).

## 6. Probes, the health listener and the scrape token

Every pod serves a **health listener** on port 8082 (`listeners.health.address`, which the chart sets): plain HTTP,
`/healthz` and `/readyz` without a credential, `/metrics` with the scrape token. The kubelet probes it, because the
image has no shell for an exec probe and the worker has no other listener.

| Probe | Request | Timing |
|---|---|---|
| `startupProbe` | `GET /healthz` | every 5 s, `startup.allowanceSeconds` (150) divided by 5 failures: the wait on the key service at start |
| `livenessProbe` | `GET /healthz` | every 10 s, three failures |
| `readinessProbe` | `GET /readyz` | every 2 s, two failures, one success |

The gateway and the administration listeners keep their own `/healthz` and `/readyz`, which the ingress checks.

**Roll-out and stop.** Gateway and administration: `RollingUpdate`, `maxSurge: 1`, `maxUnavailable: 0`,
`minReadySeconds: 5`, and `terminationGracePeriodSeconds` equal to `shutdown.readinessDelay` + `shutdown.drain_timeout` +
`ledger.shutdown_flush_timeout` + 10 s (60 s with the defaults). There is **no `preStop` hook**: the image has no
shell, and `shutdown.readinessDelay` (10 s here, where the Compose reference uses 5) is the same wait inside the
process: `/readyz` answers 503 while the listeners keep accepting, so the removal of the endpoint, which travels from the
kubelet through the API server to the ingress controller with no bound the chart controls, happens before the listeners
stop. Worker: `maxSurge: 1`, `maxUnavailable: 1`, grace `ledger.shutdown_flush_timeout` + 21 s (31 s with the defaults); it has no
drain and no readiness delay (`/readyz` answers 503 at once and it has no traffic to keep accepting): it leaves the
store within 10 s of the signal. `topology: single` rolls like the gateway with the shared counter store (`limits.store.kind: valkey`); with
the memory store (the default) its strategy is `Recreate`: the old pods stop before the new ones start, because two
processes side by side would each count the limits alone and admit up to twice a quota. Every change of the pods is
then a short outage; use Valkey for one without.

**Metrics and the scrape token.** The ServiceMonitor scrapes the health listener with this token and needs no platform
key; a scraper of the administration listener uses a key of an account with the role `platform-metrics`. `telemetry.scrapeToken` names a Secret whose key holds a token of at least 32 bytes.
The chart sets `telemetry.metrics.prometheus: true` whenever a token is named (a `config.telemetry.metrics.prometheus` of your own wins), because without it the path answers 404 whatever the token. `GET /metrics` on 8082 needs `Authorization: Bearer <token>` and answers 404 when no token is set and 401 with a wrong
one; the token opens nothing else ([telemetry guide](telemetry.md#10-the-scrape-endpoint)). It travels in clear inside
the cluster: the network policy allows only the peers of `networkPolicy.metricsFrom` to reach port 8082. With
`telemetry.serviceMonitor.enabled: true` (and the Prometheus Operator's definitions installed) the chart renders a
headless Service for the health port and a ServiceMonitor that sends the token from that Secret; put the labels your
Prometheus selects on in `telemetry.serviceMonitor.labels`. Without Prometheus Operator, scrape the pods on 8082 with
the same bearer token.

## 7. Ingress

The chart renders Ingress objects when you ask (`ingress.inference.enabled`, `ingress.admin.enabled`): class,
annotations, hosts and TLS come from the values and are passed through; it writes no annotation of a controller. Two
objects, because the administration API is not for the networks the inference API is for.

**What an ingress must do.** The [load balancer guide](load-balancer.md#1-the-ten-requirements) has ten requirements.
On Kubernetes:

| # | Requirement | What holds it |
|---|---|---|
| 2, 6 | An active check on readiness; a drain | The readiness probe, the EndpointSlices that follow it and `shutdown.readinessDelay`. A controller that sends only to ready endpoints (most do) meets both; one that does not needs its own check on `/readyz` |
| 8 | The administration API on its own entry point and port, internal network only | Two Services, two Ingress objects, and `networkPolicy.adminFrom` (empty allows nobody); and `config.listeners.admin.trusted_proxies`, which **you** set (below) |
| 9 | No affinity | `sessionAffinity: None` on both Services; do not add an affinity annotation |
| 1, 3, 4, 5, 7, 10 | Fewest in flight; no buffering; timeouts at least 40 s to read a request and 10 m 30 s to answer; retry only a connection that could not be opened; the controller's own drain; forwarded headers | **The ingress controller's configuration**, which you write. The administration Ingress must not buffer either: the exports stream |

**What the CI Traefik does, and does not.** The cluster suite runs one controller: Traefik v3.8.3, the image the Compose
reference pins, as a DaemonSet (`test/kind/ingress`) with the Kubernetes Ingress provider. It is a throwaway setup,
not a recommendation, and it is **weaker than the load balancer guide in two ways you must know**:

- **Round robin, not fewest in flight (requirement 1).** Traefik's Kubernetes Ingress provider cannot set the balancing
  strategy (`p2c` needs Traefik's own resources, which the chart does not render) or the flush interval. So the suite
  balances by weighted round robin over the ready endpoints. It still flushes the server-sent events as they are
  written, because the provider flushes at once a response that is an event stream or has no length, which is what the
  product's streams are. For requirement 1 on a cluster, use a controller whose Ingress object can ask for it, or one
  that gives you its own resources (HAProxy `leastconn`, Traefik `p2c`), and write those yourself.
- **No verification of the pods' certificates inside the cluster.** The controller reaches pod addresses, which no
  certificate names, so its transport (`serversTransport`) sets `insecureSkipVerify: true` and does not check the
  gateway's certificate. The suite also calls the ingress without verification. This is acceptable for a throwaway
  cluster; for yours, either give the pods a certificate the controller can verify (a name it connects with, not the
  pod's address) and say so in its configuration, or end TLS at the controller and carry plain HTTP to the pods, inside a
  network you trust and a policy that limits it (the inference listener serves plain HTTP when `tls.inference.secret`
  is empty, with the warning the [TLS guide](tls.md) describes). In the suite the pod listener speaks TLS and the Service carries the annotation
  `traefik.ingress.kubernetes.io/service.serversscheme: https`.

What the suite sets, with the numbers of the requirements: timeouts of 40 s, 630 s and 630 s on the entry point and
5 s, 630 s and 90 s to the backend (4); a retry middleware of two attempts that reissues a request only when the
backend could not be contacted (5); an accept grace of 5 s and a drain of 45 s, with a pod grace of 60 s (7); the
administration Ingress off in the suite's inference scenario. Requirement 10 is the controller's default. The suite
proves that traffic through this ingress survives a roll-out of the chart; it does not prove requirement 1 or the
certificate check.

**The administration entry point.** Give `ingress.admin` its own host on an internal ingress class, set
`networkPolicy.adminFrom` to the controller of that class, and keep `/metrics` of the health listener off it. The chart
derives `auth.public_origin` from the first host of the administration Ingress when `config` does not set it, and sets
`listeners.admin.allow_plaintext: true` **only when `tls.admin.secret` is empty**, which means TLS ends at the ingress
and keys travel in clear between the ingress and the pod: the [TLS guide](tls.md) says what that costs. Set
`tls.admin.secret` to serve TLS from the pod.

Set `config.listeners.admin.trusted_proxies` to the network that the controller's pods connect to the administration pods
from: the chart cannot know it, and prints a warning after an installation or an upgrade that has the administration
Ingress without it.

```yaml
config:
  listeners:
    admin:
      trusted_proxies: [10.244.7.0/24]   # the controller's pods, and nothing wider
```

The throttle of the sign-in counts failures against the source address
([sign-in guide](sign-in.md#8-authpublic_origin-reverse-proxies-and-hsts)). Without the setting every browser has the
controller's address, and the failed sign-ins of one person lock the sign-in of everybody for a time. Whoever connects
from inside the network can write the address of the client, and clients inside it are counted as one, so do not name a
wider one than needed. The controller itself must see the client's address: behind a Service that hides it (`externalTrafficPolicy: Cluster` of a load balancer) every
client is one address again. A Service of type `LoadBalancer` for the administration pods, without an Ingress, must keep
it too.

**Certificate-bound tokens.** `tls.inference.requestClientCertificate: true` sets
`listeners.inference.tls.request_client_certificate`, a key the chart manages, in the gateway pods (and the `single`
pod): the listener asks callers for a client certificate and requires none. The certificate authorities are not chart
values and mount nothing: they are data, registered with each token issuer through the API
([certificate-bound tokens guide](certificate-bound-tokens.md)). The value schema refuses `true` without
`tls.inference.secret`: the handshake must end at the pod, so a certificate cannot pass an ingress that ends TLS. A
passthrough route is controller-specific (an annotation, an `IngressRouteTCP`, a Gateway API `TLSRoute`) or a
`Service` of type `LoadBalancer` that sends the TCP connection to the pods: the latter needs nothing but
`service.inference.type: LoadBalancer`, and the cloud's balancer passes TLS through. The chart's Ingress objects stay
L7. `ci/bound-tokens.yaml` is the example. A change of the value is a rolling restart.

## 8. Network policies

On by default (`networkPolicy.enabled`). A **CNI that enforces NetworkPolicy is yours**; a cluster that does not enforce
it ignores the objects and offers no isolation. Policies select pods by the chart's labels, and the job's pod by
`pandokos.io/release` and `component: migrate`.

| Component | Ingress | Egress |
|---|---|---|
| gateway | 8080 from `inferenceFrom`; 8082 from `metricsFrom` | DNS; `egress.database`; `egress.counterStore`; `egress.keyService`; `egress.collector`; the internet on 443 except the private ranges of `egress.internet.except` (providers, issuer keys, collectors of tenants); `egress.extra.gateway` |
| admin | 8081 from `adminFrom`; 8082 from `metricsFrom` | DNS; `database`; `keyService`; `collector`; the internet on 443 (OIDC, credential validation, price refresh); `extra.admin` |
| worker | 8082 from `metricsFrom` | DNS; `database`; `counterStore`; `keyService`; `collector`; the internet on 443 (webhooks, prices); `extra.worker` |
| migrate job | none | DNS; `database` |

**The peers you fill in.** An empty `inferenceFrom`, `adminFrom` or `metricsFrom` allows **nobody**: set them to the
namespace and pods of your ingress controllers and your Prometheus (`NetworkPolicyPeer` lists), and each `egress` list
to `[{to: [<peers>], ports: [<ports>]}]` for where PostgreSQL, Valkey, the key service and the collector are. In an egress
rule `to` is required and names at least one peer: the value schema refuses a rule without it, and a member it does not know. To allow
every address, write it: `to: [{ipBlock: {cidr: 0.0.0.0/0}}]`. Without `ports` a rule allows every port of its peers. The
default internet rule excludes the private ranges, `100.64.0.0/10` (the shared range of carriers, which some clusters give to
pods) and link-local, so a PostgreSQL on such an address needs its `egress.database` entry, and a provider on one an entry in
`egress.extra.gateway` and, because the administration API checks a credential against the provider, in `egress.extra.admin`:
`[{to: [{ipBlock: {cidr: 100.64.10.0/24}}], ports: [443]}]`. A list that you set in `egress.internet.except` replaces the
default one: write these ranges in it too. Example:

```yaml
networkPolicy:
  inferenceFrom: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: ingress}}}]
  adminFrom: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: ingress-internal}}}]
  metricsFrom: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: monitoring}}}]
  egress:
    database: [{to: [{ipBlock: {cidr: 10.20.0.0/24}}], ports: [5432]}]
    counterStore: [{to: [{ipBlock: {cidr: 10.20.1.0/24}}], ports: [6379]}]
```

The kubelet's probes come from the node. Most CNIs let them through a pod policy and some do not: when pods stay
unready after you turn policies on, check that first in your CNI's documentation. The cluster suite checks, from
another namespace, that the administration and health ports refuse and the inference port answers the ingress's
namespace only; it runs that test only when the cluster's CNI enforces policies (a control policy decides) and
records it as not run otherwise.

The optional [recognizer of personal data](recognizer.md#installing-it-with-the-chart) (`recognizer.enabled`) is a
sidecar on loopback and adds no flow that leaves the pod.

## 9. Upgrading

**A rolling minor.** `helm upgrade` runs the job `R-migrate` first (`pre-upgrade`), with `migrate --rolling-only`: it
applies the pending migrations while the old pods keep serving, if every one declares that the binary of the revision
in place may run on it ([upgrade guide](upgrade.md#versions-that-may-run-together)). The old pods log `schema ahead of
this binary` and stay ready; then the Deployments roll one pod at a time. The release page of each minor says whether
its upgrade rolls.

```sh
helm upgrade pandokos oci://ghcr.io/pandokos/charts/pandokos@sha256:<digest> \
  --namespace pandokos --values values.yaml --wait --timeout 15m
```

Read the release page, take the backups of the [upgrade guide](upgrade.md), and run `pandokos config check` with the new
binary against the current configuration before you start.

**A minor that does not roll.** When a pending migration declares its own version, the job exits **3** (`migration
refused`), the upgrade fails at the hook and **no pod has changed**. Then stop, migrate, start: scale the three
Deployments to zero, upgrade with the flag off, and the Deployments come back at the new image:

```sh
kubectl -n pandokos scale deployment --selector app.kubernetes.io/instance=pandokos --replicas=0
helm upgrade pandokos oci://ghcr.io/pandokos/charts/pandokos@sha256:<digest> \
  -n pandokos -f values.yaml --set migration.rollingOnly=false --wait
```

**If the job refuses with a list**, the upgrade fails at the hook, the schema has not changed and the Deployments are still
at zero. Read the list, then start the previous release again: scale each Deployment to its number of before (the same command
for `pandokos-admin` and `pandokos-worker`).

```sh
kubectl -n pandokos logs job/pandokos-migrate
kubectl -n pandokos scale deployment pandokos-gateway --replicas=<n>
```

The upgrades from v0.3 to v0.4 and from v0.7 to v1.0.0 are this one (for v1.0.0 do the
[steps before it](upgrade.md#before-v100) first). The cluster suite runs this path from the
chart and the image of the previous release. Afterwards check `kubectl get deployment`: each Deployment has its
`replicas` again, but for a gateway with the [autoscaler](#autoscaling-the-gateway). The chart writes no `replicas` for it, and an
autoscaler does nothing while a Deployment is at zero, so `helm upgrade` succeeds with no gateway pod. Start it yourself, with your
`minReplicas`:

```sh
kubectl -n pandokos scale deployment pandokos-gateway --replicas=2
```

The commands `upgrade status` and `upgrade complete` of the guide run in a pod of the administration role, before the
Deployments are scaled to zero and again after the upgrade:

```sh
kubectl -n pandokos exec deploy/pandokos-admin -- /pandokos upgrade status
kubectl -n pandokos exec deploy/pandokos-admin -- /pandokos upgrade complete
```

With `topology: single` the Deployment is `deploy/pandokos`, here and in the commands above.

**Going back.** `helm rollback pandokos <revision>` rolls the Deployments to the old image and runs **no** migration
job (the hooks are `pre-install` and `pre-upgrade`). Inside a rolling window that is a complete way back: the old
binary accepts the schema it already accepted. What it does not undo is in the [upgrade guide](upgrade.md#6-going-back):
the migrations stay applied, and rows the new version wrote in columns the old one does not read stay unread by it.
Past a migration that did not roll, going back is a restore of the backup, as the upgrade guide says.

**Going back with `helm upgrade` (a GitOps revert).** An upgrade to the old image runs the migration job with the
**old** binary, whose `migrate` is strict: it finds a ledger longer than its own, exits 1 and the upgrade fails at the
hook, changing no pod. Turn the job off for that upgrade, `helm upgrade` with the chart and the
values of before and `--set migration.enabled=false --wait`, or use `helm rollback`, which runs
no job. `migrate` itself stays strict: an old binary never migrates a schema newer than its own.

**A changed ConfigMap or Secret.** A change of the values that changes `R-config` rolls every Deployment (a
`checksum/config` annotation changes). A change of a **Secret** does not. The certificate and the key of a listener are read
again without a restart ([TLS guide](tls.md#the-listeners)); for any other Secret, restart the pods that must read it,

```sh
kubectl -n pandokos rollout restart deployment --selector app.kubernetes.io/instance=pandokos
```

A key rotation is this, in the order of the [vault guide](vault.md#6a-rotating-the-key): step 0 puts the new key in every
role's Secret and restarts everything before any pod wraps with it.

## 10. When a role is not running

| Missing | What happens | See |
|---|---|---|
| The worker | Counters in the store are enforced as before. A request that needs its counters loaded is refused at once (`503 unavailable`) once the last heartbeat reports no worker, or admitted `unverified` under `allow`. Folds, rebases, rollups, retention, deletions, re-wraps and event delivery wait. Running gateways stay ready; a gateway that restarts under `refuse` is not ready until it sees a worker | [failure reference, section 5b](../reference/failure-behaviour.md#5b-separate-roles) |
| The administration process | The administration API and the console are gone; the inference API serves | same |
| The gateway | The inference API is gone | same |
| Valkey | The rows of [section 1a](../reference/failure-behaviour.md#1a-the-counter-store) | same |

Signals: the gauge `pandokos_limits_workers`, the log lines `no worker is running`, `worker seen` and `waiting for a
worker`, and the readiness check `counter-loader` ([log reference](../reference/logs.md), [metrics
reference](../reference/metrics.md)). A pod that is not ready is not sent traffic: `kubectl describe pod` shows the
probe that fails and `kubectl logs` the reason.

## 11. Maintaining the tools' lock

`test/kind/tools.lock` pins, with the checksums of both architectures, Helm 4, Helm 3, kind, kubectl (a release of the
newest supported minor) and kubeconform, and the two node images by digest. `make chart-tools` runs `test/kind/tools.sh`,
which downloads each into `local/tools` and refuses one whose checksum differs; `make chart-lint` renders and lints the
chart with both Helms and validates every render against the Kubernetes schemas of the oldest and the newest supported
minor; `make test-kind K8S=oldest` (or `newest`) runs the cluster suite and needs the images of `make image next-image`.
`sh test/chart/registry.sh` publishes the chart as the release does, to a registry on the loopback address
(`docker compose -f test/chart/compose.yaml up -d --wait`), pulls it by digest and compares its render with that of the directory.
CI runs the chart job and the cluster job with the two legs. No GitHub Action is added for them: the same script serves
CI and a developer.

Every value of the lock is the output of a command, never typed by hand. To move a pin, run the commands of the script's
header and replace the version and its checksums together, then update this guide, the chart's `kubeVersion` and ADR 0083
for a change of minor; `TestSupportedKubernetes` and `TestKindInfra` fail until they agree.

## 12. A cell is a release

A [cell](cells.md) is one release of the chart with its own PostgreSQL database, its own counter-store prefix and its
own key-encryption key. A **silo** is a release whose values set `config.tenancy.pinned_organization` to the organization's ID
(and, if you wish, `config.tenancy.cell_name`); the keys pass through like any other `config` key, and the value
schema refuses a pin that is not an ID and any unknown key of `tenancy`. `ci/silo.yaml` is the example: the
database `pandokos_acme`, `limits.store.valkey.key_prefix: pandokos-acme`, the key-encryption key Secret
`pandokos-kek-acme`, and a placeholder organization ID that you replace. A pool is the release without the pin.

Install each cell in its own namespace, with its own Secrets, and give each release its own hosts (the
[bridge](cells.md#5-the-bridge) routes them). The chart renders nothing else for a silo: the same Deployments, Services
and policies. PostgreSQL privilege roles are cluster-wide, so two releases that use one PostgreSQL cluster share
those roles and their passwords; a silo that must be separate in the database too has a cluster of its own. An
organization arrives in a silo by a [move](organization-move.md), run with the commands of the image against the two
databases, or by creating it in the unpinned release first and then setting the pin (see the cells guide, section 4).
Until the organization is there the pinned release is ready and empty.

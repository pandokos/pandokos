# Cells: pool, silo and bridge

A **cell** is one installation of Pandokos: its processes, its PostgreSQL database, its counter store and its
key-encryption key. A cell belongs to whole organizations: it holds an organization with all its tenants, never part
of one. This guide is about the two tiers a cell can have, the key that makes a cell a silo, the bridge that sends the
callers of an organization to the cell that holds it, and how a cell scales. Moving an organization from one cell to
another is [its own guide](organization-move.md); tokens bound to client certificates are in the
[certificate-bound tokens guide](certificate-bound-tokens.md). The decisions are
[ADR 0095](../adr/0095-cells-belong-to-organizations-the-pin-and-the-move-of-an-organization.md), which amends
[ADR 0084](../adr/0084-the-pin-of-a-silo-cell-and-the-bridge.md) and
[ADR 0085](../adr/0085-moving-a-tenant-between-cells.md).

## 1. The pool and the silo

| Tier | What it holds | What makes it so |
|---|---|---|
| **Pool** | Many organizations and their tenants, separated by row-level security under the organization and the tenant the credential selected | Nothing: it is what every installation was before |
| **Silo** | One organization with all its tenants, in a database, a store prefix and a key-encryption key of its own, so that its data, its secrets and its load are separate from every other organization's | One key: `tenancy.pinned_organization` |

A silo is the same product with the same API. Nothing is licensed, built or switched on for it: the pin, the
database, the key and the edge are the whole difference. A platform can run one pool and any number of silos, or
silos only. A silo can hold several tenants, as long as they are the tenants of its organization: the organization
creates them there like anywhere else.

| Key | Variable | Meaning |
|---|---|---|
| `tenancy.pinned_organization` | `PANDOKOS_TENANCY_PINNED_ORGANIZATION` | The **ID** of the one organization this cell serves (the ID, not the name: a name can be changed and an ID cannot, and a moved organization keeps its ID). Empty: a pool cell. Every process of the cell, of any role, reads it, and so do `config check` and `organization-move` |
| `tenancy.cell_name` | `PANDOKOS_TENANCY_CELL_NAME` | A name for the cell: 1 to 63 lower-case letters, digits and hyphens. It is written in the start line, in the manifest of a move and in the audit rows of a move, so that two cells' logs can be matched. It is in no metric and no span |

Every process of a cell must have the same value; the keys are part of the settings that the instances
compare among themselves, so an instance that disagrees is reported like any other installation setting.

A process reads the pin once, before a listener opens, and never widens or changes it while it runs. The pin names an
organization only: the pin to a tenant of v0.4 was removed in v1.0.0, and a configuration that still has that key does
not start ([upgrade guide](upgrade.md#removed-in-v100)).

## 2. What the pin refuses

The pin is a statement that is independent of everything else: **this cell opens a transaction for the pinned
organization and its tenants and for no other**, whatever a credential, a token issuer, a platform administrator or a
bug says. It is enforced in four
places, the first being the guarantee and the other three making the refusal an answer a caller understands.

| Guard | Where | What a caller sees |
|---|---|---|
| `store` | The type every tenant and organization transaction goes through, below every caller: the request pipeline, the administration listener and every job of the worker | Nothing the caller can name: the code that asked gets an error it does not expect (a `500`, a failed step of a job, an error line) |
| `authn` | Authentication, after any mechanism (a key, a token or a sign-in) has produced a principal of a tenant or an organization that is not the pin's | At the inference listener `401`, in the family's `unauthenticated` error, exactly as for a key that does not exist. At the administration listener `unauthenticated`. The reason, `tenant_not_pinned`, is in the logs and the metrics, never in the answer, and nothing is written in the other tenant's audit log |
| `admin` | The administration server, for every route whose path names another organization or a tenant of another organization, for every principal | `404`, as for one that does not exist |
| `create` | `createOrganization` (always), `createOrganizationTenant` of an organization that is not the pin's | `409` with the problem code `cell_pinned`, before anything is created |

What the pin allows: a tenant, when the database says it belongs to the pinned organization (the store asks, below every
caller, and remembers a positive answer for the life of the process, because a tenant never changes organization; a
negative answer is never remembered, so a tenant the organization has just created is served at once); the pinned
organization, decided without the database; `createOrganizationTenant` by the pinned organization. Platform
principals, platform-scope routes and the lookup of a key are not tenants and pass: a platform administrator of a silo
lists the silo's one organization and nothing else. A database that cannot answer the question is an error of the store,
never a pass.

Each refusal increments the counter `pandokos.cell.refusals` with the attribute `pandokos.cell.guard` (`store`,
`authn`, `admin` or `create`) and writes the line `tenant refused by the cell pin` at warn level, at most one a
minute for each guard, with the field `guard` and the request ID where there is one. Neither carries a tenant: a
silo says that it refused someone, not whom ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)).
A steady stream of `store` refusals means that something runs for another tenant (a job, a restored backup): look
at the next section.

## 3. At start, and while running

Every process of a pinned cell, of any role, counts what its database holds outside the pin after the schema check
and before it opens a listener or registers a job. It counts **every tenant that is not of the pinned organization and
every organization but the pinned one, in any state**: the kept records of a deleted tenant or organization are another
customer's data at rest, and a database that holds them is not a silo.

- **More than none, at start.** The line `pinned cell holds other tenants` (error, field `other_tenants`) and exit
  code 1. This is what happens to a pool backup restored by mistake into a cell that is pinned: it does not start.
- **None, or only the pinned organization and its tenants.** The process starts and writes `cell tier` (info; `tier` is
  `silo` or `pool`, `cell` is `tenancy.cell_name`). A silo whose organization has not arrived yet is an empty cell that
  can only receive that organization.
- **While running**, the job `cell-pin-check` (every role, every 60 seconds, first at start) repeats the count. While
  it finds another tenant the line `pinned cell holds other tenants` is written at each run, the gauge
  `pandokos.cell.other_tenants` shows how many, and the readiness check `cell` fails: `/readyz` answers `503`, so a
  platform takes the instance out of rotation, until the count is zero again. The pin keeps refusing the other
  tenant meanwhile. A database error leaves the last verdict as it was.

A silo does not delete or hide what it finds: removing the other organization or tenant is for an operator, with the
[tenant deletion](tenant-deletion.md) procedure or by [moving it](organization-move.md) to its own cell.
The metric and the lines are in the [metrics](../reference/metrics.md) and [log](../reference/logs.md) references.

## 4. How a silo gets its organization

No route creates an organization with an ID the caller chooses (IDs are the database's), and a pinned cell refuses
`createOrganization` altogether (`409`, `cell_pinned`). The pinned organization creates its tenants in the silo like any
organization does. A silo's organization arrives in one of two ways.

1. **A move.** The organization and its tenants are moved in from the pool (or from another silo) with
   [`pandokos organization-move`](organization-move.md), which keeps their IDs, keys and history. This is the way for
   an organization that exists. The silo is started with the pin set from the beginning
   (`tenancy.pinned_organization`): it is empty and accepts only that organization.
2. **An organization created in the silo.** Start the cell **without** the pin, create the organization
   (`pandokos organization create`) and its tenants, set `tenancy.pinned_organization` to the ID that the creation
   returned and restart the cell. Nothing but that organization may be created in between: the next start counts.

The silo needs its own database (the one other tenants' rows are not in), its own counter store or key prefix
(`limits.store.valkey.key_prefix`), and its own key-encryption key, because a key-encryption key that wrapped the
data keys of other tenants would defeat the point. The chart renders it as a release of its own
([Kubernetes guide](kubernetes.md#12-a-cell-is-a-release)); with Compose it is a second project.

**Two things a cell shares with its neighbours unless you separate them.** PostgreSQL privilege roles
(`pandokos_gateway`, `pandokos_owner` and the others) are **cluster-wide**: two cells in one PostgreSQL cluster
share those roles and their passwords, even though their databases are separate. A silo that must be separate
from the pool in the database as well has its own PostgreSQL cluster; two cells in one cluster are separate by
the database's walls only, which is a choice to make knowingly. Likewise a counter store shared by two cells is
separated by key prefix alone.

## 5. The bridge

A bridge is what routes the callers of an organization to the organization's cell. The product's part in it is the pin
and an identical API in every tier; the rest is an edge the platform operates. The unit it routes is the organization:
every tenant of an organization is reached through the organization's hosts, and the organization named at sign-in
([a sign-in provider of an organization](sign-in.md#9b-the-provider-of-an-organization) included) must be one the cell
behind the host holds.

1. **Two host names per organization that has a cell of its own**, one for the inference API and one for the
   administration API, and the hosts of the pool for every other organization: `globex.api.example` and
   `globex.admin.example` to the silo of Globex, `acme.api.example` and `acme.admin.example` (or the pool's own hosts)
   to the pool. The people and callers of an organization are given the hosts of its cell.
2. **An edge that maps a host to a cell's load balancer.** It can be DNS alone (the host resolves to the cell) or a
   proxy with a host map. The edge decides by host name only: it never reads a credential, and a credential
   cannot be routed on (a virtual key is opaque; a token would have to be trusted before it is verified). Routing
   by a header that the caller sets is not offered either: an unmodified provider SDK cannot send one.
3. **Each cell behind the edge as the [load balancer guide](load-balancer.md) requires**: no buffering, the
   timeouts, the readiness probe. For certificate-bound tokens the edge passes TLS through to the cell by server name (see
   section 6).
4. **A wrong route fails closed.** A credential presented to a cell that does not hold its tenant is unknown there:
   `401`. Nothing tells the caller which cell would have accepted it.

Because the API is the same in every tier, an organization moved to a silo changes host and nothing else: the SDKs, the
keys and the code are the same. The one difference the pin makes is the creation of organizations (`409`,
`cell_pinned`) and the routes of organizations and tenants the cell does not hold (`404`).

### The reference

`deploy/compose/bridge/` holds a reference to read, not a deployment: [`deploy/compose/bridge/haproxy.cfg`](../../deploy/compose/bridge/haproxy.cfg),
[`deploy/compose/bridge/hosts.map`](../../deploy/compose/bridge/hosts.map), which maps the two hosts of each of two
organizations, one in the pool and one in a silo, and its
[`deploy/compose/bridge/README.md`](../../deploy/compose/bridge/README.md). It is written for the HAProxy image the
[replicas reference](load-balancer.md#2-the-reference) already pins, and the compose suite checks that image accepts
it (`haproxy -c`) and that, in each frontend, a host of the map reaches its backend, any other host the pool.

- The frontend `https` ends TLS, reads the `Host` header, looks it up in `hosts.map` and sends the request to the
  backend the map names, to `pool` when the host is not listed. Keys and tokens go this way. The hop to the cell is
  TLS again, as from the [replicas reference](load-balancer.md#4-behind-tls-and-the-entry-points) to its instances:
  the edge connects to the cell's load balancer on 8080 and verifies its certificate with the cells' certificate
  authority and the cell's name (`ssl verify required ca-file ... verifyhost ... sni ...`), and the readiness check
  goes the same way. The requests carry keys, tokens and prompts; do not run this hop in plaintext.
- The frontend `passthrough` is in TCP mode: it reads the server name of the TLS hello and sends the connection,
  untouched, to the backend of that name with the suffix `-tls`. Those backends name a port of their own at the
  cell, 9443: a TCP entry of the cell's load balancer that sends the connection to the gateways' inference listener,
  which asks for client certificates. The handshake is with the cell's gateway, which is why certificate-bound tokens
  can use it (section 6); the port of the `https` backends would not do, because TLS ends at the cell's load balancer
  there.
- The two frontends carry inference only, because the port of their backends is the inference entry point of a cell. An
  administration host that reaches them finds no administration API there. The administration API enters a cell at 8081,
  on an internal network ([requirement 8](load-balancer.md#1-the-ten-requirements)): give the edge a third frontend, bound to an
  address of the internal network, that looks the host up in the same map and adds a suffix, as `passthrough` does (for example
  `-admin`), and one backend with that suffix for each cell, to its port 8081. Do not add the administration backends to
  the frontend `https`: it is open to the callers of inference. In each cell, `listeners.admin.trusted_proxies` names the
  network of the cell's load balancer **and** the address of the edge, exact and nothing wider. With the first alone every
  person has the edge's address, and the failed sign-ins of one lock everybody.
- The log holds the method and the path of a request, and not its query.
- No certificate or key is in the directory: the configuration names the paths of two files that you mount, the
  edge's certificate with its key and the certificate authority of the cells' certificates.

The same edge can run with DNS only. A cell is reached at `globex.cells.example.internal` as the `server` lines say;
adapt the names (the cell's certificate must hold the name the lines verify), the certificates and the map to your
domain, and add a backend and its `-tls` twin for each cell.

### The cut-over of an organization

When an organization is moved ([move guide](organization-move.md)): bring the cell up with the pin, move the data, add
the organization's two hosts to the map (or point their DNS names at the silo), resume the organization and its
tenants at the silo, and check one request through the edge before you release the source. Until the hosts change the
callers reach the pool, where the suspended tenants answer as a suspended tenant does; after it they reach the silo.
Keep the pool's host routing for the old callers as long as they use it: a key that reaches the pool after the move is
unknown there (`401`), because the organization has left.

## 6. Certificate-bound tokens through a bridge

TLS must end at Pandokos for a client certificate to count: a certificate-bound token is checked against the
certificate of the connection the cell ended, and a proxy that ends TLS and opens its own connection presents its own
certificate, so every bound token would be refused as `certificate_missing` or `certificate_mismatch`
([certificate-bound tokens guide](certificate-bound-tokens.md#2-before-you-start)). For bound tokens, the edge passes
the TLS connection through by server name, as the `passthrough` frontend of the reference does, or the callers reach
the cell directly. A platform that wants an L7 entry for keys and unbound tokens and a passthrough entry for bound
tokens runs both onto the same cells, the second on a host of its own at the edge and on a port of its own at the
cell: the cell's entry for it passes TLS through to the gateways as well, and the gateways' inference listener asks
for client certificates (`listeners.inference.tls.request_client_certificate`).

## 7. Checking it

| To see | Look at |
|---|---|
| The tier a process thinks it is | the line `cell tier` at start |
| A refusal by the pin | `pandokos.cell.refusals` by `pandokos.cell.guard`, and `tenant refused by the cell pin` |
| Another organization or tenant in a silo | `pinned cell holds other tenants`, `pandokos.cell.other_tenants` above 0, `/readyz` `503` |
| A route that sends an organization to the wrong cell | a `401` at the cell that does not hold the tenant, with the reason `unknown_key` in its log (`tenant_not_pinned` when the cell holds rows of that tenant, which it should not) |
| The routing at the edge | one request per host through the edge, answered by the cell you expect (the `cell` field of `cell tier`, if you named the cells) |

The tests are `TestPinnedStartRefusesOtherTenants`, `TestPinCheckWhileRunning` and, across two cells and an edge,
`TestSiloRejectsAnotherTenantsCredential` and `TestSameContractInEveryTier` of `test/cells`.

## 8. Scaling a cell

A cell grows in three ways, and each has a limit that tells you when the next is due.

**More gateways behind the load balancer.** The gateway is stateless: every instance of a cell serves every tenant of
the cell, and the counters that limits need are shared through the counter store ([replicas guide](replicas.md),
[load balancer guide](load-balancer.md)). Add replicas (`gateway.replicas` in the chart, more instances in a Compose
project) when the CPU of the gateways is the bottleneck and the latency of the requests, not of the providers, grows.
On Kubernetes the chart can add them for you: set `gateway.autoscaling.enabled` to `true` (the `split` topology only) and
the chart renders a `HorizontalPodAutoscaler` for the gateway with `gateway.autoscaling.minReplicas` (2),
`maxReplicas` (6) and a CPU target of `targetCPUUtilizationPercentage` (70), optionally a memory target and a
`behavior` for the speed of scaling. It needs a metrics API in the cluster (the chart installs none) and a CPU request on
the gateway (`gateway.resources.requests.cpu`); `gateway.replicas` is not used while the autoscaler is on, and the
disruption budget counts `minReplicas`. Details are in the [Kubernetes guide](kubernetes.md#autoscaling-the-gateway).

**What bounds a cell.** Two things do not scale with more gateways: the database and the counter store.

| What | The sign | The answer |
|---|---|---|
| PostgreSQL | connections near the pooler's limit, the write latency of the ledger, replication lag | a bigger instance, a pooler in front ([database guide](database.md)), partitions of the ledger already by month; beyond that, another cell |
| The counter store | its latency in `pandokos.limits.store` instruments, the store `degraded` ratio | a bigger instance, or a Sentinel or cluster setup ([replicas guide](replicas.md)); a store of its own for each cell |
| One worker | background work waiting on a reschedule | nothing to scale: **one worker runs the jobs, with a standby** that takes over; more worker pods are for availability, not for speed, and each passes over every tenant each minute ([performance guide](performance.md#7-sizing)) |

**When to add a cell, and when to move an organization to a silo.** Add a pool cell when the pool's database or counter
store reaches its limit and no organization stands out: new organizations are created in the new cell and the old one
keeps what it has. Move an organization to a silo ([move guide](organization-move.md)) when one organization is the
load, or must be separate from the others (its own database, store and key-encryption key), or leaves a pool that is
being retired. A silo is a cell like another: it scales by the same three ways. Moving an organization is an outage for
it, so choose the cell at creation when you know.

What is not scaled: the number of cells has no limit in the product, but each one is a release you operate
([Kubernetes guide](kubernetes.md#12-a-cell-is-a-release)) with its own migrations, upgrade and keys.

# Cells: pool, silo and bridge

A **cell** is one installation of Pandokos: its processes, its PostgreSQL database, its counter store and its
key-encryption key. This guide is about the two tiers a cell can have, the key that makes a cell a silo, and the
bridge that sends each tenant's callers to the cell that holds the tenant. Moving a tenant from one cell to another
is [its own guide](organization-move.md); tokens bound to client certificates are in the [certificate-bound tokens guide](certificate-bound-tokens.md). The decisions
are [ADR 0084](../adr/0084-the-pin-of-a-silo-cell-and-the-bridge.md) and
[ADR 0085](../adr/0085-moving-a-tenant-between-cells.md).

## 1. The pool and the silo

| Tier | What it holds | What makes it so |
|---|---|---|
| **Pool** | Many tenants, separated by row-level security under the tenant the credential selected | Nothing: it is what every installation was before |
| **Silo** | One tenant, in a database, a store prefix and a key-encryption key of its own, so that its data, its secrets and its load are separate from every other tenant's | One key: `tenancy.pinned_tenant` |

A silo is the same product with the same API. Nothing is licensed, built or switched on for it: the pin, the
database, the key and the edge are the whole difference. A platform can run one pool and any number of silos, or
silos only.

| Key | Variable | Meaning |
|---|---|---|
| `tenancy.pinned_tenant` | `PANDOKOS_TENANCY_PINNED_TENANT` | The **ID** of the one tenant this cell serves (the ID, not the name: a name can be changed and an ID cannot, and a moved tenant keeps its ID). Empty: a pool cell. Every process of the cell, of any role, reads it, and so do `config check` and `tenant-move` |
| `tenancy.cell_name` | `PANDOKOS_TENANCY_CELL_NAME` | A name for the cell: 1 to 63 lower-case letters, digits and hyphens. It is written in the start line, in the manifest of a move and in the audit rows of a move, so that two cells' logs can be matched. It is in no metric and no span |

Every process of a cell must have the same value; the two keys are part of the settings that the instances
compare among themselves, so an instance that disagrees is reported like any other installation setting.

## 2. What the pin refuses

The pin is a statement that is independent of everything else: **this cell opens a transaction for one tenant and
no other**, whatever a credential, a token issuer, a platform administrator or a bug says. It is enforced in four
places, the first being the guarantee and the other three making the refusal an answer a caller understands.

| Guard | Where | What a caller sees |
|---|---|---|
| `store` | The type every tenant transaction goes through, below every caller: the request pipeline, the administration listener and every job of the worker | Nothing the caller can name: the code that asked gets an error it does not expect (a `500`, a failed step of a job, an error line) |
| `authn` | Authentication, after any mechanism (a key or a token) has produced a principal of a tenant | At the inference listener `401`, in the family's `unauthenticated` error, exactly as for a key that does not exist. At the administration listener `unauthenticated`. The reason, `tenant_not_pinned`, is in the logs and the metrics, never in the answer, and nothing is written in the other tenant's audit log |
| `admin` | The administration server, for every tenant-scoped route whose path names another tenant, for every principal | `404`, as for a tenant that does not exist |
| `create` | `createOrganization`, `createOrganizationTenant` | `409` with the problem code `cell_pinned`, before anything is created |

Platform principals, platform-scope routes and the lookup of a key are not tenants and pass: a platform
administrator of a silo lists the silo's one tenant and nothing else. A token of a platform-level issuer that
asserts another tenant is refused at `authn`.

Each refusal increments the counter `pandokos.cell.refusals` with the attribute `pandokos.cell.guard` (`store`,
`authn`, `admin` or `create`) and writes the line `tenant refused by the cell pin` at warn level, at most one a
minute for each guard, with the field `guard` and the request ID where there is one. Neither carries a tenant: a
silo says that it refused someone, not whom ([ADR 0055](../adr/0055-operational-telemetry-holds-no-tenant-data.md)).
A steady stream of `store` refusals means that something runs for another tenant (a job, a restored backup): look
at the next section.

## 3. At start, and while running

Every process of a pinned cell, of any role, counts the tenants of its database after the schema check and
before it opens a listener or registers a job. It counts **every tenant but the pinned one, in any state**: the
kept records of a deleted tenant are another tenant's data at rest, and a database that holds them is not a silo.

- **More than none, at start.** The line `pinned cell holds other tenants` (error, field `other_tenants`) and exit
  code 1. This is what happens to a pool backup restored by mistake into a cell that is pinned: it does not start.
- **None, or only the pinned tenant.** The process starts and writes `cell tier` (info; `tier` is `silo` or
  `pool`, `cell` is `tenancy.cell_name`). A silo whose tenant has not arrived yet is an empty cell that can only
  receive that tenant.
- **While running**, the job `cell-pin-check` (every role, every 60 seconds, first at start) repeats the count. While
  it finds another tenant the line `pinned cell holds other tenants` is written at each run, the gauge
  `pandokos.cell.other_tenants` shows how many, and the readiness check `cell` fails: `/readyz` answers `503`, so a
  platform takes the instance out of rotation, until the count is zero again. The pin keeps refusing the other
  tenant meanwhile. A database error leaves the last verdict as it was.

A silo does not delete or hide what it finds: removing the other tenant is for an operator, with the
[tenant deletion](tenant-deletion.md) procedure or by [moving it](organization-move.md) to its own cell.
The metric and the lines are in the [metrics](../reference/metrics.md) and [log](../reference/logs.md) references.

## 4. How a silo gets its tenant

No route creates a tenant with an ID the caller chooses (IDs are the database's), and a pinned cell refuses
`createOrganization` and `createOrganizationTenant` altogether. A silo's tenant arrives in one of two ways.

1. **A move.** The organization and its tenants are moved in from the pool (or from another silo) with
   [`pandokos organization-move`](organization-move.md), which keeps its ID, its keys and its history. This is the way for a
   tenant that exists. The silo is started with the pin set from the beginning: it is empty and accepts only that
   organization (`tenancy.pinned_organization`).
2. **A tenant created in the silo.** Start the cell **without** the pin, create the organization (`pandokos organization create`) and then the tenant in it, set
   `tenancy.pinned_tenant` to the ID that the creation returned and restart the cell. Nothing but that tenant may
   be created in between: the next start counts.

A cell pinned to a tenant reaches only that tenant's organization (`cell_pinned` for any other) and creates no
organization; the tenant of a silo has an organization of its own in that cell's database, created by adoption when the
tenant is moved in. Pinning a cell to an organization comes with sprint 13.4.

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

A bridge is what routes a tenant's callers to the tenant's cell. The product's part in it is the pin and an
identical API in every tier; the rest is an edge the platform operates.

1. **One host name per siloed tenant**, for the inference API and for the administration API, and one for the pool:
   `acme.llm.example.com` and `acme.admin.llm.example.com` to the silo, `llm.example.com` and
   `admin.llm.example.com` to the pool. A tenant's callers and administrators are given the host of their cell.
2. **An edge that maps a host to a cell's load balancer.** It can be DNS alone (the host resolves to the cell) or a
   proxy with a host map. The edge decides by host name only: it never reads a credential, and a credential
   cannot be routed on (a virtual key is opaque; a token would have to be trusted before it is verified). Routing
   by a header that the caller sets is not offered either: an unmodified provider SDK cannot send one.
3. **Each cell behind the edge as the [load balancer guide](load-balancer.md) requires**: no buffering, the
   timeouts, the readiness probe. For certificate-bound tokens the edge passes TLS through to the cell by server name (see
   section 6).
4. **A wrong route fails closed.** A credential presented to a cell that does not hold its tenant is unknown there:
   `401`. Nothing tells the caller which cell would have accepted it.

Because the API is the same in every tier, a tenant moved to a silo changes host and nothing else: the SDKs, the
key and the code are the same. The one difference the pin makes is the creation of organizations and tenants (`409`, `cell_pinned`) and the
routes of tenants the cell does not hold (`404`).

### The reference

`deploy/compose/bridge/` holds a reference to read, not a deployment: [`deploy/compose/bridge/haproxy.cfg`](../../deploy/compose/bridge/haproxy.cfg),
[`deploy/compose/bridge/hosts.map`](../../deploy/compose/bridge/hosts.map) and its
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
- No certificate or key is in the directory: the configuration names the paths of two files that you mount, the
  edge's certificate with its key and the certificate authority of the cells' certificates.

The same edge can run with DNS only. A cell is reached at `acme.cells.example.internal` as the `server` lines say;
adapt the names (the cell's certificate must hold the name the lines verify), the certificates and the map to your
domain, and add a backend and its `-tls` twin for each cell.

### The cut-over of a tenant

When a tenant is moved ([move guide](organization-move.md)): bring the cell up with the pin, move the data, add the
tenant's host to the map (or point its DNS name at the silo), resume the tenant at the silo, and check one
request through the edge before you release the source. Until the host changes the callers reach the pool, where
the suspended tenant answers as a suspended tenant does; after it they reach the silo. Keep the pool's host
routing for the tenant's old callers as long as they use it: a key that reaches the pool after the move is unknown
there (`401`), because the tenant has left.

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
| Another tenant in a silo | `pinned cell holds other tenants`, `pandokos.cell.other_tenants` above 0, `/readyz` `503` |
| A route that sends a tenant to the wrong cell | a `401` at the cell that does not hold the tenant, with the reason `unknown_key` in its log (`tenant_not_pinned` when the cell holds rows of that tenant, which it should not) |
| The routing at the edge | one request per host through the edge, answered by the cell you expect (the `cell` field of `cell tier`, if you named the cells) |

The tests are `TestPinnedStartRefusesOtherTenants`, `TestPinCheckWhileRunning` and, across two cells and an edge,
`TestSiloRejectsAnotherTenantsCredential` and `TestSameContractInEveryTier` of `test/cells`.

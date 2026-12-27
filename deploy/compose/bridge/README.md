# Reference edge for a bridge

This directory is a reference to read, not a deployment. It shows an edge that routes by host name to the cells of
a platform: one inference host and one administration host for each organization of a cell, the pool for every other host. The guide is
[docs/operations/cells.md](../../../docs/operations/cells.md).

| File | What it is |
|---|---|
| `haproxy.cfg` | Two frontends. `https` ends TLS (keys and tokens): it looks the `Host` header up in `hosts.map` and sends the request to the backend the map names, to the backend `pool` when the host is not there, in TLS again to the cell's load balancer (port 8080), whose certificate it verifies with the cells' authority and the cell's name. `passthrough` is in TCP mode: it reads the server name of the TLS hello and sends the connection, untouched, to the backend of that name with the suffix `-tls`, which names the cell's passthrough entry (port 9443, a port of its own), so the handshake, and the client certificate, reach the cell's gateway |
| `hosts.map` | One `host backend` pair a line. The backends are the ones of `haproxy.cfg` |

The two frontends carry inference only. `hosts.map` names the administration hosts too, because it says which cell holds
an organization, but the administration API enters a cell at an entry point of its own (8081, on an internal network):
add a frontend for it, bound to an address of the internal network, and one backend for each cell to that port. The guide
says how.

Rules the reference keeps: the edge decides by host name only; it reads no credential and no header that the caller
sets to choose a cell; a wrong route ends in a `401` at the cell, which says nothing about which cell would have
accepted the credential. No request crosses a hop in clear: `https` ends the caller's TLS and opens its own TLS
connection to the cell, verified (`ssl verify required ca-file ... verifyhost ... sni ...`, the health check
included, as the [replicas reference](../replicas/haproxy/haproxy.cfg) does to its instances), and `passthrough` never
ends TLS. The certificates and the key are not here: `haproxy.cfg` names the paths of two files that you mount,
`/usr/local/etc/haproxy/certs/edge.pem` (the edge's certificate, then its key) and
`/usr/local/etc/haproxy/certs/cells-ca.pem` (the certificate authority of the cells' certificates).

To adapt it: a backend (and its `-tls` twin) for each silo cell, the addresses of the cells' load balancers in the
`server` lines (the name in `verifyhost`, `sni` and `check-sni` is the one the cell's certificate holds), two lines in
`hosts.map` (inference and administration) for each organization that lives in a silo cell, the certificate of your own domain and the authority of the cells'.
Each cell has two entry points: one that ends TLS and starts it again to the instances (8080, the
[replicas reference](../replicas/haproxy/haproxy.cfg)), for `https`, and a TCP one that sends the connection untouched to the
gateways' inference listener, which asks for client certificates
(`listeners.inference.tls.request_client_certificate`), for `passthrough` (9443). A certificate counts only where
TLS ends at the gateway, so the passthrough cannot use the first.

To check a change: with the image already pinned in
[`deploy/compose/replicas/compose.haproxy.yaml`](../replicas/compose.haproxy.yaml),

```sh
docker run --rm \
  -v "$PWD/deploy/compose/bridge/haproxy.cfg:/usr/local/etc/haproxy/haproxy.cfg:ro" \
  -v "$PWD/deploy/compose/bridge/hosts.map:/usr/local/etc/haproxy/hosts.map:ro" \
  -v "$PWD/edge.pem:/usr/local/etc/haproxy/certs/edge.pem:ro" \
  -v "$PWD/cells-ca.pem:/usr/local/etc/haproxy/certs/cells-ca.pem:ro" \
  "$(sed -n 's/^ *image: \(haproxy:[^ ]*\) *$/\1/p' deploy/compose/replicas/compose.haproxy.yaml)" \
  haproxy -c -V -f /usr/local/etc/haproxy/haproxy.cfg
```

The suite `make test-compose` (`test/compose/bridge_test.go`) runs that check and the routing cases of both
frontends against stub backends that serve TLS: the `https` backends are reached in TLS with their certificate
verified (one from another authority is refused), and the `-tls` backends see the caller's client certificate.

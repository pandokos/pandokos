# Reference edge for a bridge

This directory is a reference to read, not a deployment. It shows an edge that routes by host name to the cells of
a platform: one host per siloed tenant, the pool for every other host. The guide is
[docs/operations/cells.md](../../../docs/operations/cells.md).

| File | What it is |
|---|---|
| `haproxy.cfg` | Two frontends. `https` ends TLS (keys and tokens): it looks the `Host` header up in `hosts.map` and sends the request to the backend the map names, to the backend `pool` when the host is not there. `passthrough` is in TCP mode: it reads the server name of the TLS hello and sends the connection, untouched, to the backend of that name with the suffix `-tls`, so the handshake, and the client certificate, are the cell's |
| `hosts.map` | One `host backend` pair a line. The backends are the ones of `haproxy.cfg` |

Rules the reference keeps: the edge decides by host name only; it reads no credential and no header that the caller
sets to choose a cell; a wrong route ends in a `401` at the cell, which says nothing about which cell would have
accepted the credential. The certificate and its key are not here: `haproxy.cfg` names the path of one file,
`/usr/local/etc/haproxy/certs/edge.pem` (certificate, then key), that you mount.

To adapt it: a backend (and its `-tls` twin) for each silo cell, the addresses of the cells' load balancers in the
`server` lines, a line in `hosts.map` for each host of each siloed tenant, and the certificate of your own domain.

To check a change: with the image already pinned in
[`deploy/compose/replicas/compose.haproxy.yaml`](../replicas/compose.haproxy.yaml),

```sh
docker run --rm \
  -v "$PWD/deploy/compose/bridge/haproxy.cfg:/usr/local/etc/haproxy/haproxy.cfg:ro" \
  -v "$PWD/deploy/compose/bridge/hosts.map:/usr/local/etc/haproxy/hosts.map:ro" \
  -v "$PWD/edge.pem:/usr/local/etc/haproxy/certs/edge.pem:ro" \
  "$(sed -n 's/^ *image: \(haproxy:[^ ]*\) *$/\1/p' deploy/compose/replicas/compose.haproxy.yaml)" \
  haproxy -c -V -f /usr/local/etc/haproxy/haproxy.cfg
```

The suite `make test-compose` (`test/compose/bridge_test.go`) runs that check and a routing case with two stub
backends.

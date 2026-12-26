# TLS

Both listeners can serve TLS themselves, or run behind a proxy that terminates it.

## The listeners

| Key | Meaning |
|---|---|
| `listeners.inference.tls.cert_file`, `listeners.admin.tls.cert_file` | PEM file with the server certificate and any intermediate certificates |
| `listeners.inference.tls.key_file`, `listeners.admin.tls.key_file` | PEM file with the private key |
| `listeners.inference.tls.min_version`, `listeners.admin.tls.min_version` | `TLS1.2` (default) or `TLS1.3` |
| `listeners.inference.tls.request_client_certificate` | the inference listener requests a client certificate, for the tokens that are bound to one ([certificate-bound tokens guide](certificate-bound-tokens.md)); needs `cert_file` and `key_file` |
| `listeners.admin.tls.hsts_max_age` | `max-age` of the `Strict-Transport-Security` header that the administration listener sends when it serves TLS itself (default `8760h`; `0s` makes a browser forget the host) |
| `listeners.admin.allow_plaintext` | acknowledges plain HTTP on a non-loopback address of the administration API, because TLS ends in front of it |

Set both files of a listener to turn TLS on; setting one without the other is an error. At start
`serve` checks that the files are readable, form a pair and are valid now, and warns 14 days before
the certificate expires. Certificates are read once, at start: a renewed certificate needs a
restart. The cipher suites are those of the Go standard library.

**Client certificates.** With `listeners.inference.tls.request_client_certificate` (or `listeners.admin.tls.request_client_certificate`, which also needs `tokens.admin_listener`) the
listener asks callers for a client certificate and requires none: a caller without one connects as before. The
handshake proves only that the caller holds the private key; nothing about the certificate is trusted at that point,
and a certificate never authenticates anyone. It is read afterwards, from the connection, for a token that is bound to
a certificate, and verified then against the certificate authorities of that token's issuer
([certificate-bound tokens guide](certificate-bound-tokens.md)). The setting needs the listener's own certificate and
key, and is read at start: a change is a rolling restart. The administration and health listeners never ask for a
certificate. TLS must end at Pandokos for a certificate to count.

The administration API listens on `127.0.0.1:8081` by default. It refuses a non-loopback address
without TLS unless `listeners.admin.allow_plaintext` is true, which warns that keys travel in clear
text unless TLS ends in front of it.

## Towards providers

Every outbound TLS connection of the server (provider calls, credential validation, the price download,
an `https` proxy) verifies the certificate chain and the host name, with TLS 1.2 or later; there is no
setting that turns verification off. `upstream.tls.ca_file` (`PANDOKOS_UPSTREAM_TLS_CA_FILE`) names a PEM
file whose certificates are added to the system roots, for a provider or a proxy behind a private
authority. The file is read when `serve` starts: restart to reload it. See the
[gateway guide](gateway.md).

## Towards PostgreSQL

`database.tls.mode` is `verify-full` (the default: the certificate chain and the host name are
verified) or `disable`. With a private authority set `database.tls.ca_file` to its PEM file; the
host name in `database.address` must be in the certificate. See the [database guide](database.md).
The notification connection uses the same settings.

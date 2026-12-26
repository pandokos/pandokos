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
the certificate expires. The cipher suites are those of the Go standard library.

**A renewed certificate needs no restart.** Once a minute each listener looks at its two files, links followed. When they
changed it serves the new pair to new connections; open connections keep the certificate they began with. The new pair must
match and be valid now, as at the start. Otherwise the listener keeps the certificate it serves, tries again every minute, and
logs `listener certificate not reloaded` after three failed looks. So the two files can be written one after the
other. There is no signal and no endpoint, and the interval is not a setting.

| File or setting | Read again while the process runs |
|---|---|
| `cert_file` and `key_file` of `listeners.inference.tls` and `listeners.admin.tls` | yes, every minute |
| `upstream.tls.ca_file`, `database.tls.ca_file`, the authority files of the key service, of Valkey and of the recognizer | no: a rolling restart |
| `min_version`, `request_client_certificate` and the paths themselves | no: a rolling restart |

- **Keep the files readable while the process runs.** Files that were removed after the start, or that the process cannot read, are
  a failed look every minute; the served certificate stays. With `security.strict_secret_files` on, so is a new key file that other
  users can access.
- **Kubernetes** replaces a Secret mounted as a volume, as the chart mounts it, by changing a link, and the listener sees it. A `subPath`
  mount is never updated by Kubernetes. The kubelet can take a minute or more to bring a changed Secret to the pod.
- **A single file mounted into a container**, as the Compose installation does with its secrets, follows the file and not its name:
  write the new content into the existing file, or restart the container.
- **A client that resumes a TLS session** is not sent the certificate again. A monitor that must see the new one opens a full
  handshake.
- **What to watch:** `pandokos.listener.certificate.expiry` and `pandokos.listener.certificate.reloads`
  ([telemetry guide](telemetry.md)).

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

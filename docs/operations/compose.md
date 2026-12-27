# Docker Compose reference

A reference deployment of Pandokos with Docker Compose: one instance and PostgreSQL 19, both with
TLS, on one host. It is the shortest way to see a streamed call to OpenAI and to Anthropic go through
Pandokos with a tenant's own key, and to read the usage record it leaves. It is **not** a production
deployment: one instance, no backups of the key-encryption key, a self-signed certificate and one host
(requirement OPS-02). A second reference with three replicas and a shared counter store is [described below](#three-replicas-behind-a-load-balancer); the Kubernetes topology comes later.
[Deploying Pandokos](deployment.md) compares this with a single container and with building from source.

The files are in `deploy/compose/`:

| File | Role |
|---|---|
| `compose.yaml` | the services `postgres`, `migrate` (runs once) and `pandokos` |
| `setup.sh` | creates `./secrets`: five database passwords, the key-encryption key (32 random bytes, base64) and a self-signed TLS certificate and key (P-256, one year, names `localhost`, `pandokos`, `postgres`, `127.0.0.1`, `::1`) with `openssl`; never overwrites a file |
| `initdb/10-pandokos.sh` | on the first start of the data directory: the privilege roles of `deploy/postgres/roles.sql` as login users with the generated passwords, and the database (the "Shortest" setup of the [database guide](database.md)) |
| `quickstart.sh` | the quick start below in one guided run: `setup.sh`, `docker compose up`, the tenant `demo` with an OpenAI credential and a virtual key written to `quickstart.key` (mode 0600). It explains each step, waits for Enter on a terminal (`--yes` does not), skips what is done, takes the OpenAI key from `OPENAI_API_KEY` or asks for it without echo |
| `.gitignore` | `secrets/`, `quickstart.key` |

## Prerequisites

- Docker with Compose v2, and `openssl` on the host.
- The Pandokos image. The default `ghcr.io/pandokos/pandokos:1.0` follows the latest patch release of the minor version
  (today `v1.0.0`): the release workflow moves `1.0` at every release of that minor version that is not a
  pre-release, and `latest` when the release is the highest version. The reference follows the minor tag on purpose, so that a first trial gets the patches; production pins the digest printed on the release page (`PANDOKOS_IMAGE=ghcr.io/pandokos/pandokos@sha256:<digest>`, after the verification of the [container guide](container.md#verifying-a-release)). To run exactly one release by its tag, set `PANDOKOS_IMAGE=ghcr.io/pandokos/pandokos:1.0.0`. To run your own
  build instead, build it with `make image` in the repository and prefix the `docker compose` commands
  with `PANDOKOS_IMAGE=pandokos:dev`.
- A provider key for each provider you want to call (OpenAI, Anthropic).

## Quick start

`./quickstart.sh` does the steps of this section for OpenAI and prints the call to make; the README
starts from it. By hand, for both providers:

```sh
cd deploy/compose
./setup.sh
docker compose up -d --wait
curl --cacert secrets/tls_cert https://localhost:8080/readyz    # repeat until 200
```

`docker compose up -d --wait` returns once PostgreSQL is healthy, `migrate` has finished and
`pandokos` runs. Then create the first platform key and the first administrator (a person, with a
generated password that must be changed at the first sign-in), a tenant and a key for an
application. The CLI runs inside the container, where `PANDOKOS_CLI_SERVER` and
`PANDOKOS_CLI_CA_FILE` are already set:

```sh
docker compose exec pandokos /pandokos init --key-out /home/nonroot/bootstrap.key \
  --admin-username admin --password-out /home/nonroot/admin.password
docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/bootstrap.key pandokos \
  /pandokos organization create demo-org --max-tenants 10 --administrator-key-out /home/nonroot/demo-org.key
docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/demo-org.key pandokos \
  /pandokos tenant create --organization demo-org demo --admin-key-out /home/nonroot/demo-admin.key
pdk() { docker compose exec -T -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/demo-admin.key pandokos /pandokos "$@"; }
printf %s "$OPENAI_API_KEY"    | pdk credential create --provider openai --secret-file /dev/stdin openai-main
printf %s "$ANTHROPIC_API_KEY" | pdk credential create --provider anthropic --secret-file /dev/stdin anthropic-main
pdk service-account create --role inference app
export KEY=$(pdk key create --service-account app | awk '/^key:/ {print $2}')
pdk capability check --provider anthropic --model claude-sonnet-4-5
```

The provider keys go through standard input and are never written to disk by the reference. The
capability check answers whether the tenant can call that provider and model now; it reads
configuration and credential metadata only (never the key), so it does not prove that the provider
accepts the key (see the [administration API reference](../reference/admin-api.md)).

`key create` prints the new key as its last line (`key:` and the value) after the key's metadata;
`awk` keeps the value alone. The key is shown only once.

`--tenant` is left out because the demo-admin key belongs to the tenant and acts on it; resolving a
tenant by name needs a platform key.

Call both families with the generated certificate as the trusted authority. Python:

```python
# stream_anthropic.py: run with SSL_CERT_FILE=$PWD/secrets/tls_cert python stream_anthropic.py
import os
from anthropic import Anthropic

client = Anthropic(base_url="https://localhost:8080/anthropic", api_key=os.environ["KEY"])
with client.messages.stream(model="claude-sonnet-4-5", max_tokens=64,
                            messages=[{"role": "user", "content": "Say hello."}]) as stream:
    for text in stream.text_stream:
        print(text, end="", flush=True)
```

```python
# stream_openai.py: run with SSL_CERT_FILE=$PWD/secrets/tls_cert python stream_openai.py
import os
from openai import OpenAI

client = OpenAI(base_url="https://localhost:8080/openai/v1", api_key=os.environ["KEY"])
for chunk in client.chat.completions.create(model="gpt-4o-mini", stream=True,
                                            messages=[{"role": "user", "content": "Say hello."}]):
    if chunk.choices:
        print(chunk.choices[0].delta.content or "", end="", flush=True)
```

```sh
KEY=$KEY SSL_CERT_FILE=$PWD/secrets/tls_cert python stream_anthropic.py
KEY=$KEY SSL_CERT_FILE=$PWD/secrets/tls_cert python stream_openai.py
```

TypeScript is the same with `NODE_EXTRA_CA_CERTS=$PWD/secrets/tls_cert node stream.mjs`, the same
base URLs (`@anthropic-ai/sdk` and `openai`) and `apiKey` set to the key. With curl, pass
`--cacert secrets/tls_cert`:

```sh
curl --cacert secrets/tls_cert https://localhost:8080/anthropic/v1/messages \
  -H "X-Api-Key: $KEY" -H "Anthropic-Version: 2026-10-21" -H "Content-Type: application/json" \
  -d '{"model":"claude-sonnet-4-5","max_tokens":64,"messages":[{"role":"user","content":"Say hello."}]}'
```

## Reading the usage records

Every authenticated call leaves one record without content ([usage guide](usage.md)). List them:

```sh
pdk usage list
```

A cut Anthropic stream, for example, shows the provider's input figures and an estimated output. The
capability check and the list need no SQL and no database password.

## The observability overlay

`deploy/compose/observability/` adds an OpenTelemetry Collector, Prometheus and Grafana to the
reference deployment, with two dashboards, to look at the [metrics](telemetry.md#9-metrics). It is an
example for trying and for learning what the metrics show, not a hardened monitoring stack: it has
no authentication of its own beyond Grafana's anonymous viewer, no alerting and two days of retention.

```sh
./setup.sh        # also creates secrets/grafana_admin; never overwrites a secret that exists
docker compose -f compose.yaml -f observability/compose.yaml up -d --wait
```

- **Ports.** Grafana at `http://127.0.0.1:3000` and Prometheus at `http://127.0.0.1:9090`, on the
  host's loopback only. The collector publishes nothing.
- **What it does.** `pandokos` gets three settings: the collector as `telemetry.otlp.endpoint`, an
  export interval of 10 s and `telemetry.metrics.prometheus`. The collector, which is on the `egress`
  network so that Pandokos reaches it through the egress guard, forwards the metrics to Prometheus and
  writes a summary of the traces to its own log. Prometheus and Grafana are on a network marked
  `internal` that no one else joins; they also join a second network because Docker publishes a port
  only for a container with a route out.
- **Secrets.** The admin password of Grafana is `secrets/grafana_admin`, made by `setup.sh` like the
  others. Anonymous visitors are viewers.
- **Images** are pinned by digest, run with a read-only root file system, no capabilities and
  `no-new-privileges`; Prometheus and Grafana write to the named volumes `prometheus-data` and
  `grafana-data`.
- **Stop.** `docker compose -f compose.yaml -f observability/compose.yaml down` (add `-v` to remove the
  volumes too). Stopping the collector only is harmless: Pandokos logs `metric export failing` and goes
  on.

## The recognizer override

`deploy/compose/recognizer/` adds the optional [recognizer of personal data](recognizer.md#installing-it-with-compose)
on a network of its own with no route out:

```sh
docker compose -f compose.yaml -f recognizer/compose.yaml up -d --wait
```

## What the choices are, and why

| Concern | Choice |
|---|---|
| Listeners | `0.0.0.0:8080` (inference) and `0.0.0.0:8081` (administration) inside the container, both with TLS from the generated certificate, published on `127.0.0.1` only. Do not set `allow_plaintext` |
| Database | PostgreSQL 19, pinned by digest, on a network marked `internal` (no route out, not published); TLS on and `database.tls.mode: verify-full` with the generated certificate as the authority |
| Egress | `pandokos` is also on a second, ordinary network, to reach the providers; `migrate` and PostgreSQL are not |
| Hardening | `read_only`, `cap_drop: [ALL]`, `no-new-privileges`, the image's user (65532); secrets are files under `/run/secrets`, never environment values |
| State | the volumes `pgdata` (the database, mounted at `/var/lib/postgresql` as the PostgreSQL 18 and 19 images want) and `cli` (the home of the image user, where the CLI writes keys) |
| Order | `migrate` after PostgreSQL is healthy; `pandokos` after `migrate` finished successfully |
| Stop | `stop_grace_period: 45s`: the drain of 30 s plus the flush of the usage ledger (50 s in the replicas reference, which adds the readiness delay) |

The secret files are mode 0444 in a directory of mode 0700, because the containers run as other users
(`postgres` 70, `pandokos` 65532) and read them through bind mounts. The vault therefore logs the
expected `configuration warning` about the permissions of `vault.kek.local.key_file`
([vault guide](vault.md)); anyone who can read the directory as the host's owner can read the key.
Leave `security.strict_secret_files` off, as it is by default: with it on, these files are refused at the start. The same holds for
the secrets of Docker Swarm, unless you set their mode.

Usage and audit rows are kept for 24 months, the default. `compose.yaml` shows both settings as comments; to keep everything, set
`PANDOKOS_RETENTION_USAGE_MONTHS` and `PANDOKOS_RETENTION_AUDIT_MONTHS` to `"0"`.

## Operating it

- **Replace the certificate.** The generated one is self-signed and for these names. To serve other
  hosts, replace `secrets/tls_cert` and `secrets/tls_key` with a certificate of a real authority, publish
  the ports on another address in `compose.yaml` and restart. Clients then need no `SSL_CERT_FILE`. PostgreSQL uses the same pair
  and copies it at its start, so a renewal of these files needs a restart too.
- **Back up.** The `pgdata` volume holds the database; `secrets/pandokos_kek` is the key that opens the
  credentials in it. Keep the key apart from the database backup ([vault guide](vault.md)): the
  database without the key cannot be read, and the key without the database is useless. Losing the key
  loses every stored credential.
- **Upgrade.** This reference runs PostgreSQL 19 from v0.4.0. An installation made with an earlier one runs 18 (or 16), and its database must be moved first, before `docker compose up`: [from 18 to 19](#moving-an-installation-from-postgresql-18-to-19), [from 16](#moving-an-installation-from-postgresql-16-to-18). Back up first. Then use the new image (`PANDOKOS_IMAGE`) and run `docker compose up -d --wait`:
  Compose stops `pandokos`, `migrate` runs, and `pandokos` starts after it. The steps of a release, `upgrade complete`
  at the end included, are in the [upgrade guide](upgrade.md).
- **Stop.** `docker compose stop` drains requests and writes the ledger; `docker compose start` resumes.
- **Remove everything.** `docker compose down -v` removes the containers and the volumes: the
  database and the CLI keys are destroyed.

- **A key service instead of the key file.** The Compose files run no key service: a development-mode
  OpenBao or HashiCorp Vault loses its keys at a restart, which is the worst example to ship. To use one you
  run, set the `vault.kek.transit.*` settings and mount the token files; the steps are in the [external key
  guide](external-key.md).

Compose, PostgreSQL and the images are pinned (PostgreSQL and Valkey by their exact version tag and digest, such as
`postgres:19.0-alpine@sha256:...`) and updated by Dependabot, except a new major of PostgreSQL or
Valkey: the reference moves to one by a decision, at a minor release and with a guide to move the data
([ADR 0080](../adr/0080-supported-majors-of-postgresql-and-valkey.md)). The reference runs the latest major the suite
runs, PostgreSQL 19 and Valkey 9 since v0.4.0; a repository test holds the image to that of `test/db/latest`. The Compose reference is exercised by CI (`go test -tags compose ./test/compose/`, which needs `PANDOKOS_TEST_IMAGE`).

## Three replicas behind a load balancer

`deploy/compose/replicas/` is a second reference beside this one, which stays the quick start: PostgreSQL 19,
Valkey 9 as the counter store, `migrate`, three identical instances `pandokos-1` to `pandokos-3` from one YAML
anchor (one image, one environment, the same secrets) and one of two overlays for the load balancer. It is the
shape of [running several instances](replicas.md), and the requirements on the load balancer are in the
[load balancer guide](load-balancer.md). It is not a production deployment either: one host, one Valkey with no
persistence and a self-signed certificate.

**It needs an image of v0.4 or later**, which the default `ghcr.io/pandokos/pandokos:1.0` is. An image of v0.3
only warns of the variables it does not know: `PANDOKOS_LIMITS_STORE_*` and `PANDOKOS_SHUTDOWN_READINESS_DELAY` would be
ignored and every instance would count on its own, in silence.

| File | Role |
|---|---|
| `compose.yaml` | `postgres`, `valkey`, `migrate` (runs once) and the three instances |
| `compose.haproxy.yaml` | the load balancer `lb`: HAProxy `3.5.1-alpine`, pinned by digest, `balance leastconn` |
| `compose.traefik.yaml` | the load balancer `lb`: Traefik `v3.8.3`, pinned by digest, `strategy: p2c` |
| `haproxy/haproxy.cfg`, `traefik/traefik.yaml`, `traefik/dynamic.yaml` | the load balancers' configuration, with the number of each requirement of the guide beside the line that meets it |
| `valkey/valkey.conf` | TLS only, the ACL file, `maxmemory-policy noeviction`, no persistence |
| `setup.sh` | what `../setup.sh` creates, plus the counter store's password and its ACL file; never overwrites a file |

```sh
cd deploy/compose/replicas
./setup.sh
docker compose -f compose.yaml -f compose.haproxy.yaml up -d --wait     # or compose.traefik.yaml
```

| Service | Network | What it is |
|---|---|---|
| `lb` | `edge`, `management`, `backend` | The load balancer. The inference entry point is published on `127.0.0.1:8080`; the administration entry point is on the internal `management` network only, at `172.31.242.10:8081`, and is not published |
| `pandokos-1` to `-3` | `backend`, `database`, `counters`, `egress` | The instances. None publishes a port. `listeners.admin.trusted_proxies` names the `backend` network, so the load balancer's `X-Forwarded-For` is believed |
| `valkey` | `counters` | The counter store, which nothing but the instances reaches: not the load balancer, not the outside |
| `postgres`, `migrate` | `database` | As in the first reference |

The instances are given `limits.store.kind: valkey`, the store's address, its user and password file, and
`shutdown.readiness_delay: 5s`. **Stop grace** is `50s` for the instances and for the load balancer: 5 s of
readiness delay, the 30 s drain and the flush of the ledger, with margin. Stop one instance at a time with
`docker compose stop pandokos-1` and nothing in flight is dropped: it is taken out by its failed `/readyz`, finishes
what it has, flushes and leaves.

Using the reference as the base of an installation: replace the certificate, set the image, give the counter store
a persistent volume if you want one (harmless), and read the guide for what to change when the store is highly
available.

## Upgrading

An installation moves to a newer version by stop, migrate, start: back up, `docker compose stop`, run `migrate` of the new image once, `docker compose up -d`. The procedure, the supported upgrades, the measured interval and the way back are in the [upgrade guide](upgrade.md).

## Moving an installation from PostgreSQL 18 to 19

The reference deployment runs PostgreSQL 19 from v0.4.0 (v0.3 ran 18). PostgreSQL 18 stays supported by Pandokos
([database guide](database.md)): the move is only for this reference deployment. An installation that runs
PostgreSQL 16 follows [its own section](#moving-an-installation-from-postgresql-16-to-18), which now ends on 19.

> **Warning.** Do not pull the new `compose.yaml` and run `docker compose up` on an installation that has a
> `pgdata` volume made by PostgreSQL 18. The data directory of one major version cannot be opened by another: the 19
> image finds the cluster of 18 under `/var/lib/postgresql/18/docker`, refuses to start (the log of `postgres` says
> so) and `docker compose up --wait` fails. Nothing is lost, because nothing is written; put the old file back and
> the installation starts as it was. Do the steps below instead, in order, **with the old `compose.yaml` still in
> place until step 4**.

It is a logical dump with the 18 server and a restore into a new 19 server, as in the move from 16: the restore of a
dump into a later major is the case the restore drill runs and verifies, with both audit chains
(`TestRestoreOnLaterMajor`, [drill record](restore-drill-2026-12d.md); a physical backup cannot be restored on
another major). The commands run in `deploy/compose`, and the dump and restore follow the
[backup and restore guide](backup-and-restore.md) (steps 1.a, 4.2 and 4.6). Expect an interval without service
that grows with the size of the database. The three-replica reference (`deploy/compose/replicas`) has the same
volume and the same database service: run the same steps there, with `-f compose.yaml -f compose.haproxy.yaml` (or
the Traefik file) after `docker compose`, and `pandokos-1` to `pandokos-3` where the steps say `pandokos`; the
counter store is not touched.

1. **Keep the audit heads.** While the installation runs, record the head of every tenant's chain and of the
   platform's, with their `seq` (the commands of the [audit guide](audit.md#7-anchoring-the-head-elsewhere)):

   ```sh
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/bootstrap.key pandokos /pandokos platform-audit head -o json
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/demo-admin.key pandokos /pandokos audit head --tenant <tenant ID> -o json
   ```

   Also keep `secrets/` (it is not touched by the move; `pandokos_kek` is still the key of the credentials) and
   note the version of the Pandokos image.
2. **Stop Pandokos and dump with the 18 server**, which keeps running:

   ```sh
   docker compose stop pandokos
   docker compose exec -T postgres pg_dump -U postgres -d pandokos -Fc > pandokos-pg18.dump
   docker compose exec -T postgres pg_restore -U postgres --list < pandokos-pg18.dump > /dev/null
   ls -l pandokos-pg18.dump
   ```

   The dump is made by the superuser, in the custom format, as in step 1.a of the backup guide; the second command
   reads it back as a check. Copy it off the host.
3. **Keep the 18 volume as the way back, and free its name.** Stop everything, copy the volume `pandokos_pgdata`
   (`docker volume ls` lists it) into a volume of another name with the PostgreSQL image already in the old file,
   then remove the original, so that the new server starts on an empty one:

   ```sh
   docker compose down
   docker volume create pandokos_pgdata_pg18
   docker compose run --rm --no-deps --user root --entrypoint cp -v pandokos_pgdata_pg18:/to postgres \
     -a /var/lib/postgresql/. /to/
   docker volume rm pandokos_pgdata
   ```

   `docker compose down` does not remove volumes; the `cli` volume (the CLI's keys) stays, and so does
   `pandokos_pgdata_pg18`, which you delete yourself when you no longer need the way back
   (`docker volume rm pandokos_pgdata_pg18`).
4. **Take the new files** (the new `compose.yaml` and, with it, the new image of Pandokos if you move to this
   release at the same time; the migration of an upgrade is a separate, later step: [upgrade guide](upgrade.md)),
   and start only the new database:

   ```sh
   docker compose up -d --wait postgres
   ```

   It creates a new, empty volume, and `initdb/10-pandokos.sh` runs once on it: the privilege roles with the
   passwords of `secrets/`, and the empty database `pandokos` with its grants (the work of steps 4.1 and 4.2 of the
   backup guide).
5. **Restore** the dump into that database, stopping at the first error. Do not use `--data-only`,
   `--disable-triggers`, `--no-owner` or `--no-acl` (step 4.2 of the backup guide says why):

   ```sh
   docker compose exec -T postgres pg_restore -U postgres -d pandokos --exit-on-error < pandokos-pg18.dump
   ```

6. **Start Pandokos.** The schema comes back as it was, so `migrate` has nothing to apply when the image is the same
   (it prints `schema is at version N`):

   ```sh
   docker compose up -d --wait
   ```

7. **Verify** as step 4.6 of the backup guide does: `curl --cacert secrets/tls_cert https://localhost:8080/readyz`
   answers 200; `docker compose logs pandokos` has `vault ready` with the `kek_version` you had; and the chains
   verify against the heads of step 1:

   ```sh
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/demo-admin.key pandokos \
     /pandokos audit export --tenant <tenant ID> --to-seq <seq kept with the head> --out /home/nonroot/tenant.ndjson
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/demo-admin.key pandokos \
     /pandokos audit verify --tenant <tenant ID> --file /home/nonroot/tenant.ndjson --expect-head <hash kept outside>
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/bootstrap.key pandokos \
     /pandokos platform-audit export --to-seq <seq kept with the head> --out /home/nonroot/platform.ndjson
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/bootstrap.key pandokos \
     /pandokos platform-audit verify --file /home/nonroot/platform.ndjson --expect-head <hash kept outside>
   ```

   Then a call with a tenant's key reaches the provider and `pdk usage list` shows the records of before the move.
   When all of it is right, and not before, you may delete `pandokos_pgdata_pg18` and the dump.

**Going back** while the 18 volume is kept: stop and remove the containers (`docker compose down`), remove the 19
volume (`docker volume rm pandokos_pgdata`), put the **old** `compose.yaml` back and copy the kept volume into a
new `pandokos_pgdata`, then start:

```sh
docker compose run --rm --no-deps --user root --entrypoint cp -v pandokos_pgdata_pg18:/from:ro postgres \
  -a /from/. /var/lib/postgresql/
docker compose up -d --wait
```

(`docker compose run` creates `pandokos_pgdata` itself, from the old file's volume; do not create it by hand.) The
installation is then as it was at step 2: what Pandokos wrote after the move is not in the old volume, and a dump of
a 19 server does not restore into an 18 one. So go back soon, or not at all. Without the old volume, restore the
dump of step 2 into a new 18 server (the old file, step 4 and step 5).

## Moving an installation from PostgreSQL 16 to 18

Releases before v0.3.0 ran the reference deployment on PostgreSQL 16; v0.3 ran it on 18, and v0.4 runs it on 19.
PostgreSQL 16 stays supported by Pandokos (the minimum is 16, [database guide](database.md)): the move is only for
this reference deployment. **From 16 you can go to 19 directly**, without passing through 18: take the new files
in step 4 of this section (they now start 19) and use the dump of step 2 unchanged; the dump of a 16 server restores
into 19 as it does into 18, the steps and the checks are the same, and the old volume you keep is the 16 one.

> **Warning.** Do not pull the new `compose.yaml` and run `docker compose up` on an installation that has a
> `pgdata` volume made by PostgreSQL 16. The data directory of one major version cannot be opened by another, and
> the 18 and 19 images mount the volume one level up (`/var/lib/postgresql`, not `/var/lib/postgresql/data`): it finds
> the old data there, refuses to start (the log of `postgres` says so), and `docker compose up --wait` fails. Nothing is lost, because nothing is written; put
> the old file back and the installation starts as it was. Do the steps below instead, in order, **with the
> old `compose.yaml` still in place until step 4**.

It is a logical dump with the 16 server and a restore into a new 18 server: the restore of a dump into a later
major is the case the restore drill ran and verified, with both audit chains
(`TestRestoreOnLaterMajor`, [drill record](restore-drill-2026-11.md); a physical backup cannot be restored on
another major). The commands run in `deploy/compose`, and the dump and restore follow the
[backup and restore guide](backup-and-restore.md) (steps 1.a, 4.2 and 4.6). Expect an interval without service
that grows with the size of the database.

1. **Keep the audit heads.** While the installation runs, record the head of every tenant's chain and of the
   platform's, with their `seq` (the commands of the [audit guide](audit.md#7-anchoring-the-head-elsewhere); the
   platform's chain with the bootstrap key of the quick start, a tenant's with the key of its administrator,
   `demo-admin.key` for the tenant of the quick start):

   ```sh
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/bootstrap.key pandokos /pandokos platform-audit head -o json
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/demo-admin.key pandokos /pandokos audit head --tenant <tenant ID> -o json
   ```

   Also keep `secrets/` (it is not touched by the move; `pandokos_kek` is still the key of the credentials) and
   note the version of the Pandokos image.
2. **Stop Pandokos and dump with the 16 server**, which keeps running:

   ```sh
   docker compose stop pandokos
   docker compose exec -T postgres pg_dump -U postgres -d pandokos -Fc > pandokos-pg16.dump
   docker compose exec -T postgres pg_restore -U postgres --list < pandokos-pg16.dump > /dev/null
   ls -l pandokos-pg16.dump
   ```

   The dump is made by the superuser, in the custom format, as in step 1.a of the backup guide; the second command
   reads it back as a check. Copy it off the host: it is your way back.
3. **Remove the 16 server and its volume.** The volume is the one this deployment creates, `pandokos_pgdata`
   (`docker volume ls` lists it). Once the dump is checked and kept:

   ```sh
   docker compose down
   docker volume rm pandokos_pgdata
   ```

   `docker compose down` does not remove volumes; the `cli` volume (the CLI's keys) stays. To keep the old
   volume too, copy it before removing it: `docker run --rm -v pandokos_pgdata:/from -v "$PWD":/to alpine tar czf
   /to/pgdata-pg16.tar.gz -C /from .`.
4. **Take the new files** (the new `compose.yaml` and, with it, the new image of Pandokos if you move to this
   release at the same time; the migration of an upgrade is a separate, later step: [upgrade guide](upgrade.md)),
   and start only the new database:

   ```sh
   docker compose up -d --wait postgres
   ```

   It creates a new, empty volume, and `initdb/10-pandokos.sh` runs once on it: the privilege roles with the
   passwords of `secrets/`, and the empty database `pandokos` with its grants (the work of steps 4.1 and 4.2 of the
   backup guide).
5. **Restore** the dump into that database, stopping at the first error. Do not use `--data-only`,
   `--disable-triggers`, `--no-owner` or `--no-acl` (step 4.2 of the backup guide says why):

   ```sh
   docker compose exec -T postgres pg_restore -U postgres -d pandokos --exit-on-error < pandokos-pg16.dump
   ```

6. **Start Pandokos.** The schema comes back as it was, so `migrate` has nothing to apply when the image is the same:

   ```sh
   docker compose up -d --wait
   ```

7. **Verify** as step 4.6 of the backup guide does: `curl --cacert secrets/tls_cert https://localhost:8080/readyz`
   answers 200; `docker compose logs pandokos` has `vault ready` with the `kek_version` you had; and the chains
   verify against the heads of step 1:

   ```sh
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/demo-admin.key pandokos \
     /pandokos audit export --tenant <tenant ID> --to-seq <seq kept with the head> --out /home/nonroot/tenant.ndjson
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/demo-admin.key pandokos \
     /pandokos audit verify --tenant <tenant ID> --file /home/nonroot/tenant.ndjson --expect-head <hash kept outside>
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/bootstrap.key pandokos \
     /pandokos platform-audit export --to-seq <seq kept with the head> --out /home/nonroot/platform.ndjson
   docker compose exec -e PANDOKOS_CLI_KEY_FILE=/home/nonroot/bootstrap.key pandokos \
     /pandokos platform-audit verify --file /home/nonroot/platform.ndjson --expect-head <hash kept outside>
   ```

   Then a call with a tenant's key reaches the provider and `pdk usage list` shows the records of before the move.

**Going back** is the same with the old file: remove the new server and its volume, put the old `compose.yaml` back
and restore the dump into a 16 server the same way (the dump of a 16 server restores into 16).

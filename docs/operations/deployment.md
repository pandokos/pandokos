# Deploying Pandokos

This page helps you choose how to run Pandokos, from the simplest configuration to the most involved, and points to the
guide that has the detail of each. Every configuration runs the same image (or the same binary), needs the same
PostgreSQL, and is configured with the same [configuration reference](configuration.md); what changes is how many
instances run, where they run and what is put in front of them. Before you rely on
one, read [who assessed Pandokos and what was not assessed](../releases/v1.0.0.md#the-security-assessment-and-its-limits).

| | [1. One container](#1-a-single-container) | [2. Docker Compose, one instance](#2-docker-compose-one-instance) | [3. Docker Compose, several instances](#3-docker-compose-several-instances-behind-a-load-balancer) | [4. Kubernetes](#4-kubernetes) |
|---|---|---|---|---|
| **Instances** | 1 | 1 | 3 in the reference, as many as you add | 3 in the reference, as many as you add | Per role: two gateways, one administration process and one worker by default, as many as you set |
| **Limits** | Counted by the instance | Counted by the instance | Shared by all instances in Valkey (from v0.4) | Shared by all instances in Valkey (from v0.4) | Shared in Valkey; a worker loads the period counters from the ledger |
| **What you operate** | The container, PostgreSQL, the key-encryption key, the certificates | The same, with the Compose files that create them for you | The same, plus a load balancer (HAProxy or Traefik) and Valkey | The same, plus a load balancer (HAProxy or Traefik) and Valkey | The same, plus a cluster, an ingress controller, the Secrets and the Helm chart; PostgreSQL and Valkey stay outside it |
| **Where state lives** | PostgreSQL; the key-encryption key in a file you keep, or in a key service | PostgreSQL in a volume; the key in `deploy/compose/secrets` | PostgreSQL for everything that is the installation's; Valkey for the limit counters, which it may lose | PostgreSQL for everything that is the installation's; Valkey for the limit counters, which it may lose | The same, with the secrets in Kubernetes Secrets you create |
| **For** | Your own platform, an existing database, a first look at the image | The quickest first call, a demonstration, a development host | Trying scale-out and rolling restarts, the shape of a larger installation | Trying scale-out and rolling restarts, the shape of a larger installation | An installation on a cluster, with separate processes for the three roles and rolling updates |
| **Guide** | [Container](container.md) | [Compose](compose.md) | [Several instances](replicas.md), [load balancer](load-balancer.md) | [Several instances](replicas.md), [load balancer](load-balancer.md) | [Kubernetes](kubernetes.md) |

**Cells.** Any of the configurations is a *cell*, and a platform can run several: one pool for many organizations and a
*silo* for an organization that needs a database, a key and a load of its own, with all its tenants, and an edge that
routes each host to its cell. The [cells guide](cells.md) says how, and how a cell scales; moving an organization with its
tenants between cells is the [move guide](organization-move.md);
tokens bound to the callers' client certificates are in the [certificate-bound tokens guide](certificate-bound-tokens.md).

Whatever you choose, read the [database guide](database.md) for the roles and the schema, the
[vault guide](vault.md) for the key-encryption key (keep a copy of it apart from the database backups), and the
[backup and restore guide](backup-and-restore.md) before the installation holds anything you want to keep.

## 1. A single container

**When.** You already have PostgreSQL and a way to run a container (Docker, Podman, a scheduler of your own), and you want
Pandokos without anything else. It is also the least to learn: one image, one process, one database.

**What you need.**

- The image `ghcr.io/pandokos/pandokos`, for `linux/amd64` or `linux/arm64`; verify a release as the
  [container guide](container.md#verifying-a-release) says.
- PostgreSQL 16 to 19, one database, and the four privilege roles with a login user each
  ([database guide](database.md)).
- A key-encryption key: a file created with `pandokos kek generate` ([vault guide](vault.md)), or a transit key in
  OpenBao or HashiCorp Vault ([external key guide](external-key.md)).
- Passwords of the database users in files, mounted into the container.
- TLS: the listeners serve it with a certificate and key, or you terminate TLS in front of them ([TLS guide](tls.md)).
  The administration API listens on `127.0.0.1` inside the container unless you change it.

**In outline.**

1. Prepare the database and the secrets files.
2. Run `migrate` once with the owner's password: the schema is created by this command, and `serve` refuses a
   schema it does not match.
3. Start the container with `serve` (the default command), the gateway, admin and worker passwords and the key file.
4. Run `init` once for the bootstrap key, then create a tenant, a credential and a virtual key with the CLI
   ([keys guide](keys.md)).

The commands are in [Running the container image](container.md#starting-it).

## 2. Docker Compose, one instance

**When.** You want to see a call go through Pandokos in minutes, or to run a small installation on one host and have
the database, the secrets and the certificate made for you. It is the quick start of the [README](../../README.md).

**What it gives.** `deploy/compose` starts PostgreSQL 19 and one Pandokos instance, both with TLS, from one
`docker compose up`. `setup.sh` creates the passwords, the key-encryption key and a self-signed certificate;
`quickstart.sh` goes as far as a tenant, an OpenAI credential and a virtual key. There is no backup of the key, one
host and a certificate nobody else trusts: it shows how Pandokos behaves, it is not an installation to keep.

**What you need.** Docker with Compose v2, `openssl`, and a provider key for each provider you want to call. The default
image follows the latest patch of the minor version; to run your own build, `make image` and `PANDOKOS_IMAGE=pandokos:dev`.

```sh
cd deploy/compose
./setup.sh
docker compose up -d --wait
```

The steps after it, the usage records, the observability overlay and the upgrade are in the
[Compose guide](compose.md).

## 3. Docker Compose, several instances behind a load balancer

**When.** You want more than one instance: to take one down without dropping a request, to spread long streams over
several processes, or to see what the limits guarantee when instances share them. Choose it when you need the shape of
a larger installation; with one instance it only adds parts.

**What it gives.** `deploy/compose/replicas` starts PostgreSQL 19, Valkey 9 as the counter store, `migrate`, three
identical instances and one of two load balancers, HAProxy or Traefik, whose configuration meets the ten requirements of
the [load balancer guide](load-balancer.md). The instances share the counters of limits through Valkey, so a limit holds
for the installation and not for each instance; PostgreSQL stays the source of truth, and Valkey can lose what it
holds ([several instances](replicas.md)).

**It needs the image of v0.4 or later**, which the reference's default (`ghcr.io/pandokos/pandokos:1.0`) is. The image
of v0.3 counts per instance and ignores the settings of the store without saying so
([Compose guide](compose.md#three-replicas-behind-a-load-balancer)).

```sh
cd deploy/compose/replicas
./setup.sh
docker compose -f compose.yaml -f compose.haproxy.yaml up -d --wait   # or compose.traefik.yaml
```

What the instances share and keep, how the counter store is configured, what limits guarantee when it fails and how to
move from one instance to several are in the [guide to several instances](replicas.md); the load balancer is in its own
[guide](load-balancer.md). The reference is one host and one Valkey without persistence: use it to learn the shape, then
carry the requirements to your own platform.

## 4. Kubernetes

**When.** You run a cluster and want the controller, not an operator with a script, to roll the instances, and you
want the three roles (gateway, administration, worker) as separate processes with their own database credentials,
or the identical replicas of the previous section as one Deployment.

**What it gives.** The Helm chart in `deploy/helm/pandokos` renders the Deployments, the Services, optional Ingress
objects, the migration job, network policies, disruption budgets and, on request, a ServiceMonitor. It creates no
Secret: every secret is one you created and named in the values, and each pod mounts only the secrets of its role.
`topology: split` (the default) runs `serve --role gateway`, `serve --role admin` and `serve --role worker` as three
Deployments; `topology: single` runs `serve` with every role, as in the previous configuration.

**What you need.** Kubernetes 1.35, 1.36 or 1.37, Helm 3 or 4, PostgreSQL 16 to 19 and Valkey 8 or 9 outside the
chart, an ingress controller that meets the [ten requirements](load-balancer.md#1-the-ten-requirements), and the
Secrets of the [Kubernetes guide](kubernetes.md#3-secrets). The chart is published with each release
at `oci://ghcr.io/pandokos/charts/pandokos`: install it by digest. Everything else is in the [Kubernetes guide](kubernetes.md).

## 5. For developers: build and run from source

This section is for **development and evaluation**: reading the code, changing it, or running it against a throwaway
database. It is not a supported way to deploy Pandokos. Releases publish the container images and the Helm chart, not binaries for a
host; for anything you keep, use one of the configurations above.

**What you need.**

- Go: `go.mod` requires 1.26.0 and the release toolchain is the version in `.go-version`. A Go that is at least the
  version in `go.mod` builds it.
- Git, `make`, `psql` and Docker (for the test PostgreSQL), `curl`.

**Build.**

```sh
git clone https://github.com/pandokos/pandokos.git
cd pandokos
make build                # writes bin/pandokos
./bin/pandokos version
```

`make build` runs `go build` with `CGO_ENABLED=0 -trimpath` and the version and commit set; a plain
`go build -o bin/pandokos ./cmd/pandokos` also works and reports the version `dev` too. `make help` lists the targets.

**A database.** Either prepare PostgreSQL 16 to 19 as the [database guide](database.md) says, or start the throwaway
one of the test suite, which is enough for a first run:

```sh
make db-up          # PostgreSQL (and PgBouncer) in Docker on 127.0.0.1:55432; settings in local/testdb/env
```

`make db-up` gives a superuser `postgres` and no Pandokos role: the password is in `local/testdb/postgres_password`
and `local/testdb/env` has the connection URL for `psql`. `make db-down` discards it with its data. The test Valkey
(`make valkey-up`, `make valkey-down`) is only needed to run the tests of the shared counter store or to
try [several instances](replicas.md): a single instance counts its limits itself.

Create the roles and the database as the "Shortest" setup of the database guide does (the files below are the
git-ignored directory `local/`; use any directory you like, and keep it out of version control):

```sh
. local/testdb/env
mkdir -p local/dev/secrets
for r in owner gateway admin worker; do
  (umask 077; head -c 24 /dev/urandom | base64 | tr -d '=+/\n' > local/dev/secrets/db_$r)
done
./bin/pandokos kek generate --out local/dev/secrets/kek
psql "$PANDOKOS_TEST_DATABASE_URL" -v ON_ERROR_STOP=1 -f deploy/postgres/roles.sql
(cd local/dev && psql "$PANDOKOS_TEST_DATABASE_URL" -v ON_ERROR_STOP=1) <<'SQL'
\set owner_pw `cat secrets/db_owner`
\set gateway_pw `cat secrets/db_gateway`
\set admin_pw `cat secrets/db_admin`
\set worker_pw `cat secrets/db_worker`
ALTER ROLE pandokos_owner   LOGIN PASSWORD :'owner_pw';
ALTER ROLE pandokos_gateway LOGIN PASSWORD :'gateway_pw';
ALTER ROLE pandokos_admin   LOGIN PASSWORD :'admin_pw';
ALTER ROLE pandokos_worker  LOGIN PASSWORD :'worker_pw';
CREATE DATABASE pandokos OWNER pandokos_owner;
REVOKE ALL ON DATABASE pandokos FROM PUBLIC;
GRANT CONNECT ON DATABASE pandokos TO pandokos_gateway, pandokos_admin, pandokos_worker;
SQL
```

**A minimal configuration.** The keys that have no default are the database address, the four password files and the
key file of the vault ([configuration reference](configuration.md)). For a database on your own machine TLS towards it is
turned off, and the inference listener is bound to loopback so that serving plain HTTP raises no warning
([TLS guide](tls.md)). Write `local/dev/pandokos.yaml`:

```yaml
database:
  address: 127.0.0.1:55432
  tls:
    mode: disable
  owner:
    password_file: secrets/db_owner
  gateway:
    password_file: secrets/db_gateway
  admin:
    password_file: secrets/db_admin
  worker:
    password_file: secrets/db_worker
vault:
  kek:
    local:
      key_file: secrets/kek
listeners:
  inference:
    address: 127.0.0.1:8080
```

The administration API listens on `127.0.0.1:8081` by default. The same settings can be given as environment variables
(`PANDOKOS_DATABASE_ADDRESS`, `PANDOKOS_DATABASE_GATEWAY_PASSWORD_FILE` and so on; the file is the way to keep them
together). Relative paths are read from the directory you run the command in, so run the next commands from
`local/dev`. `pandokos config check --config pandokos.yaml` validates the file and prints the warnings.

**Create the schema, the first key, and start.**

```sh
cd local/dev
../../bin/pandokos migrate --config pandokos.yaml
../../bin/pandokos init --config pandokos.yaml --key-out bootstrap.key
../../bin/pandokos serve --config pandokos.yaml &
curl http://127.0.0.1:8080/readyz
```

`migrate` creates the schema as the owner; `init` issues the bootstrap platform key, which expires (24 hours by
default); `serve` runs the inference listener, the administration API and the worker in one process. `serve` stops on `SIGTERM` or `SIGINT` (`kill %1`, or `Ctrl-C` when it runs in the foreground).

**A first call.** The CLI is a client of the administration API and reads the key from `PANDOKOS_CLI_KEY_FILE`
([keys guide](keys.md#first-run)):

```sh
export PANDOKOS_CLI_KEY_FILE=bootstrap.key
../../bin/pandokos whoami
../../bin/pandokos organization create acme-org --max-tenants 10 --administrator-key-out acme-org.key
PANDOKOS_CLI_KEY_FILE=acme-org.key ../../bin/pandokos tenant create acme --organization acme-org --admin-key-out acme-admin.key
export PANDOKOS_CLI_KEY_FILE=acme-admin.key
printf %s "$OPENAI_API_KEY" | ../../bin/pandokos credential create --provider openai --secret-file /dev/stdin openai-main
../../bin/pandokos service-account create --role inference caller
../../bin/pandokos key create --service-account caller --key-out caller.key
curl http://127.0.0.1:8080/openai/v1/chat/completions \
  -H "Authorization: Bearer $(cat caller.key)" -H "Content-Type: application/json" \
  -d '{"model":"gpt-4o-mini","messages":[{"role":"user","content":"Say hello."}]}'
```

Without the credential the call is refused with `no_credential`, which shows the key was accepted; with it the call
goes to OpenAI with the tenant's own key and leaves a usage record (`pandokos usage list`, [usage guide](usage.md)).
Create a platform key and revoke the bootstrap key as the [keys guide](keys.md) says before leaving it running.

**Tests.** `make test` runs the suite of the root module with the race detector against the test PostgreSQL and Valkey
(`make db-up` and `make valkey-up` first); `make check` is everything a pull request must pass. The tests, the
checks, the generators and how to propose a change are in [CONTRIBUTING.md](../../CONTRIBUTING.md).

<p align="center">
  <img src="docs/assets/hero.svg" alt="Pandokos. Many tenants, one roof: every key, call and secret apart." width="100%">
</p>

<p align="center">
  <a href="https://github.com/pandokos/pandokos/actions/workflows/ci.yml"><img src="https://github.com/pandokos/pandokos/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/pandokos/pandokos/releases"><img src="https://img.shields.io/github/v/release/pandokos/pandokos" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-blue" alt="License: Apache 2.0"></a>
</p>

<p align="center">
  <b><a href="#quick-start">Quick start</a></b> ·
  <a href="#three-things-it-does">What it does</a> ·
  <a href="#how-it-is-made">How it is made</a> ·
  <a href="#proved-not-promised">Proofs</a> ·
  <a href="#how-it-compares">Comparison</a> ·
  <a href="#documentation">Documentation</a>
</p>

**Your platform serves many customers. Each has its own model keys, its own API credentials and its own people's data.
Pandokos keeps them apart, and keeps the keys out of your code.**

It is one self-hosted service between your platform and the outside: model calls, calls to external APIs and personal data
go through it, and every one of them belongs to a tenant. The wall between two tenants is in the database, not in a
`WHERE` that someone has to remember. All of it is Apache 2.0: **there is no enterprise edition.**

It is for a SaaS vendor that gives its customers models or integrations, for a company with one tenant for each department, and for a service
provider that runs one installation for several organizations.

> [!WARNING]
> **Read this before you rely on it.** Pandokos 1.0 was assessed by an automated reviewer that wrote none of the code. No person
> and no firm outside the project has assessed it. Identity and sessions were not assessed at all, and three limits above low severity, one of them high,
> are accepted ([what that covers](docs/architecture/threat-model-review-2026-12e.md#limitation),
> [the limits](docs/releases/v1.0.0.md#the-security-assessment-and-its-limits)). Local accounts have no second factor: for people, use your
> identity provider and its own. If your organization needs an independent assessment first, wait for one or make one.

## Three things it does

### 1. It calls the models with each tenant's own key

Your program keeps the official OpenAI or Anthropic SDK and changes two lines. Pandokos finds the tenant from the key,
opens that tenant's provider key, checks its limits, forwards the call as it is, streams the answer and records what it
cost.

```python
client = OpenAI(
    base_url="https://pandokos.example.com/openai/v1",
    api_key=PANDOKOS_KEY,          # a virtual key, or a token from your own identity provider
)
```

- **Bring your own key**, in a vault that writes and never reads back.
- **Limits, quotas and budgets** for a tenant, a program or a key, in the tenant's time zone and currency.
- **Usage and cost of every call**, never the prompt or the answer.

[Gateway](docs/operations/gateway.md) · [Providers](docs/operations/providers.md) · [Limits](docs/operations/limits.md) ·
[Usage](docs/operations/usage.md)

### 2. It calls external APIs without giving anyone the credential

An agent that can read a CRM should not know the password of the CRM. The tenant connects the API once; the program names
the connection, and Pandokos puts the credential in the call, renewing OAuth 2.0 tokens by itself.

```bash
curl "https://pandokos.example.com/-/connections/crm/v1/contacts?limit=10" \
  -H "Authorization: Bearer $PANDOKOS_KEY"
```

- **API keys, passwords, client credentials and a person's consent**, all sealed for their tenant.
- **A role for programs**, `connection-user`, that calls and sees no secret.
- **A record of every call, and a way to stop it**: a connection can be cut, or what it holds destroyed.

[Connections](docs/operations/connections.md) · [Guide for integrators](docs/operations/connections-integration.md)

### 3. It keeps personal data out of the prompt

For the programs that a tenant chooses, names, addresses, phones, e-mails, tax codes, bank accounts and terms of its own
become tokens before the call, and values again in the answer.

<p align="center">
  <img src="docs/assets/pseudonymization.svg" alt="The program sends a name and an e-mail address; the model receives and writes tokens; the program gets the answer with the values." width="100%">
</p>

- **One header more**, `X-Pandokos-Scope`: inside a scope a value always has the same token, so a conversation holds.
- **Streams and tool arguments** come back restored, even when a token is split between two events.
- **If it cannot protect, it refuses.** A protected call is never forwarded in clear because something failed.
- **Erase a person** and their tokens are no longer restored (a backup holds them until it expires).

It is not magic, and we say where it stops: detection is not perfect; finding personal data, in five languages and six
countries, needs an optional second container, and without it only known values and the tenant's own rules are replaced;
some kinds are measured for each language and country, the others only declared, with nothing promised; and some parts of
a request leave in clear by design.
[What the provider sees](docs/operations/pseudonymization.md#16-what-the-provider-sees) lists them.

[Pseudonymization](docs/operations/pseudonymization.md) · [Protected calls](docs/operations/protected-calls.md) ·
[Guide for integrators](docs/operations/pseudonymization-integration.md) · [Recognizer](docs/operations/recognizer.md)

## Quick start

From nothing to a first model call in three commands, on your machine. You need Docker with Compose v2, `openssl`, `curl`
and an OpenAI API key.

https://github.com/user-attachments/assets/eb59d47f-a988-45dd-bb48-637374107999

**1. Get the deployment files of the latest release.**

```bash
git clone --depth 1 --branch v1.0.0 https://github.com/pandokos/pandokos.git && cd pandokos/deploy/compose
```

**2. Run the guided setup.** It starts Pandokos (`ghcr.io/pandokos/pandokos:1.0`) and PostgreSQL, creates an organization
with a tenant, stores your OpenAI key in the tenant's vault and writes a virtual key to `quickstart.key`. It explains each
step and waits for Enter (`--yes` does not wait). Your OpenAI key is asked for without echo and never written to disk.

```bash
./quickstart.sh
```

**3. Call it.** It is the request you would send to OpenAI: only the address and the key change.

```bash
curl -sS --cacert secrets/tls_cert https://localhost:8080/openai/v1/chat/completions \
  -H "Authorization: Bearer $(cat quickstart.key)" -H "Content-Type: application/json" \
  -d '{"model":"gpt-4o-mini","messages":[{"role":"user","content":"Say hello from Pandokos."}]}'
```

This is a local trial: one instance, a self-signed certificate, ports on `127.0.0.1` only. `docker compose down -v` removes
everything. The [Compose reference](docs/operations/compose.md) has each step by hand, the SDKs in Python and TypeScript,
and Anthropic.

## How it is made

A **security kernel** that knows tenants, identities, keys and audit, and three modules on top of it: `llm-gateway`,
`credential-broker` and `pseudonymization`. A module cannot go around the kernel: an import test and the linter fail the
build.

<p align="center">
  <img src="docs/assets/architecture.svg" alt="Programs, people and automation reach Pandokos: three modules on one security kernel, over PostgreSQL. Pandokos reaches model providers, external APIs and collectors." width="100%">
</p>

- **Platform, organizations, tenants.** A customer runs its own tenants, with its own administrators, sign-in provider,
  ceilings, audit log and encryption key ([organizations](docs/operations/organizations.md)).
- **Your identity provider is welcome.** Programs call with virtual keys or with JWTs from issuers you trust, tested on
  Keycloak, Ory Hydra and Authentik ([tokens](docs/operations/tokens.md)); people sign in with a local account or OpenID
  Connect ([sign-in](docs/operations/sign-in.md)).
- **Starts small, then grows.** One container and PostgreSQL is a complete installation. Then several instances with
  Valkey, a Helm chart, or a cell of its own for one customer ([deploying](docs/operations/deployment.md)).
- **Operated like code.** An API, a CLI and [declarative documents](docs/operations/declarative.md); metrics and traces
  over OpenTelemetry with no tenant in them; [signed webhooks](docs/operations/events.md) for your billing.

The reasons are in the [architecture overview](docs/architecture/overview.md) and in the accepted
[kernel and modules proposal](planning/proposals/kernel-and-modules-high-level-design.md).

## Proved, not promised

A security claim without a test is an opinion. These are the claims, and what fails if they stop being true.

| The claim | What proves it |
|---|---|
| **One tenant never reads another** | Row-level security forced on every tenant table, and a suite that tries to cross, table by table, on every change |
| **Nobody reads a provider key back** | No operation returns one, and planted secrets are searched for in logs, traces, errors and backups |
| **The model never sees what was protected** | Planted personal values are searched for in logs, metrics, traces, events, audit, dumps and what the provider received |
| **The audit log cannot be rewritten quietly** | A hash chain for each tenant, checked by `pandokos audit verify` ([audit](docs/operations/audit.md)) |
| **A backup brings you back** | A [restore drill](docs/operations/restore-drill-2026-12d.md) of 31 cases in CI, the loss of the encryption key included |
| **Within 1.x an upgrade does not stop you** | A rolling upgrade, run under traffic on every change. [From v0.7 to v1.0.0](docs/operations/upgrade.md#the-upgrade-to-v100-step-by-step) you stop, migrate and start |
| **What you build on stays** | Within 1.x, a minor version removes and renames nothing that [what 1.x keeps stable](docs/reference/stability.md) lists. A test holds the names. The same page says how long each version gets corrections |
| **We know what can go wrong** | A [threat model](docs/architecture/security-model.md) of 159 threats, each with its control and its proof, [reviewed for every release](docs/architecture/threat-model-review-2026-12e.md) |
| **What you run is what we built** | Images and chart are signed, with provenance, and the images with an SBOM ([verify a release](docs/operations/container.md#verifying-a-release)) |

The reviews are ours. The assessment before 1.0 was made by an automated reviewer that wrote none of the code, not by an
independent party ([record](docs/architecture/threat-model-review-2026-12e.md#limitation)), and the known limits are written on
every [release page](docs/releases/v1.0.0.md#known-limits).

## How it compares

Pandokos is younger and does fewer things than LiteLLM and Bifrost. What it does, it does in the open-source core.

✅ in the open-source core · 💼 enterprise edition

| | Pandokos | LiteLLM | Bifrost |
|---|---|---|---|
| Edition | one, Apache 2.0 | MIT core and an enterprise edition | Apache 2.0 core and an enterprise edition |
| Unit of isolation | ✅ tenant inside an organization, enforced by the database | ✅ team · 💼 organization | ✅ customer and team · 💼 business unit |
| Tokens from your identity provider (JWT) | ✅ | 💼 | 💼 |
| Sign-in with SSO or OIDC | ✅ | 💼 free up to 5 users | 💼 |
| Roles (RBAC) | ✅ | 💼 | 💼 |
| Audit log of administration | ✅ sealed in a hash chain | 💼 | 💼 |
| Encryption key in an external service | ✅ OpenBao, HashiCorp Vault | 💼 | 💼 |
| Personal data replaced before the call | ✅ restored in the answer, one token for a value across the calls of a scope, a vault for each tenant | ✅ with Presidio, restored in the answer with a setting | replaced with masks or hashes; the original can be shown in its logs (💼) |
| Several replicas | ✅ | ✅ | 💼 clustering |

**Choose one of them if you need** more than a hundred providers (Pandokos speaks OpenAI, Anthropic and OpenAI-compatible
APIs), fallbacks and routing between models, caching, moderation, an MCP gateway or a web console. Pandokos has none of
these, and most are [non-goals](docs/requirements/README.md#non-goals).

<details>
<summary>Sources</summary>

From the public documentation, November 2026; the row on personal data, December 2026. LiteLLM:
[enterprise](https://docs.litellm.ai/docs/enterprise),
[multi-tenancy](https://docs.litellm.ai/docs/proxy/multi_tenant_architecture),
[PII masking](https://docs.litellm.ai/docs/proxy/guardrails/pii_masking_v2). Bifrost:
[governance](https://docs.getbifrost.ai/features/governance),
[enterprise governance](https://docs.getbifrost.ai/enterprise/advanced-governance),
[redaction](https://docs.getbifrost.ai/enterprise/guardrails/redaction.md),
[secret management](https://docs.getbifrost.ai/deployment-guides/helm/secret-management). If a cell is wrong or out of
date, please open an issue.

</details>

## Documentation

| You want to | Start from |
|---|---|
| **Install** | [Which configuration](docs/operations/deployment.md) · [Docker Compose](docs/operations/compose.md) · [one container](docs/operations/container.md) · [Kubernetes](docs/operations/kubernetes.md) · [configuration](docs/operations/configuration.md) · [performance and sizing](docs/operations/performance.md) |
| **Operate** | [Organizations](docs/operations/organizations.md) · [roles](docs/operations/roles.md) · [limits](docs/operations/limits.md) · [catalogue and prices](docs/operations/catalogue.md) · [telemetry](docs/operations/telemetry.md) · [upgrade](docs/operations/upgrade.md) · [backup and restore](docs/operations/backup-and-restore.md) |
| **Integrate** | [Gateway](docs/operations/gateway.md) · [connections](docs/operations/connections-integration.md) · [protected calls](docs/operations/pseudonymization-integration.md) · [events](docs/operations/events.md) · [administration API](docs/reference/admin-api.md) |
| **Secure** | [Security model](docs/architecture/security-model.md) · [who assessed it](docs/architecture/threat-model-review-2026-12e.md) · [vault](docs/operations/vault.md) · [external key](docs/operations/external-key.md) · [TLS](docs/operations/tls.md) · [audit](docs/operations/audit.md) · [data flows](docs/reference/data-flows.md) |
| **Look up** | [What 1.x keeps stable](docs/reference/stability.md) · [permissions](docs/reference/permissions.md) · [metrics](docs/reference/metrics.md) · [logs](docs/reference/logs.md) · [behaviour on failure](docs/reference/failure-behaviour.md) · [requirements](docs/requirements/README.md) · [decision records](docs/adr/README.md) · [history](docs/history/README.md) |

<details>
<summary><b>Every guide</b></summary>

- **Install:** [database](docs/operations/database.md), [several instances](docs/operations/replicas.md),
  [load balancer](docs/operations/load-balancer.md), [cells](docs/operations/cells.md),
  [moving an organization](docs/operations/organization-move.md), [recognizer](docs/operations/recognizer.md).
- **Operate:** [keys, `init` and revocation](docs/operations/keys.md), [signing people in](docs/operations/sign-in.md),
  [declarative configuration](docs/operations/declarative.md), [usage and reports](docs/operations/usage.md),
  [tenant export](docs/operations/tenant-export.md), [deleting a tenant](docs/operations/tenant-deletion.md).
- **Integrate:** [providers](docs/operations/providers.md), [trusted issuers and tokens](docs/operations/tokens.md),
  [connections](docs/operations/connections.md), [pseudonymization](docs/operations/pseudonymization.md),
  [protected model calls](docs/operations/protected-calls.md).
- **Secure:** [tokens bound to client certificates](docs/operations/certificate-bound-tokens.md),
  [restore drill](docs/operations/restore-drill-2026-12d.md).
- **Reference:** [events](docs/reference/events.md), [contract of the recognizer](docs/reference/recognizer-contract.md),
  [notices](docs/reference/notices.md), [architecture overview](docs/architecture/overview.md), [data model](docs/architecture/data-model.md).

</details>

## Roadmap

| Release | What it brought |
|---|---|
| [v0.1.0](docs/releases/v0.1.0.md) | Tenants, virtual keys, the vault, OpenAI and Anthropic with streaming |
| [v0.2.0](docs/releases/v0.2.0.md) | Limits and budgets, sign-in, roles, reports, tenant deletion |
| [v0.3.0](docs/releases/v0.3.0.md) | Events, external encryption key, restore drill, upgrade policy |
| [v0.4.0](docs/releases/v0.4.0.md) | Several instances, Kubernetes, cells |
| [v0.5.0](docs/releases/v0.5.0.md) | The security kernel, and organizations that run their own tenants |
| [v0.6.0](docs/releases/v0.6.0.md) | The credential broker |
| [v0.7.0](docs/releases/v0.7.0.md) | Pseudonymization |
| **[v1.0.0](docs/releases/v1.0.0.md)** | **Hardening: the current release.** An assessment by an automated reviewer that wrote none of the code, measured performance, stricter defaults, a chart in the registry |

Upgrading from v0.7? Start from [the checklist](docs/operations/upgrade.md#the-upgrade-to-v100-step-by-step). The plan is in the
[roadmap](planning/roadmap.md).

## The name

*Pandokos* is the Greek word for an inn that receives everyone. It gave the Arabic *funduq* and the Italian *fondaco*:
a trading house where merchants from different places were lodged, and their goods kept safe, under the authority of the
host. Many tenants under one roof, each with its own space and its own keys.

---

<p align="center">
  <a href="CONTRIBUTING.md">Contributing</a> ·
  <a href="SECURITY.md">Report a vulnerability</a> ·
  <a href="LICENSE">Apache License 2.0</a>
</p>

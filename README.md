# Pandokos

**LLM access for every tenant of your platform, isolated by design, not by convention.**

Pandokos is a self-hosted, multi-tenant LLM proxy for teams that build platforms. Each tenant brings
its own provider keys into a write-only vault, calls OpenAI and Anthropic APIs with the stock SDKs,
and authenticates with virtual keys or with tokens from its own identity provider; every call is
metered. Tenants are kept apart by PostgreSQL row-level security. All of it is in the Apache 2.0
core: there is no enterprise edition.

Pandokos is built as a security kernel (tenancy, identity, authorization, keys, audit, events, the
lifecycle of a tenant's data) with products on top of it. The language-model gateway is the first module
and the credential broker, through which a tenant's programs call external APIs without holding their
credentials, is the second (from v0.6), and [pseudonymization](docs/operations/pseudonymization.md), which keeps the personal
data a tenant chooses out of model calls, is the third (from v0.7); the design is in
[kernel and modules](planning/proposals/kernel-and-modules-high-level-design.md).

Federated identity is tested in CI against **Keycloak 26.8**, **Ory Hydra v26.2** and
**Authentik 2026.11** ([trusted issuers](docs/operations/tokens.md)).

[![CI](https://github.com/pandokos/pandokos/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/pandokos/pandokos/actions/workflows/ci.yml)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-blue)](LICENSE)
[![Release](https://img.shields.io/github/v/release/pandokos/pandokos)](https://github.com/pandokos/pandokos/releases)

## How it compares

Pandokos is younger and narrower than LiteLLM and Bifrost. It does fewer things, and puts tenant
isolation, custody of tenants' keys and federated identity in the open-source core.

✅ in the open-source core · 💼 enterprise edition only · 🗓️ on the Pandokos roadmap · ➖ not planned

| | Pandokos | LiteLLM | Bifrost |
|---|---|---|---|
| License | Apache 2.0, one edition | MIT core, commercial enterprise edition | Apache 2.0 core, commercial enterprise edition |
| Written in | Go | Python | Go |
| **Tenants and secrets** | | | |
| Unit of isolation | ✅ tenant, within an organization that administers its own tenants (from v0.5), enforced by PostgreSQL row-level security and separate database roles | ✅ team · 💼 organization | ✅ customer and team · 💼 business unit |
| Tenants' own provider keys (BYOK) | ✅ write-only vault, envelope encryption with per-tenant keys | ✅ provider keys encrypted in the database · 💼 team-managed models | ✅ provider keys · 💼 secret managers |
| Key-encryption key in an external KMS or secret manager | ✅ the transit engine of OpenBao or HashiCorp Vault, from v0.3 · 🗓️ cloud KMS after v1.0 | 💼 | 💼 |
| **Identity and control** | | | |
| Calls authenticated with tokens from your IdP (JWT) | ✅ tested on Keycloak, Ory Hydra, Authentik | 💼 | 💼 OIDC and JWT (SSO) |
| People sign in with SSO or OIDC | ✅ local accounts and any OpenID Connect provider, with group rules | 💼 free up to 5 users | 💼 |
| Roles (RBAC) | ✅ fifteen built-in roles (fourteen up to v0.6) at the platform, the organization and the tenant, custom roles per tenant, support actions with a stated reason | 💼 | 💼 |
| Audit log of administrative changes | ✅ atomic, append-only, sealed in a hash chain per tenant, one per organization and one for the platform, which `pandokos audit verify` checks | 💼 | 💼 |
| **Spend** | | | |
| Usage and cost of every call | ✅ without prompts or completions, in the tenant's own currency with its own price lists, readable by the tenant only | ✅ | ✅ |
| Rate limits, quotas, budgets | ✅ shared across replicas through Valkey (from v0.4), in the tenant's time zone and active currency | ✅ | ✅ |
| Usage and limit events to external systems | ✅ signed webhooks and a pull API, CloudEvents 1.0, at least once with retries, dead letters and replay | ✅ logging integrations · 💼 some destinations (Pub/Sub, GCS) | ✅ Prometheus and OpenTelemetry · 💼 log exports |
| **Providers and traffic** | | | |
| Providers | OpenAI, Anthropic, any OpenAI-compatible API · 🗓️ Gemini, Azure OpenAI (not scheduled) | 100+ | 23+ |
| Fallbacks, load balancing, routing | ➖ a transparent proxy by design | ✅ | ✅ · 💼 adaptive |
| Caching | ➖ | ✅ | ✅ semantic |
| Guardrails and moderation | ➖ | ✅ custom, Presidio · 💼 built-in | 💼 |
| MCP gateway | ➖ | ✅ | ✅ |
| **Operations** | | | |
| Administration | API and CLI · ➖ web UI | ✅ web UI | ✅ web UI |
| Replicas behind a load balancer | ✅ a shared counter store, Compose references with HAProxy and Traefik, a Helm chart for Kubernetes (from v0.4) | ✅ | 💼 clustering |
| Restore and upgrade | ✅ a restore drill in CI, the loss of the key included; the upgrade from the previous minor tested on every change | a version support policy (the four latest minor lines) | migration guides |
| Ready for production | not yet (v0.7) | ✅ | ✅ |

Compared from the public documentation in November 2026: LiteLLM [enterprise
features](https://docs.litellm.ai/docs/enterprise), [multi-tenancy](https://docs.litellm.ai/docs/proxy/multi_tenant_architecture) and
[logging](https://docs.litellm.ai/docs/proxy/logging);
Bifrost [repository](https://github.com/maximhq/bifrost), [governance](https://docs.getbifrost.ai/features/governance),
[enterprise governance](https://docs.getbifrost.ai/enterprise/advanced-governance) and
[secret management](https://docs.getbifrost.ai/deployment-guides/helm/secret-management) and
[log exports](https://docs.getbifrost.ai/enterprise/log-exports). If a cell is
wrong or out of date, please open an issue. What Pandokos will not become is in
[What it is not](#what-it-is-not).

## Quick start

From nothing to a first OpenAI call through Pandokos in three commands, on your machine. You need
Docker with Compose v2, `openssl`, `curl` and an OpenAI API key. This is a local trial, **not a
production setup**: one instance, PostgreSQL in a container, a self-signed certificate, ports
published on `127.0.0.1` only.

https://github.com/user-attachments/assets/eb59d47f-a988-45dd-bb48-637374107999

**1. Get the deployment files of the latest release.**

```bash
git clone --depth 1 --branch v0.7.0 https://github.com/pandokos/pandokos.git && cd pandokos/deploy/compose
```

**2. Run the guided setup.** It starts Pandokos and PostgreSQL with the published image
`ghcr.io/pandokos/pandokos:0.7`, creates an organization `demo-org` with a tenant `demo`, stores your OpenAI key in the tenant's vault
and issues a virtual key into `quickstart.key`. It explains each step and waits for Enter before it
(`--yes` does not wait). The OpenAI key is taken from `OPENAI_API_KEY` or asked for without echo; it
reaches Pandokos through standard input, is never written to disk and can never be read back.

```bash
./quickstart.sh
```

**3. Call it.** The request is the one you would send to OpenAI: only the address and the key change.

```bash
curl -sS --cacert secrets/tls_cert https://localhost:8080/openai/v1/chat/completions \
  -H "Authorization: Bearer $(cat quickstart.key)" -H "Content-Type: application/json" \
  -d '{"model":"gpt-4o-mini","messages":[{"role":"user","content":"Say hello from Pandokos."}]}'
```

`--cacert` makes curl trust the self-signed certificate. The official OpenAI SDKs work unchanged: set
`base_url` to `https://localhost:8080/openai/v1` and the API key to the content of `quickstart.key`.
Every call leaves a usage record with tokens and estimated cost, without content; the script prints
the command that lists them. Running the script again skips what is done; `docker compose down -v`
removes everything. Each step by hand, streaming, the SDKs in Python and TypeScript, Anthropic and the
details of each choice are in the [Docker Compose reference](docs/operations/compose.md).

## Status

> **v0.7.0 (Pseudonymization) is the current release ([release page](docs/releases/v0.7.0.md)); it breaks compatibility with v0.6 in the ways its page lists (a custom role that exports a tenant needs one more permission, `pseudonymization-user` is now the name of a built-in role, `events.webhook.private_hosts` also allows the export of the text of protected calls), and the upgrade from v0.6 rolls but ends with `pandokos upgrade complete`; once an account is bound to a policy, v0.6 must not serve traffic again, so read its breaking changes and upgrade notes before upgrading.** v0.6.0 (Credential broker, [release page](docs/releases/v0.6.0.md)), v0.5.0 (Kernel and organizations, [release page](docs/releases/v0.5.0.md)), v0.4.0 (Scale-out, [release page](docs/releases/v0.4.0.md)) and its fix release v0.4.1 ([release page](docs/releases/v0.4.1.md)), v0.3.0 (Ready to operate, [release page](docs/releases/v0.3.0.md)), v0.2.0 (Governance, [release page](docs/releases/v0.2.0.md)), v0.1.0 (Core BYOK, [release page](docs/releases/v0.1.0.md)) and its fix release v0.1.1 ([release page](docs/releases/v0.1.1.md)) came first. Unmodified OpenAI and Anthropic SDKs call models through Pandokos with a virtual key, streaming included, using the calling tenant's own stored credential (BYOK). Each authenticated request leaves one usage record with tokens and estimated cost ([docs/operations/usage.md](docs/operations/usage.md)) and two OpenTelemetry spans ([docs/operations/telemetry.md](docs/operations/telemetry.md)); every outbound connection passes an address-checking egress guard, and OpenAI-compatible providers are added by configuration ([docs/operations/providers.md](docs/operations/providers.md)). Callers authenticate with virtual keys; `pandokos init` issues the first platform key, and the CLI (a client of the administration API) creates tenants, service accounts and keys (first run: [docs/operations/keys.md](docs/operations/keys.md)). Tenants store provider credentials in a vault that nobody can read back ([docs/operations/vault.md](docs/operations/vault.md)), and the platform admin maintains a catalogue of providers, endpoints and models with grants and versioned prices ([docs/operations/catalogue.md](docs/operations/catalogue.md)). A Docker Compose reference takes you from nothing to a first call ([docs/operations/compose.md](docs/operations/compose.md)). Callers can also authenticate with a token from a trusted issuer that their organization registers, whose identity is mapped onto one service account ([docs/operations/tokens.md](docs/operations/tokens.md)). Requests per minute, tokens per minute and requests in flight are limited per tenant, service account and key, shared across the instances through Valkey (or counted by each instance with the default in-memory store), with a documented bound on the overshoot, and quotas and budgets of requests, tokens and cost per day or month, in the time zone of each tenant, are counted against the usage ledger; rules, scoped to a provider or model and with soft thresholds, are written through the administration API and the CLI ([docs/operations/limits.md](docs/operations/limits.md)). Each tenant can keep price lists of its own, one per currency, and choose an active currency: its costs, budgets and ceilings are in that currency, nothing is converted, and each usage record names the price source. Usage records, limit events and price lists are the tenant's, and the platform does not read them through the product ([docs/operations/usage.md](docs/operations/usage.md), [docs/operations/catalogue.md](docs/operations/catalogue.md)). People administer Pandokos from a browser client or with their identity provider: local accounts with Argon2id passwords, throttling and a forced first change, server-side sessions in a cookie that scripts cannot read, sign-in through an OpenID Connect provider with group rules, memberships in tenants, and idempotency keys on create operations ([docs/operations/sign-in.md](docs/operations/sign-in.md)); fifteen built-in roles at the platform, the organization and the tenant (`connection-user` and `pseudonymization-user`, roles of programs, among them), custom roles that a tenant writes itself, a rule that nobody hands out a permission they do not hold, and support actions through which the platform acts inside a tenant for a stated reason ([docs/operations/roles.md](docs/operations/roles.md)). Metrics are exported over OTLP and served for Prometheus, with no tenant in any metric, log line or span ([metrics reference](docs/reference/metrics.md), [log reference](docs/reference/logs.md)); a tenant reads reports of who spent what and exports its usage ([docs/operations/usage.md](docs/operations/usage.md#11-reports)), reads its audit log, which is sealed in a hash chain that `pandokos audit verify` checks ([docs/operations/audit.md](docs/operations/audit.md)), and keeps its configuration as a document with `pandokos export` and `pandokos apply` ([docs/operations/declarative.md](docs/operations/declarative.md)); a tenant exports its data and is then deleted in stages with cryptographic erasure and a completion record, and the key-encryption key is rotated without any action by tenants ([docs/operations/tenant-deletion.md](docs/operations/tenant-deletion.md), [docs/operations/vault.md](docs/operations/vault.md)). Epics 4 (identity federation and RBAC), 5 (limits and budgets), 6 (observability, reports and lifecycle) and 12 (operability) are complete: sprints 6.1 to 6.3 are in v0.2, and sprint 6.4 and epic 12 are in v0.3.0; epic 8 (scale-out, sprints 8.1 to 8.4) is in v0.4.0 ([record](docs/history/epic-08-scale-out/README.md)), epics 14 (kernel boundary) and 13 (organizations) are in v0.5.0, epic 15 (credential broker) is in v0.6.0 and epic 16 (pseudonymization) is in v0.7.0. Usage and limit events leave by signed webhook or are pulled over the API, in CloudEvents 1.0, written in the transaction of the fact ([events guide](docs/operations/events.md)). The key-encryption key can be held by the transit engine of an OpenBao or HashiCorp Vault service, so that none is on the Pandokos hosts ([external key guide](docs/operations/external-key.md)). The threat model has been reviewed against the code, every threat naming its control and the test that proves it, for v0.3.0, for v0.4.0 ([review record](docs/architecture/threat-model-review-2026-12.md)), for v0.5.0 ([review record](docs/architecture/threat-model-review-2026-12b.md)) for v0.6.0 ([review record](docs/architecture/threat-model-review-2026-12c.md)) and again for v0.7.0 ([review record](docs/architecture/threat-model-review-2026-12d.md)), and every parser of network input is fuzzed in CI. A restore from backups, the loss of the key included, is executed by a test suite ([backup and restore](docs/operations/backup-and-restore.md), [drill record](docs/operations/restore-drill-2026-12c.md)), the upgrade from the previous minor (today from v0.6.x, rolling) follows a stated policy tested under traffic ([upgrade guide](docs/operations/upgrade.md)), and an installation is what its configuration and its declarative documents say ([docs/operations/declarative.md](docs/operations/declarative.md)). Several instances share their limit counters in Valkey, behind a load balancer ([running several instances](docs/operations/replicas.md), [the load balancer](docs/operations/load-balancer.md)); the three roles can run as separate processes, a Helm chart installs them on Kubernetes ([docs/operations/kubernetes.md](docs/operations/kubernetes.md)) and, from v0.4 on, a minor upgrade can roll when its migrations say so ([upgrade guide](docs/operations/upgrade.md#versions-that-may-run-together)). A cell can be pinned to one organization as a silo, behind an edge that routes each organization to its cell, and an organization moves between cells with all its tenants with `pandokos organization-move`, which replaces the `tenant-move` of v0.4 ([cells](docs/operations/cells.md), [moving an organization](docs/operations/organization-move.md)); a token of a trusted issuer can be bound to the caller's client certificate, RFC 8705 ([certificate-bound tokens](docs/operations/certificate-bound-tokens.md)). Since v0.5 the code is divided into a security kernel, modules and a runtime shell, the gateway is the first module, `llm-gateway`, and an import test and the linter keep the boundary, with nothing changed for installations ([ADR 0088](docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md), [record](docs/history/epic-14-kernel-boundary/README.md)). The topology is platform, organization, tenant, and an organization creates and administers its own tenants, with its own administrators, service accounts, users and token issuers (one identity maps onto one account, and a token names no tenant), its own sign-in provider, model grants and ceilings on its tenants, usage totals, audit log, event log and key-encryption key (optionally a key of its own in the transit service); the database isolates each organization from the others, and on upgrade every tenant of v0.4 gets an organization of its own with no change of behaviour ([organizations guide](docs/operations/organizations.md), [record](docs/history/epic-13-organizations/README.md)). Since v0.6 the second module, `credential-broker` ([record](docs/history/epic-15-credential-broker/README.md)), holds a tenant's connections to external APIs and their sealed credentials, renews the OAuth 2.0 tokens of those that expire, and a program calls an API through a connection without seeing the credential; a tenant reads the records of its calls, its organization and the platform can stop a connection or destroy what it holds, with a reason, and connections are exported without secrets, erased with the tenant and moved with its organization ([connections guide](docs/operations/connections.md)). Brokered calls are off by default. Since v0.7 the third module, `pseudonymization` ([record](docs/history/epic-16-pseudonymization/README.md)), keeps the personal data a tenant chooses out of model calls: for the accounts with a policy the gateway replaces personal values with tokens before a model call and restores the answer, streams included; a direct API does the same for programs; names and addresses need an optional second container. Detection is not perfect and some places of a request stay in clear ([guide](docs/operations/pseudonymization.md)). There is no multi-factor authentication and no independent security assessment yet (epic 10): **not for production**. Requirements, architecture and plan are written and open for review; see [Documentation](#documentation) and [Roadmap](#roadmap).

## What it is

Pandokos is a self-hostable proxy that lets an organization expose LLM capabilities to several independent tenants while keeping identities, permissions, credentials, quotas, usage and administrative data strictly separated.

It can run as an internal component of a SaaS platform or as a standalone service offered to multiple organizations.

Tenants use LLM models with **BYOK** (bring your own key): each tenant supplies its own provider credentials and bears the cost directly. Pandokos keeps the keys, injects them, and measures every call.

## Responsibilities

- authentication of callers and authorization of operations (RBAC);
- strict tenant data isolation, enforced down to the database (row-level security);
- custody and controlled use of provider credentials and secrets (vault, envelope encryption);
- forwarding of requests to LLM providers, including streaming;
- calls to the external APIs of a tenant's connections, with the tenant's credential injected (from v0.6);
- replacing the personal data a tenant chooses with tokens before a model call, and restoring it (from v0.7);
- rate limiting, quotas and spend control;
- audit log, usage and cost ledger;
- distributed tracing and metrics with OpenTelemetry (OTLP);
- administration of tenants, identities, roles, providers and models;
- usage events for external systems, such as billing.

## What it is not

Pandokos is deliberately not an identity provider, an agent or workflow framework, a prompt manager or store, a semantic cache, a content-moderation or guardrail engine, a router that picks models, falls back or balances load, a translator between provider APIs, a complete billing system, a model hosting platform, or a general-purpose API gateway ([non-goals](docs/requirements/README.md#non-goals)).

## Design principles

1. Multi-tenancy by default, not an optional feature.
2. Defense in depth: authentication, authorization, database-level isolation and secret protection work together.
3. The tenant is never taken on trust from the client; it derives from an authenticated, authorized context.
4. Provider secrets are never returned in clear text after they are written.
5. Observability without indiscriminate content collection: prompts and completions are not stored by default.
6. Separation between control plane and data plane.
7. Operational portability: simple single-host installs and distributed deployments, without requiring Kubernetes.

## Documentation

- [Requirements](docs/requirements/README.md): what Pandokos must guarantee, by release.
- [Architecture](docs/architecture/overview.md), with the [data model](docs/architecture/data-model.md) and the [security model](docs/architecture/security-model.md) and its threat model review records of [November 2026](docs/architecture/threat-model-review-2026-11.md), [December 2026](docs/architecture/threat-model-review-2026-12.md) (v0.4.0), [December 2026, v0.5.0](docs/architecture/threat-model-review-2026-12b.md), [December 2026, v0.6.0](docs/architecture/threat-model-review-2026-12c.md) and [December 2026, v0.7.0](docs/architecture/threat-model-review-2026-12d.md).
- [Decision records](docs/adr/README.md): why it is built this way, the [kernel, modules and the import rule](docs/adr/0088-kernel-modules-and-runtime-shell-the-import-rule-and-the-ownership-map.md) and [organizations, the third scope of isolation](docs/adr/0089-organizations-the-third-scope-of-isolation-and-authorization.md) among them.
- [Deploying Pandokos](docs/operations/deployment.md): which configuration to choose, from one container to several instances behind a load balancer and to Kubernetes, and a build from source for developers; the [configuration reference](docs/operations/configuration.md), the [database guide](docs/operations/database.md), [keys, `init` and revocation](docs/operations/keys.md), the [vault and the key-encryption key](docs/operations/vault.md), the [external key-encryption key (OpenBao or HashiCorp Vault transit)](docs/operations/external-key.md) with [a transit key for each organization](docs/operations/external-key.md#13-a-transit-key-for-each-organization), [organizations: their tenants, people, programs, governance and keys](docs/operations/organizations.md), the [catalogue and prices](docs/operations/catalogue.md), the [gateway guide](docs/operations/gateway.md), [pseudonymization](docs/operations/pseudonymization.md), with [protected model calls](docs/operations/protected-calls.md), the [recognizer of names and addresses](docs/operations/recognizer.md) and the [guide for integrators](docs/operations/pseudonymization-integration.md), [providers (OpenAI-compatible, Anthropic)](docs/operations/providers.md), the [Docker Compose reference](docs/operations/compose.md), [limits, quotas and budgets](docs/operations/limits.md), [running several instances with a shared counter store](docs/operations/replicas.md) and [the load balancer in front of them](docs/operations/load-balancer.md), [usage and the ledger](docs/operations/usage.md), [signing people in](docs/operations/sign-in.md), the people of an organization and [its own sign-in provider](docs/operations/sign-in.md#9b-the-provider-of-an-organization), [roles, custom roles and support actions](docs/operations/roles.md), [connections of the credential broker](docs/operations/connections.md) and [building on them](docs/operations/connections-integration.md), [trusted issuers and tokens](docs/operations/tokens.md), [telemetry](docs/operations/telemetry.md), [usage reports and exports](docs/operations/usage.md#11-reports), [the audit log and its hash chain](docs/operations/audit.md), [declarative configuration (`export` and `apply`, token issuers, subject mappings, event destinations and the external reference included)](docs/operations/declarative.md), [deleting a tenant](docs/operations/tenant-deletion.md), [backup and restore](docs/operations/backup-and-restore.md) with the [restore drill record](docs/operations/restore-drill-2026-12c.md), [upgrading and the upgrade policy](docs/operations/upgrade.md), [the tenant data export](docs/operations/tenant-export.md), [cells: pool, silo and bridge](docs/operations/cells.md) and [scaling a cell](docs/operations/cells.md#8-scaling-a-cell), [moving a tenant between cells in v0.4](docs/operations/tenant-move.md) and, from v0.5, [moving an organization](docs/operations/organization-move.md), [tokens bound to client certificates](docs/operations/certificate-bound-tokens.md), [events for external systems: webhooks and the pull export](docs/operations/events.md) with the [event reference](docs/reference/events.md), the [behaviour on failure](docs/reference/failure-behaviour.md), [TLS](docs/operations/tls.md) [running the container image](docs/operations/container.md), including how to verify a release, and [running on Kubernetes](docs/operations/kubernetes.md) with the Helm chart in `deploy/helm/pandokos` and its [optional autoscaler for the gateway](docs/operations/kubernetes.md#autoscaling-the-gateway).
- Reference: the [administration API](docs/reference/admin-api.md), the [permissions and built-in roles](docs/reference/permissions.md), the [metrics](docs/reference/metrics.md), the [log messages](docs/reference/logs.md), the [tenant export schema](docs/reference/tenant-export.v1.schema.json) and the [data flows](docs/reference/data-flows.md): what each destination receives.
- [History](docs/history/README.md): the record of each completed epic, with the designs of its sprints, most recently the [kernel boundary](docs/history/epic-14-kernel-boundary/README.md) (sprints 14.1 to 14.3), [organizations](docs/history/epic-13-organizations/README.md) (sprints 13.1 to 13.4), the [credential broker](docs/history/epic-15-credential-broker/README.md) (sprints 15.1 to 15.4) and [pseudonymization](docs/history/epic-16-pseudonymization/README.md) (sprints 16.1 to 16.5).
- [Releases](docs/releases/): the page of each release, most recently [v0.7.0](docs/releases/v0.7.0.md).
- [Planning](planning/roadmap.md): epics and sprints.

## Roadmap

| Release | Theme | Status |
|---|---|---|
| v0.1 | Core BYOK: tenants, virtual keys, vault, OpenAI and Anthropic passthrough with streaming, usage ledger | released ([v0.1.0](docs/releases/v0.1.0.md), [v0.1.1](docs/releases/v0.1.1.md)) |
| v0.2 | Governance: rate limits and budgets, sign-in with local accounts or OIDC, roles, reports, tenant deletion | released ([v0.2.0](docs/releases/v0.2.0.md)) |
| v0.3 | Ready to operate: usage events, external key-encryption key, threat model review, restore drill, upgrade policy | released ([v0.3.0](docs/releases/v0.3.0.md)) |
| v0.4 | Scale-out: replicas, Kubernetes, dedicated cells, certificate-bound tokens ([epic 8](docs/history/epic-08-scale-out/README.md)) | released ([v0.4.0](docs/releases/v0.4.0.md), [v0.4.1](docs/releases/v0.4.1.md)) |
| v0.5 | Kernel and organizations: the gateway becomes the first module, `llm-gateway`, on a security kernel, with no change for installations ([epic 14](docs/history/epic-14-kernel-boundary/README.md)); a customer administers its own tenants, with its own issuers, ceilings, usage totals, audit log and key-encryption key ([epic 13](docs/history/epic-13-organizations/README.md)) | released ([v0.5.0](docs/releases/v0.5.0.md)) |
| v0.6 | Credential broker: programs call external APIs through Pandokos, which injects the tenant's credential (`credential-broker`, [epic 15](docs/history/epic-15-credential-broker/README.md)) | released ([v0.6.0](docs/releases/v0.6.0.md)) |
| v0.7 | Pseudonymization: the personal data a tenant chooses is replaced with tokens before a model call and restored in the answer, or protected and restored through an API (`pseudonymization`, [epic 16](docs/history/epic-16-pseudonymization/README.md)) | **current release** ([v0.7.0](docs/releases/v0.7.0.md)) |
| v1.0 | Hardening: independent security assessment, measured performance, the three modules included | planned |

More providers (Gemini, Azure OpenAI) are not scheduled.

Details are in the [roadmap](planning/roadmap.md).

## The name

*Pandokos* is the Greek word for an inn that receives everyone. The same word gave the Arabic *funduq* and the Italian *fondaco*: a trading house where merchants from different places were lodged and their goods kept safe under the authority of the host. That is the idea behind the project: many tenants under one roof, each with its own space and its own keys.

## Contributing and security

- Contribution guidelines: [CONTRIBUTING.md](CONTRIBUTING.md)
- Reporting a vulnerability: [SECURITY.md](SECURITY.md)

## License

Licensed under the [Apache License 2.0](LICENSE).

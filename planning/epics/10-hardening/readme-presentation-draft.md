# Draft — the presentation of Pandokos in the README (target: v1.0.0)

**Status: used in sprint 10.3.** The README of 1.0 was rewritten before that sprint, so it took from this draft only what was not there
([10.3, section 9](10.3-documentation-and-1.0/sprint.md#9-readme-index-and-requirements)). The draft stays as it was written. It is an attachment of
[epic 10](epic.md), sprint 10.3, and follows the accepted
[kernel and modules proposal](../../proposals/kernel-and-modules-high-level-design.md) (section 3.1).

This is a draft of the top of `README.md` as it would read at 1.0, when the three modules exist.
Below it, the notes say what changes in the rest of the README and what is written earlier (v0.5).

---

# Pandokos

**The security boundary between your tenants' applications and the outside world.**

Self-hosted, multi-tenant, open source. Isolated by design, not by convention.

Applications need services that live outside: public language models, SaaS APIs, partner systems.
Each call that leaves carries something worth protecting — a provider key, an API password, a
customer's personal data. Pandokos stands on the line. Every call that crosses it passes through
Pandokos, which checks who is calling and what they may do, adds the secret the application never
holds, replaces personal data before it leaves and puts it back in the answer, counts, limits and
records.

```text
   your tenants' applications                 Pandokos                       outside world
 ┌─────────────────────────────┐   ┌──────────────────────────────────┐   ┌────────────────┐
 │ hold only a Pandokos key or │──▶│ who is calling? may they?        │──▶│ language models│
 │ a token of their identity   │   │ add the credential               │   │                │
 │ provider; never a provider  │   │ replace personal data            │   │ external APIs  │
 │ key, never personal data    │◀──│ restore it in the answer         │◀──│                │
 │ sent outside                │   │ count, limit, audit              │   │                │
 └─────────────────────────────┘   └──────────────────────────────────┘   └────────────────┘
```

### Three modules on one security kernel

| Module | What it does |
|---|---|
| **LLM gateway** | Calls OpenAI, Anthropic and compatible APIs with the stock SDKs, streaming included. Each tenant's provider keys stay in Pandokos; every call is metered in tokens and cost, against the tenant's own limits, quotas and budgets. |
| **Credential broker** | Calls any external API through a connection the tenant declares. Pandokos injects the credential; the application only knows the name of the connection. |
| **Pseudonymization** | Replaces the personal data the tenant chooses to protect — e-mail addresses, phone numbers, IBANs, tax codes, its own patterns — with tokens before a request leaves, and restores them in the answer. Works inside the LLM gateway and as a service of its own. Personal values are kept encrypted, erasable person by person. |

All three use the same **kernel**:

- **Platform, organizations, tenants.** A service provider runs one installation; each customer
  organization administers its own tenants; each tenant is isolated down to the database
  (PostgreSQL row-level security, separate roles).
- **Identity.** Virtual keys, or tokens from the organization's own identity provider (tested with
  Keycloak, Ory Hydra and Authentik), optionally bound to a client certificate; people sign in with
  local accounts or any OpenID Connect provider; built-in and custom roles.
- **Keys.** Envelope encryption with a key per organization and per tenant; the master key can live
  in OpenBao or HashiCorp Vault; erasing a tenant destroys its key, backups included.
- **Audit and events.** An append-only audit log sealed in a hash chain per tenant, per
  organization and for the platform; usage and limit events by signed webhook, in CloudEvents.

Everything is in the Apache 2.0 core. There is no enterprise edition.

### Who it is for

- A **SaaS vendor** that gives each of its customers language models, integrations or both, without
  holding their keys in application code.
- A **company** that opens one tenant per department or product team, and wants one place where
  every outbound call is authorized, metered and free of personal data it should not carry.
- A **service provider** that runs Pandokos for several customer organizations.

---

## Notes on the rest of the README

- **How it compares.** Today's table compares Pandokos with two LLM proxies. At 1.0 it keeps that
  comparison for the LLM gateway and adds two rows: "personal data replaced and restored" (today
  ➖, at 1.0 ✅) and "credentials injected into calls to any API" (✅). Other products are named only
  after checking their public documentation at the time of writing, as today.
- **Status.** Today it is one paragraph of more than 900 words. It becomes five lines: the current
  release and its page, whether it is ready for production, and a link to a feature list in the
  documentation, where the detail moves.
- **What it is / Responsibilities.** Merged into the sections above (boundary, modules, kernel).
- **What it is not.** Two entries contradict the new modules and are reworded:
  - "a content-moderation or guardrail engine" → "a content-moderation engine: it replaces personal
    data the tenant chose to protect; it does not judge what a prompt or an answer says";
  - "a general-purpose API gateway" → "a general-purpose API gateway: the credential broker injects
    credentials into calls to connections a tenant declares; it does not publish, route or
    transform APIs".
  The non-goals of the requirements change the same way.
- **Design principles.** One principle is added: "Secrets and personal data cross the boundary only
  in the direction and the form the tenant allows."
- **The name.** Kept as it is: the *fondaco* — merchants from different places lodged under one roof,
  their goods kept safe under the authority of the host — fits a security boundary even better
  than it fit a proxy.

## Before 1.0

- **v0.5 (epic 14).** One sentence under the tagline: "The language-model gateway is the first
  module on a security kernel that further modules will share
  (with a link to `planning/proposals/kernel-and-modules-high-level-design.md`)."
- **v0.6 and v0.7.** Each release adds its module to the "Status" lines and to the comparison,
  without rewriting the presentation.
- **v1.0 (epic 10).** The presentation above replaces today's top of the README; the documentation
  index is reorganized by kernel and module.

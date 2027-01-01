# Declarative configuration guide

`pandokos export` writes the configuration of the platform or of one tenant as a YAML document, and
`pandokos apply` brings an installation in line with a document, through the administration API
([ADR 0066](../adr/0066-declarative-export-and-apply.md), [ADR 0019](../adr/0019-configuration.md)).
The document can be reviewed, kept in version control and repeated; the database is not a second source
of truth, because every change goes through the same operations, permissions and audit rows as a manual
one. Both commands authenticate as every API command does ([admin API](../reference/admin-api.md)).

```sh
pandokos export --tenant demo --out demo.yaml        # or --platform; without --out, standard output
pandokos apply --tenant demo --file demo.yaml --dry-run
pandokos apply --tenant demo --file demo.yaml
```

## 1. The document

A document is one YAML file of at most 4 MiB, with no anchors or aliases and no unknown member. It starts
with `pandokos: v1` and a `kind`: `platform`, `organization` or `tenant`. Resources are named by their **natural keys**;
the members of an item are those of the create body of the API, minus what the server sets (IDs, times,
computed states). Rates and amounts are decimal strings and are never converted.

| Kind | Section | Natural key | Members |
|---|---|---|---|
| `platform` | `providers` | `name` | `api_family`, `display_name`, `description`, `dataset_provider`, `stream_usage_option`, `endpoints` |
| | `providers[].endpoints` | `name` within the provider | `base_url`, `region`, `private`, `is_default`, `description` |
| | `models` | `provider`, `name` | `upstream_id`, `display_name`, `description`, `status`, `availability`, `capabilities`, `context_window`, `max_output_tokens`, `default_output_tokens` |
| | `model_grants` | `provider`, `model` | `organizations` (the **names** of the organizations the platform grants the model to; a member `tenant` or `tenants` is rejected with its path) |
| | `price_overrides` | `provider`, `model`, `valid_from` | `note`, `currency`, `rates` |
| | `organizations` | `name` | `display_name`, `max_tenants`, `billing_currency` (apply updates; it never creates an organization) |
| | `platform_limits` | `organization` (a name, or `default`), `provider`, `model`, `metric`, `currency` | `limit` or `amount`, `enforce`, `thresholds` (a member `tenant` is rejected with its path) |
| | `organization_limit_time_zones` | `organization` | `time_zone` |
| | `platform_issuers` | `name` | `description`, `issuer`, `audience`, `jwks_uri`, `algorithms`, `subject_claim`, `required_claims`, `enabled`, `require_certificate_binding`, `client_certificate_authorities`. A platform issuer authenticates the platform's service accounts only: a document that writes `tenants` or the member for the tenant claim on it is refused with a message that names the organization document |
| | `service_accounts` | `name` | `description`, `valid_from`, `valid_until`, `roles` (platform roles); never a key |
| | `subject_mappings` | `issuer` (a name), `subject` | `service_account` (a name of the platform), `description` |
| `organization` | `service_accounts` | `name` | `description`, `valid_from`, `valid_until`, `roles` (organization roles); never a key |
| | `token_issuers` | `name` | `description`, `issuer`, `audience`, `jwks_uri`, `algorithms`, `subject_claim`, `required_claims`, `enabled`, `require_certificate_binding`, `client_certificate_authorities` |
| | `subject_mappings` | `issuer` (a name), `subject` | `service_account` (a name of the organization), `description`: the mappings onto the organization's own accounts only |
| | `model_grants` | `provider`, `model` | `tenants` (the **names** of the organization's tenants it grants the model to) |
| | `limits` | `tenant` (a name, or `default`), `provider`, `model`, `metric`, `currency` | `limit` or `amount`, `enforce`, `thresholds`: the organization's ceilings on its tenants |
| | `event_webhook` | none | `url`, `enabled`; **the signing secret is never in a document**: `apply` writes the one it creates once to the file `organization-event-webhook` of `--secrets-out`, and without `--secrets-out` an absent webhook is skipped and the plan says so |
| | `signin_provider` | none | `issuer`, `client_id`, `client_auth`, `scopes`, `algorithms`, `name_claim`, `email_claim`, `groups_claim`, `group_rules`, `auto_provision`, `display_name`, `enabled`; **the client secret is never in a document** (a document that carries it is refused): `apply` changes a registered provider and keeps its secret, a provider the cell does not have, and a new `issuer` (the kept secret does not follow it), are conflicts ("register it with its client secret first", "register it again with its client secret"; `organization signin-provider set`), and a document without the section leaves the provider alone |
| | `tenants` | `name` | `external_reference`. This section **never creates a tenant**: a name that is not a tenant of the organization is a `conflict`, and the reference is the one member the organization sets |
| | `oauth_applications` | `name` | `description`, `base_url`, `authorization_url`, `token_url`, `revocation_url`, `client_id`, `client_auth`, `scopes`, `authorization_params`, `enabled`; **never the client secret**. An application the cell does not have, and a change that ends every consent, are a `conflict` ([connections guide](connections.md#the-applications-of-an-organization)). Reading an organization needs `organization_oauth_application:read` |
| `tenant` | `settings` | none | `time_zone`, `active_currency`, `metadata_keys` |
| | `model_restriction` | none | `models` (`provider/model` references) |
| | `roles` | `name` (custom roles only) | `description`, `permissions` |
| | `service_accounts` | `name` | `description`, `valid_from`, `valid_until`, `roles` |
| | `connections` | `name` | `description`, `base_url`, `private`, `enabled`, `scheme` (`type`, `header_name`, `username`, `token_url`, `client_id`, `client_auth`, `scopes`, `application`), `access` (`all`, `service_accounts` by name); **never the credential or a consent**. An update that would discard a stored credential or a consent is a `conflict`; a change of the scopes is an update; an entry that would enable a connection stopped by the platform or the organization is a `conflict` ([connections guide](connections.md#8-configuration-as-a-document)). Reading a tenant needs `connection:read` |
| | `limits` | `subject`, `provider`, `model`, `metric`, `currency` | `limit` or `amount`, `enforce`, `thresholds` |
| | `price_lists` | `currency` | `versions` |
| | `price_lists[].versions` | `provider`, `model`, `valid_from` | `note`, `rates` (`category`, `threshold`, `rate`) |
| | `subject_mappings` | `issuer` (a name of an issuer of the organization), `subject` | `service_account` (a name), `description`. A tenant document that holds `token_issuers` is refused with a message that names the organization document |
| | `pseudonymization` | a policy by `name`, a binding by the name of its account | `policies` (the members of a [policy](pseudonymization.md#14-policies) and `service_accounts`), `exempt_service_accounts`, `export` (`enabled`, `endpoint`; never the headers; left out, unchanged). A policy not in the document is left; **a binding or exemption not in it is cleared**. It holds terms in clear: keep the file as what it lists. Reading it needs the permission to write policies, else the export leaves it out |
| | `event_destinations` | `name` | `description`, `url`, `event_types`, `enabled` |

The language and the country of a tenant are not in the section `pseudonymization`: set them through the API, before a
policy that lists a national kind is applied.

In `limits` the `subject` is `tenant`, `service_account: <name>`, `key: <key ID>` (the public key ID) or a
subject mapping, `mapping: {scope: tenant, issuer: <name>, subject: <subject>}` (a mapping of an issuer of the tenant's organization; the scope `platform` is refused with `limit subject SUBJECT: a tenant maps identities of an issuer of its organization`); a rule on a mapping is
written after the others in the export, ordered by the text of its subject. A document may hold only the sections it cares about; a section that is absent means "leave alone", not
"remove".

**What is never in a document, and never exported:** a secret, a key, a credential, a person (member,
user, session), a usage figure, an ID that is not portable. The signing secret of a destination is one of
those: a document that holds a `secret` or a `signing_secret` is refused (exit 2). Platform issuers,
organization token issuers, service accounts and subject mappings of the three levels, destinations and the external reference of a tenant are
in the document; members, credentials and keys never will be. `apply` never creates a tenant, never deletes and
never rotates a secret. A platform document that changes the base URL, `private` or the default of an endpoint changes the address
of the provider: the tenants replace their credentials afterwards
([catalogue guide](catalogue.md#2a-changing-the-address-of-a-provider)).

**Destinations and `--secrets-out`.** A destination has a signing secret that is shown once, when it is created.
`apply` therefore creates a destination only when it is given `--secrets-out DIR`: the secret is written to a
file named `event-destination-<name>` in that directory (which must be private; each file is created exclusively
with mode 0600) and is never printed. Without the flag `apply` skips the destination and says so, and a
destination that exists is updated as any resource. Move the files to your secret store and delete them: nothing
else holds the secret, and `pandokos event-destination rotate-secret` replaces it.

**Settings the document cannot clear.** An absent or empty `time_zone` leaves the setting as it is,
and so does an absent `metadata_keys`; a document cannot return a tenant to "every metadata key" or to
the installation's time zone. Use `pandokos metadata-keys clear` for that. An explicit empty list,
`metadata_keys: []`, is different: it sets the empty policy, a tenant that accepts no caller metadata
key at all, and the export of such a tenant says so.

The kind `organization` is exported and applied by an organization's key, for its own organization
(`--organization ORG`, required: an organization's key may reach a document only by naming the organization). Its section `tenants` holds the external reference of each tenant
by tenant name; apply never creates a tenant (a name that is not a tenant of the organization is a plan conflict).
The section `tenants` of the platform kind is gone: a platform document that still holds it is refused with a
message that names the organization document.

## 2. `export`

`pandokos export (--platform | --organization ORG | --tenant ID) [--out FILE]` reads through the API and writes the document
deterministically: sections and items sorted by natural key, so two exports of one state are identical.
With `--out` it writes `FILE.partial` and renames it at the end. For a platform document the model grants
and price overrides are read only for the models that can have them. Export needs the read permissions
of what it reads; a missing one is the API's `403`.

## 3. `apply` and its rules

`pandokos apply --file FILE (--platform | --organization ORG | --tenant ID) [--dry-run] [--secrets-out DIR]` reads the current state through the
API, compares it with the document by natural key and plans:

| Plan | When |
|---|---|
| `create` | the resource is absent |
| `update` | a mutable member differs (the update operation of that resource) |
| `conflict` | an immutable member differs (for example the `api_family` of a provider), or something the item refers to does not exist (a tenant name in a grant, a service account in a limit's subject): reported, nothing is changed |
| `skipped` | a price version whose `valid_from` is in the past and which does not exist |
| `not in document` | the resource exists but the document does not name it: **left alone and reported**; nothing is ever deleted and there is no `--prune`. Removing a resource stays an explicit API call |

- **Versions are only added.** A price version (a platform override or a tenant list's) whose
  `(provider, model, valid_from)` exists is unchanged when its rates are equal and a `conflict`
  otherwise. An absent version is created when its `valid_from` is now or later, and reported
  `skipped: in the past` otherwise: `apply` never creates a price version dated before now, because the
  database refuses one and the history of what was charged cannot be rewritten.
- **Settings that take effect later** (the time zone, the active currency) compare the value set,
  pending included, so a document just exported compares equal.
- **Order.** Platform: providers, endpoints, models, grants, overrides, ceilings, the external references of tenants,
  then the platform service accounts, the platform issuers and the platform mappings. Organization: tenants, service
  accounts, token issuers, subject mappings, and the sections of the modules after those of the kernel, the OAuth
  applications last. Tenant: time zone and metadata keys, custom roles, service accounts
  and their roles, connections, model restriction, subject mappings, limits, price lists, the active currency
  (a budget may need its price list first), and the destinations last.
- **Updates.** An **absent** member leaves the stored value unchanged; an **explicitly empty** one clears it. This
  holds for `enabled`, `jwks_uri`, `required_claims` (`required_claims: {}`) and `event_types` (`event_types: []`)
  of an issuer or a destination, and for the `roles` of a service account of a tenant (`roles: []` takes every role away
  from it). A service account of an organization or of the platform always has a role: there `roles: []` is refused.
  An export leaves `roles` out for an account that has none. `capabilities: []` clears the capabilities of a model, and
  an export leaves the member out for a model that has none. An issuer and a sign-in provider always have a signature
  algorithm: `algorithms: []` is refused, and so is `scopes: []` of a sign-in provider, which always asks for `openid`. An empty `description` leaves the stored one. `algorithms`
  and `subject_claim` are compared only when written. On a **create**, an absent `enabled` creates the item
  **disabled** (the safe default) and absent `required_claims` and `event_types` create it empty; an export always
  writes all of these members, so a document just exported changes nothing and is safe to edit.
- **Idempotent.** The plan of a document just exported is empty: no write call, `0 changes`.

**Output and exit codes.** One line per change, such as `create service_account billing`,
`update limit …`, `conflict …`, `skipped …`, `not in document …`, then
`<n> changes, <m> conflicts, <k> left alone`. With `--dry-run` the same lines are printed and nothing is
written.

| Exit | Meaning |
|---|---|
| 0 | every planned change succeeded (conflicts and left-alone resources are reported, not failures) |
| 1 | a call failed; the rest is not attempted, and running the command again converges |
| 2 | a usage error or an invalid document (unknown member, wrong value, a forbidden member such as `secret`) |

## 4. Examples

A platform document:

```yaml
pandokos: v1
kind: platform
providers:
  - name: openai
    api_family: openai
    endpoints:
      - name: default
        base_url: https://api.openai.com
        is_default: true
models:
  - provider: openai
    name: gpt-4o
    upstream_id: gpt-4o-2024-11-20
    status: active
    availability: selected
    capabilities: [text, vision, tools, streaming]
model_grants:
  - provider: openai
    model: gpt-4o
    organizations: [acme-corp]
price_overrides:
  - provider: openai
    model: gpt-4o
    valid_from: "2027-01-01T00:00:00Z"
    currency: USD
    rates:
      - {category: input, threshold: 0, rate: "2.00"}
      - {category: output, threshold: 0, rate: "8.00"}
platform_limits:
  - organization: default
    metric: requests_per_minute
    limit: 600
    enforce: true
```

A tenant document:

```yaml
pandokos: v1
kind: tenant
settings:
  time_zone: Europe/Rome
  active_currency: EUR
  metadata_keys: [project, team]
roles:
  - name: billing-readers
    permissions: [limit:read, usage:read]
service_accounts:
  - name: billing
    roles: [usage-viewer]
limits:
  - subject: tenant
    metric: requests_per_day
    limit: 1000
    enforce: true
    thresholds: [80, 100]
price_lists:
  - currency: EUR
    versions:
      - provider: openai
        model: gpt-4o
        valid_from: "2027-01-01T00:00:00Z"
        rates:
          - {category: input, threshold: 0, rate: "2.50"}
          - {category: output, threshold: 0, rate: "10.00"}
```

A dry run against a tenant that has none of it prints one `create` line per item and
`N changes, 0 conflicts, 0 left alone`; run again after the real `apply`, it prints `0 changes`.

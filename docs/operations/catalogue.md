# The catalogue and prices

The catalogue says which providers, endpoints and models an installation knows, which tenants may use
which models, and what each model costs. This guide is for the platform administrator. Decisions:
[ADR 0035](../adr/0035-catalogue-and-model-access.md) (catalogue and access) and
[ADR 0036](../adr/0036-prices-costs-and-importer.md) (prices). The inference route reads the
catalogue on every call to resolve the provider, endpoint, model access and credential
([gateway guide](gateway.md)), and every recorded request carries a cost computed from these prices
([usage guide](usage.md)).

Every command below is a client of the administration API ([reference](../reference/admin-api.md)) and
needs a platform key; model access for a tenant needs a key of that tenant.

## 1. Concepts

| Concept | What it is | Notes |
|---|---|---|
| Provider | A company or service that sells models, such as `openai` | `name` is the first path segment of the inference route, fixed at creation, lower case letters, digits and hyphens; `healthz`, `readyz` and `v1` are reserved. Has an API family and can be disabled |
| API family | The wire format the provider speaks: `openai` or `anthropic` | Fixed per provider at creation; the list is in the program |
| Endpoint | A base URL of a provider, such as `https://api.openai.com` | A provider has one default endpoint, which the gateway uses; `private` marks one that may use `http` or a private address. A change of address has consequences for tenants (section 2a) |
| Model | What callers name: `provider/name` | `name` (public, fixed), `upstream_id` (what is sent to the provider, defaults to the name), status `active`, `deprecated` or `retired`, availability `all` or `selected`, and optionally `context_window`, `max_output_tokens` and `default_output_tokens` |
| Credential | A tenant's secret for a provider, kept in the [vault](vault.md) | The credential names the provider; the provider must be in the catalogue. It is for the address the provider had when it was entered (section 2a) |

A model is always referred to as `provider/name`, split at the first `/` (a model name may contain more
slashes, such as `meta-llama/Llama-3-70b`; a provider name never does).

## 2. The seed and how to add a provider

The migration seeds the providers `openai` and `anthropic`, each with an enabled default endpoint named
`default` (`https://api.openai.com`, `https://api.anthropic.com`) and these models, all available to
every tenant: `gpt-4o`, `gpt-4o-mini`, `gpt-4.1`, `gpt-4.1-mini`, `gpt-4.1-nano`, `gpt-5`, `gpt-5-mini`,
`gpt-5-nano`, `o3`, `o4-mini`, `text-embedding-3-small`, `text-embedding-3-large`, `claude-haiku-4-5`,
`claude-sonnet-4-5`, `claude-opus-4-5`, `claude-sonnet-4-6`, `claude-opus-4-6`. No price is seeded: the
first start imports the embedded price list (section 5).

To add an OpenAI-compatible provider, for example a self-hosted server that is not reachable from the
internet:

```
pandokos provider create vllm --family openai --display-name "Our vLLM"   # add --stream-usage-option omit if the server refuses stream_options
pandokos endpoint create vllm main --base-url http://models.internal:8000 --private
pandokos model create vllm/llama-3-70b --upstream-id meta-llama/Llama-3-70b-instruct \
    --availability selected
pandokos credential create --tenant ACME --provider vllm --secret-file ./vllm.key "vllm for ACME"
pandokos model grant vllm/llama-3-70b --organization ACME-CORP          # the platform grants it to the organization
pandokos organization grants grant --organization ACME-CORP --tenant ACME vllm/llama-3-70b   # the organization grants it on
```

**`stream_usage_option`.** Each provider of the `openai` family has this setting: `add` (default) makes
Pandokos add the usage option to a chat stream whose caller did not ask for usage ([ADR 0024](../adr/0024-openai-stream-usage-option.md)); `omit` never adds it, for a server that refuses unknown request members. With `omit` such streams are forwarded as the server sends them and their usage is estimated unless the server reports it anyway. Set it with `provider create` or `provider update` and `--stream-usage-option`; `omit` is refused for a provider of the `anthropic` family. A change reaches the gateway within `cache.catalog_ttl`. Compatible providers such as Groq, Mistral or Ollama are configuration only: see the [providers guide](providers.md) ([ADR 0042](../adr/0042-openai-compatible-providers-and-stream-usage-option.md)).

- The first endpoint of a provider becomes its default; `endpoint update --default` moves the default
  in one step. The base URL has a scheme and a host, no user information, query or fragment, and no
  trailing slash (a trailing `/` is removed; the scheme and the host are lower-cased). The native path
  of a request is appended to it. Only a `private` endpoint may use `http`, and a public one may not
  name a loopback, private, link-local or unspecified address. Host names are not resolved when the
  endpoint is written; the egress guard checks the address actually dialled, so `private` is enforced
  when connecting (see the [gateway guide](gateway.md)). Declare an endpoint `private` only for a
  destination you control.
- Base URL plus native path. The base URL is written without the SDK's `/v1`; the request's native path
  (which includes `/v1`) is appended. Examples: OpenAI, base URL `https://api.openai.com`, a call to
  `/openai/v1/chat/completions` goes to `https://api.openai.com/v1/chat/completions`; an
  OpenAI-compatible host with a path prefix, base URL `https://models.example.com/serve`, goes to
  `https://models.example.com/serve/v1/chat/completions`.
- A model is created `selected` unless `--availability all` is given: nobody may use it until a tenant
  is granted it. Names and upstream identifiers are unique per provider.
- `--default-output-tokens N` (1 to 1,000,000; `model update ... --default-output-tokens 0` clears it) sets
  the output the limiter reserves for a request to this model that sets no output limit of its own,
  in place of `limits.default_output_tokens`; the model's `max_output_tokens` still caps it. Writing it
  needs `catalog:write` and is audited with the model ([limits guide](limits.md), section 6).
- A provider is deleted only when no endpoint, model or credential references it. A model with price
  versions cannot be deleted: set its status to `retired` instead.
- **A provider or a model that a limit rule names cannot be deleted** (409 `invalid_state`), whichever
  tenant or the platform owns the rule: limit rules reference the entry by identifier, and the database
  refuses the deletion. The problem's `errors` entry has the field `limit_rules` and says what to do
  instead: *limit rules reference this provider; disable the provider instead*, or *limit rules reference
  this model; retire the model or remove its grants instead*. Disable the provider, retire the model or
  remove its grants, which change no rule. The platform administrator can list and delete platform
  ceilings; the rules of a tenant belong to the tenant, and the platform session learns only that some
  rule references the entry. Once the rules are gone the entry can be deleted; a provider or model
  created afterwards with the same name is another entry, which no earlier rule matches
  ([limits guide](limits.md), section 3).
- A disabled provider still accepts credentials, so a tenant can prepare one before the provider is
  enabled.
- `--dataset-provider ID` on a provider tells the price importer which provider of the price dataset
  holds its prices. Without it the provider's models are never priced by an import (you can set an
  override, section 6).

## 2a. Changing the address of a provider

A tenant's credential belongs to the address it was entered for: the base URL of the provider's default endpoint at
that moment, and whether the endpoint is private ([ADR 0111](../adr/0111-a-provider-credential-belongs-to-an-address.md)).
**After a change of address the calls of every tenant to that provider are answered `409 no_credential`, and nothing is
sent, until the tenant replaces its credential.** These are changes of address:

- `endpoint update` with another `--base-url`, or with another value of `--private`;
- `endpoint update --default`, or `endpoint create --default`, when the new default has another base URL or `private`;
- deleting the last endpoint and creating one with another address.

When the default endpoint has the old address and the old `private` again, the credentials entered for it work again,
without a tenant doing anything. A credential entered while the provider has no endpoint is for no address and is not usable until it is
replaced.

The answer and the audit row of the change do not say how many tenants it concerns: a platform session sees no tenant's
rows. The tenant sees the address in `base_url` and `private` of its credential (`pandokos credential get`), the capability check
gives the reason `credential_address`, and the operator's log of a refused call has `credential_reason: other_address`.

**With no interruption**, leave the provider as it is and create a second one for the new address:

1. `pandokos provider create NAME-2 --family ...`, its endpoint and its models, with their prices and grants.
2. Tell the tenants the new address, and why. Each enters its credential for the new provider
   (`pandokos credential create --provider NAME-2 ...`) and moves its callers to the path `/NAME-2/...` when it wants.
3. Disable the old provider when its usage has ended.

**In place**, when a short interruption is acceptable:

1. Tell the tenants the new address, why it changes and when, before the change: each must be able to judge whether it
   gives its key to that address.
2. Change the endpoint.
3. Each tenant replaces the secret of **every** credential of the provider, the pinned ones included:
   `pandokos credential replace --secret-file FILE CREDENTIAL`. The same secret may be given again. Its calls work as soon as that is done.
4. Check with `pandokos credential list --provider NAME` that `base_url` is the new one.

A replacement made before step 2 is for the old address. Where Pandokos has to reach the provider through a proxy, use
`upstream.proxy.url`, which changes no address ([gateway guide](gateway.md#7-tls-and-proxy)).

## 3. Who may use a model

A principal may use a model only when every one of these holds (the rule is applied in this order):

1. the provider exists, is enabled and has an enabled default endpoint;
2. a model of that provider has exactly that public name (the upstream identifier is never accepted in
   its place) and is not `retired`;
3. the model is available to the tenant: availability `all`, or `selected` and the tenant holds a
   grant;
4. the tenant has no restriction, or its restriction lists `provider/name`;
5. the key has no model list, or its list names `provider/name`.

Every failure after the first is the same refusal, so a caller cannot tell a model that does not exist
from one that was granted only to other tenants. A platform principal has no tenant and cannot call
models.

| To | Command | Permission |
|---|---|---|
| Make a model available to all or to selected organizations | `model update REF --availability all\|selected` | `catalog:write` |
| Grant a model to an organization, or take it back | `model grant REF --organization O`, `model revoke REF --organization O`, `model grants REF` | `catalog:write`, `catalog:read` |
| Grant a model the organization holds to one of its tenants, or take it back | `organization grants grant\|revoke --organization O --tenant T REF`, `organization grants list --organization O` | `organization_grant:write`, `organization_grant:read` |
| Retire or deprecate a model | `model update REF --status retired\|deprecated` | `catalog:write` |
| Narrow a tenant to a list | `model-restriction set --tenant T --model REF ...` (`--none`: no model), `model-restriction clear --tenant T`, `model-restriction get --tenant T` | `model:restrict`, `model:read` (tenant) |
| See what a tenant may use, with prices | `tenant-model list --tenant T` | `model:read` |
| Narrow one key | `key create --model REF ...` ([keys](keys.md)) | `virtual_key:write` |

**Grants cascade (sprint 13.3, [ADR 0092](../adr/0092-ceilings-by-level-and-the-counters-of-an-organization.md)).** A model of availability
`selected` reaches a tenant when the platform granted it to the tenant's organization **and** the organization granted it to the tenant;
the organization can grant only what it holds (`409 model_not_granted`), and taking a model back from an organization takes it back from its tenants in the same
transaction. A model of availability `all` reaches every tenant of every organization without grants, and an organization cannot withhold it:
use `selected` when organizations should choose. The tenant's own restriction narrows further.

Granting is idempotent, and so are revoking a grant and clearing a restriction. Switching a model
between `all` and `selected` keeps its grants; they matter again when it returns to `selected`. A
restriction and a key list can only narrow: they never give access to a model the tenant is not
otherwise allowed. A restriction may name only models visible to the tenant, and so may a key's list;
an unknown name and an invisible one give the same error.

## 4. Prices

A **price version** belongs to a model and holds a currency and, for each category, a rate per million
units. Versions never change. A new price is a new version that starts at the moment it is created or
later, never in the past; a version that has not started may be deleted. The version **in force at t**
is the one with the greatest start not after t. `price list MODEL` shows the versions and `--at TIME`
the one in force then.

Categories and the units they price, from the usage of a call (input tokens include cache reads and
writes; output tokens include reasoning, [ADR 0010](../adr/0010-usage-extraction.md)):

| Category | Units |
|---|---|
| `cache_read` | cache read tokens |
| `cache_write_1h` | tokens written to the one-hour cache |
| `cache_write` | cache write tokens, less those of the one-hour cache |
| `input_audio` | audio input tokens |
| `input` | input tokens, less cache reads, cache writes and audio input |
| `output_audio` | audio output tokens |
| `output` | output tokens, less audio output (reasoning is included) |

The cost of a call is the sum, over categories, of units times rate divided by a million. A rate may
have **tiers**: a threshold in input tokens of the request, and the rate with the greatest threshold not
above the request's input tokens applies to every unit of its category (a cliff, not a staircase). A
category with units and no rate is priced at a **fallback** rate and the cost says so: `cache_read`,
`cache_write` and `input_audio` at `input`; `cache_write_1h` at `cache_write`, then `input`;
`output_audio` at `output`. A category with no rate after the fallback makes the cost **unknown**
(`category_unpriced`); with no version in force it is unknown too (`no_price`); usage that does not add
up (a negative unit count) is unknown (`inconsistent_usage`). Zero units cost nothing. Unknown is not
zero: it is recorded as unknown.

Rates and costs are exact decimals, never floating point; the API and the CLI carry them as decimal
strings (`"2.5"`), with at most 12 fraction digits for a rate. A currency is three capital letters; an
import writes `USD`, an override may name any. Nothing converts or adds amounts of different
currencies; a cost carries its currency.

## 5. The dataset

Prices come from the open dataset **genai-prices** by Pydantic
(<https://github.com/pydantic/genai-prices>), published under the **MIT** licence (the licence and
the copyright line are kept beside the data). Pandokos reads the **v2 format**
(`prices/new_data/v2/data.json`); the older v1 files are frozen upstream.

- **Embedded.** Every release carries the v2 file of a pinned upstream commit, byte for byte, with its
  licence and a `SOURCE` file (URL, commit, retrieval date, SHA-256), in
  `internal/modules/llmgateway/pricing/genaiprices/snapshot/`. This release embeds commit `5acfa1123141`, retrieved
  2026-11-14.
- **What is imported.** The importer never creates models. For every model of a provider that has a
  `dataset_provider`, it looks for the first model of that provider in the dataset whose match clauses
  accept the catalogue model's upstream identifier (exact, case-sensitive; regular expressions use Go
  syntax), and imports the price in force today. A changed price becomes a new version starting at the
  import, with an audit record; an unchanged one creates nothing.
- **What it cannot represent** is reported per model, never silently dropped (an issue in the report):

  | Issue | Meaning |
  |---|---|
  | `scheduled_price_not_imported` | a price that starts in the future; a later import picks it up |
  | `time_of_day_price_ignored` | a price that depends on the time of day |
  | `price_variants_ignored` | variants such as a service tier; the standard price is used |
  | `category_ignored` | a unit that is not one of the seven categories (searches, images, ...) |
  | `value_not_representable` | a negative rate, more than 12 fraction digits, above 1,000,000, or a tier start above 100,000,000: the model is skipped |
  | `malformed_prices` | the price of the model has an unexpected shape: the model is skipped and the import goes on |
  | `no_supported_price` | nothing left to price: the model is skipped |
  | `regex_unsupported` | a match pattern Go cannot compile: it matches nothing; the report names the model, not the pattern |

  Per model the outcome is `created`, `unchanged`, `overridden`, `unmatched` or `skipped`. Discounted
  tiers, variants and time-of-day prices are therefore priced at the standard rate.
- **Reports.** Every run is recorded (`price-import list`, `price-import get ID` shows the report, cut
  at 60,000 bytes with a count of what was left out). A dataset that cannot be read records a failed
  run and creates nothing.

**`import-prices --file`.** `pandokos import-prices --file FILE` (or `--embedded`; add `--dry-run` to
see the report and write nothing) imports a dataset from a file, with the admin database user and no
network: use it behind a proxy or in an air-gapped network after downloading the file yourself; it remains the way for hosts that cannot reach the dataset at all. It
reads and checks the file (16 MiB at most) before it opens the database, prints `models_seen`,
`created`, `unchanged`, `overridden`, `unmatched` and `skipped`, one `name: value` line each, then one
line per model, and exits 0 on success even with issues, 1 when the import fails, 2 for wrong usage. The
same import is available through the API: `price-import run --source embedded [--dry-run]`.

**The import at start.** With `pricing.import_at_start` (`PANDOKOS_PRICING_IMPORT_AT_START`, default
`true`), `serve` imports the embedded list after its database checks and logs `prices imported`. It
skips the import in two cases, both logged as `price import skipped`: a successful import of the same
digest exists (`digest_seen`), or a successful file or download import was recorded after the retrieval
date of the embedded list (`newer_import`: an older release must not replace a newer dataset). A failure
logs `price import failed` and never stops the server. Several instances starting together take turns
and the second one skips.

**The refresh.** With `pricing.refresh.enabled` (`PANDOKOS_PRICING_REFRESH_ENABLED`, default `false`) a
job of `serve` downloads the dataset from `pricing.refresh.url` (`PANDOKOS_PRICING_REFRESH_URL`) one
minute after start and then every `pricing.refresh.interval` (`PANDOKOS_PRICING_REFRESH_INTERVAL`, 24
hours by default, 1 to 720 hours); it skips a run when another instance imported less than half an
interval ago. The download is a single `GET` over `https` with a total limit of 60 seconds and 16 MiB,
through the egress guard (it obeys `upstream.proxy.url` and `upstream.tls.ca_file`; `HTTPS_PROXY` is
ignored) and without following redirects;
a failure (`unreachable`, `timeout`, `status`, `redirect`, `too_large`, `dataset_invalid`) is logged, kept
as a failed run and not retried before the next interval. No byte of the response is logged. The URL is
operator configuration only; no request can change it. The default URL names the `main` branch, which
moves: **pin it to a commit** (`.../genai-prices/<commit>/prices/new_data/v2/data.json`) so that what you
import is what you reviewed. The dataset is data, not code; the worst a bad one does is wrong cost
estimates, which the report shows and an override corrects.

## 6. Overrides

An operator can fix a price, or price a model the dataset does not know:

```
pandokos price override openai/gpt-4o --currency USD --rate input=2.4 --rate output=9.6 \
    --rate input@200000=4.8 --note "contract price"
```

- `--rate category[@threshold]=amount` is repeatable; every category needs a rate without threshold
  (the base rate); thresholds are unique and at most 100,000,000.
- The override is a version with source `override`, starting now or at `--valid-from` (not in the past),
  and it marks the model as overridden. The rule is that imports never change an override: while a model is marked,
  a run reports it as `overridden` and creates no version for it.
- `price delete MODEL VERSION` removes a version that has not started (a scheduled override). Deleting
  the last scheduled override does not clear the mark.
- `price clear-override MODEL --reason R` lifts the mark, so the next import may create versions. It is
  refused while a version of the model has not started. The override stays in force until the next
  import creates a version.

## 7. Tenant price lists and the active currency

The prices of sections 4 to 6 are the platform's and the same for every tenant. A tenant can also hold
**price lists of its own**, for a contract price or to read its costs and set its budgets in its own
currency ([ADR 0053](../adr/0053-tenant-price-lists-and-active-currency.md), requirement CAT-11). This
section is for the tenant administrator; the platform administrator should know the rules because they
decide which of its ceilings apply ([limits guide](limits.md), section 5).

**Who reads and writes.** The tenant, and nobody else. The three permissions `price_list:read`,
`price_list:write` and `price_list:delete` are tenant-scoped and held by `tenant-admin`; no platform role
holds one, and the platform has no operation, policy or function that reads or writes a tenant's prices.
A tenant's lists are stored in the tables `tenant_price_version` and `tenant_price_rate`, behind
row-level security ([database guide](database.md), section 17). The only place where the platform meets
them is a refusal: a model that a tenant has priced cannot be deleted (retire it instead).

**One list per currency.** The versions a tenant wrote in one currency are its list in that currency.
A version is a price for a model: rates per category, with tiers and fallbacks, exact decimals, starting
now or later and never in the past, never changed, and removable only before it starts: the rules of
section 4, with the difference that a tenant can name only a model it can use (section 3). A version
of kind **`end`** stops the list for one model from its start, so that the catalogue's price applies again;
it needs a price of the list in force at its start. At most 50,000 versions per tenant; the same list,
model and start twice is a conflict.

```
pandokos price-list set --tenant ACME --currency EUR --model openai/gpt-4o \
    --rate input=2.3 --rate output=9.2 --note "contract 2026"      # --valid-from TIME to schedule
pandokos price-list set --tenant ACME --currency EUR --model openai/gpt-4o --end --valid-from 2027-01-01T00:00:00Z
pandokos price-list lists --tenant ACME                           # one row per currency
pandokos price-list list  --tenant ACME [--currency EUR] [--model openai/gpt-4o | --provider openai] [--at TIME]
pandokos price-list get   --tenant ACME ID
pandokos price-list delete --tenant ACME ID                       # only a version that has not started
```

`--rate` has the syntax of `price override`. The operations are `listPriceLists`, `listPriceListVersions`,
`createPriceListVersion`, `getPriceListVersion` and `deletePriceListVersion`; each creation and deletion
writes an audit record (`tenant_price.create`, `tenant_price.delete`) in the tenant's log
([reference](../reference/admin-api.md)).

**The active currency.** A tenant has one active currency: the default of the installation
(`pricing.default_currency`, `USD` unless configured) until it chooses another. **Every cost of the tenant
is computed in it**, for a model and an instant, in this order:

1. the tenant's list in the active currency, when it has a price for the model in force: source `tenant`;
2. otherwise the catalogue's version in force, **when it is in the active currency**: source `catalogue`;
3. otherwise there is no price: the cost is unknown (`no_price`) and `limits.on_unknown_price` decides when a
   budget applies ([limits guide](limits.md), section 5).

Lists in other currencies are kept and take no part. Nothing is converted and no two currencies are
added (never convert, never add). The usage record says which list the price came from (`price_source`,
[usage guide](usage.md)).

**Example.** The catalogue prices `openai/gpt-4o` in USD and the tenant has the default currency.

1. The tenant writes a EUR list for `openai/gpt-4o` (`price-list set --currency EUR ...`). Nothing
   changes: its active currency is USD, its costs are in USD at the catalogue price, and its USD budgets
   apply.
2. It writes a EUR budget (`limit create --metric cost_per_month --amount 400 --currency EUR`): accepted,
   because a list in EUR exists for the scope; it is **inactive** for now.
3. It sets the currency (`price-list currency set --tenant ACME EUR`). The answer says that the change is
   pending and from when, and lists the budgets and ceilings that stop applying then.
4. From the start of the next month in the tenant's time zone, EUR prices every cost and the EUR budget
   applies; the USD budgets and the platform's USD ceilings are inactive. `openai/gpt-4o-mini`, which the
   EUR list does not price and the catalogue prices in USD only, now has an unknown cost: a request to it
   under an active budget meets `limits.on_unknown_price` (409 `no_price` by default). The tenant adds
   it to the list, or does not use the model.

**Changing the active currency** (`PUT /v1/tenants/{tenant}/active-currency`, `tenant_setting:write`, no longer `price_list:write`;
`price-list currency set --tenant T CCC` or `--default`; `price-list currency get`).

- Only when **a list in that currency exists**: a price of the tenant's own in it, or a catalogue price in
  it for a model the tenant can be given, in both cases in force or starting later. Otherwise 400 on
  `currency`: `no price list in this currency: add prices in it first`. The default of the installation
  is always accepted. Withdrawing a pending change (setting the currency in force again) needs no list.
- Setting the code that equals the installation's default (`USD` for a tenant on the default) is not the
  same as setting the default: it pins that code to the tenant, schedules a pending change at the same
  instant, and nothing in force changes (the tenant stays in USD) until it follows the default again with
  `--default`. Use `--default` to follow the installation.
- It takes effect at **the start of the next month in the tenant's time zone** (the zone in force when it
  is made; the same instant as a change of zone, [limits guide](limits.md), section 4), never at once.
  Why: every day and month period in progress ends at or before that instant, so no budget is freed
  and none starts with a period already running. A second change before then replaces the pending
  currency and keeps the instant; setting the currency in force again withdraws the change.
- The resource shows `currency` (as set), `in_force` (the code in force now) and `effective_from` while a
  change is pending; the answer to a change adds `inactive_limits`. The platform reads the active
  currency, `active_currency` and `active_currency_in_force`, on the `Tenant` resource, and nothing of the
  lists.
- Only the tenant changes it: `createOrganizationTenant` and `updateOrganizationTenant` do not take it, and the database refuses
  a change from any other session.

**How fast a version takes effect.** The gateway keeps a tenant's currency and versions with its model
access ([section 8](#8-how-fast-a-change-takes-effect)): a new or removed version reaches it through a
notification, normally within a second, and within `cache.catalog_ttl` otherwise. A scheduled version, and
a pending change of currency, take effect at their instant with no notification. A request is priced
with one version from its estimate to its settlement; a version replaced while it runs does not change
it.

**What imports and overrides do not touch.** A price import or a price override writes the catalogue and
never a tenant's list, and a tenant's list never changes what the catalogue says for anyone else. A
catalogue price in another currency than a tenant's active currency (an override in EUR, say) does not
price that tenant's requests: its cost for the model is unknown. An operator that overrides prices in a
currency other than the default should say so to the tenants whose budgets are in it, or set
`pricing.default_currency`.

**Retiring a model.** A model that a tenant has priced is **retired, not deleted**: a version that has
started can never be removed, and the foreign key refuses the deletion (409 `invalid_state`, field
`tenant_prices`). A grant that is revoked leaves the tenant's versions; they price nothing while the
model cannot be called.

## 8. How fast a change takes effect

The gateway keeps the catalogue (providers, endpoints, models, price versions) and each tenant's access
(grants and restriction) in memory for `cache.catalog_ttl` (`PANDOKOS_CACHE_CATALOG_TTL`): **30 s** by
default, from 1 s to **5 m** at most. PostgreSQL notifications (`catalog` and `catalog:<tenant>`) empty
the cache at once, normally in under a second; the lifetime is the guarantee when notifications are not
delivered, for instance behind a pooler in transaction mode without `database.direct_address`
([keys](keys.md)). The administration API does not cache. A call that is already running is not
interrupted. A price changed during a call's lifetime may be priced with the previous version; the
version is recorded with the cost, so the record is self-consistent.

## 9. Limits

- Costs are **estimates, not invoices** ([ADR 0011](../adr/0011-pricing-source.md)): the provider's
  invoice is the authority. Use an override when you have a contract price.
- Price variants (service tiers, batch discounts, regions) and time-of-day prices are not represented;
  they are priced at the standard rate and reported. The request members `speed`, `service_tier` and
  `inference_geo` choose such a variant and are forwarded: see
  [What the provider does on the caller's word](gateway.md#3b-what-the-provider-does-on-the-callers-word).
- Currencies are not converted and amounts in different currencies are never added.
- A price override in another currency changes the catalogue price of the model for every tenant, and
  prices only the tenants whose active currency it is in: for one tenant's currency write a tenant price
  list instead (section 7, [limits guide](limits.md), section 5).
- The dataset is third-party data under the MIT licence; its accuracy is not guaranteed.
- A model the dataset does not match has no price until you set an override; its cost is unknown, not
  zero.
- A model without a price is served and recorded with an unknown cost, never a zero cost. Under a
  budget ([limits guide](limits.md), section 5) such a call (no price in the tenant's active currency) is
  refused with 409 `no_price` unless `limits.on_unknown_price` is `allow`.

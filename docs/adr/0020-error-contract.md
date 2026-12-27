# 0020. Error contract: the shape of the API being called

- Status: accepted
- Date: 2026-11-11

## Context

A caller uses a provider SDK. When Pandokos itself refuses a request (bad key, model not allowed,
budget exhausted), the SDK will try to parse the response as a provider error. A response in a
format of our own surfaces as an unhelpful parsing failure. At the same time callers and operators
must be able to tell a Pandokos refusal from a provider error (GW-10, LIM-09).

## Decision

**Errors from the provider** pass through unchanged: status, body and the headers on the
allow-list, including the provider's rate-limit headers.

**Errors raised by Pandokos on the inference API**:

- use the HTTP status the API family's clients expect for that condition;
- carry a body in the error shape of the API family being called, with a message that says the
  error comes from Pandokos;
- carry `x-pandokos-error: <code>` and `x-pandokos-request-id`. The presence of the first header
  is how any client distinguishes the two origins.

Initial codes, stable once released:

| Code | Status | Meaning |
|---|---|---|
| `unauthenticated` | 401 | Missing, malformed, expired or revoked credential |
| `tenant_suspended` | 403 | The tenant is not active |
| `forbidden` | 403 | The principal lacks the permission |
| `model_not_allowed` | 403 | The model is unknown or not available to this tenant or key |
| `endpoint_not_supported` | 404 | The path is not on the family's allow-list |
| `no_credential` | 409 | No usable provider credential for this tenant and provider |
| `invalid_request` | 400 | The request body cannot be read as the endpoint requires (for the model: one JSON object with exactly one string member `model`) |
| `request_timeout` | 408 | The request body was not received within the configured time |
| `request_too_large` | 413 | Body over the configured limit |
| `rate_limited` | 429 | A rate limit of Pandokos was reached |
| `quota_exceeded` | 429 | A quota or budget of Pandokos was reached |
| `upstream_unreachable` | 502 | The provider could not be reached, the connection was refused by the egress guard, or the provider answered with a redirect |
| `upstream_timeout` | 504 | The provider did not answer in time |
| `unavailable` | 503 | Pandokos cannot verify the request right now |
| `internal` | 500 | Unexpected failure |

`unauthenticated` and unknown-resource responses are deliberately uniform, so they do not reveal
whether a key ID, tenant or resource exists.

**Errors on the administration API** follow RFC 9457 problem details, with the same code
vocabulary extended for administrative conditions.

**On the entry of brokered calls** ([ADR 0099](0099-the-brokered-call.md)) there is no API family: the body is the
problem of the administration API, and the two headers are the same. Its codes add `connection_not_found` (404),
`connection_disabled` (409) and `destination_not_allowed` (403), and use `upstream_*` for the external API, whose
redirects are returned to the caller.

Error messages never include secrets, internal addresses, SQL, stack traces or anything about
another tenant.

## Consequences

- SDKs raise their usual exception types (authentication error, rate-limit error) for Pandokos
  refusals, and their built-in retry behaviour applies to 429 and 5xx as it would with the
  provider.
- Each API family must implement its error shape, which is a few lines.
- Callers that want to treat Pandokos limits differently from provider limits read one header.

## Alternatives considered

**One Pandokos error format everywhere.** Consistent for us, opaque to every SDK.

**Rewriting provider errors into a common format.** Loses provider detail and contradicts the
transparency principle.

## History

- 2026-11: sprint 3.1 adds `invalid_request` and `request_timeout`, extends
  `upstream_unreachable` to guard refusals and redirects, and puts `model_not_allowed` and
  `no_credential` into use ([ADR 0037](0037-request-pipeline-and-resolution.md),
  [ADR 0038](0038-egress-guard-upstream-tls-and-proxy.md)).
- 2026-11: sprint 3.2: invalid_request also covers a responses request that asks for background processing; unavailable also covers a full ledger buffer.
- 2026-11: sprint 3.3 adds the Anthropic error shape and the rule that chooses the shape of a request no family serves; no new code ([ADR 0041](0041-anthropic-api-family.md)).
- 2026-11: sprint 5.1 puts `rate_limited` into use, for requests, tokens and concurrency, with the limit headers of [ADR 0048](0048-reserve-and-settle.md); no new code.
- 2026-11-18: sprint 5.2 puts `quota_exceeded` into use (429) and adds `no_price` (409) ([ADR 0050](0050-quotas-and-budgets-periods-attribution-currencies.md)).
- 2026-11-22: sprint 4.2 adds seven codes: `too_many_attempts` (429), `password_change_required`, `csrf_rejected` and `sign_in_disabled` (403), `idempotency_key_reused` (422), `idempotency_in_progress` and `idempotency_response_lost` (409) ([ADR 0057](0057-local-accounts-and-sessions-formats-and-numbers.md), [ADR 0059](0059-idempotency-keys.md)).
- 2026-11-22: sprint 4.3 adds three codes: `escalation_refused` (403), `support_disabled` (403) and `role_in_use` (409) ([ADR 0060](0060-built-in-roles-custom-roles-and-the-rule-against-escalation.md), [ADR 0061](0061-support-actions-and-reasons-how-the-platform-acts-inside-a-tenant.md)).
- 2026-12-22: sprint 15.2 adds `connection_not_found`, `connection_disabled` and `destination_not_allowed`, and says the shape of the errors of a brokered call ([ADR 0099](0099-the-brokered-call.md)).
- 2026-12-22: sprint 15.3 adds the code `renewal_failed` (`502`) of a brokered call ([ADR 0100](0100-credentials-that-renew-themselves.md)).
- 2026-12-23: sprint 15.3 adds the code `consent_required` (`409`) of a brokered call ([ADR 0100](0100-credentials-that-renew-themselves.md)).
- 2026-12: invalid_request also covers a request that names another model than `model`, and its message says so.
- 2026-12-26: `no_credential` also covers a credential entered for another address than the provider has now, with a message of its own ([ADR 0111](0111-a-provider-credential-belongs-to-an-address.md)).

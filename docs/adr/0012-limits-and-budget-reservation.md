# 0012. Limits: reserve and settle, with in-process or Valkey counters

- Status: accepted
- Date: 2026-11-11

## Context

Rate limits, quotas and monetary budgets must be checked before a request is forwarded, although
its real cost is known only afterwards, and must hold when many requests run at once and when
several instances serve the same tenant (LIM-01 to LIM-12). The default installation has no
dependency beyond PostgreSQL. A database round trip per request on the hot path is not acceptable
at scale.

## Decision

**Semantics: reserve, then settle.**

1. Before forwarding, the gateway computes an estimate of the request (one request; estimated
   input tokens; output tokens up to the request's limit; the resulting cost) and atomically
   reserves it against every applicable limit: platform, tenant, key, and per model or provider
   where configured. If any reservation fails, all are released and the request is refused with
   the limit that failed.
2. After the response, the reservation is replaced by actual usage. An unused remainder returns to
   the allowance.
3. A reservation that is never settled (a crashed instance) expires on its own.

**Kinds of limit.**

- Rate limits (requests and tokens per minute): sliding-window counters.
- Quotas and budgets per day or month: a counter per period, in the configured time zone.
- Concurrency: a counter of in-flight requests.

**Guarantees, stated in the documentation.**

- Request-rate and concurrency limits are strict.
- Token and money limits are strict with respect to *reserved* amounts. Actual usage can exceed
  the estimate when the caller sets no output limit; the overshoot is bounded by the model's
  maximum output for each request in flight when the limit is reached.
- A request that fails upstream settles at zero unless the provider reports usage. A cancelled
  stream settles at the usage observed or estimated so far. A call that its caller leaves after the
  whole request was sent, and before the provider answered, settles at the estimated input and,
  unless the answer would be streamed, the reserved output; so does one that is left before the end of an
  answer that is not streamed. For a model without `max_output_tokens` the output settled in these two cases is at most
  `limits.default_output_tokens` for each choice, or what was received when that is more.

**Counter stores**, behind one interface:

- *In process*, for a single instance. Counters live in memory and are rebuilt at start from
  ledger aggregates for the current periods.
- *Valkey* (any server speaking the Redis protocol), required with more than one gateway
  instance. Reserve and settle are single atomic scripts.

PostgreSQL remains the source of truth: the worker periodically reconciles period counters with
ledger aggregates and corrects drift. Rate-limit windows are not reconciled; they are short-lived
by nature.

**When the counter store is unreachable** the gateway refuses requests by default. An operator can
choose to continue with per-instance counters, accepting that limits become approximate.

Limit refusals return HTTP 429 with `Retry-After`, remaining-allowance headers and a code that
distinguishes them from a provider's own 429.

## Consequences

- No database access on the hot path for limits.
- Valkey becomes a dependency of multi-instance deployments, and of their availability unless the
  operator relaxes the default.
- Budgets are enforced on estimated cost. Where the price is unknown the budget cannot be enforced
  ([ADR 0011](0011-pricing-source.md)); what happens then is configurable and refusal is the default.

## Alternatives considered

**Counters in PostgreSQL.** Exact and dependency-free, but a write per request on the hot path
and row contention on busy tenants.

**Check only, without reservation.** Simple, and concurrent requests overshoot without bound.

**Post-paid enforcement** (block after the budget is exceeded). Acceptable for soft thresholds,
not for a hard budget on someone else's money.

**A gossip-based or approximate distributed limiter.** Removes the dependency, at the cost of
guarantees that are hard to state and test.

## History

- 2026-11: sprint 5.1 fixes the pipeline step, the estimate, the window and the bound, which names input and output ([ADR 0048](0048-reserve-and-settle.md)), and the rules ([ADR 0049](0049-limit-rules.md)); quotas, budgets and the behaviour of a failing store follow in 5.2.
- 2026-11-18: sprint 5.2 implements periods, budgets, the rebuild of counters from the ledger and the failing store ([ADR 0050](0050-quotas-and-budgets-periods-attribution-currencies.md), [ADR 0051](0051-period-counters-and-the-ledger.md)).
- 2026-12-01: sprint 8.1 implements the Valkey counters and the failing store as a shared store, with `refuse` and `allow` as point 14 of [ADR 0078](0078-the-shared-counter-store.md), which amends "When the counter store is unreachable".
- 2026-12-26: a call that its caller leaves between the end of the request and the first header of the answer settles at an estimate: the input sent and, for an answer that is not streamed, the reserved output. The provider holds the whole request then and works on it. *Refused:* the input alone, which leaves out a short prompt that asks for a long answer. The price: a caller that gives up on a slow provider pays too, because the gateway cannot tell the two apart. A failure of the provider, a closed connection and the gateway's own time limits still settle at zero.
- 2026-12-26: a call that its caller leaves after the header of an answer that is not streamed, and before the provider ended it, settles in the same way: a header that comes early, or white space that keeps the connection open, does not say how much was made. The output is what was received when that is more than the reservation. An answer that the provider ended, or that ends for another reason than its caller, keeps the estimate of its size.
- 2026-12-27: the output settled for a call that its caller left has a cap when the model has no `max_output_tokens`: `limits.default_output_tokens` for each choice, and never less than what was received. Only the caller's word says how long such an answer can be, and the limit that it is counted on is shared with others. With `max_output_tokens` nothing changes, and neither does what is reserved. The price: a long answer that is left is counted for less than the provider may charge, so the guides advise to set `max_output_tokens` on every model.

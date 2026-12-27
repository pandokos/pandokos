package gateway

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/usage"
)

// levelPlatform is the level of a refusal by the ceiling of the platform on an organization.
const levelPlatform = "platform"

// seconds rounds a duration up to whole seconds.
func seconds(d time.Duration) int64 {
	return int64((d + time.Second - 1) / time.Second)
}

// requestEstimate is the estimate of a request before it is sent.
func (h *Handler) requestEstimate(st *reqState) LimitEstimate {
	return estimateOf(st.adapter, st.op, st.bound, int64(st.requestBytes), st.target, h.defaultOut, st.start)
}

// reserve runs step 7b: the estimate is reserved against the limits that apply to the principal
// before the credential is opened. It answers and returns false when the request is refused.
func (h *Handler) reserve(st *reqState) bool {
	if h.limits == nil {
		return true
	}
	e := h.requestEstimate(st)
	e.RequestID = st.id
	res, ref, state, err := h.limits.Reserve(st.callerCx, *st.principal, e)
	if state != "" {
		st.limitState = state
	}
	switch {
	case err != nil:
		if st.callerCx.Err() == nil {
			st.sw.Header().Set("Retry-After", unavailableRetryAfter)
		}
		h.unavailable(st)
		return false
	case ref != nil:
		st.refusal = ref
		code := family.ErrorCode(ref.Code)
		if code == "" {
			code = family.CodeRateLimited
		}
		if code != family.CodeNoPrice {
			hd := st.sw.Header()
			hd.Set("Retry-After", strconv.FormatInt(seconds(ref.RetryAfter), 10))
			hd.Set(family.HeaderLimitSubject, ref.Subject)
			hd.Set(family.HeaderLimitMetric, ref.Metric)
			switch {
			case ref.Level == levelPlatform:
				// The ceiling of the platform on an organization: its total is the sum of the sibling tenants' usage.
			case ref.Currency != "":
				hd.Set(family.HeaderLimit, millionths(ref.Limit))
				hd.Set(family.HeaderLimitRemaining, millionths(ref.Remaining))
				hd.Set(family.HeaderLimitCurrency, ref.Currency)
			default:
				hd.Set(family.HeaderLimit, strconv.FormatInt(ref.Limit, 10))
				hd.Set(family.HeaderLimitRemaining, strconv.FormatInt(ref.Remaining, 10))
			}
			if ref.Level != "" {
				hd.Set(family.HeaderLimitLevel, ref.Level)
			}
			if ref.Scope != "" {
				hd.Set(family.HeaderLimitScope, ref.Scope)
			}
			if s := seconds(ref.Reset); s > 0 {
				hd.Set(family.HeaderLimitReset, strconv.FormatInt(s, 10))
			}
		}
		h.fail(st, code)
		return false
	}
	st.reservation, st.reservedTokens, st.reservedCost = res, e.InputTokens+e.OutputTokens, e.Cost
	return true
}

// millionths formats an amount of millionths of a currency as a decimal with at most six fraction
// digits and no trailing zeros: 250500000 is "250.5", 0 is "0".
func millionths(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatInt(v/1_000_000, 10)
	if f := v % 1_000_000; f != 0 {
		s += "." + strings.TrimRight(fmt.Sprintf("%06d", f), "0")
	}
	if neg {
		s = "-" + s
	}
	return s
}

// settleLimit ends the reservation, if one is held: settle with the figures of the usage record
// when the request counts (its credential was opened), release otherwise. It never panics. It
// returns what was settled against what was reserved, nil when nothing was settled.
func (h *Handler) settleLimit(st *reqState) (est *EstimateObservation) {
	if st.reservation == nil {
		return nil
	}
	res := st.reservation
	defer func() {
		if v := recover(); v != nil {
			h.logger.Error("limit settle failed", "request_id", st.id, "panic_type", fmt.Sprintf("%T", v))
		}
	}()
	if !st.counted {
		res.Release()
		return nil
	}
	var u LimitUsage
	if st.rec != nil {
		if st.rec.InputSource != usage.SourceNone {
			u.Tokens = st.costUsage.InputTokens + st.costUsage.OutputTokens
		}
		u.Cost = st.rec.Cost
	}
	est = &EstimateObservation{ReservedTokens: st.reservedTokens, SettledTokens: u.Tokens}
	if st.reservedCost.Known {
		est.ReservedCost = st.reservedCost.Amount.Float64()
	}
	if u.Cost.Known {
		est.SettledCost = u.Cost.Amount.Float64()
	}
	est.CostComparable = st.reservedCost.Known && u.Cost.Known
	res.Settle(u)
	return est
}

// limitAttrs are the log fields of the limits: whether they were evaluated and whether the counters
// could be verified. No rule, subject, metric or scope of the tenant (ADR 0055).
func (st *reqState) limitAttrs() []any {
	attrs := []any{"limit_state", string(st.limitState)}
	if m, ok := st.reservation.(interface{ Unverified() bool }); ok && m.Unverified() {
		attrs = append(attrs, "limits_unverified", true)
	}
	return attrs
}

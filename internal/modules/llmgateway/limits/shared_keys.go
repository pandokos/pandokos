package limits

import (
	"strconv"
	"strings"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// keyspace names the keys of the shared store (sprint 8.1, section 5.3). P is the prefix, already carrying the
// layout version ("pandokos:1"). Every key of one tenant has the tenant's ID in braces, its hash tag, as the
// only braces of the key: the encoder below escapes any other.
type keyspace struct{ prefix string }

func (k keyspace) gen() string       { return k.prefix + ":gen" }
func (k keyspace) memSeen() string   { return k.prefix + ":mem:seen" }
func (k keyspace) memSafe() string   { return k.prefix + ":mem:safe" }
func (k keyspace) memInfo() string   { return k.prefix + ":mem:info" }
func (k keyspace) memRole() string   { return k.prefix + ":mem:role" }
func (k keyspace) exp() string       { return k.prefix + ":exp" }
func (k keyspace) sweepLock() string { return k.prefix + ":lk:sweep" }

// periodTenants is the index of tenants to fold: a sorted set of tenant IDs scored with the time of their last
// install; loadQueue is the list of load requests (sprint 8.2, section 5.6).
func (k keyspace) periodTenants() string { return k.prefix + ":pt" }
func (k keyspace) loadQueue() string     { return k.prefix + ":lq" }

// periodOrganizations and organizationLoadQueue are the same for the owners that are organizations (sprint 13.3):
// keys a worker of v0.4 never reads, so that in a mixed fleet only a worker that reads the ledger of an organization
// (OwnerLedger) loads, folds or rebases its counters (ADR 0092 point 12). The counters themselves are keyed as a
// tenant's, under the organization's identifier.
func (k keyspace) periodOrganizations() string   { return k.prefix + ":po" }
func (k keyspace) organizationLoadQueue() string { return k.prefix + ":lo" }

// periodIndex is the index of owners to fold that the owner belongs to.
func (k keyspace) periodIndex(org bool) string {
	if org {
		return k.periodOrganizations()
	}
	return k.periodTenants()
}

// organizationOwned reports whether the limits are counted on an organization: the rule set's Parent, whose limits
// alone carry level platform (a tenant's counters never do: NewScopedRuleSet, NewHierarchyRuleSet).
func organizationOwned(ls []Limit) bool {
	for _, l := range ls {
		if l.Level == LevelPlatform {
			return true
		}
	}
	return false
}

func (k keyspace) tag(t tenant.ID) string { return k.prefix + ":{" + t.String() + "}" }

// state is the tenant's period state: generation, epoch, cut, since.
func (k keyspace) state(t tenant.ID) string { return k.tag(t) + ":m" }

// lease is the fold lease of the tenant.
func (k keyspace) lease(t tenant.ID) string { return k.tag(t) + ":lk" }

// record is a reservation's record; id is the reservation ID.
func (k keyspace) record(t tenant.ID, id string) string { return k.tag(t) + ":r:" + escapeField(id) }

// entry is the reservation's member in exp and in the concurrency sets: <tenant>/<reservation ID>.
func (k keyspace) entry(t tenant.ID, id string) string { return t.String() + "/" + id }

// splitEntry is the inverse of entry.
func splitEntry(e string) (tenant.ID, string, bool) {
	ts, id, ok := strings.Cut(e, "/")
	if !ok || id == "" {
		return tenant.ID{}, "", false
	}
	t, err := tenant.ParseID(ts)
	if err != nil {
		return tenant.ID{}, "", false
	}
	return t, id, true
}

// concurrency, window and period are the keys of a counter of each kind; c is a counter ID.
func (k keyspace) concurrency(t tenant.ID, c string) string { return k.tag(t) + ":g:" + c }
func (k keyspace) window(t tenant.ID, c string) string      { return k.tag(t) + ":w:" + c }
func (k keyspace) period(t tenant.ID, c string) string      { return k.tag(t) + ":p:" + c }

// limitKey is the key of the counter a limit is counted in.
func (k keyspace) limitKey(l Limit) string {
	c := counterID(keyOf(l))
	switch {
	case isPeriod(l.Metric):
		return k.period(l.Tenant, c)
	case l.Metric == ConcurrentRequests:
		return k.concurrency(l.Tenant, c)
	}
	return k.window(l.Tenant, c)
}

// escapeField makes a field of an identifier safe to join with '|' and to carry in a key between the braces
// of a hash tag: the four characters that would make the encoding ambiguous are written as %XX. The
// mapping is injective because '%' itself is escaped.
func escapeField(s string) string {
	if !strings.ContainsAny(s, "|{}%") {
		return s
	}
	var b strings.Builder
	for i := range len(s) {
		switch c := s[i]; c {
		case '|', '{', '}', '%':
			b.WriteByte('%')
			b.WriteString(strings.ToUpper(strconv.FormatInt(int64(c), 16)))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// unescapeField is the inverse of escapeField; false for text that escapeField cannot have produced.
func unescapeField(s string) (string, bool) {
	if !strings.Contains(s, "%") {
		return s, true
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+3 > len(s) {
			return "", false
		}
		switch s[i+1 : i+3] {
		case "7C":
			b.WriteByte('|')
		case "7B":
			b.WriteByte('{')
		case "7D":
			b.WriteByte('}')
		case "25":
			b.WriteByte('%')
		default:
			return "", false
		}
		i += 2
	}
	return b.String(), true
}

// The two-letter codes of the metrics in a counter ID, and their inverse.
var metricCodes = map[Metric]string{
	ConcurrentRequests: "cc",
	RequestsPerMinute:  "rm",
	TokensPerMinute:    "tm",
	RequestsPerDay:     "rd",
	RequestsPerMonth:   "rn",
	TokensPerDay:       "td",
	TokensPerMonth:     "tn",
	CostPerDay:         "cd",
	CostPerMonth:       "cn",
}

var codeMetrics = func() map[string]Metric {
	m := make(map[string]Metric, len(metricCodes))
	for k, v := range metricCodes {
		m[v] = k
	}
	return m
}()

var subjectCodes = map[SubjectKind]string{SubjectTenant: "t", SubjectServiceAccount: "s", SubjectKey: "k"}

// counterID is the identifier of a counter inside the keys of its tenant: the fields of counterKey joined by
// '|' (subject kind, subject ID, provider ID, model ID, metric, currency and, for a period counter, the
// period start in Unix seconds). The tenant is the hash tag, not a field.
func counterID(k counterKey) string {
	kind, ok := subjectCodes[k.kind]
	if !ok {
		kind = "?" + escapeField(string(k.kind)) // never a code of the table, so never equal to one
	}
	f := [...]string{
		kind, escapeField(k.id), escapeField(k.provider), escapeField(k.model),
		metricCodes[k.metric], escapeField(k.currency),
	}
	s := strings.Join(f[:], "|")
	if isPeriod(k.metric) {
		s += "|" + strconv.FormatInt(k.periodStart, 10)
	}
	return s
}

// reservationID is the ID of a reservation: unique across instances without a round trip.
func reservationID(requestID, instance string, seq uint64) string {
	return requestID + "#" + instance + "#" + strconv.FormatUint(seq, 10)
}

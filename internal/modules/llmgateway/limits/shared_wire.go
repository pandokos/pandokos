package limits

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/pricing"
)

// maxWire is the largest integer the store's scripts handle exactly (they compute in doubles): 2^53 - 1.
const maxWire = 1<<53 - 1

// errMalformed is what a decoder returns for bytes that are not an answer of the script: a defect of the
// store or of the network, never a decision.
var errMalformed = errors.New("limits: malformed reply of the counter store")

func malformed(script, why string) error {
	return fmt.Errorf("%w: %s: %s", errMalformed, script, why)
}

// ---- amounts ----

// encodeCost writes a non-negative decimal as two integers: micro, whole millionths, and rem, the rest in
// units of 10^-18 (below 10^12): value = micro x 10^-6 + rem x 10^-18. A decimal with more than 18 fraction
// digits, a negative one, or one of 2^53 millionths or more is an error: the request is one whose limits
// cannot be verified (sprint 8.1, section 5.5).
func encodeCost(d pricing.Decimal) (micro, rem string, err error) {
	if d.Sign() < 0 {
		return "", "", errors.New("limits: negative cost")
	}
	ip, fp, _ := strings.Cut(d.String(), ".")
	if len(fp) > 18 {
		return "", "", errors.New("limits: a cost with more than 18 fraction digits cannot be verified")
	}
	fp += strings.Repeat("0", 18-len(fp))
	m, err := strconv.ParseUint(ip+fp[:6], 10, 64)
	if err != nil || m > maxWire {
		return "", "", errors.New("limits: a cost of 2^53 millionths or more cannot be verified")
	}
	r, err := strconv.ParseUint(fp[6:], 10, 64)
	if err != nil {
		return "", "", errors.New("limits: malformed cost")
	}
	return strconv.FormatUint(m, 10), strconv.FormatUint(r, 10), nil
}

// decodeCost is the inverse of encodeCost.
func decodeCost(micro, rem int64) pricing.Decimal {
	return microDec(micro).Add(decInt(rem).DivPow10(18))
}

// The kinds of a limit in the arguments of a script.
const (
	kindConcurrency = "g"
	kindWindow      = "w"
	kindPeriod      = "p"
	kindCost        = "c" // a period of a cost: its counters hold two integers, and so do its answers
)

func kindOf(l Limit) string {
	switch {
	case l.Metric.Cost():
		return kindCost
	case isPeriod(l.Metric):
		return kindPeriod
	case l.Metric == ConcurrentRequests:
		return kindConcurrency
	}
	return kindWindow
}

// limitFields is the number of arguments one limit takes in the call of reserve; settleFields in settle.
const (
	limitFields  = 6
	settleFields = 5
)

// limitArgs returns the arguments of reserve for one limit: kind, maximum (millionths for a cost), amount
// (for a cost: micro), the remainder of a cost (0 otherwise), period start and period end in Unix seconds
// (0 for a rate limit).
func limitArgs(l Limit, est Amounts) ([]string, error) {
	if l.Max < 0 || l.Max > maxWire {
		return nil, errors.New("limits: a maximum out of range")
	}
	kind := kindOf(l)
	amount, rem := "1", "0"
	switch {
	case l.Metric.Cost():
		var err error
		amount, rem, err = encodeCost(estAmount(l, est).c)
		if err != nil {
			return nil, err
		}
	case l.Metric == TokensPerMinute || l.Metric == TokensPerDay || l.Metric == TokensPerMonth:
		if est.Tokens < 0 || est.Tokens > maxWire {
			return nil, errors.New("limits: an estimate out of range")
		}
		amount = strconv.FormatInt(est.Tokens, 10)
	}
	ps, pe := "0", "0"
	if isPeriod(l.Metric) {
		ps, pe = strconv.FormatInt(l.Period.Start.Unix(), 10), strconv.FormatInt(l.Period.End.Unix(), 10)
	}
	return []string{kind, strconv.FormatInt(l.Max, 10), amount, rem, ps, pe}, nil
}

// settleArgs returns the arguments of settle for one limit: kind, period start, period end and what the
// request finally counts in it (micro and rem for a cost, tokens or 1 otherwise; ignored for a release).
func settleArgs(l Limit, actual Amounts) ([]string, error) {
	kind := kindOf(l)
	ps, pe, n, rem := "0", "0", "0", "0"
	if isPeriod(l.Metric) {
		ps, pe = strconv.FormatInt(l.Period.Start.Unix(), 10), strconv.FormatInt(l.Period.End.Unix(), 10)
		a := actualAmount(l, actual)
		if l.Metric.Cost() {
			var err error
			if n, rem, err = encodeCost(a.c); err != nil {
				return nil, err
			}
		} else {
			n = strconv.FormatInt(min(a.n, maxWire), 10)
		}
	} else if l.Metric == TokensPerMinute {
		n = strconv.FormatInt(min(max(actual.Tokens, 0), maxWire), 10)
	} else if l.Metric == RequestsPerMinute {
		n = "1" // a request counts 1, what it reserved: settling it changes nothing
	}
	return []string{kind, ps, pe, n, rem}, nil
}

// digest is what a reservation's record and a settle agree on: the counter IDs and maxima of its limits,
// SHA-256, 16 hexadecimal characters.
func digest(ls []Limit) string {
	h := sha256.New()
	for _, l := range ls {
		_, _ = h.Write([]byte(counterID(keyOf(l)) + "=" + strconv.FormatInt(l.Max, 10) + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// ---- replies ----

// The reader of a reply: an array whose first element is the status.
type replyReader struct {
	script string
	a      []Reply
	i      int
	err    error
}

func newReader(script string, r Reply) (*replyReader, int, error) {
	if r.Kind != ReplyArray || len(r.Array) == 0 {
		return nil, 0, malformed(script, "not an array with a status")
	}
	d := &replyReader{script: script, a: r.Array}
	st := d.int()
	if d.err != nil {
		return nil, 0, d.err
	}
	if st < statusDone || st > statusQueueFull {
		return nil, 0, malformed(script, "unknown status")
	}
	return d, int(st), nil
}

func (d *replyReader) fail(why string) {
	if d.err == nil {
		d.err = malformed(d.script, why)
	}
}

func (d *replyReader) left() int { return len(d.a) - d.i }

// int reads an integer in [-maxWire, maxWire].
func (d *replyReader) int() int64 {
	if d.err != nil {
		return 0
	}
	if d.i >= len(d.a) {
		d.fail("too short")
		return 0
	}
	e := d.a[d.i]
	d.i++
	if e.Kind != ReplyInt || e.Int > maxWire || e.Int < -maxWire {
		d.fail("not an integer in range")
		return 0
	}
	return e.Int
}

// nonneg reads an integer that is not negative.
func (d *replyReader) nonneg() int64 {
	v := d.int()
	if v < 0 {
		d.fail("negative amount")
		return 0
	}
	return v
}

func (d *replyReader) str() string {
	if d.err != nil {
		return ""
	}
	if d.i >= len(d.a) {
		d.fail("too short")
		return ""
	}
	e := d.a[d.i]
	d.i++
	if e.Kind != ReplyString {
		d.fail("not a string")
		return ""
	}
	return e.Str
}

// index reads a position in [0, n).
func (d *replyReader) index(n int) int {
	v := d.nonneg()
	if d.err == nil && v >= int64(n) {
		d.fail("an index out of range")
		return 0
	}
	return int(v)
}

// end reports the error of the reader, or one for elements left over.
func (d *replyReader) end() error {
	if d.err == nil && d.left() != 0 {
		d.fail("too long")
	}
	return d.err
}

func (d *replyReader) ms() time.Time { return time.UnixMilli(d.nonneg()) }

// counted reads what each period limit of ls counts: one integer, two (micro, rem) for a cost.
func (d *replyReader) counted(ls []Limit) []amt {
	var out []amt
	for _, l := range ls {
		if !isPeriod(l.Metric) {
			continue
		}
		if l.Metric.Cost() {
			micro, rem := d.nonneg(), d.nonneg()
			if rem >= 1_000_000_000_000 {
				d.fail("a remainder out of range")
			}
			out = append(out, amt{c: decodeCost(micro, rem)})
		} else {
			out = append(out, amt{n: d.nonneg()})
		}
	}
	return out
}

// reserveResult is the decoded answer of the reserve script.
type reserveResult struct {
	status  int
	at      time.Time
	expires time.Time
	counted []amt // taken: what each period limit now counts, in request order

	// refused
	first     int // the index of the first limit without room
	remaining int64
	retry     time.Duration
	reset     time.Duration
	over      bool
	exhausted []int // the period limits without room

	missing []int // not loaded: the indexes of the period limits
}

// decodeReserve decodes the answer of reserve to a request of ls: [0, at_ms, expires_ms, counted...], [1, at_ms,
// first, remaining, retry_ms, reset_ms, over, n, index...], [2, n, index...] or [5]. Indexes count from zero.
func decodeReserve(r Reply, ls []Limit) (reserveResult, error) {
	d, st, err := newReader("reserve", r)
	if err != nil {
		return reserveResult{}, err
	}
	out := reserveResult{status: st}
	switch st {
	case statusDone:
		out.at, out.expires = d.ms(), d.ms()
		if d.err == nil && out.expires.Before(out.at) {
			d.fail("a reservation that expires before it starts")
		}
		out.counted = d.counted(ls)
	case statusRefused:
		out.at = d.ms()
		out.first = d.index(len(ls))
		out.remaining = d.nonneg()
		out.retry = time.Duration(d.nonneg()) * time.Millisecond
		out.reset = time.Duration(d.nonneg()) * time.Millisecond
		switch d.int() {
		case 0:
		case 1:
			out.over = true
		default:
			d.fail("over is neither 0 nor 1")
		}
		out.exhausted = d.indexes(len(ls))
	case statusNotLoaded:
		out.missing = d.indexes(len(ls))
		if d.err == nil && len(out.missing) == 0 {
			d.fail("not loaded names no limit")
		}
	case statusBeforeCut:
	default:
		return reserveResult{}, malformed("reserve", "a status the script does not answer")
	}
	if err := d.end(); err != nil {
		return reserveResult{}, err
	}
	return out, nil
}

// indexes reads a count and that many indexes below n.
func (d *replyReader) indexes(n int) []int {
	c := d.nonneg()
	if d.err == nil && c > int64(d.left()) {
		d.fail("a count larger than what follows")
		return nil
	}
	var out []int
	for range c {
		out = append(out, d.index(n))
	}
	return out
}

// settleResult is the decoded answer of settle.
type settleResult struct {
	at   time.Time
	used []amt // what each period limit counts minus what is reserved, in request order
}

// decodeSettle decodes [0, at_ms, used...]; ok is false for [3], a reservation that is not outstanding.
func decodeSettle(r Reply, ls []Limit) (res settleResult, ok bool, err error) {
	d, st, err := newReader("settle", r)
	if err != nil {
		return res, false, err
	}
	switch st {
	case statusNotOutstanding:
		return res, false, d.end()
	case statusDone:
		res.at = d.ms()
		res.used = d.counted(ls)
		if err := d.end(); err != nil {
			return settleResult{}, false, err
		}
		return res, true, nil
	}
	return res, false, malformed("settle", "a status the script does not answer")
}

// installResult is the decoded answer of install.
type installResult struct {
	stale   bool // the cut given is behind the tenant's: nothing was created
	cut     time.Time
	epoch   int64
	created []int // the positions, among the counters given, that were created
}

// decodeInstall decodes [0, cut_in_force, epoch, created...] or [4, cut_in_force, epoch] to a call that gave n
// counters.
func decodeInstall(r Reply, n int) (installResult, error) {
	d, st, err := newReader("install", r)
	if err != nil {
		return installResult{}, err
	}
	if st != statusDone && st != statusStale {
		return installResult{}, malformed("install", "a status the script does not answer")
	}
	out := installResult{stale: st == statusStale, cut: time.Unix(d.nonneg(), 0), epoch: d.nonneg()}
	if out.stale {
		if err := d.end(); err != nil {
			return installResult{}, err
		}
		return out, nil
	}
	for d.err == nil && d.left() > 0 {
		out.created = append(out.created, d.index(n))
	}
	if err := d.end(); err != nil {
		return installResult{}, err
	}
	return out, nil
}

// foldBeginResult is the decoded answer of foldbegin.
type foldBeginResult struct {
	status int // statusDone, statusNotLoaded or statusLeaseHeld
	cut    time.Time
	epoch  int64
}

// decodeFoldBegin decodes [0, cut, epoch], [6] or [2].
func decodeFoldBegin(r Reply) (foldBeginResult, error) {
	d, st, err := newReader("foldbegin", r)
	if err != nil {
		return foldBeginResult{}, err
	}
	out := foldBeginResult{status: st}
	switch st {
	case statusDone:
		out.cut, out.epoch = time.Unix(d.nonneg(), 0), d.nonneg()
	case statusNotLoaded, statusLeaseHeld:
	default:
		return foldBeginResult{}, malformed("foldbegin", "a status the script does not answer")
	}
	if err := d.end(); err != nil {
		return foldBeginResult{}, err
	}
	return out, nil
}

// decodeCounterStatuses decodes [0, status...] with one status of {0, 4, 2} per counter of a call that gave n
// (foldapply, rebase), or [6] when the lease is not the caller's (leaseHeld true).
func decodeCounterStatuses(script string, r Reply, n int) (statuses []int, leaseHeld bool, err error) {
	d, st, err := newReader(script, r)
	if err != nil {
		return nil, false, err
	}
	switch st {
	case statusLeaseHeld:
		return nil, true, d.end()
	case statusDone:
		for range n {
			s := d.nonneg()
			if d.err == nil && s != statusDone && s != statusStale && s != statusNotLoaded {
				d.fail("a counter status the script does not answer")
			}
			statuses = append(statuses, int(s))
		}
		if err := d.end(); err != nil {
			return nil, false, err
		}
		return statuses, false, nil
	}
	return nil, false, malformed(script, "a status the script does not answer")
}

func decodeFoldApply(r Reply, n int) ([]int, bool, error) {
	return decodeCounterStatuses("foldapply", r, n)
}

func decodeRebase(r Reply, n int) ([]int, bool, error) {
	return decodeCounterStatuses("rebase", r, n)
}

// decodeFoldEnd decodes [0, cut].
func decodeFoldEnd(r Reply) (time.Time, error) {
	d, st, err := newReader("foldend", r)
	if err != nil {
		return time.Time{}, err
	}
	if st != statusDone {
		return time.Time{}, malformed("foldend", "a status the script does not answer")
	}
	cut := time.Unix(d.nonneg(), 0)
	return cut, d.end()
}

// beatResult is the decoded answer of beat.
type beatResult struct {
	generation string
	created    bool
	server     time.Time
	members    int
	minSafe    time.Time // zero when no other member has a safe point
	digests    int       // how many different settings digests the members have
	workers    int       // the live workers, the caller included when it is one
}

// decodeBeat decodes [0, generation, created, server_ms, members, min_safe, digests, workers].
func decodeBeat(r Reply) (beatResult, error) {
	d, st, err := newReader("beat", r)
	if err != nil {
		return beatResult{}, err
	}
	if st != statusDone {
		return beatResult{}, malformed("beat", "a status the script does not answer")
	}
	out := beatResult{generation: d.str()}
	if d.err == nil && (out.generation == "" || len(out.generation) > 64) {
		d.fail("a generation of no use")
	}
	switch d.int() {
	case 0:
	case 1:
		out.created = true
	default:
		d.fail("created is neither 0 nor 1")
	}
	out.server = d.ms()
	out.members = int(d.nonneg())
	if s := d.nonneg(); s > 0 {
		out.minSafe = time.Unix(s, 0)
	}
	out.digests = int(d.nonneg())
	if d.left() > 0 { // a reply of a script of before sprint 8.2, as the stand-ins of the older tests give, has no count
		out.workers = int(d.nonneg())
	}
	if err := d.end(); err != nil {
		return beatResult{}, err
	}
	return out, nil
}

// decodeLeave decodes [0].
func decodeLeave(r Reply) error {
	d, st, err := newReader("leave", r)
	if err != nil {
		return err
	}
	if st != statusDone {
		return malformed("leave", "a status the script does not answer")
	}
	return d.end()
}

// ---- member info ----

// memberInfo is what an instance publishes with its heartbeat (sprint 8.1, section 5.14).
type memberInfo struct {
	version     string
	digest      string
	fingerprint map[string]string // installation key -> its fingerprint; names and digests, never values
}

// EncodeMemberInfo returns the text an instance publishes: "1 <version> <digest> <key=fingerprint,...>".
// The version has no space.
func EncodeMemberInfo(version, digest string, fingerprint map[string]string) string {
	names := make([]string, 0, len(fingerprint))
	for n := range fingerprint {
		names = append(names, n)
	}
	slices.Sort(names)
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = n + "=" + fingerprint[n]
	}
	return "1 " + strings.ReplaceAll(version, " ", "_") + " " + digest + " " + strings.Join(parts, ",")
}

// decodeMemberInfo parses what EncodeMemberInfo wrote; text from another layout version or a malformed one is
// an error.
func decodeMemberInfo(s string) (memberInfo, error) {
	f := strings.SplitN(s, " ", 4)
	if len(f) < 3 || f[0] != "1" || f[1] == "" || f[2] == "" {
		return memberInfo{}, malformed("member info", "not layout 1")
	}
	out := memberInfo{version: f[1], digest: f[2], fingerprint: map[string]string{}}
	if len(f) == 4 && f[3] != "" {
		for _, p := range strings.Split(f[3], ",") {
			k, v, ok := strings.Cut(p, "=")
			if !ok || k == "" || v == "" {
				return memberInfo{}, malformed("member info", "a malformed fingerprint entry")
			}
			out.fingerprint[k] = v
		}
	}
	return out, nil
}

// ---- the load request (sprint 8.2, section 5.6) ----

// Caps of one load request.
const (
	maxLoadRequestBytes    = 16 << 10
	maxLoadRequestCounters = 64
)

// loadCounter is one counter of a load request: its identifier inside the tenant's keys and the end of its
// period, in Unix seconds.
type loadCounter struct {
	ID        string `json:"k"`
	PeriodEnd int64  `json:"e"`
}

// loadRequest is what a gateway pushes on the queue and a worker pops: identifiers and two instants.
type loadRequest struct {
	Version  int           `json:"v"`
	Tenant   string        `json:"t"`
	Deadline int64         `json:"d"` // Unix ms on the store's clock
	Counters []loadCounter `json:"c"`
}

// errLoadRequest is what the decoder says of a request that is not one: the worker drops it.
var errLoadRequest = errors.New("limits: malformed load request")

func badLoadRequest(why string) error { return fmt.Errorf("%w: %s", errLoadRequest, why) }

// check says whether the request is one a gateway could have written: the version, a tenant in its canonical
// form, one to maxLoadRequestCounters counters, each an identifier counterID can have produced for a period
// metric, with an end after its start.
func (r loadRequest) check() error {
	if r.Version != 1 {
		return badLoadRequest("another version")
	}
	if id, err := tenant.ParseID(r.Tenant); err != nil || id.String() != r.Tenant {
		return badLoadRequest("the tenant is not an ID")
	}
	if len(r.Counters) == 0 || len(r.Counters) > maxLoadRequestCounters {
		return badLoadRequest("the number of counters")
	}
	for _, c := range r.Counters {
		k, err := parseCounterID(c.ID)
		if err != nil || !isPeriod(k.metric) {
			return badLoadRequest("a counter that is not a period counter")
		}
		if c.PeriodEnd <= k.periodStart {
			return badLoadRequest("a period that ends before it starts")
		}
	}
	return nil
}

// encodeLoadRequest writes the request as JSON, at most maxLoadRequestBytes.
func encodeLoadRequest(r loadRequest) ([]byte, error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	if len(b) > maxLoadRequestBytes {
		return nil, badLoadRequest("too long")
	}
	return b, nil
}

// decodeLoadRequest reads a request, strictly: unknown fields, another version, a tenant that is not a UUID,
// a counter ID that counterID cannot have produced and the two caps are errors.
func decodeLoadRequest(b []byte) (loadRequest, error) {
	if len(b) > maxLoadRequestBytes {
		return loadRequest{}, badLoadRequest("too long")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var r loadRequest
	if err := dec.Decode(&r); err != nil {
		return loadRequest{}, badLoadRequest("not a request")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return loadRequest{}, badLoadRequest("data after the request")
	}
	if err := r.check(); err != nil {
		return loadRequest{}, err
	}
	return r, nil
}

// splitLoadRequests cuts the counters of one tenant into requests of at most maxLoadRequestCounters, and of a
// length that fits maxLoadRequestBytes.
func splitLoadRequests(tenantID string, deadline int64, cs []loadCounter) []loadRequest {
	var out []loadRequest
	cur := loadRequest{Version: 1, Tenant: tenantID, Deadline: deadline}
	size := 0
	for _, c := range cs {
		cb, _ := json.Marshal(c)
		if len(cur.Counters) > 0 && (len(cur.Counters) == maxLoadRequestCounters || size+len(cb)+1 > maxLoadRequestBytes-128) {
			out = append(out, cur)
			cur = loadRequest{Version: 1, Tenant: tenantID, Deadline: deadline}
			size = 0
		}
		cur.Counters = append(cur.Counters, c)
		size += len(cb) + 1
	}
	if len(cur.Counters) > 0 {
		out = append(out, cur)
	}
	return out
}

// parseCounterID is the inverse of counterID: subject kind and ID, provider and model IDs, metric, currency
// and period start. The tenant is not a field of the identifier; the key it returns has none. It accepts only
// what counterID can have produced: escapes in their canonical form, a period start in decimal without sign or
// leading zero, no start on a rate metric.
func parseCounterID(id string) (counterKey, error) {
	f := strings.Split(id, "|")
	if len(f) != 6 && len(f) != 7 {
		return counterKey{}, errors.New("limits: a counter ID of the wrong number of fields")
	}
	var k counterKey
	found := false
	for kind, code := range subjectCodes {
		if code == f[0] {
			k.kind, found = kind, true
		}
	}
	m, ok := codeMetrics[f[4]]
	if !found || !ok {
		return counterKey{}, errors.New("limits: a counter ID with an unknown subject or metric")
	}
	k.metric = m
	if isPeriod(m) != (len(f) == 7) {
		return counterKey{}, errors.New("limits: a period start where there is none, or none where there is one")
	}
	for i, dst := range map[int]*string{1: &k.id, 2: &k.provider, 3: &k.model, 5: &k.currency} {
		v, ok := unescapeField(f[i])
		if !ok || escapeField(v) != f[i] {
			return counterKey{}, errors.New("limits: a counter ID with an escape counterID does not write")
		}
		*dst = v
	}
	if len(f) == 7 {
		n, err := strconv.ParseInt(f[6], 10, 64)
		if err != nil || n < 0 || strconv.FormatInt(n, 10) != f[6] {
			return counterKey{}, errors.New("limits: a counter ID with a period start that is not a number")
		}
		k.periodStart = n
	}
	return k, nil
}

// decodeLoadPush decodes the answer of loadreq, [0, length] or [7, length]: queueFull is true for the second.
func decodeLoadPush(r Reply) (queueFull bool, err error) {
	d, st, err := newReader("loadreq", r)
	if err != nil {
		return false, err
	}
	if st != statusDone && st != statusQueueFull {
		return false, malformed("loadreq", "a status the script does not answer")
	}
	d.nonneg()
	return st == statusQueueFull, d.end()
}

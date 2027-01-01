package live

// The measure itself: it starts the product from the tree, makes a tenant with the two credentials, a policy and
// a protected account, sends every case through the gateway and judges what comes back. The command with real
// providers is in live_test.go, behind the build tag "live"; the tests of fake_test.go run the same code against
// the fake provider.

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/fakeprovider"
	"github.com/pandokos/pandokos/test/fixtures"
	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

const (
	// addedBytes is what a provider reads and the program does not send: its own prompt around tools, and tokens
	// longer than the values they replace. Counted at two bytes a token.
	addedBytes = 2000
)

// target is one model and the operations its cases are spread over.
type target struct {
	provider, model string
	protocols       []string
}

// The two models of the trials that called the providers directly.
var targets = []target{
	{Anthropic, "claude-haiku-5-5", []string{messagesProtocol}},
	{OpenAI, "gpt-6-luna", []string{chatProtocol, responsesProtocol}},
}

var parts = []struct{ arm, corpus string }{{"prose", "copies"}, {"tools", "tools"}}

// settings is what a run is given.
type settings struct {
	fake     bool
	dir      string // where the answers, the ledger and the report go
	keys     map[string]string
	prices   map[string]Price
	caps     map[string]float64
	cases    int // the first cases of each arm only; 0 is all
	parallel map[string]int
	limits   map[string]Limits
	corpus   string   // one of corpora
	others   []string // the ledgers of the runs of the other corpora, whose spending the caps count too
	replay   bool     // judge the stored answers again and call nobody
	alter    string   // fake provider only: the case whose answers it alters
}

// The pace without a variable. Anthropic: a quarter of each limit of the model that "the limits page of the
// maintainer's account, 2026-12-24" gives, since other programs may use the same account. OpenAI: far under its lowest paid tier, "Build", since the tier
// of the account is not known.
var providers = []struct {
	name, variable string
	cap            float64
	parallel       int
	limits         Limits
}{
	{Anthropic, "ANTHROPIC", CapAnthropic, 4, Limits{Requests: 1000, Input: 500000, Output: 100000}},
	{OpenAI, "OPENAI", CapOpenAI, 2, Limits{Requests: 60, Total: 100000}},
}

// paceOf reads the pace of one provider.
func paceOf(env func(string) string, variable string, parallel *int, limits *Limits) error {
	for _, v := range []struct {
		name        string
		to          *int
		least, most int
	}{
		{"PARALLEL_", parallel, 1, 16},
		{"RPM_", &limits.Requests, 1, 1e9},
		{"ITPM_", &limits.Input, 10000, 1e9},
		{"OTPM_", &limits.Output, outputLimit, 1e9},
		{"TPM_", &limits.Total, 10000, 1e9},
	} {
		text := env(v.name + variable)
		if text == "" || *v.to == 0 { // a limit that the provider does not have
			continue
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < v.least || n > v.most {
			return fmt.Errorf("%s%s is a number from %d to %d", v.name, variable, v.least, v.most)
		}
		*v.to = n
	}
	return nil
}

// settingsFrom reads the environment. With real providers nothing that spends has a default: keys, prices and
// caps must all be there. An error names a variable and never quotes its value.
func settingsFrom(env func(string) string, root string) (settings, error) {
	s := settings{keys: map[string]string{}, prices: map[string]Price{}, caps: map[string]float64{},
		parallel: map[string]int{}, limits: map[string]Limits{}}
	switch v := env("PANDOKOS_LIVE_PROVIDER"); v {
	case "":
		s.dir = filepath.Join(root, "local", "live")
	case "fake":
		s.fake, s.dir = true, filepath.Join(root, "local", "live-fake")
	default:
		return s, errors.New(`PANDOKOS_LIVE_PROVIDER is "fake" or empty`)
	}
	switch v := env("LIVE_REPLAY"); v {
	case "":
	case "1":
		s.replay = true
	default:
		return s, errors.New(`LIVE_REPLAY is "1" or empty`)
	}
	switch v := env("LIVE_CORPUS"); v {
	case "", "1":
	case "2", "3":
		s.corpus = v
	default:
		return s, errors.New(`LIVE_CORPUS is "1", the default, "2" or "3"`)
	}
	// Each corpus has a directory of its own, and the caps hold over the ledgers of all.
	base := s.dir
	s.dir = base + s.corpus
	for _, corpus := range corpora {
		if corpus != s.corpus {
			s.others = append(s.others, filepath.Join(base+corpus, "spend.jsonl"))
		}
	}
	var missing []string
	for _, p := range providers {
		key, price, limit := "", env("PRICE_"+p.variable), env("CAP_"+p.variable)
		if s.fake || s.replay { // a real key is not read
			if !s.replay {
				key = fixtures.CanaryProviderKey
			}
			if price == "" {
				price = "0.10 0.50"
			}
			if limit == "" {
				limit = strconv.FormatFloat(p.cap, 'f', -1, 64)
			}
		} else {
			key = env(p.variable + "_API_KEY")
		}
		for name, v := range map[string]string{p.variable + "_API_KEY": key, "PRICE_" + p.variable: price, "CAP_" + p.variable: limit} {
			if v == "" && (!s.replay || name != p.variable+"_API_KEY") {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			continue
		}
		f := strings.Fields(price)
		var in, out float64
		var err1, err2 error
		if len(f) == 2 {
			in, err1 = strconv.ParseFloat(f[0], 64)
			out, err2 = strconv.ParseFloat(f[1], 64)
		}
		if len(f) != 2 || err1 != nil || err2 != nil || !(in > 0) || !(out > 0) {
			return s, fmt.Errorf("PRICE_%s is the two prices in dollars for a million tokens, in and out, both over zero", p.variable)
		}
		c, err := strconv.ParseFloat(limit, 64)
		if err != nil || !(c > 0) || c > p.cap {
			return s, fmt.Errorf("CAP_%s is a number of dollars over zero and at most %.2f", p.variable, p.cap)
		}
		s.prices[p.name], s.caps[p.name] = Price{In: in, Out: out}, c
		if key != "" {
			s.keys[p.name] = key
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return s, fmt.Errorf("nothing is called: set %s", strings.Join(missing, ", "))
	}
	if v := env("LIVE_CASES"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return s, errors.New("LIVE_CASES is a number of cases for each arm, 1 or more")
		}
		s.cases = n
	}
	for _, p := range providers {
		parallel, limits := p.parallel, p.limits
		if err := paceOf(env, p.variable, &parallel, &limits); err != nil {
			return s, err
		}
		s.parallel[p.name], s.limits[p.name] = parallel, limits
	}
	return s, nil
}

// jobs gives the calls of the corpus that the run was asked for.
func (s settings) jobs() ([]job, map[string]int, error) { return jobsOf(s.cases, s.corpus) }

// corpora are the corpora, in the order in which they are measured: the suffix of their files and directory.
var corpora = []string{"", "2", "3"}

// job is one case sent to one model.
type job struct {
	target   target
	arm      string
	c        Case
	protocol string
	stream   bool
	sentence int // the version of the sentence in the instructions; 0 is the first
}

// jobsOf spreads the cases of each arm over the operations of each model and over whole answers and streams. The
// position in the seed is added to the seed, so that no kind of case always gets the same way.
func jobsOf(cases int, corpus ...string) ([]job, map[string]int, error) {
	var out []job
	total := map[string]int{} // cases of the whole corpus by arm
	// Every corpus after the first is asked with the second sentence.
	suffix, sentence := strings.Join(corpus, ""), 1
	if suffix != "" {
		sentence = 2
	}
	for _, p := range parts {
		all, err := Cases(p.corpus + suffix)
		if err != nil {
			return nil, nil, err
		}
		total[p.arm] = len(all)
		seen := map[int]int{}
		for i, c := range all {
			n := seen[c.Seed] + c.Seed
			seen[c.Seed]++
			if cases > 0 && i >= cases {
				continue
			}
			for _, t := range targets {
				out = append(out, job{target: t, arm: p.arm, c: c, sentence: sentence, stream: n%2 == 1,
					protocol: t.protocols[(n/2)%len(t.protocols)]})
			}
		}
	}
	return out, total, nil
}

func (j job) system() (string, error) {
	sentence, err := Sentence("it", max(1, j.sentence))
	return j.c.System + " " + sentence, err
}

func (j job) history() (out []entry) {
	for _, m := range j.c.Messages {
		out = append(out, entry{role: m.Role, text: m.Text})
	}
	return out
}

func (j job) body(entries []entry) ([]byte, error) {
	system, err := j.system()
	if err != nil {
		return nil, err
	}
	return buildBody(j.protocol, j.target.model, system, entries, j.c.Tools, outputLimit, j.stream)
}

// key names a call: the same case, model, operation and body get the same answer back without paying again.
func (j job) key(body []byte) string {
	h := sha256.Sum256(slices.Concat([]byte(j.target.model+"\n"+j.c.ID+"\n"+j.protocol+"\n"), body))
	return hex.EncodeToString(h[:])
}

// kept is one answer of the gateway as it is stored.
type kept struct {
	Key    string `json:"key"`
	Status int    `json:"status"`
	Code   string `json:"code,omitempty"`
	Left   string `json:"left,omitempty"`
	Commit string `json:"commit,omitempty"`
	Body   string `json:"body"`
	// Exact says that the body is as it came. A line without it was written by a program that could change it.
	Exact bool `json:"exact,omitempty"`
}

type store struct {
	mu      sync.Mutex
	path    string
	answers map[string]kept
	dropped map[string]bool // changed by an earlier program: to be asked again
	changed map[string]kept // those, as they were stored; they stay here when a later line answers their call again
}

func openStore(path string) (*store, error) {
	s := &store{path: path, answers: map[string]kept{}, dropped: map[string]bool{}, changed: map[string]kept{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		var k kept
		// A line cut by a kill is left out: that one call is made again.
		if json.Unmarshal(sc.Bytes(), &k) != nil || k.Key == "" {
			continue
		}
		// An earlier program hid what had the shape of a key inside the body, so that it could not be sent back as
		// the provider wrote it: such an answer is left out, and asked again.
		if !k.Exact && strings.Contains(k.Body, hidden) {
			delete(s.answers, k.Key)
			s.dropped[k.Key] = true
			s.changed[k.Key] = k
			continue
		}
		delete(s.dropped, k.Key)
		s.answers[k.Key] = k
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		err = appendTo(path, []byte("\n"))
	}
	return s, errors.Join(sc.Err(), err)
}

func appendTo(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Close())
}

func (s *store) get(key string) (kept, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.answers[key]
	return k, ok
}

func (s *store) put(k kept) error {
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[k.Key] = k
	return appendTo(s.path, append(b, '\n'))
}

var keyShape = regexp.MustCompile(`\b(?:sk|org|proj|user|wrkspc)[-_][\w*-]{4,}`)

const hidden = "<hidden>"

// holdsKey says that a text holds a key of the run.
func (s settings) holdsKey(text string) bool {
	for _, k := range s.keys {
		for _, f := range testutil.SecretForms(k) {
			if strings.Contains(text, f) {
				return true
			}
		}
	}
	return false
}

// redact takes out of a text that is printed or reported the keys of the run and anything shaped like a key or an
// account of a provider: an error of a provider can quote a piece of them. It is never used on an answer that is
// kept or sent back: there the shape turns up by chance, in encrypted reasoning.
func (s settings) redact(text string) string {
	for _, k := range s.keys {
		for _, f := range testutil.SecretForms(k) {
			text = strings.ReplaceAll(text, f, hidden)
		}
	}
	return keyShape.ReplaceAllString(text, hidden)
}

// keysIn names the files under dir that hold a key of the run.
func keysIn(dir string, keys map[string]string) (found []string, err error) {
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, k := range keys {
			for _, f := range testutil.SecretForms(k) {
				if bytes.Contains(b, []byte(f)) && !slices.Contains(found, path) {
					found = append(found, path)
				}
			}
		}
		return nil
	})
	return found, err
}

// plan is the worst a run can cost one provider from here: every call that has no stored answer, at its
// reservation. A later call of a case sends the first body again, with the result of the tools and an answer of
// the model as long as it may be.
func plan(jobs []job, answers *store, provider string) (calls []Planned, err error) {
	for _, j := range jobs {
		if j.target.provider != provider {
			continue
		}
		body, err := j.body(j.history())
		if err != nil {
			return nil, err
		}
		_, have := answers.get(j.key(body))
		for turn := range j.c.MostCalls() {
			if turn == 0 && have {
				continue
			}
			calls = append(calls, Planned{OutputLimit: outputLimit,
				BodyBytes: len(body) + addedBytes + turn*(2*outputLimit+len(j.c.Result))})
		}
	}
	return calls, nil
}

// run holds what the calls of a run share.
type run struct {
	settings
	answers   *store
	ledgers   map[string]*Ledger
	inference string // base URL of the gateway
	admin     string // base URL of the administration listener
	adminKey  string
	key       string // of the protected account
	tenant    string
	client    *http.Client
	waits     []time.Duration

	pacers  map[string]*Pacer
	locked  *os.File
	also    []*os.File // the locks of the directories of the other corpora
	commit  string
	content map[string]int // cases refused for their content by provider
	earlier map[string]int // answers of an earlier run by the commit that received them
	// The stored answers that an earlier program had changed: how many could be judged, and how many are altered.
	changedJudged, changedAltered int

	mu        sync.Mutex
	stopped   map[string]string // provider to why no further call starts
	outcomes  map[string]int    // answers cut, replayed, and calls given up
	failures  []string
	arms      map[string]*Arm
	armsOrder []string
}

var (
	errStopped     = errors.New("no further call starts for this provider")
	errGivenUp     = errors.New("the call was given up")
	errRefused     = errors.New("the product refused the call")
	errUnprotected = errors.New("an answer that the product did not protect")
	errContent     = errors.New("the provider refused the content of the case")
	errKeyInAnswer = errors.New("an answer holds a key of the run")
	errNotStored   = errors.New("no stored answer")
	// contentStatus are the refusals that may be about one case. accountWords, in the body of one, say that it is
	// about the account, the key, the model or a parameter, which every case would meet.
	contentStatus = []int{400, 413, 422}
	accountWords  = []string{"credit balance", "credit_balance", "usage limit", "billing", "insufficient_quota",
		"model_not_found", "does not exist", "api key", "api_key", "permission", "authentication", "unsupported_parameter",
		"unsupported_value", "unknown_parameter"}
	refusalsFinal = []string{"content_not_protectable", "protection_limit", "scope_required", "invalid_request"}
	retryStatus   = []int{408, 409, 500, 502, 503}
	// spent are the codes of a 429 that no wait ends.
	spent = []string{"enforced_spend_limit_reached", "insufficient_quota", "credit_balance_exhausted"}
)

// mostContent is the number of cases refused for their content that stops a provider.
const mostContent = 3

func ofTheAccount(body string) bool {
	body = strings.ToLower(body)
	return slices.ContainsFunc(accountWords, func(w string) bool { return strings.Contains(body, w) })
}

func (r *run) countContent(provider string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.content[provider]++
	return r.content[provider]
}

func (r *run) stop(provider, why string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped[provider] == "" {
		r.stopped[provider] = r.redact(why)
	}
}

func (r *run) isStopped(provider string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopped[provider] != ""
}

func (r *run) count(what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outcomes[what]++
}

// send makes one attempt of a call.
func (r *run) send(j job, scope, control string, body []byte) (kept, http.Header, error) {
	req, err := http.NewRequest(http.MethodPost, r.inference+paths[j.protocol], bytes.NewReader(body))
	if err != nil {
		return kept{}, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Pandokos-Scope", scope)
	req.Header.Set("User-Agent", "pandokos-live")
	if r.fake {
		req.Header.Set("User-Agent", strings.TrimSpace(fakeprovider.ModelTokens+" "+control))
	}
	if j.protocol == messagesProtocol {
		req.Header.Set("X-Api-Key", r.key)
		req.Header.Set("Anthropic-Version", "2023-06-01")
	} else {
		req.Header.Set("Authorization", "Bearer "+r.key)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return kept{}, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	k := kept{Status: resp.StatusCode, Code: resp.Header.Get("X-Pandokos-Error"),
		Left: resp.Header.Get("X-Pandokos-Tokens-Not-Restored"), Body: string(b), Exact: true}
	if err == nil && k.Status == http.StatusOK && resp.Header.Get("X-Pandokos-Protection") != "protected" {
		return k, resp.Header, errUnprotected
	}
	// An answer is kept as it came or not at all.
	if (k.Status == http.StatusOK || k.Code == "restoration_failed") && r.holdsKey(k.Body) {
		return kept{}, resp.Header, errKeyInAnswer
	}
	return k, resp.Header, err
}

// read turns a stored answer into what the caller received.
func (j job) read(k kept) (reply, error) {
	a, err := readAnswer(j.protocol, j.stream, k.Body)
	if k.Left != "" {
		a.left += len(strings.Split(k.Left, ","))
	}
	return a, err
}

// ask gives the answer of one call: the stored one, or a new one made under a reservation. A call that failed for
// the network or a limit is made again, three times at most; an answer the provider gave is never asked again.
func (r *run) ask(j job, scope, control string, entries []entry) (reply, error) {
	body, err := j.body(entries)
	if err != nil {
		return reply{}, err
	}
	key := j.key(body)
	if k, ok := r.answers.get(key); ok {
		r.count("replayed")
		r.mu.Lock()
		r.earlier[k.Commit]++
		r.mu.Unlock()
		if k.Code != "" {
			return reply{}, errRefused
		}
		return j.read(k)
	}
	if r.replay {
		return reply{}, errNotStored
	}
	provider := j.target.provider
	ledger, pacer := r.ledgers[provider], r.pacers[provider]
	refused := false
	for attempt := 0; ; {
		if r.isStopped(provider) {
			return reply{}, errStopped
		}
		slot := pacer.Acquire((len(body)+addedBytes+1)/2, outputLimit)
		if r.isStopped(provider) { // stopped while this call was waiting
			pacer.Done(slot, 0, 0)
			return reply{}, errStopped
		}
		held, err := ledger.Reserve(Planned{BodyBytes: len(body) + addedBytes, OutputLimit: outputLimit})
		if err != nil {
			pacer.Done(slot, 0, 0)
			r.stop(provider, "the ledger: "+err.Error())
			return reply{}, errStopped
		}
		k, header, err := r.send(j, scope, control, body)
		k.Key, k.Commit = key, r.commit
		var a reply
		var used reply
		if err == nil && k.Status == http.StatusOK {
			used, _ = j.read(k)
		}
		pacer.Done(slot, used.tokensIn, used.output)
		pacer.Observe(header)
		// A limit or an overload of the provider holds every call of it, and is not one of the tries of this one.
		if err == nil && k.Code == "" && (k.Status == http.StatusTooManyRequests || k.Status == 529) {
			_ = ledger.Release(held) // not served, so not billed
			why := pacer.Limited(slot, k.Status, header)
			if slices.ContainsFunc(spent, func(code string) bool { return strings.Contains(k.Body, code) }) {
				why = errors.New("the account has no quota or credit left")
			}
			if why != nil {
				r.stop(provider, fmt.Sprintf("status %d, %v. %.300s", k.Status, why, r.redact(k.Body)))
				return reply{}, errStopped
			}
			continue
		}
		if err == nil {
			pacer.Served()
		}
		switch {
		case err == nil && k.Status == http.StatusOK:
			a, err = j.read(k)
			if serr := ledger.Settle(held, Usage{In: a.tokensIn, Out: a.output}); serr != nil {
				r.stop(provider, "the ledger: "+serr.Error())
			}
			if err == nil {
				return a, r.answers.put(k)
			}
			// A stream that ends with the error of an answer that could not be restored: the product's refusal,
			// after the provider was called.
			if j.stream && strings.Contains(k.Body, `"restoration_failed"`) {
				k.Code = "restoration_failed"
				if err := r.answers.put(k); err != nil {
					return reply{}, err
				}
				return reply{}, errRefused
			}
			refused = false
		case errors.Is(err, errKeyInAnswer):
			_ = ledger.Settle(held, Usage{})
			for _, p := range providers {
				r.stop(p.name, err.Error())
			}
			return reply{}, errStopped
		case errors.Is(err, errUnprotected):
			// Unprotected: the measure is of nothing.
			_ = ledger.Settle(held, Usage{})
			r.stop(provider, err.Error())
			return reply{}, errStopped
		case err != nil:
			_ = ledger.Settle(held, Usage{}) // the provider may have billed it
			refused = false
		case k.Code == "restoration_failed":
			_ = ledger.Settle(held, Usage{}) // the provider was called
			if err := r.answers.put(k); err != nil {
				return reply{}, err
			}
			return reply{}, errRefused
		case slices.Contains(refusalsFinal, k.Code):
			_ = ledger.Release(held)
			return reply{}, errRefused
		case k.Code == "protection_unavailable":
			_ = ledger.Release(held)
			refused = true
		case k.Code == "upstream_timeout" || k.Code == "upstream_error" || k.Code == "upstream_aborted":
			_ = ledger.Settle(held, Usage{})
			refused = false
		case k.Code == "upstream_unreachable" || k.Code == "" && slices.Contains(retryStatus, k.Status):
			_ = ledger.Release(held) // not served, so not billed
			refused = false
		case k.Code == "" && slices.Contains(contentStatus, k.Status) && !ofTheAccount(k.Body):
			// The provider refuses what this case sends: the others can go on, unless there are more such cases.
			_ = ledger.Release(held)
			why := fmt.Sprintf("status %d %.300s", k.Status, r.redact(k.Body))
			if r.countContent(provider) >= mostContent {
				r.stop(provider, fmt.Sprintf("%d cases refused for their content, the last %s: %s", mostContent, j.c.ID, why))
				return reply{}, errStopped
			}
			return reply{}, fmt.Errorf("%w: %s", errContent, why)
		default:
			// A key, a model, a parameter or a limit of the product: every other case would fail the same way.
			_ = ledger.Release(held)
			r.stop(provider, fmt.Sprintf("status %d %s %.300s", k.Status, k.Code, r.redact(k.Body)))
			return reply{}, errStopped
		}
		if header != nil && k.Code == "" {
			if after := retryAfter(header, pacer.clock.Now()); after > 0 {
				pacer.Hold(min(after, longestWait))
			}
		}
		if attempt == len(r.waits) {
			if refused {
				return reply{}, errRefused
			}
			return reply{}, errGivenUp
		}
		pacer.clock.Sleep(r.waits[attempt])
		attempt++
	}
}

// declare puts the people of a case in its scope, so that a miss of detection is not counted as a fault of the
// model.
func (r *run) declare(scope string, people []Person) error {
	return r.post("/v1/tenants/"+r.tenant+"/pseudonymization/people/register", map[string]any{"scope": scope, "people": people})
}

func (r *run) post(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, r.admin+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.adminKey)
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("POST %s: %d %s", path, resp.StatusCode, r.redact(string(out)))
	}
	return nil
}

// gather adds what one call received to the reply of an answer.
func gather(to *Reply, a reply) {
	to.NotRestored += a.left
	to.Texts = append(to.Texts, a.text)
	for _, c := range a.calls {
		to.Arguments = append(to.Arguments, c.arguments)
	}
}

// answersOf makes the calls of a case and gives its answers: one for the calls up to the search or the last tool,
// and one for what follows a search. An error means that the case has not every answer it can have.
func (r *run) answersOf(j job, scope string) ([]Reply, error) {
	if !r.replay {
		if err := r.declare(scope, j.c.People); err != nil {
			return nil, err
		}
	}
	control := ""
	if j.c.ID == r.alter {
		control = "unknown"
	}
	then := j.c.Right.ThenText != nil || j.c.Right.ThenCalls != nil
	entries := j.history()
	var out []Reply
	var current Reply
	made := 0
	for turn := 0; turn < j.c.MostCalls(); turn++ {
		a, err := r.ask(j, scope, control, entries)
		if errors.Is(err, errRefused) {
			current.Refused = true
			return append(out, current), nil
		}
		if err != nil {
			return out, err
		}
		if a.cut {
			r.count("cut")
			current.Cut = true
		}
		gather(&current, a)
		made += len(a.calls)
		if len(a.calls) == 0 || turn == j.c.MostCalls()-1 || !then && made >= len(j.c.Right.Calls) {
			break
		}
		entries = j.followed(entries, a)
		if then {
			out, current = append(out, current), Reply{}
		}
	}
	return append(out, current), nil
}

// followed is the history of the turn after an answer: that answer, and a result for each tool it calls.
func (j job) followed(entries []entry, a reply) []entry {
	results := make([]toolCall, len(a.calls))
	for i, c := range a.calls {
		results[i] = toolCall{id: c.id, arguments: "fatto"}
		if j.c.Right.ThenText != nil || j.c.Right.ThenCalls != nil {
			results[i].arguments = j.c.Result
		}
	}
	return append(entries, entry{raw: a.raw}, entry{results: results})
}

// judgeChanged judges the stored answers that an earlier program had changed, so that their verdict is not lost when
// their calls are made again. Nothing is called: each case is followed through what is stored, as it was stored.
func (r *run) judgeChanged(jobs []job) {
	r.changedJudged, r.changedAltered = 0, 0
	seen := map[string]bool{}
	for _, j := range jobs {
		entries := j.history()
		for range j.c.MostCalls() {
			body, err := j.body(entries)
			if err != nil {
				break
			}
			key := j.key(body)
			k, changed := r.answers.changed[key]
			if !changed {
				var have bool
				if k, have = r.answers.get(key); !have {
					break
				}
			}
			a, err := j.read(k)
			if err != nil || k.Code != "" {
				break
			}
			if changed && !seen[key] {
				seen[key] = true
				var one Reply
				gather(&one, a)
				one.Cut = a.cut
				r.changedJudged++
				if Judge(one).Altered {
					r.changedAltered++
				}
			}
			if len(a.calls) == 0 {
				break
			}
			entries = j.followed(entries, a)
		}
	}
}

func armKey(j job) string { return j.arm + " " + j.target.model }

// execute makes every job, then judges: all calls are made before any answer is judged.
func (r *run) execute(jobs []job, total map[string]int) []Arm {
	for _, j := range jobs {
		if r.arms[armKey(j)] == nil {
			r.arms[armKey(j)] = &Arm{Name: j.arm, Model: j.target.model, Cases: total[j.arm]}
			r.armsOrder = append(r.armsOrder, armKey(j))
		}
	}
	type done struct {
		answers  []Reply
		complete bool
	}
	r.judgeChanged(jobs) // before any call adds an answer
	results := make([]done, len(jobs))
	var wg sync.WaitGroup
	// Each provider has its own workers, so that the pause of one does not hold the other.
	for _, p := range providers {
		next := make(chan int, len(jobs))
		for i := range jobs {
			if jobs[i].target.provider == p.name {
				next <- i
			}
		}
		close(next)
		for range max(1, r.parallel[p.name]) {
			wg.Go(func() {
				for i := range next {
					j := jobs[i]
					answers, err := r.answersOf(j, fmt.Sprintf("%s.%s.%d", j.target.model, j.arm, i))
					results[i] = done{answers, err == nil}
					if err != nil && !errors.Is(err, errStopped) {
						r.mu.Lock()
						r.failures = append(r.failures, r.redact(fmt.Sprintf("%s, %s, %s: %v", j.arm, j.target.model, j.c.ID, err)))
						r.mu.Unlock()
					}
				}
			})
		}
	}
	wg.Wait()
	for i, d := range results {
		a := r.arms[armKey(jobs[i])]
		if d.complete {
			a.Done++
		}
		for _, answer := range d.answers {
			a.Answers = append(a.Answers, Judged{Case: jobs[i].c.ID, Verdict: Judge(answer)})
		}
	}
	var out []Arm
	for _, k := range r.armsOrder {
		out = append(out, *r.arms[k])
	}
	return out
}

// close gives the directory back.
func (r *run) close() {
	_ = r.locked.Close()
	for _, f := range r.also {
		_ = f.Close()
	}
}

// commitNow names the code of this run; "+changes" says that the tree is not what was committed.
func commitNow() string {
	out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	commit := strings.TrimSpace(string(out))
	if changed, err := exec.Command("git", "status", "--porcelain", "--untracked-files=no").Output(); err != nil || len(changed) > 0 {
		commit += "+changes"
	}
	return commit
}

// lockDir keeps a second run out of the directory: two runs would each count only their own calls under way.
func lockDir(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("another run is using %s", dir)
	}
	return f, nil
}

// newRun takes the directory and only then reads what an earlier run left in it.
func newRun(s settings) (_ *run, err error) {
	locked, err := lockDir(s.dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = locked.Close()
		}
	}()
	// Two runs at once would not see each other's calls under way: the directories of the others are taken too.
	var also []*os.File
	defer func() {
		if err != nil {
			for _, f := range also {
				_ = f.Close()
			}
		}
	}()
	for _, other := range s.others {
		if _, err := os.Stat(filepath.Dir(other)); err != nil {
			continue
		}
		f, err := lockDir(filepath.Dir(other))
		if err != nil {
			return nil, err
		}
		also = append(also, f)
	}
	answers, err := openStore(filepath.Join(s.dir, "answers.jsonl"))
	if err != nil {
		return nil, err
	}
	r := &run{settings: s, locked: locked, also: also, commit: commitNow(), answers: answers,
		ledgers: map[string]*Ledger{}, pacers: map[string]*Pacer{}, client: &http.Client{Timeout: 5 * time.Minute},
		waits:   []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second},
		stopped: map[string]string{}, outcomes: map[string]int{}, earlier: map[string]int{}, content: map[string]int{}, arms: map[string]*Arm{}}
	// A run follows those of the corpora before its own: without a ledger, what it spent would not be counted.
	for _, earlier := range s.others[:slices.Index(corpora, s.corpus)] {
		if _, err := os.Stat(earlier); err != nil && !s.fake && !s.replay {
			return nil, fmt.Errorf("nothing is called: the ledger of an earlier run is not at %s, and the caps hold over all", earlier)
		}
	}
	for _, p := range providers {
		if r.ledgers[p.name], err = OpenLedger(filepath.Join(s.dir, "spend.jsonl"), p.name, s.caps[p.name], s.prices[p.name]); err != nil {
			return nil, err
		}
		for _, other := range s.others {
			if err := r.ledgers[p.name].CountToo(other); err != nil {
				return nil, err
			}
		}
		var clock Clock = wallClock{}
		if s.fake {
			clock = &VirtualClock{now: time.Now()}
		}
		r.pacers[p.name] = NewPacer(s.limits[p.name], clock, rand.Float64)
		// The provider may still count the last minute of the run before this one.
		if r.ledgers[p.name].Used() {
			r.pacers[p.name].Hold(minute)
		}
	}
	return r, nil
}

// What an answer of a case is taken to be, to say how long a run takes. Nobody measured them.
const (
	assumedOutput  = 500
	assumedSeconds = 5
)

func plural(n int) string {
	if n == 1 {
		return "call"
	}
	return "calls"
}

// paceLines says the pace of each provider and how long the calls that are left take at it.
func (r *run) paceLines(jobs []job) ([]string, error) {
	var lines []string
	for _, p := range providers {
		calls, bytes := 0, 0
		for _, j := range jobs {
			if j.target.provider != p.name {
				continue
			}
			body, err := j.body(j.history())
			if err != nil {
				return nil, err
			}
			if _, have := r.answers.get(j.key(body)); have {
				continue
			}
			calls += j.c.MostCalls()
			bytes += j.c.MostCalls() * (len(body) + addedBytes)
		}
		l, at := r.limits[p.name], max(1, r.parallel[p.name])
		minutes := func(used, limit int) float64 {
			if limit <= 0 {
				return 0
			}
			return float64(used) / float64(limit)
		}
		input := bytes / 2
		// The tokens of output of Anthropic count as they are made, and each call needs room for its whole limit.
		byPace := func(output int) float64 {
			return max(minutes(calls, l.Requests), minutes(input, l.Input), minutes(calls*output, l.Output),
				minutes(input+calls*outputLimit, l.Total), float64(calls*assumedSeconds)/60/float64(at))
		}
		limits := fmt.Sprintf("%d requests, %d tokens of input and %d of output a minute", l.Requests, l.Input, l.Output)
		if l.Total > 0 {
			limits = fmt.Sprintf("%d requests and %d tokens a minute", l.Requests, l.Total)
		}
		lines = append(lines, fmt.Sprintf("pace %s: at most %d %s at a time, %s; %d calls left at most: about %.0f min "+
			"(taking answers of %d tokens in %d s, not measured), %.0f min if every answer is as long as allowed",
			p.name, at, plural(at), limits, calls, byPace(assumedOutput), assumedOutput, assumedSeconds, byPace(outputLimit)))
	}
	return lines, nil
}

// worstCase writes what the run can cost and refuses it if that is over what is left of a cap.
func (r *run) worstCase(tb testing.TB, jobs []job) error {
	var refused []error
	for _, p := range providers {
		calls, err := plan(jobs, r.answers, p.name)
		if err != nil {
			return err
		}
		l := r.ledgers[p.name]
		worst, err := l.Worst(calls)
		if err != nil {
			return err
		}
		tb.Logf("worst case %s: %d calls, $%.4f at $%v in and $%v out for a million tokens, output of %d tokens at most; "+
			"cap $%.2f, spent before $%.4f", p.name, len(calls), worst, r.prices[p.name].In, r.prices[p.name].Out,
			outputLimit, r.caps[p.name], l.Spent())
		if err := l.Fits(calls); err != nil {
			if in, out := l.sizes(calls); errors.Is(err, ErrOverCap) {
				highest := (p.cap - l.Spent() - float64(in)*r.prices[p.name].In/1e6) / float64(out) * 1e6
				err = fmt.Errorf("%w. At $%v in, these calls start under a cap of $%.2f with output at up to $%.2f a million; "+
					"beyond that make a smaller run (LIVE_CASES), which decides nothing, or ask the maintainer",
					err, r.prices[p.name].In, p.cap, math.Floor(max(0, highest)*100)/100)
			}
			refused = append(refused, err)
		}
	}
	return errors.Join(refused...)
}

var idLine = regexp.MustCompile(`(?m)^id: ([0-9a-f-]{36})$`)

// start starts the product and makes the tenant, the credentials, the models, the policy and the protected
// account. In fake mode up is the provider, and the models ask it for its model of tokens.
func (r *run) start(t *testing.T, up *fakeprovider.Server) {
	t.Helper()
	db := dbtest.NewMigrated(t)
	db.CompleteUpgrade(t)
	in := instance.NewInstallation(instance.Build(t), db.Env(t))
	for _, k := range r.keys {
		in.Canaries.Add(k) // no output of the product may hold a key of a provider
	}
	platform := in.Init(t)
	process := in.Serve(t)
	process.Ready(t)
	cli := func(keyFile string, args ...string) string {
		t.Helper()
		code, out, errs := process.CLI(t, keyFile, args...)
		if code != 0 {
			t.Fatalf("pandokos %s: exit %d\n%s", strings.Join(args[:2], " "), code, r.redact(out+errs))
		}
		return out
	}
	dir := t.TempDir()
	read := func(file string) string {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	orgKey, adminKey, accountKey := filepath.Join(dir, "org.key"), filepath.Join(dir, "admin.key"), filepath.Join(dir, "account.key")
	cli(platform, "organization", "create", "--max-tenants", "1", "--administrator-key-out", orgKey, "live")
	m := idLine.FindStringSubmatch(cli(orgKey, "tenant", "create", "--organization", "live", "--admin-key-out", adminKey, "live"))
	if m == nil {
		t.Fatal("no tenant ID")
	}
	r.tenant = m[1]
	seen := map[string]bool{}
	for _, tg := range targets {
		create := []string{"model", "create", "--availability", "all"}
		if up != nil {
			create = append(create, "--upstream-id", fakeprovider.ModelTokens)
			if !seen[tg.provider] {
				seen[tg.provider] = true
				cli(platform, "endpoint", "update", "--base-url", up.URL(), "--private", tg.provider, "default")
			}
		}
		cli(platform, append(create, tg.provider+"/"+tg.model)...)
	}
	r.admin, r.inference = process.Scheme+"://"+process.Admin, process.Scheme+"://"+process.Inference
	r.adminKey = read(adminKey)
	// Through the API, so that no key of a provider is written to a file.
	for _, p := range providers {
		if err := r.post("/v1/tenants/"+r.tenant+"/credentials",
			map[string]any{"provider": p.name, "label": "live-" + p.name, "secret": r.keys[p.name]}); err != nil {
			t.Fatal(err)
		}
	}
	// No kind, so that no recognizer is needed: the people of each case are declared, and what a scope knows is replaced,
	// a declared name that is also an ordinary word too. Tokens are in the language of the corpus.
	settings := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settings, []byte(`{"language":"it","country":"IT"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cli(adminKey, "pseudonymization", "settings", "update", "--tenant", r.tenant, "--file", settings)
	policy := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(policy, []byte("name: live\nkinds: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cli(adminKey, "pseudonymization", "policy", "apply", "--tenant", r.tenant, "--file", policy)
	cli(adminKey, "service-account", "create", "--tenant", r.tenant, "--role", "inference", "live")
	var accounts struct {
		Items []struct {
			ID    string   `json:"id"`
			Roles []string `json:"roles"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(cli(adminKey, "service-account", "list", "--tenant", r.tenant, "-o", "json")), &accounts); err != nil {
		t.Fatal(err)
	}
	account := ""
	for _, a := range accounts.Items {
		if slices.Contains(a.Roles, "inference") {
			account = a.ID
		}
	}
	cli(adminKey, "pseudonymization", "account", "bind", "--tenant", r.tenant, "--policy", "live", account)
	cli(adminKey, "key", "create", "--tenant", r.tenant, "--service-account", account, "--key-out", accountKey)
	r.key = read(accountKey)
}

// reportName keeps the report of a judgement without calls apart from that of the run.
func (s settings) reportName() string {
	name := "report"
	if s.replay {
		name += "-replay"
	}
	return name + ".md"
}

// report writes the report of the run beside its answers.
func (r *run) report(arms []Arm) (string, error) {
	var b strings.Builder
	if r.fake {
		b.WriteString("FAKE PROVIDER: these figures say nothing about a real model.\n\n")
	}
	fmt.Fprintf(&b, "Run of %s at commit %s. Output of %d tokens at most, reasoning effort medium (none for tools on "+
		"chat.completions, which the model refuses with reasoning).\n", time.Now().UTC().Format(time.RFC3339),
		r.commit, outputLimit)
	if r.corpus != "" {
		fmt.Fprintf(&b, "Corpus %s.\n", r.corpus)
	}
	if r.replay {
		fmt.Fprintf(&b, "Judged again from stored answers: no call was made. The judge and this report are of commit %s; "+
			"the commits that received the answers are below. A stored answer is what the caller got from the product of "+
			"that commit: a replay does not show what this build would restore.\n", r.commit)
	}
	if r.cases > 0 {
		fmt.Fprintf(&b, "A small run of the first %d cases of each arm: it decides nothing.\n", r.cases)
	}
	for _, p := range providers {
		if r.replay {
			break
		}
		fmt.Fprintf(&b, "%s: spent $%.4f of $%.2f, at $%v in and $%v out for a million tokens.\n",
			p.name, r.ledgers[p.name].Spent(), r.caps[p.name], r.prices[p.name].In, r.prices[p.name].Out)
		limited, overloaded := r.pacers[p.name].Seen()
		l := r.pacers[p.name].Limits()
		fmt.Fprintf(&b, "%s: answers of a limit (429): %d, wanted 0; of an overload (529): %d. Pace at the end, a minute: "+
			"%d requests, %d in, %d out, %d together (0 is no limit).\n", p.name, limited, overloaded, l.Requests, l.Input, l.Output, l.Total)
		if why := r.stopped[p.name]; why != "" {
			fmt.Fprintf(&b, "%s STOPPED: %s\n", p.name, why)
		}
	}
	from := []string{}
	other := false
	for _, commit := range slices.Sorted(maps.Keys(r.earlier)) {
		from = append(from, fmt.Sprintf("%d at commit %s", r.earlier[commit], cmp.Or(commit, "unknown")))
		other = other || commit != r.commit
	}
	fmt.Fprintf(&b, "%d answers from an earlier run of this directory%s. Answers cut at the limit: %d.\n",
		r.outcomes["replayed"], strings.TrimSuffix(": "+strings.Join(from, ", "), ": "), r.outcomes["cut"])
	if n := len(r.answers.dropped); n > 0 {
		fmt.Fprintf(&b, "%d stored answers that an earlier program had changed were left out; a run that calls asks them again.\n", n)
	}
	if n := len(r.answers.changed); n > 0 {
		fmt.Fprintf(&b, "Stored answers that an earlier program had changed, judged as they were stored: %d of %d could be "+
			"judged, and %d of those are altered. The table does not count them.\n", r.changedJudged, n, r.changedAltered)
	}
	if other {
		fmt.Fprintf(&b, "WARNING: some answers are of code that is NOT THIS CODE (%s). To ask them again, at a cost, "+
			"remove answers.jsonl; keep spend.jsonl.\n", r.commit)
	}
	b.WriteString("\n")
	if err := WriteReport(&b, arms); err != nil {
		return "", err
	}
	if len(r.failures) > 0 {
		b.WriteString("\n## Cases without every answer\n\n- " + strings.Join(r.failures, "\n- ") + "\n")
	}
	text := r.redact(b.String())
	return text, os.WriteFile(filepath.Join(r.dir, r.reportName()), []byte(text), 0o600)
}

// prepare says the pace and the worst case, refuses a run that a cap does not hold, and starts the product.
func (r *run) prepare(t *testing.T, jobs []job, up *fakeprovider.Server) {
	t.Helper()
	lines, err := r.paceLines(jobs)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines {
		t.Log(line)
	}
	t.Log("a run that its worst case fits can still stop half way at a cap: a call that is made again is reserved again")
	if err := r.worstCase(t, jobs); err != nil {
		t.Fatalf("nothing is called: %v", err)
	}
	r.start(t, up)
}

// measure is the whole run. It refuses before anything starts if the worst case is over a cap.
func measure(t *testing.T, s settings, up *fakeprovider.Server) []Arm {
	t.Helper()
	r, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	jobs, total, err := s.jobs()
	if err != nil {
		t.Fatal(err)
	}
	if !s.replay {
		r.prepare(t, jobs, up)
	}
	arms := r.execute(jobs, total)
	text, err := r.report(arms)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + text)
	found, err := keysIn(s.dir, s.keys)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range found {
		t.Errorf("%s holds a key of a provider", path)
	}
	for _, p := range providers {
		if why := r.stopped[p.name]; why != "" {
			t.Errorf("%s stopped: %s. The same command goes on from here.", p.name, why)
		}
	}
	if len(r.failures) > 0 && !s.replay {
		t.Errorf("%d cases have not every answer. The same command asks for what is missing.", len(r.failures))
	}
	t.Logf("the report is %s", filepath.Join(s.dir, s.reportName()))
	return arms
}

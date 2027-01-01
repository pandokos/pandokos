package recognizer_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/internal/modules/pseudonymization/recognizer"
)

// The answers here are written from docs/reference/recognizer-contract-v2.md, not from the types of the client.

const (
	pathInfo2    = "/v2/info"
	pathAnalyze2 = "/v2/analyze"
)

// catalogueOf is a good answer of /v2/info with the contract and the digest.
func catalogueOf(contract, digest string) string {
	return `{"contract":"` + contract + `","engine":{"name":"pandokos-recognizer","version":"9.9.9"},` +
		`"digest":"` + digest + `","model":{"name":"` + modelName + `","digest":"` + digestB + `"},` +
		`"languages":{"it":{"roles":true,"similar":true},"nl":{"roles":false,"similar":false}},` +
		`"countries":["DE","IT"],"kinds":{` +
		`"person":{"level":"measured","measured":["de-DE","it-IT"]},` +
		`"vat":{"level":"measured","measured":["it-IT"],"countries":["DE","IT"]},` +
		`"organization":{"level":"declared"}},` +
		`"limits":{"max_body_bytes":1048576,"max_texts":256,"max_text_chars":20000,"max_total_chars":20000,` +
		`"max_candidates":4096},"later":{"a":1}}`
}

// replyOf is a good answer of /v2/analyze with the digest and the results, each a JSON object.
func replyOf(digest string, results ...string) string {
	return `{"digest":"` + digest + `","model":{"name":"` + modelName + `","digest":"` + digestB + `"},"results":[` +
		strings.Join(results, ",") + `]}`
}

// found is a result with the findings, each a JSON object, and no verdicts.
func found(findings ...string) string { return `{"findings":[` + strings.Join(findings, ",") + `]}` }

// finding is a finding at code points; more is further members, each after a comma.
func finding(start, end int, kind, more string) string {
	return fmt.Sprintf(`{"start":%d,"end":%d,"kind":%q%s}`, start, end, kind, more)
}

// recognizer2 is a fake of version 2 whose two answers a test can change.
type recognizer2 struct {
	*fake
	mu                     sync.Mutex
	infoStatus, status     int
	info, answer           string
	infoCount, answerCount int
}

func newRecognizer2(t *testing.T) *recognizer2 {
	t.Helper()
	r := &recognizer2{infoStatus: 200, status: 200, info: catalogueOf("2.0", digestA), answer: replyOf(digestA, found())}
	r.fake = newFake(t, func(w http.ResponseWriter, req *http.Request, _ []byte) {
		r.mu.Lock()
		defer r.mu.Unlock()
		switch req.URL.Path {
		case pathInfo2:
			r.infoCount++
			reply(w, r.infoStatus, r.info)
		case pathAnalyze2:
			r.answerCount++
			reply(w, r.status, r.answer)
		default:
			reply(w, http.StatusNotFound, errorBody("not_found"))
		}
	})
	return r
}

// set changes what the fake answers.
func (r *recognizer2) set(edit func(r *recognizer2)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	edit(r)
}

func (r *recognizer2) counts() (info, answer int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.infoCount, r.answerCount
}

// question is a question of the kinds about the texts.
func question(kinds []string, texts ...string) recognizer.Question {
	return recognizer.Question{Texts: texts, Kinds: slices.Clone(kinds)}
}

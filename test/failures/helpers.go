//go:build failures

package failures

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/testutil"
)

// cliOn runs a command of the line against the process and fails the test on a non-zero exit.
func cliOn(tb testing.TB, p *instance.Process, keyFile string, args ...string) string {
	tb.Helper()
	code, out, errs := p.CLI(tb, keyFile, args...)
	if code != 0 {
		tb.Fatalf("%s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, out, errs)
	}
	return out
}

func newClient() *http.Client { return &http.Client{Timeout: clientTimeout} }

// expect requires the status and the code of the answer, the Retry-After when one is given, and that the call
// ended within the bound.
func expect(tb testing.TB, what string, a answer, status int, code, retryAfter string, bound time.Duration) {
	tb.Helper()
	if a.err != nil {
		tb.Errorf("%s: no answer: %v after %v", what, a.err, a.took)
		return
	}
	if a.status != status || a.code != code || retryAfter != "" && a.retryAfter != retryAfter {
		tb.Errorf("%s: status %d %q, Retry-After %q, want %d %q %q", what, a.status, a.code, a.retryAfter, status, code, retryAfter)
	}
	if a.took > bound {
		tb.Errorf("%s: took %v, over %v", what, a.took, bound)
	}
}

// ledger is what the usage record of a call holds.
type ledger struct {
	outcome, code, outputSource string
	upstream                    int
	estimatedInput              int64
	estimatedOutput             int64
	audited                     *bool
}

// ledgerOf waits for the usage record of the request and requires it to be the only one.
func (w *world) ledgerOf(tb testing.TB, requestID string) (l ledger) {
	tb.Helper()
	testutil.Eventually(tb, 30*time.Second, "the usage record of the call", func() bool {
		rows, _ := w.records([]string{requestID})
		return rows > 0
	})
	if rows, _ := w.records([]string{requestID}); rows != 1 {
		tb.Errorf("%d usage records for one call", rows)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := w.db.Super(w.tb).QueryRow(ctx, `SELECT outcome, error_code, output_source, COALESCE(upstream_status, 0),
		COALESCE(estimated_input_tokens, 0), COALESCE(estimated_output_tokens, 0), restoration_audited FROM pandokos.usage_record WHERE request_id = $1`, requestID).
		Scan(&l.outcome, &l.code, &l.outputSource, &l.upstream, &l.estimatedInput, &l.estimatedOutput, &l.audited)
	if err != nil {
		tb.Fatal(err)
	}
	return l
}

// forwardedAsServed requires that the provider received exactly the calls that were served, since it had before
// requests, and that each of them has one usage record.
func (w *world) forwardedAsServed(tb testing.TB, before int, served []string) {
	tb.Helper()
	if got := len(w.provider.Requests()) - before; got != len(served) {
		tb.Errorf("the provider received %d calls, %d were served", got, len(served))
	}
	testutil.Eventually(tb, 30*time.Second, "one usage record for each call served", func() bool {
		rows, _ := w.records(served)
		return rows >= len(served)
	})
	if rows, twice := w.records(served); rows != len(served) || twice != 0 {
		tb.Errorf("%d usage records for %d calls served, %d of them twice", rows, len(served), twice)
	}
}

// logged reports whether a line of the log of the process holds every one of the parts.
func logged(p *instance.Process, parts ...string) bool {
next:
	for line := range strings.SplitSeq(p.Stdout.String()+p.Stderr.String(), "\n") {
		for _, part := range parts {
			if !strings.Contains(line, part) {
				continue next
			}
		}
		return true
	}
	return false
}

// hostOf is the host and port of an address.
func hostOf(tb testing.TB, address string) string {
	tb.Helper()
	u, err := url.Parse(address)
	if err != nil {
		tb.Fatal(err)
	}
	return u.Host
}

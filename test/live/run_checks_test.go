package live

// What a run says about answers it did not ask for itself, the lock of its directory, and the highest price at
// which the full run starts.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

func TestTheReportNamesTheCommitsOfEarlierAnswers(t *testing.T) {
	r, err := newRun(fakeSettings(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	j := job{target: targets[1], arm: "prose", protocol: chatProtocol, c: Case{ID: "x", Messages: []Message{{Role: "user", Text: "ciao"}}}}
	body, err := j.body(j.history())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.answers.put(kept{Key: j.key(body), Status: 200, Body: answered, Commit: "0000abc"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ask(j, "s", "", j.history()); err != nil {
		t.Fatal(err)
	}
	text, err := r.report(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1 answers from an earlier run", "1 at commit 0000abc", "NOT THIS CODE"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if r.commit == "" {
		t.Error("the run knows no commit")
	}
}

// The ledger is read under the lock, so that a second run cannot read it before the first one has written.
func TestOneRunADirectory(t *testing.T) {
	s := fakeSettings(t, nil)
	first, err := newRun(s)
	if err != nil {
		t.Fatal(err)
	}
	defer first.close()
	// A ledger that cannot be read: the second run must be refused for the lock before it comes to it.
	if err := os.WriteFile(filepath.Join(s.dir, "spend.jsonl"), []byte("not a line"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := newRun(s); err == nil || !strings.Contains(err.Error(), "another run") {
		t.Errorf("a second run: %v", err)
	}
}

// The full run starts under the caps up to a price of output; the refusal prints it and the guide gives it.
func TestTheHighestPriceOfTheFullRun(t *testing.T) {
	jobs, _, err := jobsOf(0)
	if err != nil {
		t.Fatal(err)
	}
	guide, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "docs", "operations", "pseudonymization.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range providers {
		s := settings{dir: t.TempDir(), prices: map[string]Price{Anthropic: {0.10, 0.50}, OpenAI: {0.10, 0.50}},
			caps: map[string]float64{Anthropic: CapAnthropic, OpenAI: CapOpenAI}}
		s.prices[p.name] = Price{0.10, 2}
		r, err := newRun(s)
		if err != nil {
			t.Fatal(err)
		}
		highest := map[string]string{Anthropic: "0.93", OpenAI: "0.53"}[p.name]
		if err = r.worstCase(t, jobs); err == nil || !strings.Contains(err.Error(), "at up to $"+highest) {
			t.Errorf("%s: %v", p.name, err)
		}
		if !strings.Contains(string(guide), highest) {
			t.Errorf("the guide does not give %s for %s", highest, p.name)
		}
		r.close()
	}
}

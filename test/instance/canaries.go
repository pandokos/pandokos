package instance

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// Canaries is a set of secrets that no output may hold: credentials, keys, passwords, signing
// secrets, key-service tokens. A failure names the source and the index of the secret, never the
// secret. A nil *Canaries scans nothing. A Search added to it looks for what else no output may hold.
type Canaries struct {
	mu       sync.Mutex
	secrets  [][]byte // every registered secret in its forms
	owner    []int    // the index of the registered secret of each form
	n        int
	scanned  int
	searches []Search
}

// Search looks for what no output may hold beside the secrets, and describes each find without quoting it
// (personal.Canary is one: the planted personal values, whatever the output encodes them in).
type Search interface{ Find(output []byte) []string }

// AddSearch makes every later Scan run s too.
func (c *Canaries) AddSearch(s Search) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.searches = append(c.searches, s)
}

// Add registers a secret with its derived forms (base64 and hexadecimal) and returns its index.
func (c *Canaries) Add(secret string) int {
	if c == nil || secret == "" {
		return -1
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, f := range testutil.SecretForms(secret) {
		c.secrets = append(c.secrets, []byte(f))
		c.owner = append(c.owner, c.n)
	}
	c.n++
	return c.n - 1
}

// Scan fails the test for each registered secret found in any of the outputs of the named source, and for each find
// of a Search.
func (c *Canaries) Scan(tb testing.TB, source string, outputs ...[]byte) {
	tb.Helper()
	if c == nil {
		return
	}
	c.ScanSecrets(tb, source, outputs...)
	c.mu.Lock()
	searches := slices.Clone(c.searches)
	c.mu.Unlock()
	for _, s := range searches {
		for _, out := range outputs {
			for _, found := range s.Find(out) {
				tb.Errorf("%s found in %s", found, source)
			}
		}
	}
}

// ScanSecrets is Scan for the secrets alone: for the answer of a caller, which may hold what a Search looks for.
func (c *Canaries) ScanSecrets(tb testing.TB, source string, outputs ...[]byte) {
	tb.Helper()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.scanned++
	reported := map[int]bool{}
	for _, out := range outputs {
		for i, s := range c.secrets {
			if len(s) > 0 && bytes.Contains(out, s) && !reported[c.owner[i]] {
				reported[c.owner[i]] = true
				tb.Errorf("canary %d found in %s", c.owner[i], source)
			}
		}
	}
}

// Has reports whether any registered secret is in any of the outputs. It fails nothing: a caller that must not
// write an output (a log file) withholds it instead.
func (c *Canaries) Has(outputs ...[]byte) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, out := range outputs {
		for _, s := range c.secrets {
			if len(s) > 0 && bytes.Contains(out, s) {
				return true
			}
		}
	}
	return false
}

// Scanned is the number of outputs scanned so far: a test that must prove its outputs were
// registered compares it with what it expects.
func (c *Canaries) Scanned() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.scanned
}

func decodeLine(line string) map[string]any {
	if !strings.HasPrefix(line, "{") {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(line), &m) != nil {
		return nil
	}
	return m
}

// VerboseEnv makes a process write what a search of personal values has to read: the lines of level debug and every
// trace. A harness that uses Canaries starts its processes with it.
func VerboseEnv() []string {
	return []string{"PANDOKOS_LOG_LEVEL=debug", "PANDOKOS_TELEMETRY_TRACES_SAMPLE_RATIO=1"}
}

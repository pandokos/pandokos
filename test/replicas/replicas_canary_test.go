package replicas

import (
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/fakeprovider"
)

var reMsg = regexp.MustCompile(`"msg":"([^"]*)"`)

// TestReplicasCanary is T-1194: over the suite, no password, key, credential or inference key in any output
// of a replica (the harness scans every process's output for the canaries of the installation when it
// ends), every log message is in the log reference, and no tenant identifier is in a line.
func TestReplicasCanary(t *testing.T) {
	t.Parallel()
	w := New(t)
	w.Boot()
	tn := w.AddTenant("canary")
	w.SetLimit(tn, "requests_per_minute", 3)
	w.SetLimit(tn, "requests_per_day", 50)
	for i := range 12 { // admitted, refused, from every replica
		w.MustDo(i%Count, tn, fakeprovider.ModelBasic)
	}
	reference := logReference(t)
	for i := range Count {
		out := w.Replica(i).Stdout.String() + w.Replica(i).Stderr.String()
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, tn.ID) {
				t.Errorf("replica %d: a tenant identifier in a log line: %.200s", i, line)
			}
			if strings.Contains(line, tn.Key) || strings.Contains(line, tn.Credential) {
				t.Errorf("replica %d: a key or a credential in a log line", i)
			}
		}
		for _, m := range reMsg.FindAllStringSubmatch(out, -1) {
			if !reference[m[1]] {
				t.Errorf("replica %d logged %q, which is not in the log reference", i, m[1])
			}
		}
	}
}

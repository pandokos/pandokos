package instance_test

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/instance"
	"github.com/pandokos/pandokos/test/personal"
)

// failures keeps what a scan reports instead of failing the test.
type failures struct {
	testing.TB
	got []string
}

func (f *failures) Helper() {}
func (f *failures) Errorf(format string, args ...any) {
	f.got = append(f.got, fmt.Sprintf(format, args...))
}

// T-2086: the canaries of a harness take the search of personal values beside the forms of a secret.
func TestCanariesTakeASearch(t *testing.T) {
	t.Parallel()
	v := personal.For("t", "harness").Value(personal.Address)
	planted := personal.NewCanary()
	planted.Plant(v)
	c := &instance.Canaries{}
	c.Add("a-secret-of-the-test")
	c.AddSearch(planted)
	out := []byte("line " + base64.StdEncoding.EncodeToString([]byte("x"+v.Text)))

	f := &failures{TB: t}
	c.Scan(f, "the source", out)
	if len(f.got) != 1 || !strings.Contains(f.got[0], "the source") || strings.Contains(f.got[0], v.Text) {
		t.Errorf("the scan reports %q", f.got)
	}
	f = &failures{TB: t}
	c.ScanSecrets(f, "the source", out)
	if len(f.got) != 0 {
		t.Errorf("a scan for secrets reports a personal value: %q", f.got)
	}
	c.ScanSecrets(f, "the source", []byte("a-secret-of-the-test"))
	if len(f.got) != 1 {
		t.Errorf("a scan for secrets reports %q", f.got)
	}
}

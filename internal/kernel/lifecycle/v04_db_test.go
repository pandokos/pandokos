package lifecycle_test

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/testutil"
)

var update = flag.Bool("update", false, "rewrite test/fixtures/v0.4/erasure-statements.txt from the code of v0.4 (needs the test database)")

var (
	reBlanks = regexp.MustCompile(`\s+`)
	reUUID   = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
)

// normalized is a statement with its white space collapsed and its identifiers replaced: the
// statements of the deleter bind every value, so a literal that is a UUID is the only thing to hide.
func normalized(sql string) string {
	return reUUID.ReplaceAllString(strings.TrimSpace(reBlanks.ReplaceAllString(sql, " ")), "<uuid>")
}

// TestDeleterWithNoEraser is the block "with no eraser" of T-1393, as sprint 14.3 part A writes it:
// the statements that a whole deletion sends through the recording proxy, from the request that is due
// to the end, in order, equal test/fixtures/v0.4/erasure-statements.txt. The fixture is written from
// the code of v0.4 with -update and never again: a deleter that calls modules sends the same
// statements when no module has an eraser.
func TestDeleterWithNoEraser(t *testing.T) {
	t.Parallel()
	const path = "../../../test/fixtures/v0.4/erasure-statements.txt"
	d := dbtest.NewMigrated(t)
	proxy := newRecordingProxy(t, fmt.Sprintf("%s:%d", d.Host, d.Port))
	db := workerVia(t, d, proxy.addr)
	clk := newClock()
	job := deleter(db, &testutil.LogBuffer{}, clk)

	id := d.PopulatedTenant(t)
	seedLedger(t, d, id, 60)
	d.RequestDeletion(t, id, time.Now().Add(-time.Minute))

	proxy.reset()
	_ = job.Pass(ctx(t)) // as far as the settling time
	d.AgeDeletion(t, id)
	clk.Advance(30 * time.Second)
	_ = job.Pass(ctx(t)) // to the end
	if got := stepOf(t, d, id); got != "completed/done" {
		t.Fatalf("the deletion is %s, want completed/done", got)
	}

	var b strings.Builder
	for _, sql := range proxy.statements() {
		b.WriteString(normalized(sql) + "\n")
	}
	got := b.String()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the fixture is missing (run with -update on the code of v0.4): %v", err)
	}
	if got != string(want) {
		t.Errorf("the statements of a deletion differ from the fixture of v0.4:\n%s\nwant:\n%s", got, want)
	}
}

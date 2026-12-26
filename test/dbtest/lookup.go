package dbtest

import (
	"sync"
	"testing"
)

// Lock takes the table of the schema pandokos in the mode that no read passes, from a session of its own, until
// the returned function is called or the test ends.
func (d *Database) Lock(tb testing.TB, table string) (release func()) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	conn := d.Super(tb)
	if _, err := conn.Exec(ctx, "BEGIN; LOCK TABLE "+ident("pandokos", table)+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		tb.Fatalf("lock %s: %v", table, err)
	}
	release = sync.OnceFunc(func() {
		ctx, cancel := ctx30()
		defer cancel()
		if _, err := conn.Exec(ctx, "ROLLBACK"); err != nil {
			tb.Errorf("release %s: %v", table, err)
		}
	})
	tb.Cleanup(release)
	return release
}

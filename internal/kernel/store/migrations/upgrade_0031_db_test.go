package migrations_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/isolation"
)

// TestUpgrade0031 is T-1767: after migration 0031 a destination names the module's new type and the three old ones;
// a malformed name, a null and seventeen names are refused; a destination that existed stays; the file declares
// compatible-from 27 and L-24 has no finding.
func TestUpgrade0031(t *testing.T) {
	found := false
	var earlier []string
	for _, m := range embeddedMigrations(t) {
		if m.Version == 31 {
			found = true
			if m.Name != "event_types" || m.CompatibleFrom != 27 {
				t.Errorf("0031 is %s and declares compatible-from %d, want event_types and 27", m.Name, m.CompatibleFrom)
			}
			for _, f := range isolation.LintRollingMigration(31, m.CompatibleFrom, m.SQL, earlier) {
				t.Errorf("%s %s: %s", f.Rule, f.Object, f.Detail)
			}
		}
		earlier = append(earlier, m.SQL)
	}
	if !found {
		t.Fatal("migration 0031 is not embedded")
	}

	d := dbtest.NewMigrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	tid := d.SeedTenantBare(t, "up31-tenant")
	destination, _ := d.SeedEventDestinationNamed(t, tid, "one", "https://hooks.example.test", "io.pandokos.usage.recorded.v1")
	set := func(types []any) error {
		_, err := d.Super(t).Exec(ctx, `UPDATE pandokos.event_destination SET event_types = $2::text[] WHERE id = $1::uuid`, destination, types)
		return err
	}
	if err := set([]any{"io.pandokos.connection.renewal_failed.v1", "io.pandokos.usage.recorded.v1", "io.pandokos.limit.threshold_reached.v1",
		"io.pandokos.limit.exhausted.v1"}); err != nil {
		t.Errorf("the four types of the modules: %v", err)
	}
	numbered := func(n int) (out []any) {
		for i := range n {
			out = append(out, "io.pandokos.probe.happened.v"+strconv.Itoa(i+1))
		}
		return out
	}
	for what, c := range map[string][]any{"none": {}, "sixteen": numbered(16)} {
		if err := set(c); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	for what, c := range map[string][]any{
		"another prefix": {"com.example.usage.recorded.v1"}, "no version": {"io.pandokos.usage.recorded"}, "version 0": {"io.pandokos.usage.recorded.v0"},
		"one segment": {"io.pandokos.usage.v1"}, "upper case": {"io.pandokos.Usage.recorded.v1"}, "two names in one": {"io.pandokos.a.b.v1 io.pandokos.c.d.v1 x"},
		"an empty name": {""}, "a null": {"io.pandokos.usage.recorded.v1", nil}, "seventeen": numbered(17),
	} {
		var pg *pgconn.PgError
		if err := set(c); !errors.As(err, &pg) || pg.ConstraintName != "event_destination_event_types_valid" {
			t.Errorf("%s: %v, want the constraint event_destination_event_types_valid", what, err)
		}
	}
}

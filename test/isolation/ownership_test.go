package isolation

import (
	"sort"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/dbtest"
	"github.com/pandokos/pandokos/test/ownership"
)

// TestOwnershipMapMatchesCatalog is T-1372: on a migrated database every table of the schema pandokos
// is in the ownership map or is a partition of one that is, every partition named in the map has the
// owner of its parent, every table of the map exists, and the monthly partitions made at run time are
// accepted as usage_record's without being in the map.
func TestOwnershipMapMatchesCatalog(t *testing.T) {
	t.Parallel()
	root, err := ownership.Root()
	if err != nil {
		t.Fatal(err)
	}
	m, err := ownership.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	owners := m.TableOwners()

	d := dbtest.NewMigrated(t)
	c := d.Super(t)
	rows, err := c.Query(ctx(t), `SELECT * FROM pandokos.ensure_usage_partitions(1)`)
	if err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	rows, err = c.Query(ctx(t), `
		SELECT c.relname, c.relispartition, coalesce(p.relname, '')
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_inherits i ON i.inhrelid = c.oid
		LEFT JOIN pg_class p ON p.oid = i.inhparent
		WHERE n.nspname = 'pandokos' AND c.relkind IN ('r', 'p')
		ORDER BY c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	exists := map[string]bool{}
	monthly := 0
	for rows.Next() {
		var name, parent string
		var partition bool
		if err := rows.Scan(&name, &partition, &parent); err != nil {
			t.Fatal(err)
		}
		exists[name] = true
		owner, listed := owners[name]
		switch {
		case !partition && !listed:
			t.Errorf("table pandokos.%s has no owner: add it to docs/architecture/ownership.yaml", name)
		case partition:
			parentOwner, ok := owners[parent]
			if !ok {
				t.Errorf("partition pandokos.%s: its parent %s has no owner", name, parent)
			}
			if listed && owner != parentOwner {
				t.Errorf("partition pandokos.%s is owned by %s in the map, its parent %s by %s", name, owner, parent, parentOwner)
			}
			if parent == "usage_record" && strings.HasPrefix(name, "usage_record_y") {
				monthly++
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if monthly == 0 {
		t.Error("ensure_usage_partitions(1) made no monthly partition of usage_record: the test no longer covers them")
	}
	var missing []string
	for name := range owners {
		if !exists[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	for _, name := range missing {
		t.Errorf("docs/architecture/ownership.yaml lists the table %s, which the migrated schema does not have: remove it", name)
	}
}

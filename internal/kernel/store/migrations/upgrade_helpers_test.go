package migrations_test

import (
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/store/migrate"
	"github.com/pandokos/pandokos/internal/kernel/store/migrations"
	cbmigrations "github.com/pandokos/pandokos/internal/modules/credentialbroker/migrations"
	gwmigrations "github.com/pandokos/pandokos/internal/modules/llmgateway/migrations"
	psmigrations "github.com/pandokos/pandokos/internal/modules/pseudonymization/migrations"
)

func embeddedMigrations(t *testing.T) []migrate.Migration {
	t.Helper()
	// The list of the binary: the kernel's migrations and the modules', as dbtest migrates.
	ms, err := migrations.Merge([]migrations.Owner{{Name: "llm-gateway", FS: gwmigrations.FS()}, {Name: "credential-broker", FS: cbmigrations.FS()},
		{Name: "pseudonymization", FS: psmigrations.FS()}})
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

// migrationSQL returns the SQL of the migration with the version.
func migrationSQL(t *testing.T, version int) string {
	t.Helper()
	for _, m := range embeddedMigrations(t) {
		if m.Version == version {
			return m.SQL
		}
	}
	t.Fatalf("no migration %d", version)
	return ""
}

package topology

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pandokos/pandokos/test/testutil"
)

var reImage = regexp.MustCompile(`(?m)^\s+image: (postgres:\S+)$`)

// loggedPostgres is a PostgreSQL of its own that writes every statement and its parameters, at full length, to its
// log, and counts the statements in pg_stat_statements: the server of the test database does neither. It needs
// Docker and runs the image of the test database (test/db/compose.yaml). It returns the URL of its superuser and
// what reads the log.
func loggedPostgres(t *testing.T) (url string, log func() []byte) {
	t.Helper()
	compose, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), "test", "db", "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	image := reImage.FindSubmatch(compose)
	if image == nil {
		t.Fatal("test/db/compose.yaml names no image of PostgreSQL")
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	name, password := "pandokos-canary-"+hex.EncodeToString(random[:4]), hex.EncodeToString(random[4:])
	docker := func(env []string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("docker %s: %v\n%s", args[0], err, out)
		}
		return string(out)
	}
	// The password travels in the environment, never in an argument.
	docker([]string{"POSTGRES_PASSWORD=" + password}, "run", "-d", "--name", name, "-e", "POSTGRES_PASSWORD",
		"--tmpfs", "/var/lib/postgresql/data", "-p", "127.0.0.1::5432", string(image[1]),
		"postgres", "-c", "max_connections=200", "-c", "fsync=off", "-c", "log_statement=all",
		"-c", "log_parameter_max_length=-1", "-c", "log_parameter_max_length_on_error=-1",
		"-c", "shared_preload_libraries=pg_stat_statements")
	t.Cleanup(func() { docker(nil, "rm", "-f", "-v", name) })
	address := strings.TrimSpace(strings.SplitN(docker(nil, "port", name, "5432/tcp"), "\n", 2)[0])
	url = "postgres://postgres:" + password + "@" + address + "/postgres?sslmode=disable"
	testutil.Eventually(t, time.Minute, "the PostgreSQL of the canary", func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		c, err := pgx.Connect(ctx, url)
		if err != nil {
			return false
		}
		return c.Close(ctx) == nil
	})
	return url, func() []byte { return []byte(docker(nil, "logs", name)) }
}

package topology

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pandokos/pandokos/test/fixture"
	"github.com/pandokos/pandokos/test/testutil"
)

// TestSplitCredentials is T-1250: each process has only its own password file (the others point at paths that
// do not exist); a gateway given the admin user refuses at start (the check of sprint 1.2); no database user is
// a member of two roles.
func TestSplitCredentials(t *testing.T) {
	t.Parallel()
	w := New(t)
	w.Start("admin")
	w.Catalogue()
	w.Start("worker")
	w.Start("gateway")

	t.Run("a process starts with the files of its role only", func(t *testing.T) {
		for _, c := range []struct{ roles, absent string }{
			{"gateway", "PANDOKOS_DATABASE_ADMIN_PASSWORD_FILE"},
			{"admin", "PANDOKOS_DATABASE_WORKER_PASSWORD_FILE"},
			{"worker", "PANDOKOS_DATABASE_GATEWAY_PASSWORD_FILE"},
		} {
			env := w.env(parseRoles(t, c.roles), CommonEnv())
			found := false
			for _, e := range env {
				if v, ok := strings.CutPrefix(e, c.absent+"="); ok {
					found = true
					if _, err := os.Stat(v); err == nil {
						t.Errorf("%s: %s names a file that exists", c.roles, c.absent)
					}
				}
			}
			if !found {
				t.Errorf("%s: the environment does not set %s", c.roles, c.absent)
			}
		}
	})

	t.Run("a gateway given the admin user refuses", func(t *testing.T) {
		// The password file of the gateway holds the admin user's: the check of 1.2 sees a role with more
		// grants than its own and refuses to start.
		admPw := testutil.WriteSecret(t, "swapped-gateway-password", w.DB.Passwords()[2]) // roleNames: owner, gateway, admin, worker
		env := append(w.env(parseRoles(t, "gateway"), CommonEnv()), "PANDOKOS_DATABASE_GATEWAY_USER="+w.DB.User("admin"), "PANDOKOS_DATABASE_GATEWAY_PASSWORD_FILE="+admPw)
		p := w.Inst.Bin.Serve(t, env, "--role", "gateway")
		testutil.Eventually(t, 30*time.Second, "the process to exit", func() bool {
			select {
			case <-p.Exited():
				return true
			default:
				return false
			}
		})
		if p.Code() == 0 {
			t.Errorf("a gateway with the admin user exited 0")
		}
		if len(fixture.CompleteLines(p.Stdout.String(), "listening")) != 0 {
			t.Error("a gateway with the admin user opened a listener")
		}
	})

	t.Run("no user is a member of two roles", func(t *testing.T) {
		db := w.DB.Super(t)
		rows, err := db.Query(context.Background(), `SELECT r.rolname, count(*) FROM pg_auth_members m JOIN pg_roles r ON r.oid = m.member
			JOIN pg_roles g ON g.oid = m.roleid WHERE g.rolname LIKE 'pandokos\_%' GROUP BY 1 HAVING count(*) > 1`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			var n int
			_ = rows.Scan(&name, &n)
			t.Errorf("the database user %s is a member of %d roles of the product", name, n)
		}
	})
}

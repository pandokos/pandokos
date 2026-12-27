package admin_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/authn"
	"github.com/pandokos/pandokos/test/apitest"
)

// TestFailureRowsHaveShares: the failures that name an existing key or account have their rows whatever arrives without a
// name, and those of one key, account, tenant or organization leave room to the others. The clock of the cap stands still.
func TestFailureRowsHaveShares(t *testing.T) {
	t.Parallel()
	now := time.Now()
	freeze := apitest.WithBase(func(o *admin.BaseOptions) { o.Now = func() time.Time { return now } })
	wrong := func(t *testing.T, p *people, username string) {
		t.Helper()
		p.d.Age(t, "signin_throttle", "", time.Minute, "last_failure_at")
		if r := p.api.NewBrowser().SignIn(t, username, "wrong password here"); r.Status != http.StatusUnauthorized {
			t.Fatalf("a wrong password: %d %s", r.Status, r.Body)
		}
	}
	rows := func(t *testing.T, p *people, table, resourceID string) (n int) {
		t.Helper()
		if err := p.api.Super(t).QueryRow(ctx(t), `SELECT count(*) FROM pandokos.`+table+` WHERE action = 'auth.failure' AND resource_id = $1`, resourceID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	send := func(t *testing.T, p *people, n int, bearer string) {
		t.Helper()
		for range n {
			if r := p.api.Do(t, "GET", "/v1/me", bearer, nil, nil); r.Status != http.StatusUnauthorized {
				t.Fatalf("a refused credential: %d", r.Status)
			}
		}
	}

	t.Run("credentials that name nobody", func(t *testing.T) {
		p := newPeople(t, apitest.PeopleConfig{Admin: freeze})
		person := p.d.PlatformUser(t, "named.person", nil)
		unknown, unknownID, _, _ := authn.Generate(authn.KindTenant)
		send(t, p, 40, "pdk_nonsense")
		send(t, p, 40, unknown.Reveal())
		if a, b := rows(t, p, "platform_audit_event", ""), rows(t, p, "platform_audit_event", unknownID); a+b != 60 {
			t.Errorf("%d rows of credentials that name nobody, want 60", a+b)
		}
		wrong(t, p, "nobody.at.all")
		for range 9 {
			wrong(t, p, "named.person")
		}
		if n := rows(t, p, "platform_audit_event", person.ID); n != 9 {
			t.Errorf("%d rows of 9 wrong passwords of a person", n)
		}
		if n := rows(t, p, "platform_audit_event", ""); n > 60 {
			t.Errorf("an unknown username took the room of those that exist: %d", n)
		}
	})

	t.Run("one existing key", func(t *testing.T) {
		p := newPeople(t, apitest.PeopleConfig{Admin: freeze})
		person := p.d.PlatformUser(t, "named.person", nil)
		key, id, _, _ := authn.Generate(authn.KindPlatform)
		_, _, other, _ := authn.Generate(authn.KindPlatform)
		if _, err := p.api.Super(t).Exec(ctx(t), `INSERT INTO pandokos.platform_key (key_id, secret_hash) VALUES ($1, $2)`, id, other[:]); err != nil {
			t.Fatal(err)
		}
		send(t, p, 80, key.Reveal())
		if n := rows(t, p, "platform_audit_event", id); n != 45 {
			t.Errorf("%d rows of one key, want 45", n)
		}
		for range 9 {
			wrong(t, p, "named.person")
		}
		if n := rows(t, p, "platform_audit_event", person.ID); n != 9 {
			t.Errorf("%d rows of 9 wrong passwords of a person", n)
		}
	})

	t.Run("the keys of one tenant", func(t *testing.T) {
		p := newPeople(t, apitest.PeopleConfig{Admin: freeze})
		person := p.d.PlatformUser(t, "named.person", nil)
		tn, _ := p.api.Tenant(t, "many-keys")
		var account string
		super := p.api.Super(t)
		if err := super.QueryRow(ctx(t), `INSERT INTO pandokos.service_account (tenant_id, name) VALUES ($1::uuid, 'bot') RETURNING id::text`, tn.ID).Scan(&account); err != nil {
			t.Fatal(err)
		}
		for range 8 {
			key, id, _, _ := authn.Generate(authn.KindTenant)
			_, _, other, _ := authn.Generate(authn.KindTenant)
			if _, err := super.Exec(ctx(t), `INSERT INTO pandokos.virtual_key (tenant_id, service_account_id, key_id, secret_hash) VALUES ($1::uuid, $2::uuid, $3, $4)`, tn.ID, account, id, other[:]); err != nil {
				t.Fatal(err)
			}
			send(t, p, 10, key.Reveal())
		}
		for range 9 {
			wrong(t, p, "named.person")
		}
		if n := rows(t, p, "platform_audit_event", person.ID); n != 9 {
			t.Errorf("%d rows of 9 wrong passwords of a person", n)
		}
	})
}

package admin_test

// A generated password that nobody changed yet is pending. Whoever issued it was checked against what the account
// held then, so it stops working when the account gains a role or a permission.

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/perm"
	"github.com/pandokos/pandokos/test/apitest"
	"github.com/pandokos/pandokos/test/dbtest"
)

const invalidated = "user.password_invalidated"

// firstPassword is a member with a new account and the password that whoever made it received.
type firstPassword struct{ id, username, password string }

func (w *rw) newMember(t *testing.T, by *apitest.Caller, roles ...string) firstPassword {
	t.Helper()
	username := apitest.UniqueName("member")
	m := decode[adminapi.MemberCreated](t, by.Do(t, http.MethodPost, w.tp("/members"),
		map[string]any{"account": "new", "username": username, "roles": roles}, nil), 201)
	return firstPassword{id: m.Member.UserID, username: username, password: m.InitialPassword}
}

func (w *rw) setRoles(t *testing.T, id string, roles ...string) {
	t.Helper()
	if r := w.owner.Do(t, http.MethodPatch, w.tp("/members/"+id), map[string]any{"roles": roles}, nil); r.Status != 200 {
		t.Fatalf("set the roles %v: %d %s", roles, r.Status, r.Body)
	}
}

func (w *rw) setPermissions(t *testing.T, role string, perms ...string) {
	t.Helper()
	if r := w.owner.Do(t, http.MethodPatch, w.tp("/roles/"+role), map[string]any{"permissions": perms}, nil); r.Status != 200 {
		t.Fatalf("set the permissions of %s: %d %s", role, r.Status, r.Body)
	}
}

func (w *rw) roleState(t *testing.T, role, verb string) {
	t.Helper()
	if r := w.owner.Do(t, http.MethodPost, w.tp("/roles/"+role+"/"+verb), map[string]any{"reason": "test"}, nil); r.Status != 200 {
		t.Fatalf("%s %s: %d %s", verb, role, r.Status, r.Body)
	}
}

// works signs in with the first password, in a browser of its own.
func (w *rw) works(t *testing.T, m firstPassword) *apitest.Browser {
	t.Helper()
	b := w.api.NewBrowser()
	if r := b.SignIn(t, m.username, m.password); r.Status != 200 {
		t.Errorf("sign-in with a password that must still work: %d %s", r.Status, r.Body)
	}
	return b
}

// expired checks that the first password is refused as any expired password is.
func (w *rw) expired(t *testing.T, m firstPassword) {
	t.Helper()
	if r := w.api.NewBrowser().SignIn(t, m.username, m.password); r.Status != 401 {
		t.Errorf("sign-in with a password that must have stopped working: %d %s", r.Status, r.Body)
		return
	}
	var reason any
	for _, r := range w.audit(t, "auth.failure") {
		if r.ResourceID == m.id {
			reason = r.Detail["reason"]
		}
	}
	if reason != "password_expired" {
		t.Errorf("the log says %v, want password_expired", reason)
	}
}

// invalidations returns the causes written for the user, in order.
func (w *rw) invalidations(t *testing.T, id string) []string {
	t.Helper()
	var out []string
	for _, r := range w.audit(t, invalidated) {
		if r.ResourceID != id {
			continue
		}
		if r.ResourceType != "user" || r.Outcome != "success" || r.RequestID == "" || r.ActorID == "" {
			t.Errorf("the row of the invalidation: %s", r.Raw)
		}
		cause, _ := r.Detail["cause"].(string)
		out = append(out, cause)
	}
	return out
}

func (w *rw) causes(t *testing.T, id string, want ...string) {
	t.Helper()
	if got := w.invalidations(t, id); !slices.Equal(got, want) {
		t.Errorf("invalidations of the user: %v, want %v", got, want)
	}
}

func TestFirstPasswordExpiresWhenTheMemberGainsARole(t *testing.T) {
	t.Parallel()
	w := newRW(t)
	issuer := w.api.AsRole(t, w.tenant.ID, "tenant-admin")
	m := w.newMember(t, issuer, "read-only")
	escalation(t, "the issuer cannot give owner itself", issuer.Do(t, http.MethodPatch, w.tp("/members/"+m.id), map[string]any{"roles": []string{"owner"}}, nil))
	w.causes(t, m.id)

	w.setRoles(t, m.id, "owner")
	w.expired(t, m)
	w.causes(t, m.id, "member.update")
	var update, invalidation string
	for _, r := range w.audit(t, "member.update") {
		update = r.RequestID
	}
	for _, r := range w.audit(t, invalidated) {
		invalidation = r.RequestID
	}
	if update != invalidation {
		t.Errorf("the two rows are of the requests %q and %q", update, invalidation)
	}
	// A password that has expired is not invalidated a second time.
	w.setRoles(t, m.id, "owner", "developer")
	w.causes(t, m.id, "member.update")

	t.Run("after it, the next reset is checked against the account as it is", func(t *testing.T) {
		reset := w.tp("/members/" + m.id + "/reset-password")
		escalation(t, "a reset by the first issuer", issuer.Do(t, http.MethodPost, reset, map[string]any{"reason": "again"}, nil))
		p := decode[adminapi.PasswordReset](t, w.owner.Do(t, http.MethodPost, reset, map[string]any{"reason": "again"}, nil), 200)
		m.password = p.Password
		w.works(t, m)
	})
}

func TestFirstPasswordStaysWhenNothingIsGained(t *testing.T) {
	t.Parallel()
	w := newRW(t)
	w.role(t, "grows", authz.MemberRead, authz.RoleRead)

	two := w.newMember(t, w.owner, "read-only", "developer")
	same := w.newMember(t, w.owner, "grows")
	w.setRoles(t, two.id, "developer", "read-only") // the same roles
	w.setRoles(t, two.id, "read-only")              // a role taken away
	if r := w.owner.Do(t, http.MethodPatch, w.tp("/members/"+two.id), map[string]any{"display_name": "Someone"}, nil); r.Status != 200 {
		t.Fatalf("rename: %d %s", r.Status, r.Body)
	}
	w.setPermissions(t, "grows", authz.MemberRead) // a permission taken away
	if r := w.owner.Do(t, http.MethodPatch, w.tp("/roles/grows"), map[string]any{"description": "other"}, nil); r.Status != 200 {
		t.Fatalf("describe: %d %s", r.Status, r.Body)
	}
	w.roleState(t, "grows", "activate") // active already
	w.roleState(t, "grows", "deactivate")
	w.works(t, two)
	w.works(t, same)
	w.causes(t, two.id)
	w.causes(t, same.id)

	t.Run("a member that chose its own password", func(t *testing.T) {
		id, b := w.member(t, "read-only")
		w.setRoles(t, id, "owner")
		if r := b.Do(t, http.MethodGet, "/v1/me", nil, nil); r.Status != 200 {
			t.Errorf("its session: %d %s", r.Status, r.Body)
		}
		w.causes(t, id)
	})

	t.Run("a user of the organization that holds the role", func(t *testing.T) {
		w.role(t, "shared", authz.MemberRead)
		person := organizationMember(t, w.d, w.tid, apitest.UniqueName("orguser"), "shared")
		if _, err := w.d.Super(t).Exec(ctx(t), `UPDATE pandokos.organization_local_account SET must_change = true,
			password_expires_at = now() + interval '1 hour' WHERE user_id = $1::uuid`, person.ID); err != nil {
			t.Fatal(err)
		}
		w.setPermissions(t, "shared", authz.MemberRead, authz.MemberWrite)
		if n := w.d.Count(t, `SELECT count(*) FROM pandokos.organization_local_account WHERE user_id = $1::uuid AND password_expires_at > now()`, person.ID); n != 1 {
			t.Error("the password of a user of the organization was expired")
		}
		w.causes(t, person.ID)
	})
}

func TestFirstPasswordSessionEndsWithTheGain(t *testing.T) {
	t.Parallel()
	w := newRW(t)
	m := w.newMember(t, w.api.AsRole(t, w.tenant.ID, "tenant-admin"), "read-only")
	b := w.works(t, m)
	w.setRoles(t, m.id, "owner")
	if r := b.Do(t, http.MethodGet, "/v1/me", nil, nil); r.Status != 401 {
		t.Errorf("the session opened with the first password: %d %s", r.Status, r.Body)
	}
	change := map[string]any{"current_password": m.password, "new_password": dbtest.NewPassword(t)}
	if r := b.Do(t, http.MethodPost, "/v1/auth/password", change, nil); r.Status != 401 {
		t.Errorf("a change of password on that session: %d %s", r.Status, r.Body)
	}
	w.expired(t, m)
}

func TestFirstPasswordExpiresWhenARoleGainsPermissions(t *testing.T) {
	t.Parallel()
	w := newRW(t)
	w.role(t, "grows", authz.MemberRead)
	w.role(t, "sleeps", authz.MemberRead)
	w.role(t, "other", authz.RoleRead)
	issuer := w.api.AsRole(t, w.tenant.ID, "tenant-admin")

	first, second := w.newMember(t, issuer, "grows"), w.newMember(t, issuer, "grows", "other")
	sleeper, bystander := w.newMember(t, issuer, "sleeps"), w.newMember(t, issuer, "other", "read-only")
	b := w.works(t, first)

	w.setPermissions(t, "grows", authz.MemberRead, perm.UsageRead)
	w.expired(t, first)
	w.expired(t, second)
	w.causes(t, first.id, "role.update")
	w.causes(t, second.id, "role.update")
	if r := b.Do(t, http.MethodGet, "/v1/me", nil, nil); r.Status != 401 {
		t.Errorf("the session of a holder: %d %s", r.Status, r.Body)
	}
	w.works(t, sleeper)
	w.works(t, bystander)

	// A role that gives nothing may grow; its holders gain when it is activated.
	w.roleState(t, "sleeps", "deactivate")
	w.setPermissions(t, "sleeps", authz.MemberRead, authz.SupportActionEnd)
	w.works(t, sleeper)
	w.causes(t, sleeper.id)
	w.roleState(t, "sleeps", "activate")
	w.expired(t, sleeper)
	w.causes(t, sleeper.id, "role.activate")
	w.works(t, bystander)
	w.causes(t, bystander.id)
}

func TestFirstPasswordGivenUnderASupportActionExpiresWithAPromotion(t *testing.T) {
	t.Parallel()
	w := newRW(t)
	_, support := w.api.NewPlatformServiceAccount(t, authz.RolePlatformAdmin)
	open := map[string]any{"reason": apitest.Reason("open"), "permissions": []string{authz.MemberRead, authz.MemberWrite}, "duration_seconds": 600}
	decode[adminapi.SupportAction](t, support.Do(t, http.MethodPost, "/v1/tenant-support/"+w.tenant.ID+"/actions", open,
		http.Header{"Idempotency-Key": {apitest.UniqueName("open")}}), 201)
	m := w.newMember(t, support, "read-only")
	b := w.works(t, m)
	w.setRoles(t, m.id, "owner")
	w.expired(t, m)
	w.causes(t, m.id, "member.update")
	if r := b.Do(t, http.MethodGet, "/v1/me", nil, nil); r.Status != 401 {
		t.Errorf("the session opened with the first password: %d %s", r.Status, r.Body)
	}
}

// lockWaits returns when n statements of the database wait for a lock, or when finished says that nothing will.
func lockWaits(t *testing.T, d *dbtest.Database, n int, finished func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if d.Count(t, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") >= n || finished() {
			return
		}
	}
	t.Fatalf("%d statements never waited for a lock", n)
}

// inOrder runs first and then second while another connection holds the lock of the user row, so that they reach
// that row in this order, releases the lock and returns the two answers.
func (w *rw) inOrder(t *testing.T, userID string, first, second func() *apitest.Response) (*apitest.Response, *apitest.Response) {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := w.d.Super(t).Begin(c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(c) }()
	if _, err := tx.Exec(c, "SELECT 1 FROM pandokos.app_user WHERE id = $1::uuid FOR UPDATE", userID); err != nil {
		t.Fatal(err)
	}
	var answers [2]chan *apitest.Response
	for i, op := range []func() *apitest.Response{first, second} {
		answers[i] = make(chan *apitest.Response, 1)
		done := answers[i]
		go func() { done <- op() }()
		lockWaits(t, w.d, i+1, func() bool { return len(done) == 1 })
	}
	if err := tx.Commit(c); err != nil {
		t.Fatal(err)
	}
	return <-answers[0], <-answers[1]
}

func TestFirstPasswordResetRacingAGain(t *testing.T) {
	t.Parallel()
	w := newRW(t)
	issuer := w.api.AsRole(t, w.tenant.ID, "tenant-admin")
	gains := map[string]struct {
		start []string
		gain  func(m firstPassword, role string) func() *apitest.Response
		cause string
	}{
		"a role given to the member": {[]string{"read-only"}, func(m firstPassword, _ string) func() *apitest.Response {
			return func() *apitest.Response {
				return w.owner.Do(t, http.MethodPatch, w.tp("/members/"+m.id), map[string]any{"roles": []string{"owner"}}, nil)
			}
		}, "member.update"},
		"a permission given to its role": {nil, func(_ firstPassword, role string) func() *apitest.Response {
			return func() *apitest.Response {
				return w.owner.Do(t, http.MethodPatch, w.tp("/roles/"+role), map[string]any{"permissions": []string{authz.MemberRead, authz.SupportActionEnd}}, nil)
			}
		}, "role.update"},
	}
	for name, c := range gains {
		for _, resetFirst := range []bool{true, false} {
			order := "the gain first"
			if resetFirst {
				order = "the reset first"
			}
			t.Run(name+", "+order, func(t *testing.T) {
				role := apitest.UniqueName("grows")
				w.role(t, role, authz.MemberRead)
				roles := c.start
				if roles == nil {
					roles = []string{role}
				}
				m := w.newMember(t, issuer, roles...)
				reset := func() *apitest.Response {
					return issuer.Do(t, http.MethodPost, w.tp("/members/"+m.id+"/reset-password"), map[string]any{"reason": "locked out"}, nil)
				}
				gain := c.gain(m, role)
				var reseted, gained *apitest.Response
				if resetFirst {
					reseted, gained = w.inOrder(t, m.id, reset, gain)
				} else {
					gained, reseted = w.inOrder(t, m.id, gain, reset)
				}
				if gained.Status != 200 {
					t.Fatalf("the gain: %d %s", gained.Status, gained.Body)
				}
				if resetFirst {
					m.password = decode[adminapi.PasswordReset](t, reseted, 200).Password
				} else {
					escalation(t, "a reset after the gain", reseted)
				}
				w.expired(t, m)
				w.causes(t, m.id, c.cause)
			})
		}
	}
}

// A change of the roles of a holder and a change of the role both lock the role and the user. They take them in one
// order, the role first: in the other order the two would wait for each other and one would fail.
func TestFirstPasswordChangesOfAHolderAndOfItsRoleDoNotDeadlock(t *testing.T) {
	t.Parallel()
	w := newRW(t)
	for name, roles := range map[string]func(held string) []string{
		"the role is kept and another added": func(held string) []string { return []string{held, "developer"} },
		"the role is taken away":             func(string) []string { return []string{"developer"} },
	} {
		t.Run(name, func(t *testing.T) {
			role := apitest.UniqueName("grows")
			w.role(t, role, authz.MemberRead)
			m := w.newMember(t, w.owner, role)
			member, grown := w.inOrder(t, m.id, func() *apitest.Response {
				return w.owner.Do(t, http.MethodPatch, w.tp("/members/"+m.id), map[string]any{"roles": roles(role)}, nil)
			}, func() *apitest.Response {
				return w.owner.Do(t, http.MethodPatch, w.tp("/roles/"+role), map[string]any{"permissions": []string{authz.MemberRead, authz.RoleRead}}, nil)
			})
			if member.Status != 200 || grown.Status != 200 {
				t.Errorf("the member: %d %s\nthe role: %d %s", member.Status, member.Body, grown.Status, grown.Body)
			}
			w.expired(t, m)
			w.causes(t, m.id, "member.update")
		})
	}
}

// A role held by many accounts locks and expires them all in one change.
func TestRoleOfManyPendingPasswords(t *testing.T) {
	t.Parallel()
	w := newRW(t)
	w.role(t, "crowd", authz.MemberRead)
	const holders = 1000
	w.newMember(t, w.owner, "read-only") // its hash is copied: the column accepts only a real one
	var hash string
	if err := w.d.Super(t).QueryRow(ctx(t), "SELECT password_hash FROM pandokos.local_account LIMIT 1").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	for i, q := range []string{
		`INSERT INTO pandokos.app_user (sign_in, tenant_id) SELECT 'local', $1::uuid FROM generate_series(1, $2::int)`,
		`INSERT INTO pandokos.local_account (user_id, username, password_hash, must_change, password_expires_at)
		 SELECT u.id, 'crowd-' || u.id, $2::text, true, now() + interval '1 hour' FROM pandokos.app_user u
		  WHERE u.tenant_id = $1::uuid AND NOT EXISTS (SELECT 1 FROM pandokos.local_account a WHERE a.user_id = u.id)`,
		`INSERT INTO pandokos.membership (tenant_id, user_id) SELECT $1::uuid, a.user_id FROM pandokos.local_account a WHERE a.username LIKE $2::text`,
		`INSERT INTO pandokos.membership_role (tenant_id, user_id, role) SELECT $1::uuid, a.user_id, 'crowd' FROM pandokos.local_account a WHERE a.username LIKE $2::text`,
	} {
		var second any = "crowd-%"
		switch i {
		case 0:
			second = holders
		case 1:
			second = hash
		}
		if _, err := w.d.Super(t).Exec(ctx(t), q, w.tenant.ID, second); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	w.setPermissions(t, "crowd", authz.MemberRead, perm.UsageRead)
	t.Logf("a change of a role with %d pending holders took %v", holders, time.Since(start))
	if n := len(w.audit(t, invalidated)); n != holders {
		t.Errorf("%d rows of invalidation, want %d", n, holders)
	}
}

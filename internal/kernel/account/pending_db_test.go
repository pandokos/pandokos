package account_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/account"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/test/dbtest"
)

// invalidate expires the pending passwords of the users in the platform scope.
func (e *env) invalidate(t *testing.T, ids ...string) []string {
	t.Helper()
	var changed []string
	err := e.db.Platform(ctx(t), func(c context.Context, tx store.Tx) error {
		var err error
		changed, err = e.svc.InvalidatePending(c, tx, ids...)
		return err
	})
	if err != nil {
		t.Fatalf("InvalidatePending: %v", err)
	}
	return changed
}

func TestInvalidatePending(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	later, earlier := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	pending := e.d.PlatformUser(t, "pending.user", nil, dbtest.MustChange(later))
	expired := e.d.PlatformUser(t, "expired.user", nil, dbtest.MustChange(earlier))
	chosen := e.d.PlatformUser(t, "chosen.user", nil)
	other := e.d.PlatformUser(t, "other.user", nil, dbtest.MustChange(later))
	tokens := map[string]secret.Secret{}
	for _, p := range []dbtest.Person{pending, chosen, other} {
		r, err := e.signIn(t, p.Username, p.Password, src1, "")
		if err != nil {
			t.Fatalf("sign-in of %s: %v", p.Username, err)
		}
		tokens[p.ID] = r.Token
	}
	_, _, expiredBefore := e.localRow(t, expired.ID)

	got := e.invalidate(t, pending.ID, expired.ID, chosen.ID)
	if !slices.Equal(got, []string{pending.ID}) {
		t.Fatalf("changed %v, want only %s", got, pending.ID)
	}
	if _, err := e.signIn(t, pending.Username, pending.Password, src1, ""); refusal(t, "the invalidated password", err).Reason != "password_expired" {
		t.Errorf("the invalidated password: %v", err)
	}
	if e.lookup(t, tokens[pending.ID]) == nil || e.sessionsOf(t, pending.ID) != 0 {
		t.Error("the session of the invalidated password is still there")
	}
	for _, p := range []dbtest.Person{chosen, other} {
		if err := e.lookup(t, tokens[p.ID]); err != nil {
			t.Errorf("the session of %s: %v", p.Username, err)
		}
		if _, err := e.signIn(t, p.Username, p.Password, src1, ""); err != nil {
			t.Errorf("the password of %s: %v", p.Username, err)
		}
	}
	if _, _, after := e.localRow(t, expired.ID); !after.Equal(*expiredBefore) {
		t.Error("a password that had expired was written again")
	}
	if got := e.invalidate(t, pending.ID); len(got) != 0 {
		t.Errorf("invalidated a second time: %v", got)
	}
	if got := e.invalidate(t); len(got) != 0 {
		t.Errorf("invalidated with no user: %v", got)
	}
}

// expire does, under the lock of the race, what an invalidation does.
func expire(exec func(string, ...any), userID string) {
	exec("UPDATE pandokos.local_account SET password_expires_at = now() WHERE user_id = $1::uuid", userID)
	exec("DELETE FROM pandokos.user_session WHERE user_id = $1::uuid", userID)
}

// A sign-in or a change of password that read the account before the password was invalidated must not give the
// password back a session, or make it a lasting one.
func TestInvalidationRacesWithTheUseOfThePassword(t *testing.T) {
	t.Parallel()
	t.Run("sign-in", func(t *testing.T) {
		e := newEnv(t)
		u := e.d.PlatformUser(t, "racing.user", nil, dbtest.MustChange(time.Now().Add(time.Hour)))
		err := e.race(t, u.ID, func() error {
			_, err := e.signIn(t, u.Username, u.Password, src1, "")
			return err
		}, func(exec func(string, ...any)) { expire(exec, u.ID) })
		if r := refusal(t, "a sign-in that overlaps an invalidation", err); r.Reason != "password_expired" {
			t.Errorf("reason %q", r.Reason)
		}
		if n := e.sessionsOf(t, u.ID); n != 0 {
			t.Errorf("%d sessions", n)
		}
	})
	t.Run("change of password", func(t *testing.T) {
		e := newEnv(t)
		u := e.d.PlatformUser(t, "racing.user", nil, dbtest.MustChange(time.Now().Add(time.Hour)))
		first, err := e.signIn(t, u.Username, u.Password, src1, "")
		if err != nil {
			t.Fatal(err)
		}
		hash, _, _ := e.localRow(t, u.ID)
		next := dbtest.NewPassword(t)
		err = e.race(t, u.ID, func() error {
			_, err := e.svc.ChangePassword(ctx(t), first.Session, secret.New(u.Password), secret.New(next), src1)
			return err
		}, func(exec func(string, ...any)) { expire(exec, u.ID) })
		var pe *account.PolicyError
		if !errors.As(err, &pe) || pe.Field != "current_password" {
			t.Errorf("a change that overlaps an invalidation: %v, want the refusal of the current password", err)
		}
		if after, must, _ := e.localRow(t, u.ID); after != hash || !must {
			t.Error("the change was written")
		}
		if n := e.sessionsOf(t, u.ID); n != 0 {
			t.Errorf("%d sessions", n)
		}
	})
}

// The time a password stops working is written with the clock of the database: a process whose clock is behind
// refuses it as well, before and after it waited for the lock.
func TestInvalidatedPasswordAndAClockBehind(t *testing.T) {
	t.Parallel()
	behind := func(o *account.Options) { o.Now = func() time.Time { return time.Now().Add(-10 * time.Minute) } }
	t.Run("sign-in after", func(t *testing.T) {
		e := newEnv(t, behind)
		u := e.d.PlatformUser(t, "pending.user", nil, dbtest.MustChange(time.Now().Add(time.Hour)))
		if got := e.invalidate(t, u.ID); !slices.Equal(got, []string{u.ID}) {
			t.Fatalf("changed %v", got)
		}
		_, err := e.signIn(t, u.Username, u.Password, src1, "")
		if r := refusal(t, "the invalidated password", err); r.Reason != "password_expired" {
			t.Errorf("reason %q", r.Reason)
		}
		if n := e.sessionsOf(t, u.ID); n != 0 {
			t.Errorf("%d sessions", n)
		}
	})
	t.Run("sign-in that overlaps", func(t *testing.T) {
		e := newEnv(t, behind)
		u := e.d.PlatformUser(t, "racing.user", nil, dbtest.MustChange(time.Now().Add(time.Hour)))
		err := e.race(t, u.ID, func() error {
			_, err := e.signIn(t, u.Username, u.Password, src1, "")
			return err
		}, func(exec func(string, ...any)) { expire(exec, u.ID) })
		if r := refusal(t, "a sign-in that overlaps an invalidation", err); r.Reason != "password_expired" {
			t.Errorf("reason %q", r.Reason)
		}
	})
}

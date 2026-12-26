package account

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/password"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// hashWait is how long a request waits for a slot of the hasher before it is answered 503.
const hashWait = 2 * time.Second

// afterCommit collects what must be written in a tenant's session once the transaction of the
// platform scope has committed: the audit rows of a user that a tenant manages go to that tenant's
// log, which the platform scope cannot write.
type afterCommit []func(ctx context.Context) error

// holder is the local account that a sign-in or a change of password is about, whichever directory keeps it: the
// installation's (platform-managed and tenant-managed users) or an organization's.
type holder struct {
	id, state, displayName, username, hash string
	mustChange                             bool
	expires                                *time.Time
	managing                               tenant.ID       // the tenant that manages the user; zero otherwise
	organization                           organization.ID // the organization of the user; zero otherwise
	organizationName                       string
	organizationRoles                      []string
}

func holderOfInstallation(a queries.GetAccountForSignInRow) (holder, error) {
	managing, err := parseManaging(a.ManagingTenantID)
	if err != nil {
		return holder{}, err
	}
	return holder{id: a.UID, state: a.State, displayName: a.DisplayName, username: a.Username, hash: a.PasswordHash,
		mustChange: a.MustChange, expires: a.PasswordExpiresAt, managing: managing}, nil
}

func holderOfOrganization(userID, organizationID, name, username, hash, state, displayName string, mustChange bool, expires *time.Time, roles []string) (holder, error) {
	oid, err := organization.ParseID(organizationID)
	if err != nil {
		return holder{}, err
	}
	return holder{id: userID, state: state, displayName: displayName, username: username, hash: hash, mustChange: mustChange,
		expires: expires, organization: oid, organizationName: name, organizationRoles: roles}, nil
}

// throttleKey is the key of the failures of the account: the username at the installation, the organization and
// the username inside an organization.
func (h holder) throttleKey() []byte {
	if !h.organization.IsZero() {
		return OrganizationUsernameKey(h.organization, h.username)
	}
	return UsernameKey(h.username)
}

// record writes e to the log that the user belongs to inside tx: the organization's for a user of an organization,
// the platform's for a user that the platform manages; for a user that a tenant manages it is queued for the
// tenant's log, which the platform scope cannot write.
func (s *Service) record(ctx context.Context, tx store.Tx, later *afterCommit, h holder, e audit.Event) error {
	if !h.organization.IsZero() {
		return audit.RecordOrganization(ctx, tx, h.organization, e)
	}
	managing := h.managing
	if managing.IsZero() {
		return audit.RecordPlatform(ctx, tx, e)
	}
	*later = append(*later, func(ctx context.Context) error {
		return s.o.DB.WithTenant(ctx, managing, func(ctx context.Context, tx store.Tx) error {
			return audit.RecordTenant(ctx, tx, managing, e)
		})
	})
	return nil
}

func (a afterCommit) run(ctx context.Context) error {
	for _, f := range a {
		if err := f(ctx); err != nil {
			return err
		}
	}
	return nil
}

func parseManaging(raw string) (tenant.ID, error) {
	if raw == "" {
		return tenant.ID{}, nil
	}
	return tenant.ParseID(raw)
}

// errChanged ends a transaction that found the account other than the one that was verified.
var errChanged = errors.New("account: the account changed during the sign-in")

// stillVerified locks the user and its local account and checks that the account is active and still
// holds the hash that the password was verified against: a change, a reset or a disable that
// committed meanwhile ended the sessions and must not be followed by a new one. It returns the
// reason of the refusal, empty when the account is as verified, and whether the password has stopped working, which a
// gain of the account can have brought forward: by the clock of the database, which wrote that moment, or by the one
// of this process (never for a user of an organization).
func (s *Service) stillVerified(ctx context.Context, q *queries.Queries, h holder) (string, bool, error) {
	var state, hash string
	var expired bool
	var err error
	if h.organization.IsZero() {
		var cur queries.LockLocalAccountRow
		cur, err = q.LockLocalAccount(ctx, h.id)
		state, hash = cur.State, cur.PasswordHash
		expired = cur.PasswordExpired || cur.PasswordExpiresAt != nil && !s.o.Now().Before(*cur.PasswordExpiresAt)
	} else {
		var cur queries.LockOrganizationLocalAccountRow
		cur, err = q.LockOrganizationLocalAccount(ctx, h.id)
		state, hash = cur.State, cur.PasswordHash
	}
	switch {
	case errors.Is(err, store.ErrNoRows):
		return "unknown_user", false, nil
	case err != nil:
		return "", false, err
	case state != "active":
		return "user_disabled", false, nil
	case hash != h.hash:
		return "wrong_password", false, nil
	}
	return "", expired, nil
}

func userOf(h holder) User {
	return User{
		ID: h.id, SignIn: "local", DisplayName: h.displayName, State: h.state, Username: h.username,
		TenantID: h.managing, MustChange: h.mustChange, OrganizationID: h.organization, OrganizationName: h.organizationName,
		OrganizationRoles: h.organizationRoles,
	}
}

func actorOf(u User) audit.Actor {
	return audit.Actor{Type: audit.ActorUser, ID: u.ID, Name: u.Username}
}

// SignIn checks a username and a password from a source address and, when presented holds a
// session of the same user, replaces it (section 5.5). It runs in three transactions of the
// platform scope: a read of the throttle rows and the account, then, after the hash has been
// computed outside any transaction, either the count of the failure or the writes of the success.
// It looks in the installation's accounts: the platform's and the tenants'.
func (s *Service) SignIn(ctx context.Context, username string, pw secret.Secret, source netip.Addr, presented string) (SignInResult, error) {
	return s.SignInOrganization(ctx, "", username, pw, source, presented)
}

// SignInOrganization is SignIn for a user of the organization that organizationName names; with an empty name it is
// SignIn. An organization that does not exist is a user that does not exist: the same work, the same refusal,
// and failures counted under the name that was typed.
func (s *Service) SignInOrganization(ctx context.Context, organizationName, username string, pw secret.Secret, source netip.Addr, presented string) (SignInResult, error) {
	res, err := s.signIn(ctx, organizationName, username, pw, source, presented)
	s.counter.Add("password", signInResult(err))
	return res, err
}

// lookup reads, in the platform scope, the account that a sign-in names and the key of its failures. found is false
// for an unknown user and for an unknown organization.
func (s *Service) lookup(ctx context.Context, q *queries.Queries, organizationName, username string) (h holder, akey []byte, found bool, err error) {
	if organizationName == "" {
		akey = UsernameKey(username)
		a, err := q.GetAccountForSignIn(ctx, username)
		if errors.Is(err, store.ErrNoRows) {
			return holder{}, akey, false, nil
		}
		if err != nil {
			return holder{}, nil, false, err
		}
		h, err = holderOfInstallation(a)
		return h, akey, err == nil, err
	}
	o, err := q.GetOrganizationByName(ctx, organizationName)
	if errors.Is(err, store.ErrNoRows) {
		// The second statement runs all the same: an unknown organization takes the time of a known one.
		_, err = q.GetOrganizationAccountForSignIn(ctx, queries.GetOrganizationAccountForSignInParams{Organization: organizationName, Username: username})
		if err != nil && !errors.Is(err, store.ErrNoRows) {
			return holder{}, nil, false, err
		}
		return holder{}, unknownOrganizationKey(organizationName, username), false, nil
	}
	if err != nil {
		return holder{}, nil, false, err
	}
	oid, err := organization.ParseID(o.ID)
	if err != nil {
		return holder{}, nil, false, err
	}
	akey = OrganizationUsernameKey(oid, username)
	a, err := q.GetOrganizationAccountForSignIn(ctx, queries.GetOrganizationAccountForSignInParams{Organization: organizationName, Username: username})
	if errors.Is(err, store.ErrNoRows) {
		return holder{}, akey, false, nil
	}
	if err != nil {
		return holder{}, nil, false, err
	}
	h, err = holderOfOrganization(a.UserID, a.OrganizationID, organizationName, a.Username, a.PasswordHash, a.UserState, a.DisplayName, a.MustChange, a.PasswordExpiresAt, a.Roles)
	return h, akey, err == nil, err
}

func (s *Service) signIn(ctx context.Context, organizationName, username string, pw secret.Secret, source netip.Addr, presented string) (SignInResult, error) {
	username = strings.ToLower(username)
	organizationName = strings.ToLower(organizationName) // organization names are lower-case
	skey := sourceKey(source)

	var (
		rows  []queries.GetThrottleRow
		acct  holder
		akey  []byte
		found bool
	)
	err := s.o.DB.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if acct, akey, found, err = s.lookup(ctx, q, organizationName, username); err != nil {
			return err
		}
		rows, err = q.GetThrottle(ctx, [][]byte{akey, skey})
		return err
	})
	if err != nil {
		return SignInResult{}, err
	}
	if wait := s.retryAfter(rows, akey); wait > 0 {
		return SignInResult{}, &Refusal{Reason: "throttled", RetryAfter: wait}
	}

	// One computation always runs, against the stored hash or a dummy one; it is outside any
	// transaction. A busy hasher is no attempt.
	hctx, cancel := context.WithTimeout(ctx, hashWait)
	defer cancel()
	var ok, outdated bool
	if found {
		ok, outdated, err = s.o.Hasher.Verify(hctx, acct.hash, pw)
	} else {
		err = s.o.Hasher.Dummy(hctx, pw)
	}
	if err != nil {
		return SignInResult{}, err
	}
	reason := ""
	switch {
	case !found:
		reason = "unknown_user"
	case acct.state != "active":
		reason = "user_disabled"
	case !ok:
		reason = "wrong_password"
	case acct.expires != nil && !s.o.Now().Before(*acct.expires):
		reason = "password_expired"
	}
	if reason != "" {
		return SignInResult{}, s.failSignIn(ctx, akey, skey, reason, acct, found)
	}
	newHash := ""
	if outdated {
		if newHash, err = s.o.Hasher.Hash(hctx, pw); err != nil {
			newHash = "" // the hash is upgraded at a later sign-in
		}
	}

	u := userOf(acct)
	var res SignInResult
	var later afterCommit
	changed := ""
	err = s.o.DB.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		later = nil
		q := queries.New(tx)
		var err error
		var expired bool
		if changed, expired, err = s.stillVerified(ctx, q, acct); err != nil {
			return err
		}
		if changed == "" && expired {
			changed = "password_expired"
		}
		if changed != "" {
			return errChanged
		}
		if _, err := q.DeleteThrottle(ctx, akey); err != nil {
			return err
		}
		if newHash != "" {
			if err := s.upgradeHash(ctx, q, acct, newHash); err != nil {
				return err
			}
		}
		if presented != "" {
			if err := s.o.Sessions.DeletePresented(ctx, tx, presented, u.ID); err != nil {
				return err
			}
		}
		tok, sess, err := s.o.Sessions.Create(ctx, tx, u.ID, "local")
		if err != nil {
			return err
		}
		res = SignInResult{User: u, Token: tok, Session: sess}
		return s.record(ctx, tx, &later, acct, audit.Event{Actor: actorOf(u), Action: "auth.sign_in", ResourceType: "user", ResourceID: u.ID,
			Outcome: "success", Detail: map[string]any{"method": "local"}})
	})
	if errors.Is(err, errChanged) {
		return SignInResult{}, s.failSignIn(ctx, akey, skey, changed, acct, found)
	}
	if err != nil {
		return SignInResult{}, err
	}
	if err := later.run(ctx); err != nil {
		return SignInResult{}, err
	}
	return res, nil
}

// upgradeHash rehashes the password with the current parameters; a concurrent change of the password wins.
func (s *Service) upgradeHash(ctx context.Context, q *queries.Queries, h holder, newHash string) error {
	var err error
	if h.organization.IsZero() {
		_, err = q.UpgradePasswordHash(ctx, queries.UpgradePasswordHashParams{NewHash: newHash, UserID: h.id, OldHash: h.hash})
	} else {
		_, err = q.UpgradeOrganizationPasswordHash(ctx, queries.UpgradeOrganizationPasswordHashParams{NewHash: newHash, UserID: h.id, OldHash: h.hash})
	}
	return err
}

// failSignIn counts the failure for both keys, writes the lock when this failure caused it, and
// returns the refusal that the caller reports; an error of the count is returned as it is.
func (s *Service) failSignIn(ctx context.Context, akey, skey []byte, reason string, acct holder, found bool) error {
	var later afterCommit
	lockedNow := false
	err := s.o.DB.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		later = nil
		lockedNow = false
		locked, failures, err := s.countFailure(ctx, tx, akey, skey)
		if err != nil {
			return err
		}
		if locked {
			lockedNow = true
		}
		if locked && found {
			return s.record(ctx, tx, &later, acct, audit.Event{Actor: audit.Actor{Type: audit.ActorAnonymous}, Action: "user.lock", ResourceType: "user",
				ResourceID: acct.id, Outcome: "success", Detail: map[string]any{"failures": failures}})
		}
		return nil
	})
	if err != nil {
		return err
	}
	if lockedNow {
		s.counter.Lock()
	}
	if err := later.run(ctx); err != nil {
		return err
	}
	r := &Refusal{Reason: reason}
	if found {
		r.UserID, r.TenantID, r.OrganizationID = acct.id, acct.managing, acct.organization
	}
	return r
}

// ChangePassword changes the password of the user of sess and ends their other sessions; the session in
// use is replaced by a new one (section 5.4). A wrong current password counts in the throttle of the
// username, like a wrong password at sign-in; for a user of an organization, of the username in its organization.
func (s *Service) ChangePassword(ctx context.Context, sess Session, current, next secret.Secret, source netip.Addr) (SignInResult, error) {
	var (
		acct holder
		rows []queries.GetThrottleRow
	)
	err := s.o.DB.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		var err error
		if acct, err = s.accountOfUser(ctx, q, sess.UserID); err != nil {
			return err
		}
		rows, err = q.GetThrottle(ctx, [][]byte{acct.throttleKey()})
		return err
	})
	if err != nil {
		if errors.Is(err, store.ErrNoRows) {
			return SignInResult{}, ErrNoUser
		}
		return SignInResult{}, err
	}
	akey := acct.throttleKey()
	if wait := s.retryAfter(rows, akey); wait > 0 {
		return SignInResult{}, &Refusal{Reason: "throttled", RetryAfter: wait}
	}
	hctx, cancel := context.WithTimeout(ctx, hashWait)
	defer cancel()
	ok, _, err := s.o.Hasher.Verify(hctx, acct.hash, current)
	if err != nil {
		return SignInResult{}, err
	}
	if !ok {
		var later afterCommit
		err := s.o.DB.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
			later = nil
			locked, failures, err := s.countFailure(ctx, tx, akey, sourceKey(source))
			if err != nil {
				return err
			}
			if locked {
				return s.record(ctx, tx, &later, acct, audit.Event{Actor: audit.Actor{Type: audit.ActorAnonymous}, Action: "user.lock", ResourceType: "user",
					ResourceID: acct.id, Outcome: "success", Detail: map[string]any{"failures": failures}})
			}
			return nil
		})
		if err == nil {
			err = later.run(ctx)
		}
		if err != nil {
			return SignInResult{}, err
		}
		return SignInResult{}, &PolicyError{Field: "current_password", Violation: "is not the current password"}
	}
	switch v := password.Check(next, acct.username, s.o.MinLength); {
	case v != "":
		return SignInResult{}, &PolicyError{Field: "new_password", Violation: v}
	case next.Reveal() == current.Reveal():
		return SignInResult{}, &PolicyError{Field: "new_password", Violation: "must differ from the current password"}
	}
	hash, err := s.o.Hasher.Hash(hctx, next)
	if err != nil {
		return SignInResult{}, err
	}

	user := userOf(acct)
	user.MustChange = false
	var res SignInResult
	var later afterCommit
	changed := ""
	err = s.o.DB.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		later = nil
		q := queries.New(tx)
		var err error
		if changed, _, err = s.stillVerified(ctx, q, acct); err != nil {
			return err
		}
		// The session may have ended while the new hash was computed, with a reset, a disable or an invalidation of
		// a pending password: then its password is not one to build on. The lock of the user is held.
		if changed == "" {
			open, err := q.ListSessionsOfUser(ctx, acct.id)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(open, func(r queries.ListSessionsOfUserRow) bool { return r.ID == sess.ID }) {
				changed = "session_ended"
			}
		}
		if changed != "" {
			return errChanged
		}
		if err := s.setPassword(ctx, q, acct, hash); err != nil {
			return err
		}
		if _, err := q.DeleteThrottle(ctx, akey); err != nil {
			return err
		}
		if _, err := s.o.Sessions.DeleteOfUser(ctx, tx, acct.id, ""); err != nil {
			return err
		}
		tok, created, err := s.o.Sessions.Create(ctx, tx, acct.id, sess.Method)
		if err != nil {
			return err
		}
		res = SignInResult{User: user, Token: tok, Session: created}
		return s.record(ctx, tx, &later, acct, audit.Event{Actor: actorOf(user), Action: "user.password_change", ResourceType: "user", ResourceID: acct.id, Outcome: "success"})
	})
	if errors.Is(err, errChanged) {
		// The password, the state or the session changed while the new hash was computed: the current password is
		// not the one that was verified, and nothing is written.
		return SignInResult{}, &PolicyError{Field: "current_password", Violation: "is not the current password"}
	}
	if err != nil {
		return SignInResult{}, err
	}
	if err := later.run(ctx); err != nil {
		return SignInResult{}, err
	}
	return res, nil
}

// accountOfUser reads the local account of a user, in the platform scope: the organization's when the user is of an
// organization, the installation's otherwise. store.ErrNoRows: no such user; ErrNotLocal: it has no password.
func (s *Service) accountOfUser(ctx context.Context, q *queries.Queries, userID string) (holder, error) {
	o, err := q.GetOrganizationAccountOfUser(ctx, userID)
	if err == nil {
		return holderOfOrganization(o.UserID, o.OrganizationID, o.OrganizationName, o.Username, o.PasswordHash, o.UserState, o.DisplayName, o.MustChange, o.PasswordExpiresAt, o.Roles)
	}
	if !errors.Is(err, store.ErrNoRows) {
		return holder{}, err
	}
	u, err := q.GetUser(ctx, userID)
	if err != nil {
		return holder{}, err
	}
	if u.SignIn != "local" {
		return holder{}, ErrNotLocal
	}
	a, err := q.GetAccountForSignIn(ctx, u.Username)
	if err != nil {
		return holder{}, err
	}
	return holderOfInstallation(a)
}

// setPassword stores the hash of a password that the person chose.
func (s *Service) setPassword(ctx context.Context, q *queries.Queries, h holder, hash string) error {
	var err error
	if h.organization.IsZero() {
		_, err = q.SetPassword(ctx, queries.SetPasswordParams{PasswordHash: hash, MustChange: false, UserID: h.id})
	} else {
		_, err = q.SetOrganizationLocalAccountPassword(ctx, queries.SetOrganizationLocalAccountPasswordParams{PasswordHash: hash, MustChange: false, UserID: h.id})
	}
	return err
}

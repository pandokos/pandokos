package admin

// Handlers of the operations on sign-in and the caller's own sessions (sprint 4.2, sections 5.4 to
// 5.6). The two operations of the identity provider are written in step C8.

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/account"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/authz"
	"github.com/pandokos/pandokos/internal/kernel/oidc"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/session"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// GetAuthMethods says which ways of signing in the listener offers. The people of an organization sign in with a
// password, and through the provider of its organization when it has one: a name that is unknown, inactive or without an
// enabled provider is told as the local method alone.
func (s *server) GetAuthMethods(ctx context.Context, in adminapi.GetAuthMethodsInput) (*adminapi.AuthMethods, error) {
	m := &adminapi.AuthMethods{Local: adminapi.LocalAuthMethod{Enabled: s.authOpts.LocalEnabled}}
	switch {
	case in.Organization != "":
		var err error
		if m.Oidc, err = s.organizationMethod(ctx, in.Organization); err != nil {
			return nil, err
		}
	case s.oidc != nil:
		m.Oidc = adminapi.OidcAuthMethod{Enabled: true, DisplayName: s.authOpts.OIDCDisplayName, StartPath: "/v1/auth/oidc/start"}
	}
	return m, nil
}

// oidcStateTTL is how long a sign-in transaction lives; maxOidcLogins bounds the live ones, and startsOfOneSource those
// that one source address started and has not come back from, for the platform and the organizations together: whoever
// starts sign-ins without end holds a twentieth of them, a tenth where two windows meet, and the people at other
// addresses sign in.
const (
	oidcStateTTL      = account.SignInStartWindow
	maxOidcLogins     = 10000
	startsOfOneSource = 500
)

// errTooManyStarts is told to a source that has its share of the transactions, and to everybody when all are taken.
var errTooManyStarts = &retryError{code: adminapi.ProblemCodeTooManyAttempts, after: time.Minute}

// StartOidcSignIn sends the browser to the identity provider (section 5.8): one transaction row, the
// seed in a cookie that binds the flow to this browser, and a 303 to the authorization endpoint.
func (s *server) StartOidcSignIn(ctx context.Context, in adminapi.StartOidcSignInInput) (*adminapi.Redirect, error) {
	if s.oidc == nil && !s.organizationSigninOn() {
		return nil, errSignInDisabled
	}
	var live int32
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		live, err = queries.New(tx).CountOidcLogins(ctx)
		return err
	})
	if err != nil {
		return nil, err
	}
	if live >= maxOidcLogins {
		return nil, errTooManyStarts
	}
	rp, org := s.oidc, organization.ID{}
	if in.Organization != "" {
		// Whatever the cause, the person is sent back with the redirect of an outage and told nothing of why.
		if rp, org, err = s.startOrganizationSignIn(ctx, stateOf(ctx), in.Organization); err != nil {
			return s.oidcUnavailable(stateOf(ctx), unavailableCause(err)), nil
		}
	} else if rp == nil {
		return nil, errSignInDisabled
	}
	redirect, seed, hash, err := rp.Start(ctx)
	if err != nil {
		if in.Organization != "" {
			return s.oidcUnavailable(stateOf(ctx), err), nil
		}
		return nil, err
	}
	var orgRef *string
	if !org.IsZero() {
		id := org.String()
		orgRef = &id
	}
	err = s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		counted, err := account.CountSignInStart(ctx, tx, stateOf(ctx).source, startsOfOneSource)
		if err != nil {
			return err
		}
		if !counted {
			return errTooManyStarts
		}
		return queries.New(tx).CreateOidcLogin(ctx, queries.CreateOidcLoginParams{StateHash: hash[:], ExpiresAt: s.now().Add(oidcStateTTL), OrganizationID: orgRef})
	})
	if err != nil {
		return nil, err
	}
	setCookie(ctx, oidc.SeedCookie(seed))
	return &adminapi.Redirect{Location: redirect}, nil
}

// CompleteOidcSignIn is the callback of the identity provider (section 5.8): the binding cookie and the
// state, the one-use transaction, the code and the ID token, the user, the rules, the session. It
// always answers a redirect and clears the seed cookie; nothing of the provider's answer reaches the
// response.
func (s *server) CompleteOidcSignIn(ctx context.Context, in adminapi.CompleteOidcSignInInput) (*adminapi.Redirect, error) {
	if s.oidc == nil && !s.organizationSigninOn() {
		return nil, errSignInDisabled
	}
	st := stateOf(ctx)
	setCookie(ctx, oidc.ClearSeedCookie())
	failed := func(reason, userID string, tid tenant.ID) (*adminapi.Redirect, error) {
		s.stats.oidc.Add("oidc", account.SignInRefused)
		s.oidcFailed(ctx, st, reason, userID, "", tid)
		return s.postSignIn("sign_in_failed"), nil
	}
	query := url.Values{}
	for k, v := range map[string]string{"code": in.Code, "state": in.State, "error": in.Error, "iss": in.Iss} {
		if v != "" {
			query.Set(k, v)
		}
	}
	hash, err := oidc.StateHash(st.seed, query)
	if err != nil {
		return failed(oidcReason(err), "", tenant.ID{})
	}
	var taken bool
	var orgRef *string // the organization the transaction was started for; nil: the platform's provider
	err = s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		orgRef, err = queries.New(tx).TakeOidcLogin(ctx, hash[:])
		if errors.Is(err, store.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		taken = true
		return account.ReturnSignInStart(ctx, tx, st.source)
	})
	if err != nil {
		return s.oidcUnavailable(st, err), nil
	}
	if !taken || (orgRef == nil && s.oidc == nil) {
		return failed("state_unknown", "", tenant.ID{})
	}
	if orgRef != nil {
		if !s.organizationSigninOn() {
			// The transaction was started by a process on which the sign-in of organizations is on.
			return failed("state_unknown", "", tenant.ID{})
		}
		org, err := organization.ParseID(*orgRef)
		if err != nil {
			return s.oidcUnavailable(st, err), nil
		}
		return s.completeOrganizationSignIn(ctx, st, query, org)
	}
	id, err := s.oidc.Complete(ctx, st.seed, query)
	if err != nil {
		var f *oidc.Failure
		if errors.As(err, &f) {
			return failed(f.Reason, "", tenant.ID{})
		}
		return s.oidcUnavailable(st, err), nil
	}
	res, err := s.accounts.SignInFederated(ctx, s.federatedInput(id, st.presented))
	if err != nil {
		var r *account.Refusal
		if errors.As(err, &r) {
			// The token was validated: the subject is the provider's word and goes to the audit row.
			result := account.SignInRefused
			if r.Reason == "user_disabled" {
				result = account.SignInDisabled
			}
			s.stats.oidc.Add("oidc", result)
			s.oidcFailed(ctx, st, r.Reason, r.UserID, id.Subject, r.TenantID)
			return s.postSignIn("sign_in_failed"), nil
		}
		return s.oidcUnavailable(st, err), nil
	}
	s.stats.oidc.Add("oidc", account.SignInOK)
	setCookie(ctx, session.Cookie(res.Token))
	return &adminapi.Redirect{Location: s.postSignInPath()}, nil
}

// unavailableCause is err when the outage redirect says what it is, and an outage otherwise: a refusal of the start of an
// organization is not told.
func unavailableCause(err error) error {
	if errors.Is(err, errNoSigninProvider) {
		return errSigninOff
	}
	return err
}

func oidcReason(err error) string {
	var f *oidc.Failure
	if errors.As(err, &f) {
		return f.Reason
	}
	return "provider_error"
}

// oidcUnavailable answers an outage of the provider or the database with the redirect that says so,
// and logs the class of the error, never the error itself.
func (s *server) oidcUnavailable(st *reqState, err error) *adminapi.Redirect {
	s.stats.oidc.Add("oidc", account.SignInUnavailable)
	if errors.Is(err, authz.ErrUnavailable) || store.IsUnavailable(err) {
		s.log.Warn("sign-in through the identity provider unavailable", "request_id", st.id)
		return s.postSignIn("unavailable")
	}
	st.errCode = adminapi.ProblemCodeInternal
	attrs := []any{"request_id", st.id, "operation", st.operation}
	if sqlstate := store.SQLState(err); sqlstate != "" {
		attrs = append(attrs, "sqlstate", sqlstate)
	}
	s.log.Error("internal error", attrs...)
	return s.postSignIn("sign_in_failed")
}

func (s *server) postSignInPath() string {
	if s.authOpts.PostSignInPath == "" {
		return "/"
	}
	return s.authOpts.PostSignInPath
}

// postSignIn is the redirect of a refused sign-in: the configured path with sign_in_error.
func (s *server) postSignIn(reason string) *adminapi.Redirect {
	p := s.postSignInPath()
	sep := "?"
	if strings.Contains(p, "?") {
		sep = "&"
	}
	return &adminapi.Redirect{Location: p + sep + "sign_in_error=" + reason}
}

// federatedInput resolves the group rules for this sign-in: the platform roles that the groups of the user give.
func (s *server) federatedInput(id oidc.Identity, presented string) account.FederatedInput {
	return account.FederatedInput{
		Issuer: s.oidc.Issuer(), Subject: id.Subject, DisplayName: id.Name, Email: id.Email,
		AutoProvision: s.authOpts.AutoProvision, Reconcile: len(s.authOpts.GroupRules) > 0, Presented: presented,
		PlatformRoles: oidc.Grants(s.authOpts.GroupRules, id.Groups),
	}
}

// ruleSkipped is the line of a group rule of an organization's provider that gives nothing at a sign-in. It names
// the position of the rule and the request, nothing else.
func ruleSkipped(log *slog.Logger, position int, requestID string) {
	log.Warn("group rule skipped", "request_id", requestID, "rule", position)
}

// oidcFailed logs and audits a refused sign-in through the identity provider, within the cap. The
// user is recorded when the failure is about one. The subject is recorded, in the audit row only,
// when the ID token was valid (section 5.8, step 4); before that it is not the provider's word.
func (s *server) oidcFailed(ctx context.Context, st *reqState, reason, userID, subject string, tid tenant.ID) {
	audited := false
	if s.limiter.allow(personOf(organization.ID{}, tid, userID, subject)) {
		audited = s.recordAuthFailure(ctx, st, "oidc", reason, userID, subject, tid) == nil
		if !audited {
			s.log.Debug("authentication failure not recorded", "request_id", st.id)
		}
	}
	s.log.Warn("authentication failed", "listener", "admin", "request_id", st.id, "reason", reason, "audited", audited)
}

// SignIn checks a username and a password (section 5.5). A refusal is a 401 whatever the reason, a
// delayed or locked attempt a 429; neither says anything about the account.
func (s *server) SignIn(ctx context.Context, in adminapi.SignInInput) (*adminapi.Session, error) {
	st := stateOf(ctx)
	if !s.authOpts.LocalEnabled {
		s.signInFailed(ctx, st, &account.Refusal{Reason: "local_disabled"})
		return nil, errSignInDisabled
	}
	if s.accounts == nil {
		return nil, errSignInDisabled
	}
	res, err := s.accounts.SignInOrganization(ctx, in.Body.Organization, in.Body.Username, secret.New(in.Body.Password), st.source, st.presented)
	if err != nil {
		var r *account.Refusal
		if errors.As(err, &r) && r.RetryAfter == 0 {
			s.signInFailed(ctx, st, r)
		}
		return nil, err
	}
	setCookie(ctx, session.Cookie(res.Token))
	return s.sessionBody(res.Session, res.User, true), nil
}

// signInFailed logs a refused sign-in and records it in the audit log, within the cap of failures. The
// row names the user when the account exists and never the username that was typed.
func (s *server) signInFailed(ctx context.Context, st *reqState, r *account.Refusal) {
	audited := false
	if s.limiter.allow(personOf(r.OrganizationID, r.TenantID, r.UserID, "")) {
		audited = s.recordSignInFailure(ctx, st, r) == nil
		if !audited {
			s.log.Debug("authentication failure not recorded", "request_id", st.id)
		}
	}
	s.log.Warn("authentication failed", "listener", "admin", "request_id", st.id, "reason", r.Reason, "audited", audited)
}

func (s *server) recordSignInFailure(ctx context.Context, st *reqState, r *account.Refusal) error {
	if !r.OrganizationID.IsZero() {
		return s.recordOrganizationAuthFailure(ctx, st, r)
	}
	return s.recordAuthFailure(ctx, st, "local", r.Reason, r.UserID, "", r.TenantID)
}

// recordOrganizationAuthFailure writes the auth.failure row of a refused sign-in of a user of an organization, in the
// log of that organization.
func (s *server) recordOrganizationAuthFailure(ctx context.Context, st *reqState, r *account.Refusal) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	return s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		return audit.RecordOrganization(ctx, tx, r.OrganizationID, audit.Event{
			Actor:  audit.Actor{Type: audit.ActorAnonymous},
			Action: "auth.failure", ResourceType: "user", ResourceID: r.UserID, Outcome: "failure", RequestID: st.id,
			Detail: map[string]any{"reason": r.Reason, "method": "local", "listener": "admin"},
		})
	})
}

// recordAuthFailure writes the auth.failure row of a refused sign-in: in the log of the tenant that
// manages the user, else in the platform's.
func (s *server) recordAuthFailure(ctx context.Context, st *reqState, method, reason, userID, subject string, tid tenant.ID) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	e := audit.Event{
		Actor:  audit.Actor{Type: audit.ActorAnonymous},
		Action: "auth.failure", ResourceType: "user", ResourceID: userID, Outcome: "failure", RequestID: st.id,
		Detail: map[string]any{"reason": reason, "method": method, "listener": "admin"},
	}
	if subject != "" {
		e.Detail["subject"] = subject
	}
	if !tid.IsZero() {
		return s.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
			return audit.RecordTenant(ctx, tx, tid, e)
		})
	}
	return s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error { return audit.RecordPlatform(ctx, tx, e) })
}

// SignOut ends the session of the request and clears the cookie.
func (s *server) SignOut(ctx context.Context, _ adminapi.SignOutInput) (*adminapi.SignedOut, error) {
	st := stateOf(ctx)
	if st.session == nil {
		panic("admin: signOut without a session")
	}
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error { return s.sessions.Delete(ctx, tx, st.session.ID) })
	if err != nil {
		return nil, err
	}
	setCookie(ctx, session.ClearCookie())
	return &adminapi.SignedOut{SignedOut: true}, nil
}

// ChangePassword changes the password of the user of the session; the session is replaced (section 5.4).
func (s *server) ChangePassword(ctx context.Context, in adminapi.ChangePasswordInput) (*adminapi.Session, error) {
	st := stateOf(ctx)
	if st.session == nil || st.user == nil {
		panic("admin: changePassword without a session")
	}
	res, err := s.accounts.ChangePassword(ctx, *st.session, secret.New(in.Body.CurrentPassword), secret.New(in.Body.NewPassword), st.source)
	if errors.Is(err, account.ErrNotLocal) {
		return nil, &stateError{fields: []adminapi.FieldError{{Field: "user", Message: "has no password"}}}
	}
	if err != nil {
		return nil, err
	}
	setCookie(ctx, session.Cookie(res.Token))
	return s.sessionBody(res.Session, res.User, true), nil
}

// ListOwnSessions lists the sessions of the user of the request, the current one marked.
func (s *server) ListOwnSessions(ctx context.Context, _ adminapi.ListOwnSessionsInput) (*adminapi.SessionList, error) {
	st := stateOf(ctx)
	if st.session == nil || st.user == nil {
		panic("admin: listOwnSessions without a session")
	}
	var rows []queries.ListSessionsOfUserRow
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListSessionsOfUser(ctx, st.user.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.SessionList{Items: []adminapi.Session{}}
	for _, r := range rows {
		sess := session.Session{ID: r.ID, UserID: r.UserID, Method: r.Method, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, ExpiresAt: r.ExpiresAt}
		out.Items = append(out.Items, *s.sessionBody(sess, *st.user, sess.ID == st.session.ID))
	}
	return out, nil
}

// DeleteOwnSession ends one session of the user of the request; another user's is a 404.
func (s *server) DeleteOwnSession(ctx context.Context, in adminapi.DeleteOwnSessionInput) (*adminapi.Session, error) {
	st := stateOf(ctx)
	if st.session == nil || st.user == nil {
		panic("admin: deleteOwnSession without a session")
	}
	if _, err := tenant.ParseID(in.Session); err != nil {
		return nil, ErrNotFound
	}
	var out *adminapi.Session
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		rows, err := q.ListSessionsOfUser(ctx, st.user.ID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.ID != in.Session {
				continue
			}
			sess := session.Session{ID: r.ID, UserID: r.UserID, Method: r.Method, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt, ExpiresAt: r.ExpiresAt}
			out = s.sessionBody(sess, *st.user, sess.ID == st.session.ID)
		}
		if out == nil {
			return ErrNotFound
		}
		_, err = q.DeleteSessionOfUser(ctx, queries.DeleteSessionOfUserParams{ID: in.Session, UserID: st.user.ID})
		return err
	})
	if err != nil {
		return nil, err
	}
	if out.Current {
		setCookie(ctx, session.ClearCookie())
	}
	return out, nil
}

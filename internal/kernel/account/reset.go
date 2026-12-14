package account

import (
	"context"
	"errors"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/password"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// ResetPassword gives the user the generated password g that must be changed, ends their sessions and
// removes the throttle row of their username (section 5.4). g comes from Generate, so that the hash is
// computed before the transaction and not while it holds the lock of the user. tx is a session of the
// platform scope, or of the tenant that manages the user; in the second the throttle table is not
// visible and Unlock finishes the work in the platform scope. It returns the password, shown once,
// and the time it stops working.
func (s *Service) ResetPassword(ctx context.Context, tx store.Tx, userID string, g Generated) (secret.Secret, time.Time, error) {
	q := queries.New(tx)
	u, err := q.GetUser(ctx, userID)
	if errors.Is(err, store.ErrNoRows) {
		return secret.Secret{}, time.Time{}, ErrNoUser
	}
	if err != nil {
		return secret.Secret{}, time.Time{}, err
	}
	if u.SignIn != "local" {
		return secret.Secret{}, time.Time{}, ErrNotLocal
	}
	expires := g.ExpiresAt
	if _, err := q.SetPassword(ctx, queries.SetPasswordParams{PasswordHash: g.Hash, MustChange: true, PasswordExpiresAt: &expires, UserID: userID}); err != nil {
		return secret.Secret{}, time.Time{}, err
	}
	if _, err := q.DeleteSessionsOfUser(ctx, queries.DeleteSessionsOfUserParams{UserID: userID}); err != nil {
		return secret.Secret{}, time.Time{}, err
	}
	if _, err := q.DeleteThrottle(ctx, UsernameKey(u.Username)); err != nil {
		return secret.Secret{}, time.Time{}, err
	}
	return g.Password, expires, nil
}

// ResetOrganizationPassword is ResetPassword for a user of the organization of tx, a session of that organization;
// username is the user's name in it, which names the throttle row to remove.
func (s *Service) ResetOrganizationPassword(ctx context.Context, tx store.Tx, id organization.ID, userID, username string, g Generated) (secret.Secret, time.Time, error) {
	expires := g.ExpiresAt
	q := queries.New(tx)
	n, err := q.SetOrganizationLocalAccountPassword(ctx, queries.SetOrganizationLocalAccountPasswordParams{PasswordHash: g.Hash, MustChange: true, PasswordExpiresAt: &expires, UserID: userID})
	if err != nil {
		return secret.Secret{}, time.Time{}, err
	}
	if n == 0 {
		return secret.Secret{}, time.Time{}, ErrNotLocal
	}
	if _, err := q.ReleaseOrganizationUser(ctx, queries.ReleaseOrganizationUserParams{UserID: userID, Sessions: true, ThrottleKey: OrganizationUsernameKey(id, username)}); err != nil {
		return secret.Secret{}, time.Time{}, err
	}
	return g.Password, expires, nil
}

// UnlockOrganization removes the lock and the failure count of a user of the organization of tx.
func (s *Service) UnlockOrganization(ctx context.Context, tx store.Tx, id organization.ID, userID, username string) error {
	_, err := queries.New(tx).ReleaseOrganizationUser(ctx, queries.ReleaseOrganizationUserParams{UserID: userID, ThrottleKey: OrganizationUsernameKey(id, username)})
	return err
}

// CreateOrganizationAccount gives a user of the organization a local account with the generated password, which must be
// changed. tx is a session of the organization, or the platform scope for the first administrator of an organization.
func (s *Service) CreateOrganizationAccount(ctx context.Context, tx store.Tx, id organization.ID, userID, username string, g Generated) error {
	exp := g.ExpiresAt
	return queries.New(tx).CreateOrganizationLocalAccount(ctx, queries.CreateOrganizationLocalAccountParams{
		OrganizationID: id.String(), UserID: userID, Username: username, PasswordHash: g.Hash, MustChange: true, PasswordExpiresAt: &exp,
	})
}

// Unlock removes the lock and the failure count of a username. tx is a session of the platform scope.
func (s *Service) Unlock(ctx context.Context, tx store.Tx, username string) error {
	_, err := queries.New(tx).DeleteThrottle(ctx, UsernameKey(username))
	return err
}

// Generated is a first password: the password itself, shown once, its hash and the time it stops
// working. The hash is computed outside any transaction.
type Generated struct {
	Password  secret.Secret
	Hash      string
	ExpiresAt time.Time
}

// Generate makes a first password for a new local account (section 5.4).
func (s *Service) Generate(ctx context.Context) (Generated, error) {
	pw, err := password.Generate()
	if err != nil {
		return Generated{}, err
	}
	hctx, cancel := context.WithTimeout(ctx, hashWait)
	defer cancel()
	hash, err := s.o.Hasher.Hash(hctx, pw)
	if err != nil {
		return Generated{}, err
	}
	return Generated{Password: pw, Hash: hash, ExpiresAt: s.o.Now().Add(s.o.GeneratedPasswordTTL).UTC().Truncate(time.Second)}, nil
}

// CreateAccount gives the user a local account with the generated password, which must be changed.
func (s *Service) CreateAccount(ctx context.Context, tx store.Tx, userID, username string, g Generated) error {
	exp := g.ExpiresAt
	return queries.New(tx).CreateLocalAccount(ctx, queries.CreateLocalAccountParams{
		UserID: userID, Username: username, PasswordHash: g.Hash, MustChange: true, PasswordExpiresAt: &exp,
	})
}

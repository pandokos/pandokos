package account

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// InvalidatePending expires the generated passwords of the users that still work and that nobody changed, and ends
// the sessions of those users, so that none of them can still change such a password. It returns the users whose
// password it expired. Whoever issued such a password was checked against what the account held then: the caller
// runs this when the account gains a role or a permission, in the transaction of the gain and after it locked the
// users, as the issue of a password locks them. tx is a session of the tenant that manages the users, or of the
// platform scope. The passwords of the users of an organization are not concerned.
func (s *Service) InvalidatePending(ctx context.Context, tx store.Tx, userIDs ...string) ([]string, error) {
	q := queries.New(tx)
	changed, err := q.ExpirePendingPasswords(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	for _, id := range changed {
		if _, err := q.DeleteSessionsOfUser(ctx, queries.DeleteSessionsOfUserParams{UserID: id}); err != nil {
			return nil, err
		}
	}
	return changed, nil
}

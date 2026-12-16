package vault

import (
	"context"
	"errors"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// PurposeEventWebhook is the purpose under which the secret of the webhook of an organization is sealed.
const PurposeEventWebhook = "event-webhook"

// ResealOrganizationWebhook seals the secrets of the webhook of an organization again under the active version of its key, when
// either is sealed under another. It runs in the session of the organization of tx and reports whether it resealed, and the
// active version that the secrets are sealed under then. The
// statement is guarded by secret_created_at: a secret rotated meanwhile is left for the next pass. An expired previous
// secret is dropped by the database in the same statement.
func (k *Keyring) ResealOrganizationWebhook(ctx context.Context, tx store.Tx, org organization.ID, now time.Time) (resealed bool, version int32, err error) {
	q := queries.New(tx)
	row, err := q.GetOrganizationEventWebhookSecrets(ctx)
	if errors.Is(err, store.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	active, err := q.GetOrganizationSessionKEK(ctx, nil)
	if err != nil {
		return false, 0, err
	}
	hasPrevious := row.PreviousSecret != nil && row.PreviousSecretKeyVersion != nil && row.PreviousSecretExpiresAt != nil
	keepPrevious := hasPrevious && row.PreviousSecretExpiresAt.After(now)
	// An expired previous secret is dropped by the statement, and then it no longer seals a version of the key.
	if row.SecretKeyVersion == active.Version && (!hasPrevious || (keepPrevious && *row.PreviousSecretKeyVersion == active.Version)) {
		return false, 0, nil
	}
	set := queries.ResealOrganizationEventWebhookParams{SecretCreatedAt: row.SecretCreatedAt}
	if set.Secret, set.SecretKeyVersion, err = reseal(ctx, k, tx, org, row.Secret, row.SecretKeyVersion); err != nil {
		return false, 0, err
	}
	if keepPrevious {
		prev, version, err := reseal(ctx, k, tx, org, row.PreviousSecret, *row.PreviousSecretKeyVersion)
		if err != nil {
			return false, 0, err
		}
		set.PreviousSecret, set.PreviousSecretKeyVersion = prev, &version
	}
	n, err := q.ResealOrganizationEventWebhook(ctx, set)
	return n > 0, set.SecretKeyVersion, err
}

func reseal(ctx context.Context, k *Keyring, tx store.Tx, org organization.ID, sealed []byte, version int32) ([]byte, int32, error) {
	plain, err := k.OpenOrganizationSecret(ctx, tx, org, PurposeEventWebhook, version, sealed)
	if err != nil {
		return nil, 0, err
	}
	return k.SealOrganizationSecret(ctx, tx, org, PurposeEventWebhook, plain)
}

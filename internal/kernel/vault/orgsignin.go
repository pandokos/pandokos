package vault

import (
	"context"
	"errors"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// PurposeSigninProvider is the purpose under which the client secret of the sign-in provider of an organization is sealed.
const PurposeSigninProvider = "signin-provider"

// ResealOrganizationSigninProvider seals the client secret of the sign-in provider of an organization again under the
// active version of its key, when it is sealed under another. It runs in the session of the organization of tx, records
// the change in the organization's log and reports whether it resealed and the version the secret is sealed under then.
// The statement is guarded by the time the secret was set: a secret replaced meanwhile is left for the next pass.
func (k *Keyring) ResealOrganizationSigninProvider(ctx context.Context, tx store.Tx, org organization.ID) (resealed bool, version int32, err error) {
	q := queries.New(tx)
	row, err := q.GetOrganizationSigninProviderSecret(ctx, org.String())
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
	if row.ClientSecretKeyVersion == active.Version {
		return false, 0, nil
	}
	plain, err := k.OpenOrganizationSecret(ctx, tx, org, PurposeSigninProvider, row.ClientSecretKeyVersion, row.ClientSecret)
	if err != nil {
		return false, 0, err
	}
	sealed, version, err := k.SealOrganizationSecret(ctx, tx, org, PurposeSigninProvider, plain)
	if err != nil {
		return false, 0, err
	}
	n, err := q.ResealOrganizationSigninProvider(ctx, queries.ResealOrganizationSigninProviderParams{
		ClientSecret: sealed, ClientSecretKeyVersion: version, Organization: org.String(), ClientSecretSetAt: row.ClientSecretSetAt,
	})
	if err != nil || n == 0 {
		return false, 0, err
	}
	err = q.InsertOrganizationAuditEvent(ctx, resealAudit(org, version))
	return err == nil, version, err
}

// resealAudit is the row of the log of the organization (the vault imports no audit package: the host is the actor).
func resealAudit(org organization.ID, version int32) queries.InsertOrganizationAuditEventParams {
	return queries.InsertOrganizationAuditEventParams{
		OrganizationID: org.String(), ActorType: "host", ActorName: "organization key", Action: ResealAuditAction,
		ResourceType: "organization_signin_provider", ResourceID: org.String(), Outcome: "success", Detail: resealDetail(version),
	}
}

// ResealAuditAction is the audit action of a reseal of the client secret of a sign-in provider, in both logs.
const ResealAuditAction = "organization_signin_provider.reseal"

func resealDetail(version int32) string {
	return `{"key_version":` + strconv.Itoa(int(version)) + `}`
}

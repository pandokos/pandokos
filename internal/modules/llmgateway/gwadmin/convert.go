package gwadmin

import (
	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// credRow is the metadata of a credential: every row shape that sqlc generates for the
// statements of credentials has these members and no other, so each converts to it directly.
// The sealed secret is not among them and no statement of the admin role can return it.
type credRow = queries.PandokosProviderCredentialMetadatum

func credentialOut(r credRow) adminapi.Credential {
	return adminapi.Credential{
		ID: r.ID, TenantID: r.TenantID, Provider: r.Provider, Label: r.Label, Description: r.Description,
		Owner: adminapi.CredentialOwnerTenant, State: adminapi.CredentialState(r.State), IsDefault: r.IsDefault,
		Fingerprint: r.Fingerprint, Hint: r.Hint, BaseURL: r.BaseUrl, Private: r.Private, ExpiresAt: admin.UTCPtr(r.ExpiresAt), ValidatedAt: admin.UTCPtr(r.ValidatedAt), RotatedAt: admin.UTCPtr(r.RotatedAt),
		StateChangedAt: r.StateChangedAt.UTC(), StateChangedBy: adminapi.CredentialActor(r.StateChangedBy), StateReason: r.StateReason,
		CreatedAt: r.CreatedAt.UTC(),
	}
}

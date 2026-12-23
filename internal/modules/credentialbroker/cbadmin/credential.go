package cbadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// WriteConnectionCredential seals the credential of a connection under a new record, which replaces the stored one:
// an old ciphertext put back would not open.
func (s *Server) WriteConnectionCredential(ctx context.Context, in adminapi.WriteConnectionCredentialInput) (*adminapi.Connection, error) {
	value := secret.New(in.Body.Secret)
	var out *adminapi.Connection
	err := s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		c, err := ses.lock(ctx, in.Connection)
		if err != nil {
			return err
		}
		if c.ApplicationID != nil {
			return admin.InvalidState("scheme.type", "the secret of a connection of an application is the application's")
		}
		if err := schemeOf(c).CheckSecret(value); err != nil {
			return admin.FieldsError(fieldError(err))
		}
		record, err := ses.q.NewConnectionCredentialID(ctx)
		if err != nil {
			return err
		}
		sealed, err := s.o.Sealer.Seal(ctx, ses.tx, ses.tid, record, value)
		if err != nil {
			return err
		}
		replaced := true
		if _, err := ses.q.DeleteConnectionCredential(ctx, c.ID); admin.IsNoRowsErr(err) {
			replaced = false
		} else if err != nil {
			return err
		}
		if _, err := ses.q.InsertConnectionCredential(ctx, queries.InsertConnectionCredentialParams{
			TenantID: ses.tid.String(), ID: record, ConnectionID: c.ID, KeyVersion: sealed.KeyVersion, Sealed: sealed.Secret,
			Fingerprint: sealed.Fingerprint, Hint: sealed.Hint,
		}); err != nil {
			return err
		}
		// A new secret may repair what was refused: the next call asks for a token at once.
		if _, err := ses.q.ClearGrantFailure(ctx, c.ID); err != nil {
			return err
		}
		if out, err = ses.read(ctx, c); err != nil {
			return err
		}
		if err := admin.RecordDataKey(ctx, ses.tx, ses.tid, sealed); err != nil {
			return err
		}
		return ses.record(ctx, "connection_credential.write", c.ID, map[string]any{
			"name": c.Name, "fingerprint": sealed.Fingerprint, "hint": sealed.Hint, "key_version": sealed.KeyVersion, "replaced": replaced,
		})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeConnectionCredential deletes the stored credential of a connection.
func (s *Server) RevokeConnectionCredential(ctx context.Context, in adminapi.RevokeConnectionCredentialInput) (*adminapi.Connection, error) {
	var out *adminapi.Connection
	err := s.inTenant(ctx, in.Tenant, func(ctx context.Context, ses *session) error {
		c, err := ses.lock(ctx, in.Connection)
		if err != nil {
			return err
		}
		if c.ApplicationID != nil {
			return admin.InvalidState("scheme.type", "a connection of an application has no credential to revoke: revoke its consent")
		}
		revoked, err := ses.q.DeleteConnectionCredential(ctx, c.ID)
		if admin.IsNoRowsErr(err) {
			return admin.ErrInvalidState
		}
		if err != nil {
			return err
		}
		discarded, err := ses.q.DeleteConnectionGrant(ctx, c.ID)
		if err != nil {
			return err
		}
		if out, err = ses.read(ctx, c); err != nil {
			return err
		}
		detail := map[string]any{"name": c.Name, "fingerprint": revoked.Fingerprint}
		if discarded > 0 {
			detail["grant_discarded"] = true
		}
		return ses.record(ctx, "connection_credential.revoke", c.ID, detail)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

package vault

// The secrets of an organization that a module owns: one table, pandokos.organization_secret, sealed in the form of
// orgsecret.go with the record in the associated data.

import (
	"context"
	"errors"
	"strconv"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// recordPurpose is the purpose under which one record is sealed: "<module>/<purpose>#<record>", so the sealed
// value of one record does not open as another's.
// The record's identifier is taken only in the canonical form of a UUID, which is the form the database gives back.
func recordPurpose(purpose, id string) (string, error) {
	if _, err := tenant.ParseID(id); err != nil {
		return "", errOrganizationSecret
	}
	return purpose + "#" + id, nil
}

// PutOrganizationSecret seals plaintext under the active key of the organization of tx (an organization session)
// and inserts the record id, or replaces its sealed value. purpose is "<module>/<purpose>". The organization must
// have an active key (EnsureOrganizationKey, in a transaction of the platform, before).
func (k *Keyring) PutOrganizationSecret(ctx context.Context, tx store.Tx, org organization.ID, purpose, id string, plaintext secret.Secret) error {
	bound, err := recordPurpose(purpose, id)
	if err != nil {
		return &KeyringError{Organization: org, Step: "wrap", err: err}
	}
	sealed, version, err := k.SealOrganizationSecret(ctx, tx, org, bound, plaintext)
	if err != nil {
		return err
	}
	n, err := queries.New(tx).PutOrganizationSecretRecord(ctx, queries.PutOrganizationSecretRecordParams{
		Organization: org.String(), ID: id, Purpose: purpose, Sealed: sealed, KeyVersion: version,
	})
	if err != nil {
		return err
	}
	if n != 1 { // the record is of another purpose
		return &KeyringError{Organization: org, Version: version, Step: "wrap", err: errOrganizationSecret}
	}
	return nil
}

// OpenTenantOrganizationSecret opens a record, of the purpose given, of the organization of the tenant of tx (a
// tenant session). Which organization that is comes from the session in the database, never from the caller.
// Errors carry no detail, as the keyring's.
func (k *Keyring) OpenTenantOrganizationSecret(ctx context.Context, tx store.Tx, purpose, id string) (secret.Secret, error) {
	bound, err := recordPurpose(purpose, id)
	if err != nil {
		return secret.Secret{}, &KeyringError{Step: "load", err: err}
	}
	rows, err := queries.New(tx).TenantOrganizationSecret(ctx, queries.TenantOrganizationSecretParams{ID: id, Purpose: purpose})
	if err != nil {
		return secret.Secret{}, &KeyringError{Step: "load", err: err}
	}
	if len(rows) != 1 {
		return secret.Secret{}, &KeyringError{Step: "load", err: errOrganizationSecret}
	}
	return k.openRecord(ctx, tx, bound, OrganizationRecord{rows[0].OrganizationID, rows[0].KeyVersion, rows[0].Sealed})
}

// OrganizationRecord is a record as the database gave it to a tenant session, through
// pandokos.tenant_organization_secret.
type OrganizationRecord struct {
	OrganizationID string
	KeyVersion     int32
	Sealed         []byte
}

// OpenTenantOrganizationRecord is OpenTenantOrganizationSecret for a caller that read the record itself, so that
// it is of the same statement as what the caller reads with it. tx is the tenant session that read it.
func (k *Keyring) OpenTenantOrganizationRecord(ctx context.Context, tx store.Tx, purpose, id string, r OrganizationRecord) (secret.Secret, error) {
	bound, err := recordPurpose(purpose, id)
	if err != nil {
		return secret.Secret{}, &KeyringError{Step: "load", err: err}
	}
	return k.openRecord(ctx, tx, bound, r)
}

func (k *Keyring) openRecord(ctx context.Context, tx store.Tx, bound string, r OrganizationRecord) (secret.Secret, error) {
	version := r.KeyVersion
	kek, found, err := tenantKEK(ctx, tx, &version)
	if err != nil {
		return secret.Secret{}, &KeyringError{Version: version, Step: "load", err: err}
	}
	if !found || kek.org.String() != r.OrganizationID {
		return secret.Secret{}, &KeyringError{Version: version, Step: "load", err: ErrKeyVersionUnknown}
	}
	return k.openUnder(ctx, kek, bound, r.Sealed)
}

// RecordResealAuditAction is the audit action of a reseal of a secret that a module owns, in the organization's log.
const RecordResealAuditAction = "organization_secret.reseal"

// ResealOrganizationSecrets seals again the records of the organization of tx that are under another version than
// the active one, and records each in the organization's log; it returns how many it sealed. A record is guarded by
// the time its secret was set: one replaced meanwhile is left for the next pass. A record that does not open does
// not hold the others back.
func (k *Keyring) ResealOrganizationSecrets(ctx context.Context, tx store.Tx, org organization.ID) (int, error) {
	q := queries.New(tx)
	active, err := q.GetOrganizationSessionKEK(ctx, nil)
	if errors.Is(err, store.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	rows, err := q.ListStaleOrganizationSecrets(ctx, queries.ListStaleOrganizationSecretsParams{Organization: org.String(), KeyVersion: active.Version})
	if err != nil {
		return 0, err
	}
	n := 0
	var failed error
	for _, r := range rows {
		purpose, err := recordPurpose(r.Purpose, r.ID)
		if err != nil {
			return n, err
		}
		plain, err := k.OpenOrganizationSecret(ctx, tx, org, purpose, r.KeyVersion, r.Sealed)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		sealed, version, err := k.SealOrganizationSecret(ctx, tx, org, purpose, plain)
		if err != nil {
			return n, err
		}
		updated, err := q.ResealOrganizationSecretRecord(ctx, queries.ResealOrganizationSecretRecordParams{
			Sealed: sealed, KeyVersion: version, Organization: org.String(), ID: r.ID, SetAt: r.SetAt,
		})
		if err != nil {
			return n, err
		}
		if updated == 0 {
			continue
		}
		audit := resealAudit(org, version)
		audit.Action, audit.ResourceType, audit.ResourceID = RecordResealAuditAction, "organization_secret", r.ID
		audit.Detail = `{"key_version":` + strconv.Itoa(int(version)) + `,"purpose":"` + r.Purpose + `"}` // the purpose has the form its column checks
		if err := q.InsertOrganizationAuditEvent(ctx, audit); err != nil {
			return n, err
		}
		n++
	}
	return n, failed
}

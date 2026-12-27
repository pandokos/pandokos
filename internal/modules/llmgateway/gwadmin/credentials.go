package gwadmin

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/catalog"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/credentials"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/queries"
)

// Sprint 2.1, section 5.4: the credential operations of a tenant. The operations of the
// platform (tenant_credentials.go) share the functions below; they never seal a secret.
//
// Rules that hold for every function here:
//   - the secret of a request is a secret.Secret from the moment it is read, and is never put in
//     an error, a log line, a problem or an audit row;
//   - the provider is asked before the transaction is opened;
//   - the audit row is written in the transaction that changes the data;
//   - only the metadata view and metadata columns are read: the admin role cannot read the
//     sealed secret.

const (
	minSecretBytes = 8
	maxSecretBytes = 8192
	changedByTen   = "tenant"
	changedByPlat  = "platform"
)

// errUnknownProvider is the refusal of a credential that names a provider the catalogue does not hold.
var errUnknownProvider = &adminapi.FieldError{Field: "provider", Message: "must name a provider this installation supports"}

// checkProvider refuses a provider that is not in the catalogue. A disabled provider still
// accepts credentials. The catalogue is readable in every session.
func (s *server) checkProvider(ctx context.Context, tid tenant.ID, name string) (*adminapi.FieldError, error) {
	var known bool
	err := s.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
		_, err := queries.New(tx).GetProvider(ctx, name)
		switch {
		case err == nil:
			known = true
		case !admin.IsNoRowsErr(err):
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !known {
		return errUnknownProvider, nil
	}
	return nil, nil
}

// checkSecret applies the rules of the secret: 8 to 8192 bytes, no control character, no white
// space at either end. A message names the member and the rule, never the value.
func checkSecret(v string) *adminapi.FieldError {
	switch {
	case len(v) < minSecretBytes:
		return &adminapi.FieldError{Field: "secret", Message: "length must be at least 8 bytes"}
	case len(v) > maxSecretBytes:
		return &adminapi.FieldError{Field: "secret", Message: "length must be at most 8192 bytes"}
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return &adminapi.FieldError{Field: "secret", Message: "must not contain control characters"}
		}
	}
	if strings.TrimSpace(v) != v {
		return &adminapi.FieldError{Field: "secret", Message: "must not start or end with white space"}
	}
	return nil
}

// validationTarget returns the endpoint a credential of provider is presented to when the
// request asks for validation: the family and the enabled default endpoint of an enabled
// provider, read from the catalogue before any transaction of the write. The field error says
// that validation is not available (no validator, a disabled provider, no enabled default
// endpoint, a family without a validator); the error is a failure to read the catalogue.
func (s *server) validationTarget(ctx context.Context, provider string, validate bool) (*credentials.ValidationTarget, *adminapi.FieldError, error) {
	if !validate {
		return nil, nil, nil
	}
	unavailable := &adminapi.FieldError{Field: "validate", Message: "is not available for this provider"}
	if s.validator == nil {
		return nil, unavailable, nil
	}
	snap, err := catalog.LoadSnapshot(ctx, s.db)
	if err != nil {
		return nil, nil, err
	}
	prov, ok := snap.Provider(provider)
	if !ok || !prov.Enabled || !slices.Contains(credentials.ValidatorFamilies(), prov.Family) {
		return nil, unavailable, nil
	}
	ep, ok := snap.DefaultEndpoint(provider)
	if !ok {
		return nil, unavailable, nil
	}
	return &credentials.ValidationTarget{Family: prov.Family, BaseURL: ep.BaseURL, Private: ep.Private}, nil, nil
}

// validate presents the secret to the provider. It runs before any transaction is opened and
// logs one line with the outcome and the status; the response of the provider is never seen.
func (s *server) validate(ctx context.Context, provider string, t *credentials.ValidationTarget, sec secret.Secret) error {
	start := time.Now()
	verdict, status := s.validator.Validate(ctx, *t, sec)
	outcome := "unavailable"
	switch verdict {
	case credentials.Accepted:
		outcome = "accepted"
	case credentials.Rejected:
		outcome = "rejected"
	}
	s.log.Info("credential validation", "request_id", admin.RequestID(ctx), "provider", provider,
		"outcome", outcome, "upstream_status", status, "duration_ms", time.Since(start).Milliseconds())
	switch verdict {
	case credentials.Accepted:
		return nil
	case credentials.Rejected:
		return errCredentialRejected
	}
	return errValidationUnavailable
}

// validatedElsewhere reports whether the provider that accepted a secret was at another address than the one the
// credential was just written for: the catalogue changed in between, and the write is not made.
func validatedElsewhere(t *credentials.ValidationTarget, c credRow) bool {
	return t != nil && (t.BaseURL != c.BaseUrl || t.Private != c.Private)
}

// credentialSide is who a credential operation is made for: the tenant itself, the platform (any tenant, which
// must exist) or an organization (a tenant of its own, named under the organization of the path).
type credentialSide struct {
	platform     bool
	organization string
}

var (
	tenantSide   = credentialSide{}
	platformSide = credentialSide{platform: true}
)

// inTenant runs fn in a session of the tenant. For a platform operation it first verifies that
// the tenant exists; for an organization's, the database confirms that the tenant is the organization's, and
// otherwise the answer is the one for a tenant that does not exist.
func (s *server) inTenant(ctx context.Context, tid tenant.ID, side credentialSide, fn func(ctx context.Context, tx store.Tx, q *queries.Queries) error) error {
	if side.organization != "" {
		return s.InOrganizationTenantPath(ctx, side.organization, tid.String(), func(ctx context.Context, tx store.Tx, _ *kqueries.Queries, _ tenant.ID) error {
			return fn(ctx, tx, queries.New(tx))
		})
	}
	return s.db.WithTenant(ctx, tid, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		if side.platform {
			if _, err := kqueries.New(tx).GetTenant(ctx, tid.String()); err != nil {
				if admin.IsNoRowsErr(err) {
					return admin.ErrNotFound
				}
				return err
			}
		}
		return fn(ctx, tx, q)
	})
}

// recordCredential writes the audit row of an operation on a credential.
func recordCredential(ctx context.Context, tx store.Tx, tid tenant.ID, action, id, reason string, detail map[string]any) error {
	return audit.RecordTenant(ctx, tx, tid, audit.Event{Actor: audit.ActorOf(admin.PrincipalOf(ctx)), Action: action, ResourceType: "credential", ResourceID: id,
		Outcome: "success", RequestID: admin.RequestID(ctx), Reason: reason, Detail: detail})
}

// identity is the part of the detail that tells which credential a row is about.
func identity(c queries.LockCredentialRow) map[string]any {
	return map[string]any{"provider": c.Provider, "label": c.Label, "fingerprint": c.Fingerprint}
}

// listQuery is what the two list operations have in common.
type listQuery struct {
	sort            adminapi.Sort
	cursor          string
	limit           int
	state, provider string
}

func (s *server) listCredentials(ctx context.Context, tid tenant.ID, side credentialSide, lq listQuery) (*adminapi.CredentialList, error) {
	sortBy := string(lq.sort)
	if sortBy == "" {
		sortBy = "created_at"
	}
	after, _, id, err := admin.DecodeCursor(lq.cursor, sortBy)
	if err != nil {
		return nil, err
	}
	limit, ask := admin.LimitOf(lq.limit)
	var rows []queries.PandokosProviderCredentialMetadatum
	err = s.inTenant(ctx, tid, side, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		rows, err = q.ListCredentials(ctx, queries.ListCredentialsParams{
			State: lq.state, Provider: lq.provider, After: after, Sort: sortBy, AfterID: admin.AfterID(after, id), PageSize: ask,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := &adminapi.CredentialList{Items: []adminapi.Credential{}}
	for i, r := range rows {
		if i == limit {
			out.NextCursor = admin.EncodeCursor(sortBy, "", rows[limit-1].ID)
			break
		}
		out.Items = append(out.Items, credentialOut(r))
	}
	return out, nil
}

func (s *server) getCredential(ctx context.Context, tid tenant.ID, side credentialSide, id string) (*adminapi.Credential, error) {
	var row credRow
	err := s.inTenant(ctx, tid, side, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		row, err = q.GetCredential(ctx, id)
		return err
	})
	if admin.IsNoRowsErr(err) {
		return nil, admin.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	o := credentialOut(row)
	return &o, nil
}

// ListCredentials lists the credentials of a tenant.
func (s *server) ListCredentials(ctx context.Context, in adminapi.ListCredentialsInput) (*adminapi.CredentialList, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.listCredentials(ctx, tid, tenantSide, listQuery{in.Sort, in.Cursor, in.Limit, string(in.State), in.Provider})
}

// GetCredential reads the metadata of a credential.
func (s *server) GetCredential(ctx context.Context, in adminapi.GetCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.getCredential(ctx, tid, tenantSide, in.Credential)
}

// CreateCredential registers a provider credential: the secret is sealed under the data key of
// the tenant and the first credential of a provider becomes its default.
func (s *server) CreateCredential(ctx context.Context, in adminapi.CreateCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	b := in.Body
	v, verr, err := s.validationTarget(ctx, b.Provider, b.ValidateAtWrite)
	if err != nil {
		return nil, err
	}
	perr, err := s.checkProvider(ctx, tid, b.Provider)
	if err != nil {
		return nil, err
	}
	if err := admin.FieldsError(perr, checkSecret(b.Secret), verr); err != nil {
		return nil, err
	}
	sec := secret.New(b.Secret)
	if v != nil {
		if err := s.validate(ctx, b.Provider, v, sec); err != nil {
			return nil, err
		}
	}
	var out credRow
	for attempt := 0; ; attempt++ {
		err = s.inTenant(ctx, tid, tenantSide, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
			id, err := q.NewCredentialID(ctx)
			if err != nil {
				return err
			}
			sealed, err := s.sealer.Seal(ctx, tx, tid, id, sec)
			if err != nil {
				return err
			}
			row, err := q.CreateCredential(ctx, queries.CreateCredentialParams{
				TenantID: tid.String(), ID: id, Provider: b.Provider, Label: b.Label, Description: b.Description,
				KeyVersion: sealed.KeyVersion, Secret: sealed.Secret, Fingerprint: sealed.Fingerprint, Hint: sealed.Hint,
				ExpiresAt: admin.UTCPtr(b.ExpiresAt), Validated: v != nil,
			})
			if err != nil {
				return err
			}
			out = credRow(row)
			if validatedElsewhere(v, out) {
				return errValidationUnavailable
			}
			if err := admin.RecordDataKey(ctx, tx, tid, sealed); err != nil {
				return err
			}
			detail := map[string]any{"provider": row.Provider, "label": row.Label, "fingerprint": row.Fingerprint, "hint": row.Hint,
				"is_default": row.IsDefault, "validated": row.ValidatedAt != nil}
			if row.ExpiresAt != nil {
				detail["expires_at"] = admin.FmtTime(row.ExpiresAt)
			}
			return recordCredential(ctx, tx, tid, "credential.create", row.ID, "", detail)
		})
		if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" {
			switch {
			case name == "provider_credential_label_key":
				return nil, admin.ErrConflict
			case name == "provider_credential_default_key" && attempt == 0:
				continue // two first credentials of a provider at once: the loser retries as a non-default
			}
		}
		if kind, name, ok := store.ConstraintViolation(err); ok && kind == "foreign_key" && name == "provider_credential_provider_fkey" {
			// The provider was deleted between the check and the insert.
			return nil, admin.FieldsError(errUnknownProvider)
		}
		if err != nil {
			return nil, err
		}
		o := credentialOut(out)
		return &o, nil
	}
}

// UpdateCredential changes the label, the description and the expiry.
func (s *server) UpdateCredential(ctx context.Context, in adminapi.UpdateCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	b := in.Body
	if !b.Label.Set && !b.Description.Set && !b.ExpiresAt.Set {
		return nil, admin.Invalid("body", "must change at least one member")
	}
	var out credRow
	err = s.inTenant(ctx, tid, tenantSide, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		if _, err := q.LockCredential(ctx, in.Credential); err != nil {
			if admin.IsNoRowsErr(err) {
				return admin.ErrNotFound
			}
			return err
		}
		cur, err := q.GetCredential(ctx, in.Credential)
		if err != nil {
			return err
		}
		detail := map[string]any{}
		par := queries.UpdateCredentialParams{ID: cur.ID}
		if b.Label.Set && b.Label.Value != cur.Label {
			par.SetLabel, par.Label = true, b.Label.Value
			detail["label"] = admin.Change(cur.Label, b.Label.Value)
		}
		if b.Description.Set && b.Description.Value != cur.Description {
			par.SetDescription, par.Description = true, b.Description.Value
			detail["description"] = admin.Change(cur.Description, b.Description.Value)
		}
		if b.ExpiresAt.Set {
			var want *time.Time
			if !b.ExpiresAt.Null {
				u := b.ExpiresAt.Value.UTC()
				want = &u
			}
			if !admin.SameTime(want, cur.ExpiresAt) {
				par.SetExpiresAt, par.ExpiresAt = true, want
				detail["expires_at"] = admin.Change(admin.FmtTime(cur.ExpiresAt), admin.FmtTime(want))
			}
		}
		if len(detail) == 0 {
			out = cur
			return nil
		}
		row, err := q.UpdateCredential(ctx, par)
		if err != nil {
			return err
		}
		out = credRow(row)
		return recordCredential(ctx, tx, tid, "credential.update", cur.ID, "", detail)
	})
	if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" && name == "provider_credential_label_key" {
		return nil, admin.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	o := credentialOut(out)
	return &o, nil
}

// ReplaceCredentialSecret seals a new secret for an existing credential. The ID of the
// credential, and so the pins of the keys, stay.
func (s *server) ReplaceCredentialSecret(ctx context.Context, in adminapi.ReplaceCredentialSecretInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	b := in.Body
	if err := admin.FieldsError(checkSecret(b.Secret)); err != nil {
		return nil, err
	}
	// The provider of the credential picks the validator: a short read, no transaction stays open.
	var cur credRow
	if err := s.inTenant(ctx, tid, tenantSide, func(ctx context.Context, _ store.Tx, q *queries.Queries) error {
		var err error
		cur, err = q.GetCredential(ctx, in.Credential)
		return err
	}); err != nil {
		if admin.IsNoRowsErr(err) {
			return nil, admin.ErrNotFound
		}
		return nil, err
	}
	v, verr, err := s.validationTarget(ctx, cur.Provider, b.ValidateAtWrite)
	if err != nil {
		return nil, err
	}
	if err := admin.FieldsError(verr); err != nil {
		return nil, err
	}
	if cur.State == "revoked" {
		return nil, admin.ErrInvalidState
	}
	sec := secret.New(b.Secret)
	if v != nil {
		if err := s.validate(ctx, cur.Provider, v, sec); err != nil {
			return nil, err
		}
	}
	var out credRow
	err = s.inTenant(ctx, tid, tenantSide, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		lock, err := q.LockCredential(ctx, in.Credential)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		if lock.State == "revoked" {
			return admin.ErrInvalidState
		}
		sealed, err := s.sealer.Seal(ctx, tx, tid, lock.ID, sec)
		if err != nil {
			return err
		}
		row, err := q.ReplaceCredentialSecret(ctx, queries.ReplaceCredentialSecretParams{
			KeyVersion: sealed.KeyVersion, Secret: sealed.Secret, Fingerprint: sealed.Fingerprint, Hint: sealed.Hint,
			ExpiresAt: admin.UTCPtr(b.ExpiresAt), Validated: v != nil, ID: lock.ID,
		})
		if err != nil {
			return err
		}
		out = credRow(row)
		if validatedElsewhere(v, out) {
			return errValidationUnavailable
		}
		if err := admin.RecordDataKey(ctx, tx, tid, sealed); err != nil {
			return err
		}
		return recordCredential(ctx, tx, tid, "credential.rotate", lock.ID, "", map[string]any{
			"provider": lock.Provider, "label": lock.Label, "fingerprint": admin.Change(lock.Fingerprint, row.Fingerprint),
			"hint": row.Hint, "validated": row.ValidatedAt != nil,
		})
	})
	if err != nil {
		return nil, err
	}
	o := credentialOut(out)
	return &o, nil
}

// changeState is the state machine of section 5.4, shared by the tenant verbs and the two
// platform ones. The row is locked first; an operation that changes nothing writes no audit row.
func (s *server) changeState(ctx context.Context, tid tenant.ID, side credentialSide, id, verb, reason string) (*adminapi.Credential, error) {
	changedBy := changedByTen
	if side != tenantSide {
		changedBy = changedByPlat
	}
	var out credRow
	err := s.inTenant(ctx, tid, side, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		lock, err := q.LockCredential(ctx, id)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		var to string
		switch verb {
		case "disable":
			to = "disabled"
		case "enable":
			to = "active"
		default:
			to = "revoked"
		}
		switch lock.State {
		case to:
			// Nothing to change.
		case "revoked":
			return admin.ErrInvalidState
		default:
			row, err := q.SetCredentialState(ctx, queries.SetCredentialStateParams{State: to, ChangedBy: changedBy, Reason: reason, ID: lock.ID})
			if err != nil {
				return err
			}
			out = credRow(row)
			return recordCredential(ctx, tx, tid, "credential."+verb, lock.ID, reason, identity(lock))
		}
		out, err = q.GetCredential(ctx, lock.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	o := credentialOut(out)
	return &o, nil
}

// DisableCredential disables a credential: it stays, it is not used.
func (s *server) DisableCredential(ctx context.Context, in adminapi.DisableCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.changeState(ctx, tid, tenantSide, in.Credential, "disable", in.Body.Reason)
}

// EnableCredential enables a disabled credential, whoever disabled it.
func (s *server) EnableCredential(ctx context.Context, in adminapi.EnableCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.changeState(ctx, tid, tenantSide, in.Credential, "enable", in.Body.Reason)
}

// RevokeCredential revokes a credential: final, and the sealed secret is destroyed.
func (s *server) RevokeCredential(ctx context.Context, in adminapi.RevokeCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	return s.changeState(ctx, tid, tenantSide, in.Credential, "revoke", in.Body.Reason)
}

// SetDefaultCredential makes a credential the default of its provider.
func (s *server) SetDefaultCredential(ctx context.Context, in adminapi.SetDefaultCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	var out credRow
	for attempt := 0; ; attempt++ {
		err = s.inTenant(ctx, tid, tenantSide, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
			lock, err := q.LockCredential(ctx, in.Credential)
			if admin.IsNoRowsErr(err) {
				return admin.ErrNotFound
			}
			if err != nil {
				return err
			}
			if lock.State == "revoked" {
				return admin.ErrInvalidState
			}
			if lock.IsDefault {
				out, err = q.GetCredential(ctx, lock.ID)
				return err
			}
			previous, err := q.ClearDefaultCredential(ctx, lock.Provider)
			if err != nil && !admin.IsNoRowsErr(err) {
				return err
			}
			row, err := q.SetDefaultCredential(ctx, lock.ID)
			if err != nil {
				return err
			}
			out = credRow(row)
			detail := identity(lock)
			delete(detail, "fingerprint")
			detail["previous"] = previous
			return recordCredential(ctx, tx, tid, "credential.set_default", lock.ID, in.Body.Reason, detail)
		})
		if kind, name, ok := store.ConstraintViolation(err); ok && kind == "unique" && name == "provider_credential_default_key" && attempt == 0 {
			continue // another default was set at the same moment
		}
		if err != nil {
			return nil, err
		}
		o := credentialOut(out)
		return &o, nil
	}
}

// DeleteCredential removes a credential and returns its metadata as it was. It is refused
// while a key that can still be used is pinned to it, and while it is the default and another
// credential of the provider is not revoked.
func (s *server) DeleteCredential(ctx context.Context, in adminapi.DeleteCredentialInput) (*adminapi.Credential, error) {
	tid, err := admin.TenantID(in.Tenant)
	if err != nil {
		return nil, err
	}
	var out credRow
	err = s.inTenant(ctx, tid, tenantSide, func(ctx context.Context, tx store.Tx, q *queries.Queries) error {
		lock, err := q.LockCredential(ctx, in.Credential)
		if admin.IsNoRowsErr(err) {
			return admin.ErrNotFound
		}
		if err != nil {
			return err
		}
		usable, err := kqueries.New(tx).CountUsablePins(ctx, lock.ID)
		if err != nil {
			return err
		}
		if usable > 0 {
			return admin.ErrInvalidState
		}
		if lock.IsDefault {
			others, err := q.CountOtherCredentials(ctx, queries.CountOtherCredentialsParams{Provider: lock.Provider, ID: lock.ID})
			if err != nil {
				return err
			}
			if others > 0 {
				return admin.ErrInvalidState
			}
		}
		pins, err := countPins(ctx, kqueries.New(tx), lock.ID)
		if err != nil {
			return err
		}
		out, err = q.GetCredential(ctx, lock.ID)
		if err != nil {
			return err
		}
		n, err := q.DeleteCredential(ctx, lock.ID)
		if err != nil {
			return err
		}
		if n == 0 {
			return admin.ErrNotFound
		}
		detail := identity(lock)
		detail["state"] = out.State
		detail["cleared_pins"] = pins
		return recordCredential(ctx, tx, tid, "credential.delete", lock.ID, "", detail)
	})
	if err != nil {
		return nil, err
	}
	o := credentialOut(out)
	return &o, nil
}

// countPins counts the keys of the tenant pinned to a credential, whatever their state: the
// ones that are revoked or expired lose the pin when the credential is deleted. It pages
// through the keys of the tenant, which is rare enough for a deletion.
func countPins(ctx context.Context, kq *kqueries.Queries, credentialID string) (int, error) {
	const page = 200
	n, after, afterID := 0, false, "00000000-0000-0000-0000-000000000000"
	for {
		rows, err := kq.ListVirtualKeys(ctx, kqueries.ListVirtualKeysParams{
			ServiceAccountID: "00000000-0000-0000-0000-000000000000", After: after, Sort: "created_at", AfterID: afterID, PageSize: page,
		})
		if err != nil {
			return 0, err
		}
		for _, k := range rows {
			if k.CredentialID != nil && *k.CredentialID == credentialID {
				n++
			}
		}
		if len(rows) < page {
			return n, nil
		}
		after, afterID = true, rows[len(rows)-1].ID
	}
}

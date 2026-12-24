package psstore

// The export of the text of protected calls: what a tenant writes, the destination that an organization gives its
// tenants, and what the gateway reads of both. A header is a secret: those of a tenant are sealed under its data
// key in a domain of their own, those of an organization under its key, and only the gateway opens them.

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/secret"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/kernel/vault"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/queries"
)

// organizationHeaders is the purpose of the secret of an organization that holds the headers of its destination.
const organizationHeaders = "pseudonymization/export-headers"

// headersDomain is the key domain of the headers of a tenant.
func headersDomain() (vault.Domain, error) {
	return vault.NewDomain("pseudonymization", "export-headers")
}

// Export is the export of a tenant as the administration shows it. It holds no header.
type Export struct {
	Enabled bool
	// Endpoint is the tenant's own destination, "" for none.
	Endpoint   string
	HeadersSet bool
	// OrganizationEndpoint is the destination of the tenant's organization, used when the tenant has none.
	OrganizationEndpoint string
	// HeadersReplaced says, in the answer of a change, that the change wrote or removed the headers.
	HeadersReplaced bool
	// Sealed is what sealing them made; its DataKeyCreated asks for a row of the audit log.
	Sealed vault.Sealed
}

// ExportChange holds the members of the export that change: a nil one stays. An empty endpoint removes the
// destination and its headers; an empty set of headers removes them.
type ExportChange struct {
	Enabled  *bool
	Endpoint *string
	Headers  *map[string]string
}

// ExportError is a change of the export that its state does not allow. It names a member and holds no value.
type ExportError struct{ Member, Why string }

// Error says which member and why.
func (e *ExportError) Error() string { return "psstore: export " + e.Member + " " + e.Why }

// Unwrap reports ErrInvalidState.
func (e *ExportError) Unwrap() error { return ErrInvalidState }

const (
	whyMoved    = "are required again, or an empty set, when the endpoint changes"
	whyOrphan   = "need an endpoint of the same level"
	whyNowhere  = "needs an endpoint, of the tenant or of its organization"
	whyRequired = "is required when the destination is set for the first time"
)

// apply gives the export after the change, or why it is refused.
func (c ExportChange) apply(before Export) (Export, error) {
	after := before
	after.HeadersReplaced, after.Sealed = false, vault.Sealed{}
	if c.Enabled != nil {
		after.Enabled = *c.Enabled
	}
	if c.Endpoint != nil {
		after.Endpoint = *c.Endpoint
	}
	moved := after.Endpoint != before.Endpoint
	switch {
	case c.Headers != nil:
		if len(*c.Headers) > 0 && after.Endpoint == "" {
			return Export{}, &ExportError{"headers", whyOrphan}
		}
		after.HeadersSet, after.HeadersReplaced = len(*c.Headers) > 0, len(*c.Headers) > 0 || before.HeadersSet
	case moved && before.HeadersSet:
		// Stored headers never follow to another address.
		if after.Endpoint != "" {
			return Export{}, &ExportError{"headers", whyMoved}
		}
		after.HeadersSet, after.HeadersReplaced = false, true
	}
	if after.Enabled && after.Endpoint == "" && after.OrganizationEndpoint == "" && (!before.Enabled || moved) {
		return Export{}, &ExportError{"enabled", whyNowhere}
	}
	return after, nil
}

// changed reports whether after differs from before in what is stored.
func (after Export) changed(before Export) bool {
	return after.Enabled != before.Enabled || after.Endpoint != before.Endpoint || after.HeadersReplaced
}

func exportOf(r queries.GetExportSettingsRow) Export {
	return Export{Enabled: deref(r.ExportEnabled), Endpoint: deref(r.ExportEndpoint), HeadersSet: r.HeadersSet,
		OrganizationEndpoint: deref(r.OrganizationEndpoint)}
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// writeExport writes the export of the tenant of tx, whose settings row is locked.
func (s *Store) writeExport(ctx context.Context, tx store.Tx, t tenant.ID, c ExportChange, after *Export) error {
	q := queries.New(tx)
	if !after.HeadersReplaced {
		return q.UpdateExport(ctx, queries.UpdateExportParams{Enabled: after.Enabled, Endpoint: nilIfEmpty(after.Endpoint)})
	}
	p := queries.UpdateExportAndHeadersParams{Enabled: after.Enabled, Endpoint: nilIfEmpty(after.Endpoint)}
	if after.HeadersSet {
		if s.exportSealer == nil {
			return s.keysErr
		}
		plain, err := json.Marshal(*c.Headers)
		if err != nil {
			return errors.New("psstore: the headers cannot be written")
		}
		sealed, err := s.exportSealer.Seal(ctx, tx, t, t.String(), secret.New(string(plain)))
		clear(plain)
		if err != nil {
			return err
		}
		after.Sealed = sealed
		p.Headers, p.KeyVersion = sealed.Secret, &sealed.KeyVersion
	}
	return q.UpdateExportAndHeaders(ctx, p)
}

// headersOf reads the headers that were sealed; it says nothing of what it cannot read.
func headersOf(plain secret.Secret) (map[string]string, error) {
	var out map[string]string
	if err := json.Unmarshal([]byte(plain.Reveal()), &out); err != nil {
		return nil, ErrIntegrity
	}
	if len(out) == 0 {
		return nil, nil
	}
	return maps.Clone(out), nil
}

// ExportSettings is where the gateway sends the text of the protected calls of a tenant, ready to use: the
// tenant's own destination with its headers, or that of its organization with the organization's. When the tenant
// did not turn the export on, or there is no destination, enabled is false and the rest is empty. The caller keeps
// the answer; a change of it is told by the notification "pseudonymization:<tenant>". No error holds a header.
func (s *Store) ExportSettings(ctx context.Context, t tenant.ID) (enabled bool, endpoint string, headers map[string]string, err error) {
	var sealed []byte
	var version int32
	err = s.db.WithTenant(ctx, t, func(ctx context.Context, tx store.Tx) error {
		row, err := queries.New(tx).GetExport(ctx)
		if err != nil || !deref(row.ExportEnabled) {
			return err
		}
		if at := deref(row.ExportEndpoint); at != "" {
			endpoint, sealed, version = at, row.ExportHeaders, deref(row.ExportHeadersKeyVersion)
			return nil
		}
		endpoint = deref(row.OrganizationEndpoint)
		if !deref(row.OrganizationHeadersSet) {
			return nil
		}
		if s.keys == nil {
			return s.keysErr
		}
		// The record came with the address: read apart, a write between the two would send the headers of one
		// destination to another.
		plain, err := s.keys.OpenTenantOrganizationRecord(ctx, tx, organizationHeaders, row.OrganizationRecord.String(),
			vault.OrganizationRecord{OrganizationID: row.RecordOrganization, KeyVersion: row.RecordKeyVersion, Sealed: row.RecordSealed})
		if err != nil {
			return err
		}
		headers, err = headersOf(plain)
		return err
	})
	if err != nil {
		return false, "", nil, translate(err)
	}
	if endpoint == "" {
		return false, "", nil, nil
	}
	if sealed != nil {
		if s.exportUnsealer == nil {
			return false, "", nil, s.keysErr
		}
		plain, err := s.exportUnsealer.Unseal(ctx, t, t.String(), version, sealed)
		if err != nil {
			return false, "", nil, err
		}
		if headers, err = headersOf(plain); err != nil {
			return false, "", nil, err
		}
	}
	return true, endpoint, headers, nil
}

// Destination is where an organization sends the text of the protected calls of its tenants. It holds no header.
type Destination struct {
	Endpoint   string
	HeadersSet bool
	UpdatedAt  time.Time
}

// DestinationChange sets the destination of an organization. Headers nil keeps them, which a change of the
// endpoint does not allow while there are any.
type DestinationChange struct {
	Endpoint string
	Headers  *map[string]string
}

// OrganizationExport reads the destination of an organization, ErrNotFound when it has none.
func (s *Store) OrganizationExport(ctx context.Context, org organization.ID) (out Destination, err error) {
	err = s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		row, err := queries.New(tx).GetOrganizationExport(ctx)
		if errors.Is(err, store.ErrNoRows) {
			return ErrNotFound
		}
		out = Destination{Endpoint: row.Endpoint, HeadersSet: row.HeadersSet, UpdatedAt: row.UpdatedAt}
		return err
	})
	return out, translate(err)
}

// PutOrganizationExport sets the destination of an organization. A change that changes nothing writes nothing and
// does not call audit; before is empty for a destination set for the first time.
func (s *Store) PutOrganizationExport(ctx context.Context, org organization.ID, c DestinationChange,
	audit func(ctx context.Context, tx store.Tx, before, after Destination) error,
) (out Destination, err error) {
	if s.keys == nil {
		return Destination{}, s.keysErr
	}
	// Before the work transaction: the key of the organization is made in a transaction of its own.
	if err := s.keys.EnsureOrganizationKey(ctx, org); err != nil {
		return Destination{}, err
	}
	err = s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		cur, err := q.LockOrganizationExport(ctx)
		created := errors.Is(err, store.ErrNoRows)
		if err != nil && !created {
			return err
		}
		before := Destination{Endpoint: cur.Endpoint, HeadersSet: cur.HeadersSet, UpdatedAt: cur.UpdatedAt}
		after := Destination{Endpoint: c.Endpoint, HeadersSet: before.HeadersSet}
		switch {
		case c.Endpoint == "":
			return &ExportError{"endpoint", whyRequired}
		case c.Headers != nil:
			after.HeadersSet = len(*c.Headers) > 0
		case before.HeadersSet && before.Endpoint != c.Endpoint:
			return &ExportError{"headers", whyMoved}
		}
		if !created && before.Endpoint == after.Endpoint && c.Headers == nil {
			out = before
			return nil
		}
		id := cur.ID
		if created {
			if id, err = q.NewOrganizationExportID(ctx); err != nil {
				return err
			}
		}
		if created || c.Headers != nil {
			headers := map[string]string{}
			if c.Headers != nil {
				headers = *c.Headers
			}
			plain, err := json.Marshal(headers)
			if err != nil {
				return errors.New("psstore: the headers cannot be written")
			}
			err = s.keys.PutOrganizationSecret(ctx, tx, org, organizationHeaders, id.String(), secret.New(string(plain)))
			clear(plain)
			if err != nil {
				return err
			}
		}
		if created {
			after.UpdatedAt, err = q.InsertOrganizationExport(ctx, queries.InsertOrganizationExportParams{
				OrganizationID: uuidOf(org.String()), ID: id, Endpoint: after.Endpoint, HeadersSet: after.HeadersSet})
		} else {
			after.UpdatedAt, err = q.UpdateOrganizationExport(ctx, queries.UpdateOrganizationExportParams{
				Endpoint: after.Endpoint, HeadersSet: after.HeadersSet})
		}
		if err != nil {
			return err
		}
		out = after
		if audit != nil {
			return audit(ctx, tx, before, after)
		}
		return nil
	})
	if err != nil {
		return Destination{}, translate(err)
	}
	return out, nil
}

// DeleteOrganizationExport removes the destination of an organization and its headers, ErrNotFound when there is
// none. The answer is the destination as it was.
func (s *Store) DeleteOrganizationExport(ctx context.Context, org organization.ID,
	audit func(ctx context.Context, tx store.Tx, had Destination) error,
) (out Destination, err error) {
	err = s.db.WithOrganization(ctx, org, func(ctx context.Context, tx store.Tx) error {
		cur, err := queries.New(tx).LockOrganizationExport(ctx)
		if errors.Is(err, store.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		out = Destination{Endpoint: cur.Endpoint, HeadersSet: cur.HeadersSet, UpdatedAt: cur.UpdatedAt}
		// The record of the headers takes the row with it.
		n, err := kqueries.New(tx).DeleteOrganizationSecretRecord(ctx, kqueries.DeleteOrganizationSecretRecordParams{
			Organization: org.String(), ID: cur.ID.String(), Purpose: organizationHeaders})
		if err == nil && n != 1 {
			err = ErrNotFound
		}
		if err == nil && audit != nil {
			err = audit(ctx, tx, out)
		}
		return err
	})
	if err != nil {
		return Destination{}, translate(err)
	}
	return out, nil
}

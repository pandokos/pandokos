package admin

import (
	"context"
	"maps"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// Part is what one module brings to the administration API: its operations and its hooks (sprint 14.3,
// section 5.5). The kernel serves the operations of every part and calls their hooks in the order of the
// list; a part with no hook of a kind leaves it nil.
type Part struct {
	Owner  string
	Routes adminapi.Routes
	Hooks  Hooks
}

// Hooks are the points where the kernel's own operations ask a module. A nil function means nothing to do.
type Hooks struct {
	// CheckVirtualKey runs in the transaction that issues a virtual key: what the key says about the
	// module's resources (the pinned credential, the models) is valid, or a kit error.
	CheckVirtualKey func(ctx context.Context, tx store.Tx, id tenant.ID, credentialID string, models []string) error
	// VirtualKeyDetail adds to the detail of the audit record of a new key what the module knows about it.
	VirtualKeyDetail func(ctx context.Context, tx store.Tx, detail map[string]any, models []string) error
	// SubjectRemoving runs first in the transaction that revokes a virtual key or deletes a subject mapping or
	// a token issuer, before the kernel reads or changes anything: a module takes there the locks that keep
	// its own operations from creating something for the subject meanwhile, in the order they take them.
	SubjectRemoving func(ctx context.Context, tx store.Tx) error
	// SubjectRemoved runs in the transaction that revokes a virtual key or deletes a subject mapping or a
	// token issuer; what it returns is merged into the detail of the audit record of the removal.
	SubjectRemoved func(ctx context.Context, tx store.Tx, r SubjectRemoval) (detail map[string]any, err error)
}

// SubjectRemoval says which subject was removed: Cause is key_revoked, subject_mapping_deleted or
// token_issuer_deleted, and CauseID the identifier of the key, the mapping or the issuer.
type SubjectRemoval struct {
	Cause    string
	CauseID  string
	TenantID tenant.ID
	// Reason is the reason of the request that removed the subject, empty when it carries none.
	Reason string
}

// The causes of a removal, the values of SubjectRemoval.Cause.
const (
	CauseKeyRevoked         = "key_revoked"
	CauseMappingDeleted     = "subject_mapping_deleted"
	CauseTokenIssuerDeleted = "token_issuer_deleted"
)

// Zones is the calendar the kernel needs for the time zone of a tenant: a port the kernel declares.
type Zones interface {
	// Canonical returns the name of the zone, or an error when it is unknown.
	Canonical(zone string) (string, error)
	// NextChange returns when a change of zone takes effect.
	NextChange(inForce string, now time.Time) (time.Time, error)
}

// checkVirtualKey asks every part whether what the key says about its resources is valid; the first error wins.
func (s *server) checkVirtualKey(ctx context.Context, tx store.Tx, id tenant.ID, credentialID string, models []string) error {
	for _, h := range s.hooks {
		if h.CheckVirtualKey == nil {
			continue
		}
		if err := h.CheckVirtualKey(ctx, tx, id, credentialID, models); err != nil {
			return err
		}
	}
	return nil
}

// virtualKeyDetail lets every part add what it knows about a new key to the detail of its audit record.
func (s *server) virtualKeyDetail(ctx context.Context, tx store.Tx, detail map[string]any, models []string) error {
	for _, h := range s.hooks {
		if h.VirtualKeyDetail == nil {
			continue
		}
		if err := h.VirtualKeyDetail(ctx, tx, detail, models); err != nil {
			return err
		}
	}
	return nil
}

// subjectRemoving lets every part take its locks before a subject is removed; the first error wins.
func (s *server) subjectRemoving(ctx context.Context, tx store.Tx) error {
	for _, h := range s.hooks {
		if h.SubjectRemoving == nil {
			continue
		}
		if err := h.SubjectRemoving(ctx, tx); err != nil {
			return err
		}
	}
	return nil
}

// subjectRemoved tells every part that a subject is being removed and returns what they say, merged in order
// into one detail for the audit record of the removal; the first error wins.
func (s *server) subjectRemoved(ctx context.Context, tx store.Tx, r SubjectRemoval) (map[string]any, error) {
	merged := map[string]any{}
	for _, h := range s.hooks {
		if h.SubjectRemoved == nil {
			continue
		}
		detail, err := h.SubjectRemoved(ctx, tx, r)
		if err != nil {
			return nil, err
		}
		maps.Copy(merged, detail)
	}
	return merged, nil
}

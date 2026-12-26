package vault

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The actions of the platform's log for the transit key of an organization.
const (
	actionTransitCreate  = "organization_kek.transit_create"
	actionTransitAdopt   = "organization_kek.transit_adopt" // the service had the key before this installation recorded it
	actionTransitDestroy = "organization_kek.transit_destroy"
)

// IsOrganizationTransitForm reports whether a wrapped organization key is in the form 0x05 (its first byte).
func IsOrganizationTransitForm(wrapped []byte) bool {
	return len(wrapped) > 0 && wrapped[0] == FormatOrganizationTransit
}

// organizationKeyForm is the form an organization key has when it is up to date: 0x05 with a service for the keys of
// organizations, else the form of the installation's provider.
func (k *Keyring) organizationKeyForm() byte {
	switch {
	case k.orgKeys != nil:
		return FormatOrganizationTransit
	case k.p.Name() == providerTransit:
		return transitWrapFormat
	}
	return wrapFormat
}

// namedOpener is a provider that opens the form 0x05 by the name of the key, without the setting that makes it wrap
// in that form.
type namedOpener interface {
	unwrapNamed(ctx context.Context, name string, wrapped, aad []byte) ([]byte, error)
}

// unwrapNamed sends the call to the transit provider, if the router has one.
func (r *Router) unwrapNamed(ctx context.Context, name string, wrapped, aad []byte) ([]byte, error) {
	if o, ok := r.byName[providerTransit].(namedOpener); ok {
		return o.unwrapNamed(ctx, name, wrapped, aad)
	}
	return nil, ErrKeyVersionUnknown
}

// wrapOrganizationKey wraps an organization key as the setting says. With a service it makes the transit key of the
// organization when the service has none, records the key and audits it in tx the first time (as created, or as
// adopted when the service had it already), wraps with it and returns the
// installation's active version as the label: kek_version keeps naming the generation the row was last wrapped in.
// The key is made in the service before the row is committed: a row that fails to commit leaves a key that the next
// call finds. tx is a platform transaction.
func (k *Keyring) wrapOrganizationKey(ctx context.Context, tx store.Tx, org organization.ID, key, aad []byte) (string, []byte, error) {
	if k.orgKeys == nil {
		return k.p.Wrap(ctx, key, aad)
	}
	q := queries.New(tx)
	name := k.orgKeys.KeyName(org)
	row, err := q.GetOrganizationTransitKey(ctx, org.String())
	switch {
	case err == nil:
		// A name the configuration no longer gives the organization (the prefix changed) is never wrapped under: a new
		// name would split the versions of one key in two, and the erasure would destroy only one of them.
		if row.Name != name {
			return "", nil, ErrOrganizationKeyName
		}
	case errors.Is(err, store.ErrNoRows):
	default:
		return "", nil, err
	}
	unrecorded := errors.Is(err, store.ErrNoRows)
	created, err := k.orgKeys.EnsureKey(ctx, name)
	if err != nil {
		return "", nil, err
	}
	if unrecorded {
		action := actionTransitCreate
		if !created {
			// The only trace that another installation may use the same key.
			action = actionTransitAdopt
			k.log.Warn("organization transit key adopted")
		}
		if err := q.CreateOrganizationTransitKey(ctx, queries.CreateOrganizationTransitKeyParams{Organization: org.String(), Name: name}); err != nil {
			return "", nil, err
		}
		if err := recordTransitAudit(ctx, q, action, org); err != nil {
			return "", nil, err
		}
	}
	wrapped, err := k.orgKeys.WrapWith(ctx, name, key, aad)
	if err != nil {
		return "", nil, err
	}
	active, err := q.ActiveKEKVersionID(ctx)
	if err != nil {
		return "", nil, err
	}
	return active, wrapped, nil
}

// ErrOrganizationKeyName is an organization whose transit key is recorded under a name that the configuration does not
// give it: the prefix of the names changed after keys existed. The text is fixed; it names neither key nor organization.
var ErrOrganizationKeyName = errors.New("vault: the transit key of an organization has a name that differs from the configured one")

// CheckOrganizationKeyNames counts the transit keys, not destroyed, whose recorded name differs from the one the
// configuration gives the organization, and returns ErrOrganizationKeyName when there is one. Without the service it
// has nothing to check. It runs in the worker, before the erasures.
func (k *Keyring) CheckOrganizationKeyNames(ctx context.Context) (int, error) {
	if k.orgKeys == nil || k.db == nil {
		return 0, nil
	}
	var rows []queries.PandokosOrganizationTransitKey
	err := k.db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		rows, err = queries.New(tx).ListOrganizationTransitKeys(c)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("vault: cannot list the transit keys: %w", err)
	}
	differ := 0
	for _, r := range rows {
		org, perr := organization.ParseID(r.OrganizationID)
		if r.DestroyedAt == nil && (perr != nil || r.Name != k.orgKeys.KeyName(org)) {
			differ++
		}
	}
	if differ > 0 {
		return differ, ErrOrganizationKeyName
	}
	return 0, nil
}

// openStoredOrganizationKey opens a wrapped organization key by its first byte: the form 0x05 with the service, or,
// when the setting is off and the key is being converted back, with the provider and the name the database holds;
// any other form with the installation's provider.
func (k *Keyring) openStoredOrganizationKey(ctx context.Context, q *queries.Queries, org organization.ID, kekVersion string, wrapped, aad []byte) ([]byte, error) {
	if !IsOrganizationTransitForm(wrapped) {
		return k.p.Unwrap(ctx, kekVersion, wrapped, aad)
	}
	if k.orgKeys != nil {
		return k.orgKeys.UnwrapWith(ctx, k.orgKeys.KeyName(org), wrapped, aad)
	}
	o, ok := k.p.(namedOpener)
	if !ok {
		return nil, ErrKeyVersionUnknown
	}
	tk, err := q.GetOrganizationTransitKey(ctx, org.String())
	if err != nil {
		return nil, ErrKeyVersionUnknown
	}
	return o.unwrapNamed(ctx, tk.Name, wrapped, aad)
}

// recordTransitAudit writes the row of the platform's log for the transit key of an organization. The vault imports
// no audit package: the row is the statement of the log, with the host as the actor.
func recordTransitAudit(ctx context.Context, q *queries.Queries, action string, org organization.ID) error {
	return q.InsertPlatformAuditEvent(ctx, queries.InsertPlatformAuditEventParams{
		ActorType: "host", ActorName: "organization key", Action: action, ResourceType: "organization_kek",
		ResourceID: org.String(), Outcome: "success", Detail: "{}",
	})
}

// DestroyOrganizationTransitKeys destroys the transit keys of the organizations that are erased, up to limit, and
// records each one: the destruction in the service first, then the mark and the audit row in one transaction. A key
// that could not be destroyed is retried by the next pass; the error says how many, never which. It runs in the worker.
func (k *Keyring) DestroyOrganizationTransitKeys(ctx context.Context, limit int) (int, error) {
	if k.orgKeys == nil || k.db == nil {
		return 0, nil
	}
	var todo []queries.PandokosOrganizationTransitKey
	err := k.db.Platform(ctx, func(c context.Context, tx store.Tx) error {
		var err error
		todo, err = queries.New(tx).ListOrganizationTransitKeysToDestroy(c, int32(min(max(limit, 1), 1000))) // #nosec G115 -- bounded
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("vault: cannot list the transit keys to destroy: %w", err)
	}
	destroyed, failed := 0, 0
	for _, t := range todo {
		if ctx.Err() != nil {
			return destroyed, ctx.Err()
		}
		org, perr := organization.ParseID(t.OrganizationID)
		if perr == nil {
			perr = k.orgKeys.DestroyKey(ctx, t.Name)
		}
		if perr == nil {
			perr = k.db.Platform(ctx, func(c context.Context, tx store.Tx) error {
				q := queries.New(tx)
				if _, err := q.MarkOrganizationTransitKeyDestroyed(c, t.OrganizationID); err != nil {
					return err
				}
				return recordTransitAudit(c, q, actionTransitDestroy, org)
			})
		}
		if perr != nil {
			failed++
			k.log.Warn("organization transit key not destroyed", slog.String("error_class", errorClass(perr)))
			continue
		}
		destroyed++
	}
	if failed > 0 {
		return destroyed, fmt.Errorf("vault: %d organization transit keys not destroyed", failed)
	}
	return destroyed, nil
}

package admin

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// The key-encryption key of an organization (sprint 13.1, section 5.8): the platform reads its versions and
// rotates it (D-19). The organization reads nothing of it. No statement here reads wrapped_key, and no handler
// holds a key.

// organizationKeyVersions reads the versions of the key of an organization, oldest first, with the number of data
// keys wrapped under each.
func organizationKeyVersions(ctx context.Context, q *queries.Queries, org string) ([]adminapi.OrganizationKeyVersion, error) {
	rows, err := q.ListOrganizationKEKs(ctx, &org)
	if err != nil {
		return nil, err
	}
	usage, err := q.OrganizationKEKUsage(ctx, org)
	if err != nil {
		return nil, err
	}
	used := make(map[int32]int64, len(usage))
	for _, u := range usage {
		used[u.Version] = u.DataKeys
	}
	out := make([]adminapi.OrganizationKeyVersion, 0, len(rows))
	for _, r := range rows {
		v := adminapi.OrganizationKeyVersion{
			Version: int(r.Version), State: adminapi.KEKVersionState(r.State), DataKeys: int(used[r.Version]),
			CreatedAt: r.CreatedAt.UTC(), RetiredAt: UTCPtr(r.RetiredAt),
		}
		if r.KekVersion != nil {
			v.InstallationVersion = *r.KekVersion
		}
		out = append(out, v)
	}
	return out, nil
}

// organizationTransitKey reads the name and the state of the transit key of an organization (sprint 13.4); nil when
// none was made. It reads the form of the versions, never the key.
func organizationTransitKey(ctx context.Context, q *queries.Queries, org string) (*adminapi.OrganizationTransitKey, error) {
	r, err := q.OrganizationTransitKeyState(ctx, org)
	if errors.Is(err, store.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	state := adminapi.OrganizationTransitKeyStateUnused
	switch {
	case r.Destroyed:
		state = adminapi.OrganizationTransitKeyStateDestroyed
	case r.InUse:
		state = adminapi.OrganizationTransitKeyStateInUse
	}
	return &adminapi.OrganizationTransitKey{Name: r.Name, State: state}, nil
}

// ListOrganizationKeyVersions lists the versions of the key of an organization.
func (s *server) ListOrganizationKeyVersions(ctx context.Context, in adminapi.ListOrganizationKeyVersionsInput) (*adminapi.OrganizationKeyVersionList, error) {
	out := &adminapi.OrganizationKeyVersionList{}
	err := s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		org, err := organizationByRef(ctx, q, in.Organization)
		if err != nil {
			return err
		}
		if out.Items, err = organizationKeyVersions(ctx, q, org.ID); err != nil {
			return err
		}
		out.TransitKey, err = organizationTransitKey(ctx, q, org.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RotateOrganizationKey makes a new version of the key of an organization active and the previous one retiring;
// the worker moves the data keys to the new version and retires the old one. Before the upgrade is complete
// organizations hold no key (D-4): upgrade_pending.
func (s *server) RotateOrganizationKey(ctx context.Context, in adminapi.RotateOrganizationKeyInput) (*adminapi.OrganizationKeyVersion, error) {
	complete, err := s.keys.UpgradeComplete(ctx)
	if err != nil {
		return nil, err
	}
	if !complete {
		return nil, errUpgradePending
	}
	var out adminapi.OrganizationKeyVersion
	err = s.db.Platform(ctx, func(ctx context.Context, tx store.Tx) error {
		q := queries.New(tx)
		org, err := organizationByRef(ctx, q, in.Organization)
		if err != nil {
			return err
		}
		// One rotation at a time: a second waits here and then sees the version the first made.
		if org, err = q.LockOrganization(ctx, org.ID); err != nil {
			return err
		}
		if org.State == "deleting" || org.State == "deleted" {
			return ErrInvalidState
		}
		oid, err := organization.ParseID(org.ID)
		if err != nil {
			return err
		}
		versions, err := organizationKeyVersions(ctx, q, org.ID)
		if err != nil {
			return err
		}
		detail := map[string]any{}
		for _, v := range versions {
			if v.State != adminapi.KEKVersionStateActive {
				continue
			}
			if _, err := q.SetOrganizationKEKState(ctx, queries.SetOrganizationKEKStateParams{State: "retiring", OrganizationID: org.ID, Version: int32(v.Version)}); err != nil { //nolint:gosec // a version number
				return err
			}
			detail["from_version"] = v.Version
		}
		version, err := s.keys.CreateOrganizationKey(ctx, tx, oid)
		if err != nil {
			return err
		}
		detail["to_version"] = version
		if err := recordOrganizationControl(ctx, tx, org.ID, PlatformEvent(ctx, "organization_kek.rotate", "organization_kek", org.ID, detail)); err != nil {
			return err
		}
		if versions, err = organizationKeyVersions(ctx, q, org.ID); err != nil {
			return err
		}
		for _, v := range versions {
			if v.Version == int(version) {
				out = v
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

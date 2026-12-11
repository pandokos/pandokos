package gwadmin

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	kqueries "github.com/pandokos/pandokos/internal/kernel/store/queries"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// GetTenantTimeZone reads the time zone of a tenant.
func (s *server) GetTenantTimeZone(ctx context.Context, in adminapi.GetTenantTimeZoneInput) (*adminapi.TenantTimeZone, error) {
	var out adminapi.TenantTimeZone
	err := s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, _ store.Tx, kq *kqueries.Queries, _ tenant.ID) error {
		row, err := kq.GetTenantTimeZone(ctx)
		if err != nil {
			return err
		}
		out = s.TenantTimeZoneOut(row.TimeZone, row.TimeZonePrevious, row.TimeZoneEffectiveFrom)
		return nil
	})
	if admin.IsNoRowsErr(err) {
		return nil, admin.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SetTenantTimeZone sets the time zone of a tenant, in the session of the tenant.
func (s *server) SetTenantTimeZone(ctx context.Context, in adminapi.SetTenantTimeZoneInput) (*adminapi.TenantTimeZone, error) {
	if err := s.CheckZone(in.Body.TimeZone); err != nil {
		return nil, err
	}
	var out adminapi.TenantTimeZone
	err := s.InTenantPath(ctx, in.Tenant, func(ctx context.Context, tx store.Tx, kq *kqueries.Queries, tid tenant.ID) error {
		ch, err := s.SetTimeZone(ctx, kq, tid.String(), in.Body.TimeZone)
		if err != nil {
			return err
		}
		out = adminapi.TenantTimeZone{TimeZone: ch.To, InForce: ch.InForce, EffectiveFrom: ch.Effective}
		if !ch.Changed {
			return nil
		}
		return audit.RecordTenant(ctx, tx, tid, admin.TenantEvent(ctx, "tenant.time_zone_update", "tenant", tid.String(), zoneDetail(ch)))
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// zoneDetail is the audit detail of a change of zone.
func zoneDetail(ch admin.ZoneChange) map[string]any {
	return map[string]any{"from": ch.From, "to": ch.To, "in_force": ch.InForce, "effective_from": admin.FmtTime(ch.Effective)}
}

package admin

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
	"github.com/pandokos/pandokos/internal/kernel/store/queries"
)

// ZoneInForce returns the zone name that is in force at now: the previous one while a change is
// pending, the current one otherwise ("" is the default of the installation).
func ZoneInForce(current, previous string, from *time.Time, now time.Time) string {
	if from != nil && now.Before(*from) {
		return previous
	}
	return current
}

// zoneName resolves a zone name to the name of its calendar: the default zone is named.
func (s *Base) zoneName(name string) string {
	if zone, err := s.zones.Canonical(name); err == nil {
		return zone
	}
	return name
}

// TenantTimeZoneOut builds the resource of the time zone of a tenant.
func (s *Base) TenantTimeZoneOut(zone, previous string, from *time.Time) adminapi.TenantTimeZone {
	now := s.now()
	out := adminapi.TenantTimeZone{TimeZone: zone, InForce: s.zoneName(ZoneInForce(zone, previous, from, now))}
	if from != nil && now.Before(*from) {
		out.EffectiveFrom = UTCPtr(from)
	}
	return out
}

// ZoneChange is the result of SetTimeZone.
type ZoneChange struct {
	From, To  string     // the zone as set, before and after
	InForce   string     // the name of the zone in force
	Effective *time.Time // the instant of a pending change, nil when none
	Changed   bool
}

// SetTimeZone applies the change rule of section 5.7 to the row of a tenant, in the session that
// holds it. The clock is the one of the database, which the trigger of the table compares with.
func (s *Base) SetTimeZone(ctx context.Context, q *queries.Queries, tenantID, zone string) (ZoneChange, error) {
	cur, err := q.LockTenantTimeZone(ctx, tenantID)
	if IsNoRowsErr(err) {
		return ZoneChange{}, ErrNotFound
	}
	if err != nil {
		return ZoneChange{}, err
	}
	res := ZoneChange{From: cur.TimeZone, To: cur.TimeZone}
	pending := cur.TimeZoneEffectiveFrom != nil && cur.DbNow.Before(*cur.TimeZoneEffectiveFrom)
	inForce := cur.TimeZone
	if pending {
		inForce = cur.TimeZonePrevious
	}
	set := func(to, previous string, from *time.Time) error {
		if _, err := q.SetTenantTimeZone(ctx, queries.SetTenantTimeZoneParams{ID: tenantID, TimeZone: to, TimeZonePrevious: previous, TimeZoneEffectiveFrom: from}); err != nil {
			return err
		}
		res.Changed, res.To, res.Effective = true, to, UTCPtr(from)
		return nil
	}
	switch {
	case zone == cur.TimeZone:
		if pending {
			res.Effective = UTCPtr(cur.TimeZoneEffectiveFrom)
		}
	case zone == inForce:
		err = set(zone, "", nil)
	case pending:
		err = set(zone, cur.TimeZonePrevious, cur.TimeZoneEffectiveFrom)
	default:
		var at time.Time
		if at, err = s.zones.NextChange(inForce, cur.DbNow); err == nil {
			err = set(zone, inForce, &at)
		}
	}
	if err != nil {
		return ZoneChange{}, err
	}
	res.InForce = s.zoneName(inForce)
	return res, nil
}

// CheckZone validates a zone name (400 on time_zone): "" is the default.
func (s *Base) CheckZone(zone string) error {
	if _, err := s.zones.Canonical(zone); err != nil {
		return Invalid("time_zone", "must name a time zone of the IANA database whose offsets are whole minutes")
	}
	return nil
}

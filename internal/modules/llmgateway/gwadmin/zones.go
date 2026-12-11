package gwadmin

import (
	"time"

	"github.com/pandokos/pandokos/internal/kernel/admin"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
)

// zones adapts the gateway's calendar to the port the kernel declares for the time zone of a tenant.
type zones struct{ z *limits.Zones }

// Zones returns the kernel's port over the zones of the installation.
func Zones(z *limits.Zones) admin.Zones { return zones{z} }

// Canonical returns the name of the zone's calendar: the default zone is named.
func (a zones) Canonical(zone string) (string, error) {
	cal, err := a.z.Calendar(zone)
	if err != nil {
		return "", err
	}
	return cal.Zone(), nil
}

// NextChange returns the instant a change of zone takes effect when the zone in force is inForce.
func (a zones) NextChange(inForce string, now time.Time) (time.Time, error) {
	cal, err := a.z.Calendar(inForce)
	if err != nil {
		return time.Time{}, err
	}
	return limits.NextChange(cal, now), nil
}

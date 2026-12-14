package vault

import (
	"context"

	"github.com/pandokos/pandokos/internal/kernel/organization"
)

// VisitOrganization is the visit of one organization of a pass, for the tests of what happens between the
// listing of the organizations and the visit.
func (r *Rewrapper) VisitOrganization(ctx context.Context, org organization.ID, active string, retiring bool) error {
	_, err := r.rewrapOrganization(ctx, org, active, retiring)
	return err
}

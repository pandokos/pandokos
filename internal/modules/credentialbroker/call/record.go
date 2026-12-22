package call

import (
	"context"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/credentialbroker/queries"
)

// Call is the record of a brokered call: who began it, through which connection, as which request.
type Call struct {
	Tenant                       tenant.ID
	RequestID                    string
	ConnectionID, ConnectionName string
	Actor                        audit.Actor
	Method                       string
}

// Recorder writes the record of a call before the call is forwarded.
type Recorder interface {
	Record(ctx context.Context, c Call) error
}

// recordTimeout bounds the write of a record; a call whose record is not written is not forwarded.
const recordTimeout = 5 * time.Second

// NewRecorder returns the recorder of the gateway pool: one insert in the tenant's session, under a deadline of 5 s.
func NewRecorder(db *store.DB) Recorder { return recorder{db} }

type recorder struct{ db *store.DB }

func (r recorder) Record(ctx context.Context, c Call) error {
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	return r.db.WithTenant(ctx, c.Tenant, func(ctx context.Context, tx store.Tx) error {
		return queries.New(tx).InsertConnectionCall(ctx, queries.InsertConnectionCallParams{
			TenantID: c.Tenant.String(), RequestID: c.RequestID,
			ConnectionID: c.ConnectionID, ConnectionName: c.ConnectionName,
			ActorID: c.Actor.ID, ActorName: c.Actor.Name, KeyID: c.Actor.KeyID, Method: c.Method,
		})
	})
}

package call

import (
	"context"
	"errors"

	"github.com/pandokos/pandokos/internal/kernel/audit"
	"github.com/pandokos/pandokos/internal/kernel/store"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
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

// NewRecorder returns the recorder of the gateway pool.
func NewRecorder(*store.DB) Recorder { return recorder{} }

type recorder struct{}

func (recorder) Record(context.Context, Call) error { return errors.New("not implemented") }

package telemetry

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// AttrCellGuard is the place of the pin that refused a tenant (M76).
const AttrCellGuard = "pandokos.cell.guard"

// CellGuards are the values of pandokos.cell.guard (M76): the place of the pin that refused a tenant (sprint 8.3,
// section 5.2).
var CellGuards = []string{"store", "authn", "admin", "create"}

// ObserveCellRefusal records one refusal by the pin of a silo cell (M76). A guard outside CellGuards is counted
// as "_OTHER".
func (m *Metrics) ObserveCellRefusal(guard string) {
	if m == nil || m.inst == nil {
		return
	}
	m.inst.cellRefusals.Add(context.Background(), 1, metric.WithAttributes(attribute.String(AttrCellGuard, valueOf(CellGuards, guard))))
}

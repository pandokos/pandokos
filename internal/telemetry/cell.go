package telemetry

// CellGuards are the values of pandokos.cell.guard (M76): the place of the pin that refused a tenant (sprint 8.3,
// section 5.2).
var CellGuards = []string{"store", "authn", "admin", "create"}

// ObserveCellRefusal records one refusal by the pin of a silo cell (M76). Not recorded yet.
func (m *Metrics) ObserveCellRefusal(_ string) {}

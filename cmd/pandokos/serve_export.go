package main

import (
	"github.com/pandokos/pandokos/internal/kernel/tenant"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/family"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/gateway"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/destination"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/psexport"
	"github.com/pandokos/pandokos/internal/telemetry"
)

// textExport is the gateway's port over the export of the text of protected calls.
type textExport struct{ e *psexport.Exporter }

// Wants implements gateway.TextExporter.
func (x textExport) Wants(t tenant.ID) bool { return x.e.Wants(t) }

// Export implements gateway.TextExporter.
func (x textExport) Export(c gateway.ExportedCall) {
	x.e.Export(psexport.Call{
		Tenant: c.Tenant, Operation: c.Operation, Provider: c.Provider, Model: c.Model,
		TraceID: c.TraceID, ParentSpanID: c.ParentSpanID, Start: c.Start, End: c.End,
		Request: exportedTexts(c.Request), Answer: exportedTexts(c.Answer), Cut: c.Cut,
	})
}

func exportedTexts(texts []family.Text) []psexport.Text {
	out := make([]psexport.Text, len(texts))
	for i, t := range texts {
		out[i] = psexport.Text{Role: t.Role, Value: t.Value}
	}
	return out
}

// newExport builds the one exporter of the process. Its way out is the guard's: a tenant's setting reaches an inner
// address only at a host that the operator lists for its webhooks, as the check of the write allows.
func (p *process) newExport(settings psexport.Settings, m *telemetry.Metrics) *psexport.Exporter {
	return psexport.New(psexport.Options{
		Settings: settings, Transport: destination.Transport(p.guard.Transport, p.cfg.Events.Webhook.PrivateHosts), Logger: p.logger,
		Counted: m.ObservePseudonymizationExport,
	})
}

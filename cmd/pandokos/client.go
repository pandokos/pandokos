package main

import (
	"context"
	"io"
	"slices"

	"github.com/pandokos/pandokos/internal/cli"
	"github.com/pandokos/pandokos/internal/composition"
	"github.com/pandokos/pandokos/internal/kernel/declare"
	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
	"github.com/pandokos/pandokos/internal/kernel/tenantexport"
)

// runClient runs an API command: a client of the administration API. The event types that "event schema"
// prints are the kernel's and those of the modules of the binary.
func runClient(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string) int {
	schemas := map[string][]byte{}
	for _, t := range slices.Concat(schema.Types(), moduleEventTypes(composition.Declared())) {
		schemas[t.Name] = t.Schema
	}
	ms := composition.Declared()
	sections, kinds := declare.KernelSections(), slices.Clone(tenantexport.Kinds)
	for _, m := range ms {
		sections = append(sections, m.Sections()...)
		kinds = append(kinds, m.ExportKinds()...)
	}
	return cli.Run(ctx, args, stdout, stderr, environ, cli.Options{EventSchemas: schemas, Sections: sections, ExportKinds: kinds})
}

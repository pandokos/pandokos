package main

import (
	"context"
	"io"
	"slices"

	"github.com/pandokos/pandokos/internal/cli"
	"github.com/pandokos/pandokos/internal/kernel/outbox/schema"
	"github.com/pandokos/pandokos/internal/modules/llmgateway"
)

// runClient runs an API command: a client of the administration API. The event types that "event schema"
// prints are the kernel's and those of the modules of the binary.
func runClient(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string) int {
	schemas := map[string][]byte{}
	for _, t := range slices.Concat(schema.Types(), moduleEventTypes(modules(llmgateway.Options{}))) {
		schemas[t.Name] = t.Schema
	}
	return cli.Run(ctx, args, stdout, stderr, environ, cli.Options{EventSchemas: schemas})
}

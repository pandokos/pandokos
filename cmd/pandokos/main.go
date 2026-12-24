// Command pandokos is the Pandokos server and its command line.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	_ "time/tzdata" // the zone database of limits.time_zone does not depend on the container image

	"github.com/pandokos/pandokos/internal/buildinfo"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, os.Environ()))
}

// run is the whole program, so that it can be tested. It returns the exit code.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, environ []string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "serve":
		return runServe(ctx, args[1:], stdout, stderr, environ)
	case "migrate":
		return runMigrate(ctx, args[1:], stdout, stderr, environ)
	case "init":
		return runInit(ctx, args[1:], stdout, stderr, environ)
	case "import-prices":
		return runImportPrices(ctx, args[1:], stdout, stderr, environ)
	case "whoami", "tenant", "service-account", "key", "platform-key", "credential", "tenant-credential", "connection",
		"provider", "endpoint", "model", "price", "price-import", "tenant-model", "model-restriction", "capability", "usage",
		"token-issuer", "subject-mapping", "platform-issuer", "limit", "platform-limit", "price-list",
		"platform-user", "member", "permission", "role", "tenant-support", "support-action",
		"audit", "platform-audit", "metadata-keys", "export", "apply", "kek-version", "tenant-export",
		"event-destination", "event", "platform-event", "organization", "platform-service-account", "platform-subject-mapping",
		"organization-service-account", "organization-issuer", "organization-subject-mapping", "organization-user",
		"organization-support", "organization-credential", "tenant-connection", "organization-connection", "platform", "pseudonymization":
		return runClient(ctx, args, stdout, stderr, environ)
	case "organization-move":
		return runOrganizationMove(ctx, args[1:], stdout, stderr, environ)
	case "tenant-move":
		fmt.Fprintln(stderr, "tenant-move was replaced by organization-move: a tenant moves with its organization")
		return moveUsage
	case "user":
		return runUser(ctx, args[1:], stdout, stderr, environ)
	case "upgrade":
		return runUpgrade(ctx, args[1:], stdout, stderr, environ)
	case "kek":
		return runKEK(ctx, args[1:], stdout, stderr, environ)
	case "config":
		return runConfig(args[1:], stdout, stderr, environ)
	case "version":
		fmt.Fprintln(stdout, buildinfo.String())
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "pandokos: unknown command %q\n", args[0])
		fmt.Fprint(stderr, usage)
		return 2
	}
}

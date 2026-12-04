package main

import (
	"fmt"
	"io"
)

// runNotImplemented answers the commands of sprint 8.3 that are registered and not written yet: tenant-move,
// certificate-scope and certificate-mapping. It exits 1 and changes nothing.
func runNotImplemented(name string, stderr io.Writer) int {
	fmt.Fprintf(stderr, "pandokos: %s: not implemented\n", name)
	return 1
}

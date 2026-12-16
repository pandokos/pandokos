// Package migrations holds the schema migrations of the llm-gateway, embedded in the binary (sprint 14.3,
// section 5.12). The first, 0024, makes a limit rule name an identity of an organization issuer (sprint 13.2); 0025 holds the governance of organizations (sprint 13.3).
package migrations

import (
	"embed"
	"io/fs"
)

//go:embed sql
var files embed.FS

// FS returns the files of sql/ at the root of the file system, as the module contract hands them to the kernel.
func FS() fs.FS {
	sub, err := fs.Sub(files, "sql")
	if err != nil {
		panic(err) // the directory is embedded: it cannot be missing
	}
	return sub
}

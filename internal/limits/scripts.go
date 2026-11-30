package limits

import (
	"embed"
	"path"
)

// The scripts of the shared store are constant, embedded files: no value of a caller ever becomes script
// text; identifiers travel as KEYS and ARGV (sprint 8.1, sections 5.2 and 5.4).
//
//go:embed lua/*.lua
var luaFiles embed.FS

// ScriptNames are the nine scripts, in the order of the table of section 5.4.
func ScriptNames() []string {
	return []string{"reserve", "settle", "install", "foldbegin", "foldapply", "foldend", "rebase", "beat", "leave"}
}

// ScriptSource returns the text of the script called name, or false when there is none.
func ScriptSource(name string) (string, bool) {
	b, err := luaFiles.ReadFile(path.Join("lua", name+".lua"))
	if err != nil {
		return "", false
	}
	return string(b), true
}

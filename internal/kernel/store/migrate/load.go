package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

var headerPrefix = "-- pandokos:compatible-from"

var headerLine = regexp.MustCompile(`^-- pandokos:compatible-from ([0-9]+)[ \t]*$`)

// headerFrom is the first schema version whose files must declare the header (sprint 8.2, section 5.9).
const headerFrom = 18

// parseHeader reads the header "-- pandokos:compatible-from K" on the first line of a file. It returns zero
// when there is none; a header that is malformed or outside 1 to version is an error, and so is a missing one
// from version 18 on.
func parseHeader(version int, b []byte) (int, error) {
	first, _, _ := strings.Cut(string(b), "\n")
	first = strings.TrimSuffix(first, "\r")
	if !strings.HasPrefix(first, headerPrefix) {
		if version >= headerFrom {
			return 0, fmt.Errorf("the first line must be %q followed by a schema version from 1 to %d", headerPrefix+" <K>", version)
		}
		return 0, nil
	}
	m := headerLine.FindStringSubmatch(first)
	if m == nil {
		return 0, fmt.Errorf("the header %q must be %q with one number", first, headerPrefix+" <K>")
	}
	k, err := strconv.Atoi(m[1])
	if err != nil || k < 1 || k > version {
		return 0, fmt.Errorf("compatible-from %s is outside 1 to %d, the version of the file", m[1], version)
	}
	return k, nil
}

var fileName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// forbidden are the statements that cannot run inside the transaction the migrator opens, or
// that would change who owns what the migration creates.
var forbidden = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?m)^\s*(COMMIT|ROLLBACK)\b`),
	regexp.MustCompile(`(?i)\bCONCURRENTLY\b`),
	regexp.MustCompile(`(?i)\bSET\s+(SESSION\s+|LOCAL\s+)?ROLE\b`),
	regexp.MustCompile(`(?i)\bSET\s+SESSION\s+AUTHORIZATION\b`),
}

// Load reads every *.sql file of dir in fsys, sorted by version, and requires the versions to be 1 to n
// without gaps. Every error names the file.
func Load(fsys fs.FS, dir string) ([]Migration, error) {
	out, err := Read(fsys, dir)
	if err != nil {
		return nil, err
	}
	for i, m := range out {
		if m.Version != i+1 {
			return nil, fmt.Errorf("migration file %s: %w", m.ID()+".sql", errors.New("versions must be 1..n without gaps"))
		}
	}
	return out, nil
}

// Read reads and checks every *.sql file of dir in fsys, sorted by version, like Load but without the
// requirement that the versions start at 1 and have no gap: a module's directory holds the versions
// that follow the kernel's, and module.Migrations checks the merged sequence.
func Read(fsys fs.FS, dir string) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("migrations: %w", err)
	}
	var out []Migration
	files := map[int]string{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		name := e.Name()
		m := fileName.FindStringSubmatch(name)
		if m == nil {
			return nil, fmt.Errorf("migration file %s: the name must be NNNN_name.sql with four digits and a name of [a-z0-9_]", name)
		}
		version, _ := strconv.Atoi(m[1])
		if other, dup := files[version]; dup {
			return nil, fmt.Errorf("migration file %s: version %d is also used by %s", name, version, other)
		}
		files[version] = name
		b, err := fs.ReadFile(fsys, path.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("migration file %s: %w", name, err)
		}
		switch {
		case len(b) == 0:
			return nil, fmt.Errorf("migration file %s: the file is empty", name)
		case !utf8.Valid(b):
			return nil, fmt.Errorf("migration file %s: the file is not valid UTF-8", name)
		}
		for _, re := range forbidden {
			if re.Match(b) {
				return nil, fmt.Errorf("migration file %s: matches %s, which cannot run in the migration transaction", name, re.String())
			}
		}
		k, err := parseHeader(version, b)
		if err != nil {
			return nil, fmt.Errorf("migration file %s: %w", name, err)
		}
		sum := sha256.Sum256(b)
		out = append(out, Migration{Version: version, Name: m[2], SQL: string(b), Checksum: hex.EncodeToString(sum[:]), CompatibleFrom: k})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

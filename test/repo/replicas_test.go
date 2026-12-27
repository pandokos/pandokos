package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/pandokos/pandokos/internal/config"
	"github.com/pandokos/pandokos/internal/modules/llmgateway/limits"
)

const valkeyLib = "github.com/valkey-io/valkey-go"

// rootGoFiles returns every Go file of the root module (tests included), as paths relative to the root, with the
// directories of tools, worktrees, testdata and nested modules left out.
func rootGoFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root(t), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".claude", "node_modules", "testdata", "vendor", "local":
				return filepath.SkipDir
			}
			if path != root(t) {
				if _, serr := os.Stat(filepath.Join(path, "go.mod")); serr == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			rel, _ := filepath.Rel(root(t), path)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestStoreLayering is T-R104: only internal/valkey imports the client library; the non-test code of
// internal/modules/llmgateway/limits imports neither it nor internal/valkey; and go.mod has exactly one more direct requirement.
func TestStoreLayering(t *testing.T) {
	t.Run("only internal/valkey imports the client library", func(t *testing.T) {
		n := 0
		for _, rel := range rootGoFiles(t) {
			paths, _, _ := importsAndNames(t, rel)
			for _, p := range paths {
				if p == valkeyLib || strings.HasPrefix(p, valkeyLib+"/") {
					n++
					if dir := filepath.ToSlash(filepath.Dir(rel)); dir != "internal/valkey" {
						t.Errorf("%s imports the client library: only internal/valkey may", rel)
					}
				}
			}
		}
		if n == 0 {
			t.Error("no file imports the client library: the test would prove nothing")
		}
	})

	t.Run("internal/modules/llmgateway/limits imports neither the library nor internal/valkey", func(t *testing.T) {
		files := nonTestGoFiles(t, []string{"internal/modules/llmgateway/limits"})
		for _, rel := range files {
			paths, _, _ := importsAndNames(t, rel)
			for _, p := range paths {
				if p == valkeyLib || strings.HasPrefix(p, valkeyLib+"/") || p == modulePath+"/internal/valkey" || strings.HasPrefix(p, modulePath+"/internal/valkey/") {
					t.Errorf("%s imports %s: limits declares the interface it needs and cmd/pandokos passes the client", rel, p)
				}
			}
		}
	})

	t.Run("one more direct requirement", func(t *testing.T) {
		gomod := read(t, "go.mod")
		direct := 0
		in := false
		hasLib := false
		for _, line := range strings.Split(gomod, "\n") {
			switch {
			case strings.HasPrefix(line, "require ("):
				in = true
			case in && line == ")":
				in = false
			case in && !strings.Contains(line, "// indirect") && strings.TrimSpace(line) != "":
				direct++
				hasLib = hasLib || strings.Contains(line, valkeyLib+" ")
			case strings.HasPrefix(line, "require ") && !strings.Contains(line, "(") && !strings.Contains(line, "// indirect"):
				direct++
				hasLib = hasLib || strings.Contains(line, valkeyLib+" ")
			}
		}
		if !hasLib {
			t.Errorf("go.mod has no direct requirement of %s", valkeyLib)
		}
		// Fourteen before sprint 8.1 (TestDependencies lists them), the client library, and golang.org/x/text, which
		// pseudonymization needs for the normal form of a value (sprint 16.2).
		if direct != 16 {
			t.Errorf("go.mod has %d direct requirements, want 16: the fourteen of v0.3, %s and golang.org/x/text", direct, valkeyLib)
		}
	})
}

var (
	luaStatusRE   = regexp.MustCompile(`\[(\d+)[\],]`)
	luaReturnRE   = regexp.MustCompile(`return\s*\{\s*(\d+)`)
	luaLocalKeyRE = regexp.MustCompile(`local\s+(\w+)\s*=\s*KEYS\[`)
	luaCallRE     = regexp.MustCompile(`redis\.(?:call|pcall)\(\s*'([A-Za-z]+)'\s*(?:,\s*([^,)]+))?`)
)

// stripLua removes the comments of a Lua script.
func stripLua(src string) string {
	var out []string
	for _, line := range strings.Split(src, "\n") {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// TestLuaScripts is T-R105: ten scripts (loadreq is the tenth; beat, leave, install and foldbegin change); each header states the contract of section 5.4 and the status
// codes equal the Go constants; no key literal and no key built in a script; no script text built in Go; the
// clock override is set in test files only; the property-test files have no branch on the store.
func TestLuaScripts(t *testing.T) {
	names := limits.ScriptNames()
	t.Run("ten scripts", func(t *testing.T) {
		if len(names) != 10 {
			t.Fatalf("ScriptNames lists %d scripts, want 10: %v", len(names), names)
		}
		files, _ := filepath.Glob(filepath.Join(root(t), "internal", "modules", "llmgateway", "limits", "lua", "*.lua"))
		if len(files) != 10 {
			t.Errorf("internal/modules/llmgateway/limits/lua holds %d files, want 10", len(files))
		}
		for _, n := range names {
			src, ok := limits.ScriptSource(n)
			if !ok || strings.TrimSpace(src) == "" {
				t.Errorf("the script %q is not embedded", n)
			}
		}
	})

	t.Run("the changed contracts (section 5.6)", func(t *testing.T) {
		want := map[string][]string{
			"loadreq":   {"KEYS[1]", "queue", "ARGV[1]", "ARGV[2]", "ARGV[3]"},
			"beat":      {"KEYS[5]", "ARGV[6]", "workers"},
			"leave":     {"role"},
			"install":   {"KEYS[3]", "ARGV[5]"},
			"foldbegin": {"index"},
		}
		for n, subs := range want {
			src, ok := limits.ScriptSource(n)
			if !ok {
				t.Errorf("the script %q is not embedded", n)
				continue
			}
			header := ""
			for _, line := range strings.Split(src, "\n") {
				if !strings.HasPrefix(line, "--") {
					break
				}
				header += line + "\n"
			}
			for _, sub := range subs {
				if !strings.Contains(strings.ToLower(header), strings.ToLower(sub)) {
					t.Errorf("%s.lua: the header does not state %q", n, sub)
				}
			}
		}
	})

	statusOfGo := map[string]int{}
	t.Run("the status codes of the Go constants", func(t *testing.T) {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root(t), "internal", "modules", "llmgateway", "limits", "store.go"), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, id := range vs.Names {
					if strings.HasPrefix(id.Name, "status") && i < len(vs.Values) {
						if lit, ok := vs.Values[i].(*ast.BasicLit); ok {
							n, _ := strconv.Atoi(lit.Value)
							statusOfGo[id.Name] = n
						}
					}
				}
			}
		}
		for name, want := range map[string]int{"statusDone": 0, "statusRefused": 1, "statusNotLoaded": 2, "statusNotOutstanding": 3, "statusStale": 4, "statusBeforeCut": 5, "statusLeaseHeld": 6} {
			if got, ok := statusOfGo[name]; !ok || got != want {
				t.Errorf("the Go constant %s is %d (declared: %v), section 5.4 says %d", name, got, ok, want)
			}
		}
	})

	t.Run("each header states the contract and the statuses are the constants", func(t *testing.T) {
		valid := map[int]bool{}
		for _, n := range statusOfGo {
			valid[n] = true
		}
		for _, n := range names {
			src, _ := limits.ScriptSource(n)
			header := ""
			for _, line := range strings.Split(src, "\n") {
				if !strings.HasPrefix(line, "--") {
					break
				}
				header += line + "\n"
			}
			for _, want := range []string{"-- KEYS:", "-- ARGV:", "-- Answers", "KEYS[1] is always the generation key", "no key name is built here", "A violated contract is an error reply PKERR"} {
				if !strings.Contains(header, want) {
					t.Errorf("%s.lua: the header does not state %q", n, want)
				}
			}
			for _, m := range luaStatusRE.FindAllStringSubmatch(header[strings.Index(header, "-- Answers"):], -1) {
				v, _ := strconv.Atoi(m[1])
				if !valid[v] {
					t.Errorf("%s.lua: the header answers with the status %d, which is not a Go constant", n, v)
				}
			}
			for _, m := range luaReturnRE.FindAllStringSubmatch(stripLua(src), -1) {
				v, _ := strconv.Atoi(m[1])
				if !valid[v] {
					t.Errorf("%s.lua: the body returns the status %d, which is not a Go constant", n, v)
				}
			}
		}
	})

	t.Run("no key literal and no key built in a script", func(t *testing.T) {
		for _, n := range names {
			src, _ := limits.ScriptSource(n)
			code := stripLua(src)
			if strings.Contains(code, "..") {
				t.Errorf("%s.lua: the concatenation operator is used: no key (and no text) is built in a script", n)
			}
			for _, bad := range []string{"string.format", "string.rep", "pandokos", ":gen", ":exp", ":mem", ":lk"} {
				if strings.Contains(code, bad) {
					t.Errorf("%s.lua: %q in the code: keys come in KEYS", n, bad)
				}
			}
			locals := map[string]bool{}
			for _, m := range luaLocalKeyRE.FindAllStringSubmatch(code, -1) {
				locals[m[1]] = true
			}
			for _, m := range luaCallRE.FindAllStringSubmatch(code, -1) {
				cmd, key := m[1], strings.TrimSpace(m[2])
				if strings.EqualFold(cmd, "TIME") || key == "" {
					continue
				}
				if !strings.HasPrefix(key, "KEYS[") && !locals[key] {
					t.Errorf("%s.lua: %s is called with %q as its key, which is not an element of KEYS", n, cmd, key)
				}
			}
		}
	})

	t.Run("no script text built in Go", func(t *testing.T) {
		for _, rel := range nonTestGoFiles(t, []string{"internal/modules/llmgateway/limits", "internal/valkey", "cmd/pandokos"}) {
			if strings.HasSuffix(rel, "scripts.go") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(root(t), rel))
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(b), "\n") {
				if code, _, _ := strings.Cut(line, "//"); strings.Contains(code, "redis.call") || strings.Contains(code, "redis.error_reply") || strings.Contains(code, "KEYS[") {
					t.Errorf("%s:%d: script text in Go: scripts are the embedded files of internal/modules/llmgateway/limits/lua", rel, i+1)
				}
			}
			file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root(t), rel), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				// valkey.NewScript(name, body) and limits.Script{Name, Body} take their body from the embedded files.
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "NewScript" && len(c.Args) == 2 {
					if _, lit := c.Args[1].(*ast.BasicLit); lit {
						t.Errorf("%s: NewScript is given a literal body", rel)
					}
					if bin, isBin := c.Args[1].(*ast.BinaryExpr); isBin && bin.Op == token.ADD {
						t.Errorf("%s: NewScript is given a concatenated body", rel)
					}
				}
				return true
			})
		}
	})

	t.Run("the clock override is set in test files only", func(t *testing.T) {
		for _, rel := range rootGoFiles(t) {
			if strings.HasSuffix(rel, "_test.go") || !strings.HasPrefix(rel, "internal/modules/llmgateway/limits/") {
				if !strings.HasSuffix(rel, "_test.go") {
					if b, err := os.ReadFile(filepath.Join(root(t), rel)); err == nil && strings.Contains(string(b), "SetSharedClocks") {
						t.Errorf("%s names SetSharedClocks: it exists in a _test.go file of package limits only", rel)
					}
				}
				continue
			}
			b, err := os.ReadFile(filepath.Join(root(t), rel))
			if err != nil {
				t.Fatal(err)
			}
			for i, line := range strings.Split(string(b), "\n") {
				code, _, _ := strings.Cut(line, "//")
				if regexp.MustCompile(`\bserverClock\s*(=[^=]|:[^=])`).MatchString(code) || regexp.MustCompile(`\.serverClock\s*=`).MatchString(code) {
					if !strings.Contains(code, "serverClock func") {
						t.Errorf("%s:%d sets the clock override of the scripts outside a test file: %s", rel, i+1, strings.TrimSpace(line))
					}
				}
			}
		}
	})

	t.Run("the property tests have no branch on the store", func(t *testing.T) {
		forbidden := map[string]bool{"Memory": true, "Shared": true, "NewMemory": true, "NewShared": true, "Local": true, "MemoryOptions": true, "SharedOptions": true, "Fallback": true}
		for _, rel := range []string{"property_test.go", "property_periods_test.go", "currency_property_test.go", "zone_property_test.go"} {
			path := filepath.Join(root(t), "internal", "modules", "llmgateway", "limits", rel)
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.Ident:
					if forbidden[x.Name] {
						t.Errorf("internal/modules/llmgateway/limits/%s names %s: a property test takes a storeFactory and nothing else of the store", rel, x.Name)
					}
				case *ast.TypeAssertExpr:
					t.Errorf("internal/modules/llmgateway/limits/%s has a type assertion: a property test does not look at what the store is", rel)
				case *ast.TypeSwitchStmt:
					t.Errorf("internal/modules/llmgateway/limits/%s has a type switch: a property test does not look at what the store is", rel)
				}
				return true
			})
		}
	})
}

// ---- the Compose reference ----------------------------------------------------------------------

func parseDur(t *testing.T, s string) time.Duration {
	t.Helper()
	s = strings.TrimSpace(strings.Trim(s, `"'`))
	if d, err := time.ParseDuration(s); err == nil {
		return d
	}
	m := regexp.MustCompile(`^(\d+)(us|ms|s|m|h|d)?$`).FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("cannot read the duration %q", s)
	}
	n, _ := strconv.Atoi(m[1])
	unit := map[string]time.Duration{"us": time.Microsecond, "ms": time.Millisecond, "": time.Millisecond, "s": time.Second, "m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[m[2]]
	return time.Duration(n) * unit
}

func configDefault(t *testing.T, name string) time.Duration {
	t.Helper()
	for _, k := range config.Keys() {
		if k.Name == name {
			d, err := time.ParseDuration(k.Default)
			if err != nil {
				t.Fatalf("%s: default %q: %v", name, k.Default, err)
			}
			return d
		}
	}
	t.Fatalf("no configuration key %s", name)
	return 0
}

func yamlNode(t *testing.T, rel string) *yaml.Node {
	t.Helper()
	var n yaml.Node
	if err := yaml.Unmarshal([]byte(read(t, rel)), &n); err != nil {
		t.Fatalf("%s does not parse: %v", rel, err)
	}
	return &n
}

// mapGet returns the value of key in a mapping node (anchors and merges not followed), or nil.
func mapGet(n *yaml.Node, key string) *yaml.Node {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}
	if n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func scalars(n *yaml.Node) []string {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.AliasNode {
		return scalars(n.Alias)
	}
	var out []string
	switch n.Kind {
	case yaml.DocumentNode:
		for _, c := range n.Content {
			out = append(out, scalars(c)...)
		}
	case yaml.ScalarNode:
		out = append(out, n.Value)
	case yaml.SequenceNode:
		for _, c := range n.Content {
			out = append(out, scalars(c)...)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			out = append(out, n.Content[i].Value)
			out = append(out, scalars(n.Content[i+1])...)
		}
	}
	return out
}

const replicasDir = "deploy/compose/replicas"

// TestReplicasCompose is T-R106: both overlays parse; images pinned by digest and covered by Dependabot; the
// three replicas come from one anchor; the ten requirements of section 5.16 as far as a file can show them
// (strategy, check path and intervals, timeouts at least the values derived from the keys' defaults, no
// affinity directive, the administration entry point's network); the stop grace; Valkey's settings.
func TestReplicasCompose(t *testing.T) {
	files := map[string]*yaml.Node{}
	for _, f := range []string{"compose.yaml", "compose.haproxy.yaml", "compose.traefik.yaml"} {
		files[f] = yamlNode(t, replicasDir+"/"+f)
	}
	base := files["compose.yaml"]

	t.Run("the store's user may use the list commands of the load queue (sprint 8.2)", func(t *testing.T) {
		for _, f := range []string{replicasDir + "/setup.sh", "test/valkey/up.sh", "docs/operations/replicas.md"} {
			text := read(t, f)
			i := strings.Index(text, "+evalsha")
			if i < 0 {
				t.Errorf("%s has no ACL line", f)
				continue
			}
			end := strings.IndexAny(text[i:], "\n\"")
			acl := text[i : i+end]
			for _, c := range []string{"+rpush", "+lpop", "+blpop", "+llen"} {
				if !regexp.MustCompile(`(^|\s)` + regexp.QuoteMeta(c) + `(\s|$|')`).MatchString(acl) {
					t.Errorf("%s: the ACL of the store's user lacks %s: %s", f, c, acl)
				}
			}
		}
	})

	t.Run("the store's user: the prefix's keys and the scripts' commands only, the default user off", func(t *testing.T) {
		script := read(t, replicasDir+"/setup.sh")
		_, block, _ := strings.Cut(script, `if [ ! -e "$dir/valkey_acl" ]; then`)
		_, block, _ = strings.Cut(block, "{\n")
		block, _, ok := strings.Cut(block, `} > "$dir/valkey_acl"`)
		// The test of the file's absence and the one write of it: nothing else adds a user.
		if !ok || strings.Count(script, `"$dir/valkey_acl"`) != 2 {
			t.Fatal("setup.sh does not write the ACL file once, from one block")
		}
		lines := strings.Split(strings.TrimSpace(block), "\n")
		if len(lines) != 2 || strings.TrimSpace(lines[0]) != `echo "user default off"` {
			t.Fatalf("setup.sh writes %d lines, want the default user turned off and the store's user", len(lines))
		}
		rules, ok := strings.CutPrefix(strings.TrimSpace(lines[1]), `echo "user pandokos on #$hash ~pandokos:* resetchannels -@all `)
		if !ok {
			t.Fatalf("the store's user is not limited to the prefix's keys, no channel and no command first: %s", lines[1])
		}
		commands := strings.Fields(strings.TrimSuffix(rules, `"`))
		for _, c := range commands {
			if !strings.HasPrefix(c, "+") || strings.HasPrefix(c, "+@") {
				t.Errorf("setup.sh: %q is not one command added", c)
			}
		}
		// The tests run the scripts as the test server's user, and the guide is what operators copy.
		for f, re := range map[string]string{
			"test/valkey/up.sh":           `(?m)^\s+'(\+[^']*)'$`,
			"docs/operations/replicas.md": `(?m)^ACL SETUSER pandokos on '#<sha256 of the password>' '~pandokos:\*' resetchannels -@all (\+.*)$`,
		} {
			m := regexp.MustCompile(re).FindStringSubmatch(read(t, f))
			if m == nil {
				t.Errorf("%s has no ACL of the expected shape", f)
			} else if !slices.Equal(strings.Fields(m[1]), commands) {
				t.Errorf("%s gives the user other commands than setup.sh", f)
			}
		}
	})

	t.Run("images are pinned and covered by Dependabot", func(t *testing.T) {
		for f := range files {
			images := composeImages(t)[replicasDir+"/"+f]
			if f != "compose.yaml" && len(images) == 0 {
				t.Errorf("%s has no image", f)
			}
			for _, img := range images {
				if !pinnedImageRE.MatchString(img) && !imageVariableRE.MatchString(img) {
					t.Errorf("%s: the image %q is not name:tag@sha256:<digest>", f, img)
				}
			}
		}
		if !dependabotEntries(t)[[2]string{"docker-compose", "/" + replicasDir}] {
			t.Errorf("dependabot.yml has no docker-compose entry for /%s", replicasDir)
		}
	})

	var anchor string
	t.Run("the three replicas come from one anchor", func(t *testing.T) {
		services := mapGet(base, "services")
		if services == nil {
			t.Fatal("compose.yaml has no services")
		}
		for _, name := range []string{"pandokos-1", "pandokos-2", "pandokos-3"} {
			svc := mapGet(services, name)
			if svc == nil {
				t.Errorf("no service %s", name)
				continue
			}
			var merged string
			for i := 0; i+1 < len(svc.Content); i += 2 {
				k, v := svc.Content[i], svc.Content[i+1]
				if k.Value == "<<" {
					if v.Kind == yaml.AliasNode {
						merged = v.Alias.Anchor
					}
					continue
				}
				if k.Value != "hostname" && k.Value != "container_name" {
					t.Errorf("%s sets %s: the three replicas are identical but for their names", name, k.Value)
				}
			}
			if merged == "" {
				t.Errorf("%s does not merge an anchor", name)
			}
			if anchor == "" {
				anchor = merged
			} else if merged != anchor {
				t.Errorf("%s merges %q, the others %q", name, merged, anchor)
			}
		}
	})

	t.Run("the replicas' anchor: hardening, stop grace, store and delay, no published port", func(t *testing.T) {
		var tmpl *yaml.Node
		doc := base
		if doc.Kind == yaml.DocumentNode {
			doc = doc.Content[0]
		}
		for i := 0; i+1 < len(doc.Content); i += 2 {
			if doc.Content[i+1].Anchor == anchor && anchor != "" {
				tmpl = doc.Content[i+1]
			}
		}
		if tmpl == nil {
			t.Fatalf("the anchor %q is not defined at the top of compose.yaml", anchor)
		}
		text := strings.Join(scalars(tmpl), "\n")
		for _, want := range []string{"read_only", "cap_drop", "ALL", "no-new-privileges", "PANDOKOS_LIMITS_STORE_KIND", "valkey",
			"PANDOKOS_LIMITS_STORE_VALKEY_ADDRESSES", "PANDOKOS_LIMITS_STORE_VALKEY_PASSWORD_FILE", "PANDOKOS_LIMITS_STORE_VALKEY_USERNAME",
			"PANDOKOS_SHUTDOWN_READINESS_DELAY", "PANDOKOS_LISTENERS_ADMIN_TRUSTED_PROXIES"} {
			if !strings.Contains(text, want) {
				t.Errorf("the replicas' anchor does not contain %q", want)
			}
		}
		if mapGet(tmpl, "ports") != nil {
			t.Error("the replicas publish a port: only the load balancer does")
		}
		// Stop grace: the readiness delay, the drain and the ledger flush, from the keys' defaults.
		grace := mapGet(tmpl, "stop_grace_period")
		if grace == nil {
			t.Fatal("the replicas have no stop_grace_period")
		}
		delay := time.Duration(0)
		if m := regexp.MustCompile(`PANDOKOS_SHUTDOWN_READINESS_DELAY\W+(\d+\w*)`).FindStringSubmatch(text); m != nil {
			delay = parseDur(t, m[1])
		}
		if delay < 2*2*time.Second+time.Second {
			t.Errorf("the readiness delay of the reference is %v: it must exceed the load balancers' time to notice (2 checks of 2 s)", delay)
		}
		want := delay + configDefault(t, "shutdown.drain_timeout") + configDefault(t, "ledger.shutdown_flush_timeout")
		if got := parseDur(t, grace.Value); got < want {
			t.Errorf("stop_grace_period is %v, want at least %v (readiness delay + drain + ledger flush)", got, want)
		}
	})

	// The words searched for below are also in the comments of the file: the settings are its directives.
	t.Run("Valkey's directives", func(t *testing.T) {
		got := directives(t, read(t, replicasDir+"/valkey/valkey.conf"))
		want := map[string]string{
			"port": "0", "tls-port": "6379", "tls-auth-clients": "no",
			"tls-cert-file": "/run/secrets/tls_cert", "tls-key-file": "/run/secrets/tls_key", "tls-ca-cert-file": "/run/secrets/tls_cert",
			"aclfile": "/run/secrets/valkey_acl", "save": `""`, "appendonly": "no", "maxmemory-policy": "noeviction",
		}
		if !maps.Equal(got, want) {
			t.Errorf("Valkey's directives are %v, want %v", got, want)
		}
		// An argument of the command line would override the file.
		command := scalars(mapGet(mapGet(mapGet(base, "services"), "valkey"), "command"))
		if !slices.Equal(command, []string{"valkey-server", "/etc/valkey/valkey.conf"}) {
			t.Errorf("Valkey's command is %v, want the server with the file only", command)
		}
	})

	t.Run("Valkey's settings", func(t *testing.T) {
		svc := mapGet(mapGet(base, "services"), "valkey")
		if svc == nil {
			t.Fatal("no service valkey")
		}
		text := strings.Join(scalars(svc), "\n")
		for _, f := range []string{"valkey/valkey.conf"} {
			if b, err := os.ReadFile(filepath.Join(root(t), replicasDir, f)); err == nil {
				text += "\n" + string(b)
			}
		}
		for _, want := range []string{"noeviction", "appendonly", "no", "tls-port", "aclfile"} {
			if !strings.Contains(text, want) {
				t.Errorf("Valkey's configuration lacks %q", want)
			}
		}
		if !regexp.MustCompile(`save\s+(""|'')`).MatchString(text) && !strings.Contains(text, `--save`) {
			t.Error("Valkey's configuration does not turn snapshots off (save \"\")")
		}
		if !strings.Contains(strings.Join(scalars(mapGet(svc, "networks")), " "), "counters") {
			t.Error("Valkey is not on the network counters")
		}
		if n := scalars(mapGet(svc, "networks")); len(n) != 1 {
			t.Errorf("Valkey is on %v: the counters network only", n)
		}
		if mapGet(svc, "ports") != nil {
			t.Error("Valkey publishes a port")
		}
		for name, net := range map[string]string{"counters": "internal", "backend": "internal", "management": "internal"} {
			n := mapGet(mapGet(base, "networks"), name)
			if n == nil || !strings.Contains(strings.Join(scalars(n), " "), "true") || !strings.Contains(strings.Join(scalars(n), " "), net) {
				t.Errorf("the network %s is not internal", name)
			}
		}
	})

	inferenceReadHeader := configDefault(t, "listeners.inference.read_header_timeout")
	bodyRead := configDefault(t, "limits.request_body_read_timeout")
	maxDuration := configDefault(t, "limits.max_request_duration")
	requestFloor := inferenceReadHeader + bodyRead // 40 s with the defaults
	responseFloor := maxDuration + 30*time.Second  // 10 m 30 s

	t.Run("HAProxy: the ten requirements", func(t *testing.T) {
		cfg := read(t, replicasDir+"/haproxy/haproxy.cfg")
		overlay := strings.Join(scalars(files["compose.haproxy.yaml"]), "\n")
		for n, re := range map[string]string{
			"1 least connections":    `(?m)^\s*balance\s+leastconn\b`,
			"2 health check path":    `(?m)option\s+httpchk\s+(GET\s+)?/readyz|httpchk\s+GET\s+/readyz`,
			"2 check parameters":     `check\b[^\n]*\binter\s+2s\b[^\n]*\bfall\s+2\b[^\n]*\brise\s+2\b`,
			"2 check over TLS":       `check-ssl`,
			"5 retries":              `(?m)^\s*retries\s+\d+`,
			"5 redispatch":           `(?m)^\s*option\s+redispatch`,
			"5 retry only on conn":   `retry-on\s+conn-failure`,
			"7 hard stop":            `hard-stop-after`,
			"8 administration back":  `(?m)^backend\s+admin\b`,
			"8 administration front": `(?m)^frontend\s+admin\b`,
			"8 administration port":  `:8081\b|\s8081\b`,
			"10 forwarded for":       `option\s+forwardfor`,
		} {
			if !regexp.MustCompile(re).MatchString(cfg) {
				t.Errorf("haproxy.cfg: requirement %s: no match for %s", n, re)
			}
		}
		for _, no := range []string{"cookie ", "stick-table", "stick on", "stick match", "compression", "http-buffer-request", "balance roundrobin", "balance source", "capture request header", "capture response header"} {
			if strings.Contains(cfg, no) {
				t.Errorf("haproxy.cfg has %q: affinity, buffering, compression and logs of headers are what a load balancer of Pandokos must not do", no)
			}
		}
		timeouts := map[string]time.Duration{}
		for _, m := range regexp.MustCompile(`(?m)^\s*timeout\s+(\S+)\s+(\S+)`).FindAllStringSubmatch(cfg, -1) {
			timeouts[m[1]] = parseDur(t, m[2])
		}
		for name, floor := range map[string]time.Duration{"http-request": requestFloor, "server": responseFloor, "client": responseFloor} {
			if got, ok := timeouts[name]; !ok || got < floor {
				t.Errorf("haproxy.cfg: timeout %s is %v (set: %v), want at least %v, derived from the defaults of the configuration keys", name, got, ok, floor)
			}
		}
		if _, ok := timeouts["connect"]; !ok {
			t.Error("haproxy.cfg has no timeout connect")
		}
		if !strings.Contains(overlay, "8080") || !strings.Contains(overlay, "127.0.0.1") {
			t.Error("compose.haproxy.yaml does not publish the inference entry point on the loopback")
		}
		if regexp.MustCompile(`8444|8081`).MatchString(strings.Join(scalars(mapGet(mapGet(mapGet(files["compose.haproxy.yaml"], "services"), "lb"), "ports")), " ")) {
			t.Error("compose.haproxy.yaml publishes the administration entry point")
		}
	})

	t.Run("Traefik: the ten requirements", func(t *testing.T) {
		static := read(t, replicasDir+"/traefik/traefik.yaml")
		dynamic := read(t, replicasDir+"/traefik/dynamic.yaml")
		all := static + "\n" + dynamic
		for n, re := range map[string]string{
			"1 p2c":                   `strategy:\s*p2c`,
			"2 health check path":     `path:\s*/readyz`,
			"2 health check interval": `interval:\s*2s`,
			"2 health check timeout":  `timeout:\s*\d+(ms|s)`,
			"3 flush":                 `flushInterval:\s*-\d+`,
			"4 reading timeout":       `readTimeout:`,
			"4 writing timeout":       `writeTimeout:`,
			"4 response header":       `responseHeaderTimeout:`,
			"5 retry middleware":      `retry:`,
			"7 grace":                 `graceTimeOut:`,
			"8 administration entry":  `admin:\s*\n\s*address:\s*":?\d+"|address:\s*":8444"|:8081`,
			"10 forwarded headers":    `(?s).`,
		} {
			if !regexp.MustCompile(re).MatchString(all) {
				t.Errorf("traefik: requirement %s: no match for %s", n, re)
			}
		}
		for _, no := range []string{"sticky", "hrw", "leasttime", "providers:\n  docker", "dashboard: true", "api:\n  insecure"} {
			if strings.Contains(all, no) {
				t.Errorf("the Traefik files have %q: affinity, the Docker provider and the dashboard are not wanted", no)
			}
		}
		for key, floor := range map[string]time.Duration{"readTimeout": requestFloor, "writeTimeout": responseFloor, "idleTimeout": responseFloor} {
			for _, m := range regexp.MustCompile(key+`:\s*(\S+)`).FindAllStringSubmatch(static, -1) {
				if d := parseDur(t, m[1]); d < floor {
					t.Errorf("traefik.yaml: %s is %v, want at least %v, derived from the defaults of the configuration keys", key, d, floor)
				}
			}
		}
		if m := regexp.MustCompile(`dialTimeout:\s*(\S+)`).FindStringSubmatch(all); m == nil {
			t.Error("the Traefik files set no dialTimeout in the servers transport")
		}
		if sock := mapGet(mapGet(files["compose.traefik.yaml"], "services"), "lb"); sock != nil && strings.Contains(strings.Join(scalars(sock), " "), "docker.sock") {
			t.Error("Traefik is given the Docker socket")
		}
	})

	t.Run("the administration entry point is on the internal network only", func(t *testing.T) {
		for _, f := range []string{"compose.haproxy.yaml", "compose.traefik.yaml"} {
			lb := mapGet(mapGet(files[f], "services"), "lb")
			if lb == nil {
				t.Errorf("%s has no service lb", f)
				continue
			}
			nets := strings.Join(scalars(mapGet(lb, "networks")), " ")
			for _, want := range []string{"edge", "management", "backend"} {
				if !strings.Contains(nets, want) {
					t.Errorf("%s: the load balancer is not on the network %s", f, want)
				}
			}
			if strings.Contains(nets, "counters") || strings.Contains(nets, "database") {
				t.Errorf("%s: the load balancer reaches %s: it must not reach the counter store or the database", f, nets)
			}
			for _, p := range scalars(mapGet(lb, "ports")) {
				if !strings.HasPrefix(p, "127.0.0.1:") {
					t.Errorf("%s publishes %q: published ports are on the host's loopback", f, p)
				}
				if strings.Contains(p, ":8081") || strings.Contains(p, ":8444") {
					t.Errorf("%s publishes the administration entry point (%s): it is reached on the management network only", f, p)
				}
			}
		}
	})
}

// ---- the documents --------------------------------------------------------------------------------

// TestLoadBalancersLogNoQuery: the log of every HAProxy reference holds the method and the path of a request and not its
// query, the Traefik reference has no access log, and requirement 10 of the guide names the query.
func TestLoadBalancersLogNoQuery(t *testing.T) {
	cmd := exec.Command("git", "ls-files", "deploy")
	cmd.Dir = root(t)
	listed, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	configs := 0
	for _, f := range strings.Fields(string(listed)) {
		if !strings.HasSuffix(f, "haproxy.cfg") {
			continue
		}
		configs++
		cfg := regexp.MustCompile(`(?m)^\s*#.*$`).ReplaceAllString(read(t, f), "")
		formats := regexp.MustCompile(`(?m)^\s*log-format\s+(.*)$`).FindAllStringSubmatch(cfg, -1)
		if len(formats) == 0 {
			t.Errorf("%s has no log-format", f)
		}
		for _, m := range formats {
			if !strings.Contains(m[1], "%HM") || !strings.Contains(m[1], "%HPO") {
				t.Errorf("%s: the format does not hold the method (%%HM) and the path without the query (%%HPO): %s", f, m[1])
			}
			// The request line, the address with its query, the query, the captured headers, and what a sample can fetch.
			if no := regexp.MustCompile(`%(\{[^}]*\})?((r|HU|HQ|hr|hrl|hs|hsl)\b|\[)`).FindString(m[1]); no != "" {
				t.Errorf("%s: the format holds %s: a query, a header or a value taken from the request", f, no)
			}
		}
		if no := regexp.MustCompile(`option\s+https?log|error-log-format|\bcapture\b`).FindString(cfg); no != "" {
			t.Errorf("%s has %q: it logs more than the method and the path", f, no)
		}
	}
	if configs < 2 {
		t.Errorf("%d HAProxy references: the test would prove nothing", configs)
	}
	if strings.Contains(regexp.MustCompile(`(?m)#.*$`).ReplaceAllString(read(t, replicasDir+"/traefik/traefik.yaml"), ""), "accessLog") {
		t.Error("the Traefik reference has an access log")
	}
	guide := read(t, "docs/operations/load-balancer.md")
	row := regexp.MustCompile(`(?m)^\| 10 \|.*$`).FindString(guide)
	why := regexp.MustCompile(`(?ms)^10\. \*\*.*?\n\n`).FindString(guide)
	for name, text := range map[string]string{"the table": row, "the reason": why} {
		if !strings.Contains(text, "query") {
			t.Errorf("requirement 10 does not name the query in %s: %q", name, text)
		}
	}
}

// TestReplicaDocuments is T-R107: the two new guides exist with the sections of plan E; the limits guide no
// longer says each instance counts alone; the failure reference has section 1a with tests that exist; the
// upgrade guide states section 5.20 (TestUpgradePolicy holds the words); the requirements page marks the three
// requirements; the threat model has the store's rows and the fuzz row; the release notes of v0.4.0 have the
// upgrade note.
func TestReplicaDocuments(t *testing.T) {
	t.Run("the replicas guide", func(t *testing.T) {
		doc := read(t, "docs/operations/replicas.md")
		heads := regexp.MustCompile(`(?m)^## (\d+)\. (.+)$`).FindAllStringSubmatch(doc, -1)
		want := []string{"What several instances share", "The counter store", "Configuration", "What limits guarantee", "When the store fails",
			"When the store loses its data", "Clocks", "Restarting", "Moving from one instance to several", "What is not supported"}
		if len(heads) < len(want) {
			t.Fatalf("replicas.md has %d numbered sections, want %d", len(heads), len(want))
		}
		for i, w := range want {
			if !strings.Contains(strings.ToLower(heads[i][2]), strings.ToLower(w)) {
				t.Errorf("section %d of replicas.md is %q, want one about %q", i+1, heads[i][2], w)
			}
		}
		for _, w := range []string{"ACL SETUSER", "as one instance would", "noeviction", "Sentinel", "shutdown.readiness_delay", "limits.store.kind"} {
			if !strings.Contains(doc, w) {
				t.Errorf("replicas.md does not mention %q", w)
			}
		}
	})

	t.Run("the load balancer guide", func(t *testing.T) {
		doc := read(t, "docs/operations/load-balancer.md")
		rows := 0
		for _, line := range strings.Split(doc, "\n") {
			if regexp.MustCompile(`^\|\s*\d+\s*\|`).MatchString(line) {
				rows++
			}
		}
		if rows < 10 {
			t.Errorf("load-balancer.md has %d numbered requirement rows, want the ten of section 5.16", rows)
		}
		for _, w := range []string{"p2c", "least", "HAProxy", "Traefik", "affinity", "/readyz", "X-Forwarded-For"} {
			if !strings.Contains(doc, w) {
				t.Errorf("load-balancer.md does not mention %q", w)
			}
		}
	})

	t.Run("the limits guide", func(t *testing.T) {
		doc := read(t, "docs/operations/limits.md")
		for _, bad := range []string{"Each instance counts alone", "each instance counts alone", "until the Valkey store exists"} {
			if strings.Contains(doc, bad) {
				t.Errorf("limits.md still says %q", bad)
			}
		}
		if !strings.Contains(doc, "replicas.md") {
			t.Error("limits.md does not link the replicas guide")
		}
	})

	t.Run("the failure reference", func(t *testing.T) {
		doc := read(t, "docs/reference/failure-behaviour.md")
		i := strings.Index(doc, "## 1a. The counter store")
		if i < 0 {
			t.Fatal("failure-behaviour.md has no section \"1a. The counter store\"")
		}
		section := doc[i:]
		if j := strings.Index(section[3:], "\n## "); j >= 0 {
			section = section[:j+3]
		}
		tests := testFunctions(t)
		have := map[string]bool{}
		for k := range tests {
			have[k[strings.Index(k, ".")+1:]] = true
		}
		cited := 0
		for _, m := range regexp.MustCompile("`((?:Test|Fuzz)\\w+)`").FindAllStringSubmatch(section, -1) {
			cited++
			if !have[m[1]] {
				t.Errorf("section 1a cites %s, which no test file declares", m[1])
			}
		}
		for _, id := range []string{"TestStoreDownBeforeReserve", "TestStoreDownBeforeSettle", "TestStoreSlow", "TestStoreRestartedEmpty", "TestStoreRecoveryNoDoubleCount", "TestStoreFlapping", "TestSentinelFailover"} {
			if !strings.Contains(section, id) {
				t.Errorf("section 1a does not cite %s", id)
			}
		}
		if cited < 7 {
			t.Errorf("section 1a cites %d tests", cited)
		}
	})

	t.Run("the requirements page", func(t *testing.T) {
		doc := read(t, "docs/requirements/README.md")
		for _, id := range []string{"LIM-10", "OPS-03", "OPS-14"} {
			var row string
			for _, line := range strings.Split(doc, "\n") {
				if strings.HasPrefix(line, "| "+id+" |") {
					row = line
				}
			}
			if !strings.Contains(row, "tested (sprint 8.1)") {
				t.Errorf("the row of %s does not say \"tested (sprint 8.1)\": %q", id, row)
			}
		}
	})

	t.Run("the threat model", func(t *testing.T) {
		doc := read(t, modelFile)
		for _, w := range []string{"counter store", "FuzzDecodeStoreReply", "script", "noeviction", "ACL"} {
			if !strings.Contains(doc, w) {
				t.Errorf("the threat model does not mention %q", w)
			}
		}
		rows := 0
		for _, line := range strings.Split(doc, "\n") {
			if strings.HasPrefix(line, "| TM-") && strings.Contains(strings.ToLower(line), "counter store") {
				rows++
			}
		}
		if rows < 5 {
			t.Errorf("the threat model has %d rows for the counter store, want the five of section 6 (the network, what it reveals, injection, a store that fills, a store used to lift limits)", rows)
		}
	})

	t.Run("the release notes", func(t *testing.T) {
		doc := read(t, "docs/releases/v0.4.0.md")
		for _, w := range []string{"limits.store.kind", "shutdown.readiness_delay", "stop, migrate, start", "replicas"} {
			if !strings.Contains(doc, w) {
				t.Errorf("the release notes of v0.4.0 do not mention %q", w)
			}
		}
		i := strings.Index(doc, "## Upgrade notes")
		j := strings.Index(doc[i+3:], "\n## ")
		if i < 0 || !strings.Contains(doc[i:i+3+max(j, 0)], "counter store") {
			t.Error("the upgrade notes of v0.4.0 do not carry the counter store")
		}
	})
}

// cellIndex is the position of a cell, or -1 (indexOfCell of the other tests answers 0 for a cell it does not find).
func cellIndex(cells []string, cell string) int {
	for i, c := range cells {
		if strings.TrimSpace(c) == cell {
			return i
		}
	}
	return -1
}

// ---- the worker's jobs ------------------------------------------------------------------------------

// registration is one call of process.run in cmd/pandokos: the role and the name of a job (sprint 8.2, section 5.5).
type registration struct{ role, name, file string }

// registrations reads the calls of the method run with a role constant and a string name from the non-test files
// of cmd/pandokos. Nothing else may start a goroutine there: a "go" statement outside process.go is returned in
// stray.
func registrations(t *testing.T) (regs []registration, stray []string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root(t), "cmd", "pandokos", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("cmd/pandokos: %v", err)
	}
	roleOf := map[string]string{"jobGateway": "gateway", "jobAdmin": "admin", "jobWorker": "worker", "jobEvery": "every"}
	fset := token.NewFileSet()
	for _, f := range files {
		base := filepath.Base(f)
		if strings.HasSuffix(base, "_test.go") || onlyWithTag(t, f, "profile") {
			continue // the profile build is not the released product
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("%s: %v", base, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.GoStmt:
				if base != "process.go" {
					stray = append(stray, base+":"+strconv.Itoa(fset.Position(x.Pos()).Line))
				}
			case *ast.CallExpr:
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "run" || len(x.Args) != 3 {
					return true
				}
				role, ok1 := x.Args[0].(*ast.Ident)
				name, ok2 := x.Args[1].(*ast.BasicLit)
				if !ok1 || !ok2 || name.Kind != token.STRING {
					return true
				}
				if r, ok := roleOf[role.Name]; ok {
					nm, _ := strconv.Unquote(name.Value)
					regs = append(regs, registration{r, nm, base})
				}
			}
			return true
		})
	}
	return regs, stray
}

// normalise lower-cases a job name and turns every run of non-letters into one space.
func normalise(s string) string {
	return strings.TrimSpace(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(s), " "))
}

// TestWorkerInventory is T-R108 (sprint 8.2 changes it): every job a process starts is registered with
// process.run(role, name, fn) in cmd/pandokos and nothing else starts a goroutine there; each registration is a
// row of the inventory of the failure reference whose column Role holds its role, with the column "With several
// instances" filled and a test that exists.
func TestWorkerInventory(t *testing.T) {
	regs, stray := registrations(t)
	if len(regs) < 12 {
		t.Fatalf("read %d registrations of process.run in cmd/pandokos: %v", len(regs), regs)
	}
	// Sprint 8.3 changes the inventory: cell-pin-check runs in every role (a pinned cell checks that it holds no
	// other tenant whatever it serves) and the loop below then demands its row and its test.
	pin := false
	for _, g := range regs {
		if g.name == "cell-pin-check" {
			pin = true
			if g.role != "every" {
				t.Errorf("%s registers cell-pin-check for the %s role, want every role", g.file, g.role)
			}
		}
	}
	if !pin {
		t.Error("no process.run registers the job cell-pin-check (sprint 8.3, role every)")
	}
	for _, s := range stray {
		t.Errorf("%s starts a goroutine outside process.run", s)
	}
	// The inventory: the rows of the table of the failure reference whose header has "With several instances".
	doc := read(t, "docs/reference/failure-behaviour.md")
	var header []string
	type row struct{ cells []string }
	var rows []row
	for _, line := range strings.Split(doc, "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := mdCells(line)
		if header == nil {
			if cellIndex(cells, "With several instances") >= 0 {
				header = cells
			}
			continue
		}
		if isSeparator(line) {
			continue
		}
		rows = append(rows, row{cells})
	}
	if header == nil {
		t.Fatal("no table of failure-behaviour.md has the column \"With several instances\"")
	}
	several, testCol, roleCol := cellIndex(header, "With several instances"), cellIndex(header, "Test"), cellIndex(header, "Role")
	if testCol < 0 {
		t.Fatalf("the inventory has no column \"Test\": %v", header)
	}
	if roleCol < 0 {
		t.Fatalf("the inventory has no column \"Role\": %v", header)
	}
	tests := testFunctions(t)
	have := map[string]bool{}
	for k := range tests {
		have[k[strings.Index(k, ".")+1:]] = true
	}
	roleWords := map[string]bool{"gateway": true, "admin": true, "worker": true, "every": true}
	for _, r := range rows {
		if len(r.cells) <= max(several, testCol, roleCol) {
			continue
		}
		c := strings.ToLower(r.cells[roleCol])
		ok := false
		for w := range roleWords {
			if strings.Contains(c, w) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("%s: the column Role is %q, want gateway, admin, worker or every role", r.cells[0], r.cells[roleCol])
		}
	}
	for _, g := range regs {
		var found *row
		for k := range rows {
			if len(rows[k].cells) <= max(several, testCol, roleCol) {
				continue
			}
			cell, want := normalise(rows[k].cells[0]), normalise(g.name)
			if want != "" && (strings.Contains(cell, want) || strings.Contains(want, cell)) {
				found = &rows[k]
				break
			}
		}
		if found == nil {
			t.Errorf("%s registers the job %q (%s): the inventory of the failure reference has no row for it", g.file, g.name, g.role)
			continue
		}
		roleCell := strings.ToLower(found.cells[roleCol])
		if g.role == "every" {
			if !strings.Contains(roleCell, "every") && !strings.Contains(roleCell, "all") {
				t.Errorf("%s: registered for every role, the column Role says %q", found.cells[0], found.cells[roleCol])
			}
		} else if !strings.Contains(roleCell, g.role) && !strings.Contains(roleCell, "every") {
			t.Errorf("%s: registered for the %s role, the column Role says %q", found.cells[0], g.role, found.cells[roleCol])
		}
		if strings.TrimSpace(found.cells[several]) == "" {
			t.Errorf("%s: the column \"With several instances\" is empty", found.cells[0])
		}
		cell := found.cells[testCol]
		names := regexp.MustCompile("`((?:Test|Fuzz)\\w+)`").FindAllStringSubmatch(cell, -1)
		if len(names) == 0 && !strings.Contains(strings.ToLower(cell), "none needed") {
			t.Errorf("%s: no test named in %q", found.cells[0], cell)
		}
		for _, m := range names {
			if !have[m[1]] {
				t.Errorf("%s: the test %s does not exist", found.cells[0], m[1])
			}
		}
	}
}

// ---- the test infrastructure ------------------------------------------------------------------------

// TestValkeyTestInfra is T-R109: test/valkey pins its images; the Makefile has valkey-up, valkey-down and
// test-sentinel; ci.yml starts Valkey where section 7 says, has the leg valkey-floor (ADR 0080) and the job sentinel without
// continue-on-error; the gate refuses the opt-out in CI.
func TestValkeyTestInfra(t *testing.T) {
	t.Run("the images of test/valkey are pinned", func(t *testing.T) {
		n := 0
		for f, images := range composeImages(t) {
			if !strings.HasPrefix(f, "test/valkey/") {
				continue
			}
			for _, img := range images {
				n++
				if !pinnedImageRE.MatchString(img) {
					t.Errorf("%s: the image %q is not name:tag@sha256:<digest>", f, img)
				}
			}
		}
		if n < 3 {
			t.Errorf("%d images in test/valkey", n)
		}
	})

	t.Run("the Makefile", func(t *testing.T) {
		mk := read(t, "Makefile")
		for _, target := range []string{"valkey-up", "valkey-down", "test-sentinel"} {
			if !regexp.MustCompile(`(?m)^` + target + `:`).MatchString(mk) {
				t.Errorf("the Makefile has no target %s", target)
			}
		}
		if !strings.Contains(mk, "local/testvalkey/env") {
			t.Error("make test does not load local/testvalkey/env")
		}
	})

	t.Run("ci.yml", func(t *testing.T) {
		ci := read(t, ".github/workflows/ci.yml")
		for _, job := range []string{"test", "sdk", "upgrade", "browser", "image"} {
			block := jobBlock(t, "ci.yml", ci, job)
			if !strings.Contains(block, "test/valkey/up.sh") || !strings.Contains(block, "Start Valkey") {
				t.Errorf("the job %s of ci.yml has no step \"Start Valkey\" that runs test/valkey/up.sh", job)
			}
			if !strings.Contains(block, "add-mask") || !strings.Contains(block, "local/testvalkey/env") {
				t.Errorf("the job %s of ci.yml does not mask the password files and load local/testvalkey/env", job)
			}
		}
		testJob := jobBlock(t, "ci.yml", ci, "test")
		if !regexp.MustCompile(`(?s)name:\s*valkey-floor\s.*?valkey:\s*floor\s`).MatchString(testJob) || !strings.Contains(testJob, "PANDOKOS_TEST_VALKEY: ${{ matrix.valkey }}") {
			t.Error("the job test has no leg valkey-floor with valkey: floor given to the step as PANDOKOS_TEST_VALKEY")
		}
		if !hasJob(ci, "sentinel") {
			t.Fatal("ci.yml has no job sentinel")
		}
		sentinel := jobBlock(t, "ci.yml", ci, "sentinel")
		if strings.Contains(sentinel, "continue-on-error") || !strings.Contains(sentinel, "make test-sentinel") || !strings.Contains(sentinel, "timeout-minutes: 22") {
			t.Errorf("the job sentinel must run make test-sentinel for at most 22 minutes, without continue-on-error:\n%s", sentinel)
		}
		if image := jobBlock(t, "ci.yml", ci, "image"); !strings.Contains(image, "TestReplicas") {
			t.Error("the job image does not run the replicas Compose cases (TestReplicas)")
		}
	})

	t.Run("the gate refuses the opt-out in CI", func(t *testing.T) {
		gate := read(t, "test/valkeytest/gate.go")
		iCI := strings.Index(gate, `optOut != "" && inCI`)
		iRun := strings.Index(gate, "case value != \"\"")
		if iCI < 0 || iRun < 0 || iCI > iRun {
			t.Error("test/valkeytest/gate.go does not refuse PANDOKOS_TEST_NO_VALKEY in CI before it looks at the address")
		}
		if !strings.Contains(gate, "cannot be skipped in CI") {
			t.Error("the gate's refusal does not say that Valkey tests cannot be skipped in CI")
		}
		if !strings.Contains(read(t, "test/valkeytest/gate_test.go"), "CI") {
			t.Error("test/valkeytest/gate_test.go does not test the gate in CI")
		}
	})
}

// directives reads a configuration of one directive per line, without its comments. A directive given twice fails.
func directives(t *testing.T, text string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, _ := strings.Cut(line, " ")
		name = strings.ToLower(name)
		if _, ok := out[name]; ok {
			t.Errorf("the directive %s is given twice", name)
		}
		out[name] = strings.TrimSpace(value)
	}
	return out
}

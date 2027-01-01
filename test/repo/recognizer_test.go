package repo

import (
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const recognizerDockerfile = "recognizer/Dockerfile"

// continued joins the lines of a Dockerfile that end with a backslash.
func continued(dockerfile string) []string {
	return strings.Split(regexp.MustCompile(`\\\r?\n`).ReplaceAllString(dockerfile, " "), "\n")
}

func tracked(t *testing.T) []string {
	t.Helper()
	cmd := exec.Command("git", "ls-files")
	cmd.Dir = root(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

// TestRecognizerIsPinned is T-R173: every FROM of the recognizer's Dockerfile by digest, every download with its
// checksum, every installation hashed, model.lock complete, and no model file in the repository.
func TestRecognizerIsPinned(t *testing.T) {
	t.Run("no model file is tracked", func(t *testing.T) {
		for _, f := range tracked(t) {
			for _, ext := range []string{".onnx", ".onnx_data", ".safetensors"} {
				if strings.HasSuffix(f, ext) {
					t.Errorf("%s is a model file", f)
				}
			}
		}
	})

	t.Run("requirements are hashed", func(t *testing.T) {
		for _, f := range []string{"recognizer/requirements.txt", "recognizer/build/requirements.txt", "test/recognizer/texts-requirements.txt"} {
			n := 0
			for _, l := range continued(read(t, f)) {
				if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
					continue
				}
				n++
				if !strings.Contains(l, "==") || !strings.Contains(l, "--hash=sha256:") {
					t.Errorf("%s: %q has no exact version and hash", f, l)
				}
			}
			if n == 0 {
				t.Errorf("%s has no requirement", f)
			}
		}
	})

	t.Run("model.lock", func(t *testing.T) {
		values := map[string][][]string{}
		for _, l := range strings.Split(read(t, "recognizer/model.lock"), "\n") {
			if f := strings.Fields(l); len(f) > 1 && !strings.HasPrefix(f[0], "#") {
				values[f[0]] = append(values[f[0]], f[1:])
			}
		}
		one := func(key, form string) string {
			v := values[key]
			if len(v) != 1 || len(v[0]) != 1 || !regexp.MustCompile(form).MatchString(v[0][0]) {
				t.Errorf("model.lock: %s is %v, want one value %s", key, v, form)
				return ""
			}
			return v[0][0]
		}
		one("source", `^huggingface\.co/Horizon-Labs/pii-redactor-base$`)
		one("revision", `^[0-9a-f]{40}$`)
		one("name", `^pii-redactor-base-q8$`)
		digest := one("digest", `^sha256:[0-9a-f]{64}$`)
		sum := regexp.MustCompile(`^[0-9a-f]{64}$`)
		if len(values["input"]) != 3 {
			t.Errorf("model.lock has %d input lines, want the three files read", len(values["input"]))
		}
		for _, v := range values["input"] {
			if len(v) != 3 || !sum.MatchString(v[0]) || !regexp.MustCompile(`^[1-9][0-9]*$`).MatchString(v[1]) {
				t.Errorf("model.lock: input %v, want sum, size and file", v)
			}
		}
		produced := map[string]string{}
		for _, v := range values["output"] {
			if len(v) < 2 || !sum.MatchString(v[0]) {
				t.Errorf("model.lock: output %v, want sum and file", v)
				continue
			}
			produced[v[1]] = v[0]
		}
		var lines strings.Builder
		for _, name := range []string{"config.json", "model.onnx", "tokenizer.json"} {
			if produced[name] == "" {
				t.Errorf("model.lock has no output %s", name)
			}
			fmt.Fprintf(&lines, "%s  %s\n", produced[name], name)
		}
		if want := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(lines.String()))); len(values["output"]) != 3 || digest != want {
			t.Errorf("model.lock: the digest is not that of its three output lines")
		}
	})

	t.Run("the Dockerfile", func(t *testing.T) {
		text := read(t, recognizerDockerfile)
		froms, unpinned := unpinnedFroms(text)
		if froms < 2 || len(unpinned) != 0 {
			t.Errorf("%d external images, not by digest: %v", froms, unpinned)
		}
		adds, installs := 0, 0
		for _, l := range continued(text) {
			trimmed := strings.TrimSpace(l)
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			if strings.HasPrefix(trimmed, "ADD ") && strings.Contains(trimmed, "://") {
				adds++
				if !regexp.MustCompile(`--checksum=sha256:[0-9a-f]{64}\s`).MatchString(trimmed) {
					t.Errorf("an ADD without its checksum: %s", trimmed)
				}
			}
			for _, cmd := range strings.Split(trimmed, "&&") {
				if !regexp.MustCompile(`\bpip3? install\b`).MatchString(cmd) {
					continue
				}
				installs++
				for _, flag := range []string{"--require-hashes", "--no-deps", "--only-binary :all:"} {
					if !strings.Contains(strings.Join(strings.Fields(cmd), " "), flag) {
						t.Errorf("a pip install without %s: %s", flag, cmd)
					}
				}
			}
		}
		if adds != 4 || installs < 2 {
			t.Errorf("%d downloads and %d installations: want the three files of the model, the lists and the requirements", adds, installs)
		}
	})
}

// TestRecognizerPipeline is T-R174: CI builds, tests and scans the second image at the thresholds of the first;
// the release signs, attests and verifies it by digest before it publishes; the nightly run scans it.
func TestRecognizerPipeline(t *testing.T) {
	scanOf := func(text string) string {
		return regexp.MustCompile(`(?s)uses: anchore/scan-action@[0-9a-f]{40}.*?(?:\n      - |\n\n|\z)`).FindString(text)
	}
	t.Run("ci.yml", func(t *testing.T) {
		ci := read(t, ".github/workflows/ci.yml")
		job := jobBlock(t, "ci.yml", ci, "recognizer")
		for _, want := range []string{"recognizer/Dockerfile", "linux/amd64", "linux/arm64", "-tags recognizer", "./test/recognizer/",
			"timeout-minutes:", "uses: anchore/sbom-action@"} {
			if !strings.Contains(job, want) {
				t.Errorf("the job recognizer of ci.yml does not have %q", want)
			}
		}
		if strings.Contains(job, "continue-on-error") {
			t.Error("the job recognizer has continue-on-error")
		}
		first, second := scanOf(jobBlock(t, "ci.yml", ci, "image")), scanOf(job)
		for _, key := range []string{"fail-build", "severity-cutoff", "only-fixed"} {
			re := regexp.MustCompile(key + `:\s*(\S+)`)
			a, b := re.FindStringSubmatch(first), re.FindStringSubmatch(second)
			if a == nil || b == nil || a[1] != b[1] {
				t.Errorf("the scan of the recognizer does not have the %s of the image's: %v and %v", key, b, a)
			}
		}
	})

	t.Run("release.yml", func(t *testing.T) {
		release := read(t, ".github/workflows/release.yml")
		const ref = `"${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}"`
		for _, want := range []string{"ghcr.io/pandokos/pandokos-recognizer", "recognizer/Dockerfile", "cosign sign --yes " + ref,
			"cosign attest --yes --type spdxjson", "uses: actions/attest-build-provenance@", "cosign verify " + ref,
			"cosign verify-attestation " + ref, `gh attestation verify "oci://${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}"`} {
			if !strings.Contains(release, want) {
				t.Errorf("release.yml does not have %q", want)
			}
		}
		if n := strings.Count(release, "uses: actions/attest-build-provenance@"); n < 2 {
			t.Errorf("%d provenance attestations, want one for each image", n)
		}
		var verifying string
		for _, m := range regexp.MustCompile(`(?m)^  ([A-Za-z0-9_-]+):\s*$`).FindAllStringSubmatch(release[strings.Index(release, "\njobs:"):], -1) {
			if strings.Contains(jobBlock(t, "release.yml", release, m[1]), "cosign verify "+ref) {
				verifying = m[1]
			}
		}
		if verifying == "" {
			t.Fatal("no job of release.yml verifies the recognizer's image")
		}
		publish := jobBlock(t, "release.yml", release, "publish")
		for _, need := range []string{"verify", verifying} {
			if !regexp.MustCompile(`needs:\s*\[[^\]]*[\[\s,]` + regexp.QuoteMeta(need) + `[\],\s]`).MatchString(publish) {
				t.Errorf("publish does not need %s", need)
			}
		}
		if !regexp.MustCompile(`image:[^\n]*RECOGNIZER_IMAGE[^\n]*@[^\n]*RECOGNIZER_DIGEST`).MatchString(jobBlock(t, "release.yml", release, verifying)) {
			t.Errorf("the job %s does not scan the recognizer's image by digest", verifying)
		}

		// What the job compares before anything is published: the scan fails as the image's does, both platforms are
		// there, and the model is the one of the lock file.
		job := jobBlock(t, "release.yml", release, verifying)
		main := scanOf(jobBlock(t, "ci.yml", read(t, ".github/workflows/ci.yml"), "image"))
		scan := stepBlock(t, job, "Scan the published recognizer image")
		for key, value := range map[string]string{"fail-build": "true", "severity-cutoff": "", "only-fixed": ""} {
			re := regexp.MustCompile(key + `:\s*(\S+)`)
			a, b := re.FindStringSubmatch(main), re.FindStringSubmatch(scan)
			if a == nil || b == nil || a[1] != b[1] || value != "" && b[1] != value {
				t.Errorf("the scan of the published recognizer image does not have the %s of the image's: %v and %v", key, b, a)
			}
		}
		if strings.Contains(job, "continue-on-error") {
			t.Errorf("the job %s has continue-on-error", verifying)
		}
		for step, wants := range map[string][]string{
			"Verify the platforms of the recognizer": {"imagetools inspect " + ref + " > platforms-recognizer.txt",
				"grep -q 'linux/amd64' platforms-recognizer.txt", "grep -q 'linux/arm64' platforms-recognizer.txt"},
			"Verify the model of the recognizer": {"recognizer/model.lock", ref, "--memory 1000m", "http://127.0.0.1:8090/v2/info",
				`["model"]["digest"]`, `test "$got" = "$want"`},
		} {
			block := stepBlock(t, job, step)
			for _, want := range wants {
				if !strings.Contains(block, want) {
					t.Errorf("the step %q does not have %q", step, want)
				}
			}
		}
	})

	t.Run("scheduled.yml", func(t *testing.T) {
		text := read(t, ".github/workflows/scheduled.yml")
		if !strings.Contains(text, "ghcr.io/pandokos/pandokos-recognizer") || strings.Count(text, "uses: anchore/scan-action@") < 2 {
			t.Error("scheduled.yml does not scan the recognizer's image")
		}
	})
}

// TestRecognizerTelemetryOff is T-R175: the telemetry of the inference library is off by the variable of the
// image and by the call made before the session exists.
func TestRecognizerTelemetryOff(t *testing.T) {
	if !regexp.MustCompile(`(?m)^ENV\s(.*\s)?ORT_DISABLE_TELEMETRY=1(\s|$)`).MatchString(strings.Join(continued(read(t, recognizerDockerfile)), "\n")) {
		t.Error("the Dockerfile does not set ORT_DISABLE_TELEMETRY=1")
	}
	engine := regexp.MustCompile(`(?m)#.*$`).ReplaceAllString(read(t, "recognizer/app/model.py"), "")
	off, session := strings.Index(engine, "disable_telemetry_events()"), strings.Index(engine, "InferenceSession(")
	if off < 0 || session < 0 || off > session {
		t.Error("model.py does not call disable_telemetry_events() before the session is made")
	}
}

// TestRecognizerCorpus is T-R176: no Go file outside the experiments reads them, and the corpus of the tests is
// declared invented and holds no line that the secret scan would report.
func TestRecognizerCorpus(t *testing.T) {
	const dir = "experi" + "ments"
	// The one directory that another check names, to skip it: exactly these words, in exactly this file.
	const skipped, skippedIn = `"` + dir + `/pseudonymization/a0/sdk/go"`, "test/repo/repo_test.go"
	read1 := 0
	err := filepath.WalkDir(root(t), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "local", "node_modules", dir:
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		read1++
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, b, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING &&
				(strings.Contains(lit.Value, dir+"/") || lit.Value == `"`+dir+`"`) &&
				(lit.Value != skipped || path != filepath.Join(root(t), filepath.FromSlash(skippedIn))) {
				t.Errorf("%s names %s", fset.Position(lit.Pos()), lit.Value)
			}
			return true
		})
		return nil
	})
	if err != nil || read1 < 100 {
		t.Fatalf("%d Go files read: %v", read1, err)
	}

	var rules []*regexp.Regexp
	for _, m := range regexp.MustCompile(`(?m)^regex\s*=\s*'''(.*)'''\s*$`).FindAllStringSubmatch(read(t, ".gitleaks.toml"), -1) {
		rules = append(rules, regexp.MustCompile(m[1]))
	}
	if len(rules) == 0 {
		t.Fatal("no rule read from .gitleaks.toml")
	}
	// Every file of data, the compressed ones as they read: its directory says that the content is invented.
	base := filepath.Join(root(t), "test", "recognizer")
	readmes := map[string]string{}
	seen := map[string]int{}
	err = filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := filepath.Ext(path)
		if ext != ".jsonl" && ext != ".json" && ext != ".tsv" && ext != ".gz" {
			return nil
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		dir, _, inside := strings.Cut(filepath.ToSlash(rel), "/")
		readme, ok := readmes[dir]
		// A file beside the Go code holds figures of the tests, not texts; it is still scanned.
		if !ok && inside {
			b, err := os.ReadFile(filepath.Join(base, dir, "README.md"))
			if err != nil {
				t.Errorf("test/recognizer/%s holds data and has no README.md", dir)
			} else if !strings.Contains(strings.ToLower(string(b)), "invented") {
				t.Errorf("test/recognizer/%s/README.md does not say that its content is invented", dir)
			}
			readme, readmes[dir] = string(b), string(b)
		}
		seen[dir]++
		if dir == "corpus" && !strings.Contains(readme, strings.TrimSuffix(filepath.Base(path), ".jsonl")) {
			t.Errorf("test/recognizer/corpus/README.md does not say how %s is made", filepath.Base(path))
		}
		f, err := os.Open(path) // #nosec G304 G122 -- a file of the repository's tree
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		var r io.Reader = f
		if ext == ".gz" {
			if r, err = gzip.NewReader(f); err != nil {
				return err
			}
		}
		content, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(content), "\n") {
			for _, re := range rules {
				if re.MatchString(line) {
					t.Errorf("test/recognizer/%s line %d matches a rule of the secret scan", rel, i+1)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir, least := range map[string]int{"corpus": 4} {
		if seen[dir] < least {
			t.Errorf("%d files of data in test/recognizer/%s, want at least %d", seen[dir], dir, least)
		}
	}
}

// TestImageNotices holds that both images carry their notices under /licenses: the product's those of the lists of
// names it embeds and of the list of common passwords, the recognizer's the ones its build gathers (T-R275 says what
// they name).
func TestImageNotices(t *testing.T) {
	for dockerfile, wanted := range map[string][]string{
		"Dockerfile":         {"internal/modules/pseudonymization/names/NOTICE.md /licenses/", "internal/kernel/password/common.LICENSE /licenses/"},
		recognizerDockerfile: {"--from=licenses /licenses /licenses"},
	} {
		lines := continued(read(t, dockerfile))
		last := 0
		for i, l := range lines {
			if strings.HasPrefix(l, "FROM ") {
				last = i
			}
		}
		for _, w := range wanted {
			if !slices.ContainsFunc(lines[last:], func(l string) bool { return strings.HasPrefix(l, "COPY "+w) }) {
				t.Errorf("%s: the last stage does not copy %s", dockerfile, w)
			}
		}
	}
}

// TestRecognizerDeploy is T-R278: the deployments give the recognizer 1,000 MB, none names a variable of the server
// that is gone, and the job, the targets and the tag are those of the one recognizer there is.
func TestRecognizerDeploy(t *testing.T) {
	compose := read(t, "deploy/compose/recognizer/compose.yaml")
	if !regexp.MustCompile(`(?m)^    mem_limit: 1000m$`).MatchString(compose) {
		t.Error("the Compose file does not limit the recognizer to 1000m")
	}
	values := read(t, "deploy/helm/pandokos/values.yaml")
	sidecar := regexp.MustCompile(`(?ms)^recognizer:\n.*?(^\S|\z)`).FindString(values)
	if n := strings.Count(sidecar, "memory: 1000Mi\n"); n != 2 {
		t.Errorf("values.yaml: %d lines of 1000Mi in the recognizer, want the request and the limit", n)
	}

	gone := regexp.MustCompile(`RECOGNIZER_PART_|recognizer2|RECOGNIZER2|pandokos-recognizer:next`)
	for _, f := range tracked(t) {
		if f != "Makefile" && !strings.HasPrefix(f, "deploy/") && !strings.HasPrefix(f, ".github/") {
			continue
		}
		if m := gone.FindString(read(t, f)); m != "" {
			t.Errorf("%s names %s", f, m)
		}
	}

	ci := read(t, ".github/workflows/ci.yml")
	job := jobBlock(t, "ci.yml", ci, "recognizer")
	for _, want := range []string{"scope=recognizer", "tags: pandokos-recognizer:ci", "artifact-name: sbom-recognizer-ci.spdx.json",
		"-run '^TestRecognizer' ./test/compose/", "linux/arm64"} {
		if !strings.Contains(job, want) {
			t.Errorf("the job recognizer of ci.yml does not have %q", want)
		}
	}

	makefile := read(t, "Makefile")
	for _, target := range []string{"recognizer-model", "recognizer-deps", "recognizer-image", "recognizer-texts",
		"recognizer-measure", "recognizer-budget", "test-recognizer"} {
		if !regexp.MustCompile(`(?m)^` + target + `:`).MatchString(makefile) {
			t.Errorf("the Makefile has no target %s", target)
		}
	}
	if !regexp.MustCompile(`(?m)^RECOGNIZER_IMAGE \?= pandokos-recognizer:local$`).MatchString(makefile) {
		t.Error("the local image of the Makefile is not pandokos-recognizer:local")
	}
}

// TestRecognizerDocuments is T-R177: ADR 0102 exists and is linked, the keys are in the configuration reference
// and the guide documents each variable of the process.
func TestRecognizerDocuments(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(root(t), "docs/adr", "0102-*.md"))
	if len(files) != 1 {
		t.Errorf("%d files of ADR 0102, want 1", len(files))
	}
	link := regexp.MustCompile(`\]\((\./)?0102-[a-z0-9-]+\.md\)`)
	for _, number := range []string{"0018", "0038", "0088"} {
		if !link.MatchString(adr(t, number)) {
			t.Errorf("ADR %s does not link to ADR 0102", number)
		}
	}
	if !link.MatchString(read(t, "docs/adr/README.md")) {
		t.Error("the index of the ADRs does not link to ADR 0102")
	}
	reference := read(t, "docs/operations/configuration.md")
	for _, key := range []string{"address", "local_networks", "tls.ca_file", "tls.client_cert_file", "tls.client_key_file",
		"request_timeout", "max_request_bytes", "model_digest"} {
		if !strings.Contains(reference, "`pseudonymization.recognizer."+key+"`") {
			t.Errorf("docs/operations/configuration.md has no key pseudonymization.recognizer.%s", key)
		}
	}
	guide := read(t, "docs/operations/recognizer.md")
	for _, v := range []string{"ADDRESS", "HEALTH_ADDRESS", "THREADS", "QUEUE", "PART_CHARS", "PART_OVERLAP", "TLS_CERT_FILE",
		"TLS_KEY_FILE", "TLS_CLIENT_CA_FILE"} {
		if !strings.Contains(guide, "`RECOGNIZER_"+v+"`") {
			t.Errorf("docs/operations/recognizer.md does not document RECOGNIZER_%s", v)
		}
	}
}

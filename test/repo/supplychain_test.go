package repo

import (
	"crypto/rand"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

var composeImageRE = regexp.MustCompile(`(?m)^\s*image:\s*(\S.*?)\s*$`)

// composeImages returns, per Compose file tracked by git, its image: values.
func composeImages(t *testing.T) map[string][]string {
	t.Helper()
	cmd := exec.Command("git", "ls-files")
	cmd.Dir = root(t)
	listed, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	out := map[string][]string{}
	for _, f := range strings.Split(strings.TrimSpace(string(listed)), "\n") {
		base := path.Base(f)
		if !strings.HasSuffix(base, ".yaml") && !strings.HasSuffix(base, ".yml") {
			continue
		}
		if !strings.HasPrefix(base, "compose") && !strings.HasPrefix(base, "docker-compose") && base != "override.yaml" {
			continue
		}
		var images []string
		for _, m := range composeImageRE.FindAllStringSubmatch(read(t, f), -1) {
			v := m[1]
			if i := strings.Index(v, " #"); i >= 0 {
				v = strings.TrimSpace(v[:i])
			}
			images = append(images, strings.Trim(v, `"'`))
		}
		out[f] = images
	}
	return out
}

// jobBlock returns the text of a job of a workflow: from its line at two spaces of indentation to
// the next job.
func jobBlock(t *testing.T, workflow, text, name string) string {
	t.Helper()
	i := regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(name) + `:\s*$`).FindStringIndex(text)
	if i == nil {
		t.Fatalf("%s has no job %s", workflow, name)
	}
	rest := text[i[1]:]
	if j := regexp.MustCompile(`(?m)^  [A-Za-z0-9_-]+:\s*$`).FindStringIndex(rest); j != nil {
		rest = rest[:j[0]]
	}
	return text[i[0]:i[1]] + rest
}

// stepBlock returns the step of that name of a job: from its name to the next step.
func stepBlock(t *testing.T, job, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(job, "      - name: "+name+"\n")
	if !ok {
		t.Fatalf("the job has no step %q", name)
	}
	rest, _, _ = strings.Cut(rest, "\n      - ")
	return rest
}

// hasJob reports whether the workflow has a job of that name.
func hasJob(text, name string) bool {
	return regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(name) + `:\s*$`).MatchString(text)
}

var fuzzTimeRE = regexp.MustCompile(`make fuzz FUZZTIME=(\d+[smh])\b`)

// TestFuzzRunsInCI is T-R92 (sprint 12.2, section 5.10): ci.yml has a job fuzz that runs make fuzz
// with a FUZZTIME, without continue-on-error; scheduled.yml has a schedule trigger and a job that
// runs make fuzz with a longer one; no workflow names a fuzz target (the Makefile is the one list).
func TestFuzzRunsInCI(t *testing.T) {
	wf := workflows(t)
	ci, ok := wf["ci.yml"]
	if !ok {
		t.Fatal("no ci.yml")
	}
	job := jobBlock(t, "ci.yml", ci, "fuzz")
	m := fuzzTimeRE.FindStringSubmatch(job)
	if m == nil {
		t.Fatalf("the job fuzz of ci.yml does not run make fuzz FUZZTIME=<duration>:\n%s", job)
	}
	if strings.Contains(job, "continue-on-error") {
		t.Error("the job fuzz of ci.yml has continue-on-error: a crash must fail the job")
	}
	if !strings.Contains(job, "timeout-minutes:") {
		t.Error("the job fuzz of ci.yml has no timeout-minutes")
	}
	short, err := time.ParseDuration(m[1])
	if err != nil {
		t.Fatal(err)
	}

	sched, ok := wf["scheduled.yml"]
	if !ok {
		t.Fatal("no scheduled.yml")
	}
	if !regexp.MustCompile(`(?m)^  schedule:\s*$`).MatchString(sched) || !strings.Contains(sched, "cron:") {
		t.Error("scheduled.yml has no schedule trigger")
	}
	sm := fuzzTimeRE.FindStringSubmatch(jobBlock(t, "scheduled.yml", sched, "fuzz"))
	if sm == nil {
		t.Fatal("the job fuzz of scheduled.yml does not run make fuzz FUZZTIME=<duration>")
	}
	if long, err := time.ParseDuration(sm[1]); err != nil || long <= short {
		t.Errorf("the nightly FUZZTIME %s is not longer than the one of the pull request %s", sm[1], m[1])
	}
	if strings.Contains(jobBlock(t, "scheduled.yml", sched, "fuzz"), "continue-on-error") {
		t.Error("the job fuzz of scheduled.yml has continue-on-error")
	}
	for name, text := range wf {
		if strings.Contains(text, "-fuzz ") || strings.Contains(text, "go test -fuzz") {
			t.Errorf("%s names a fuzz target: the workflows call make fuzz", name)
		}
	}
	// The list both workflows run has the targets of pseudonymization: the recognizer's two, the tokens and the
	// documents.
	for _, target := range []string{"FuzzFind", "FuzzDecode", "FuzzScan", "FuzzDocument"} {
		if !strings.Contains(read(t, "Makefile"), "-fuzz '^"+target+"$$'") {
			t.Errorf("make fuzz does not run %s", target)
		}
	}
}

var (
	pinnedImageRE = regexp.MustCompile(`^[^\s:@$]+(:[^\s@$]+)?@sha256:[0-9a-f]{64}$`)
	// The two variables of the Pandokos image and the two of the recognizer's that Compose files may hold (T-R93).
	imageVariableRE = regexp.MustCompile(`^\$\{PANDOKOS_IMAGE:-ghcr\.io/pandokos/pandokos:[0-9]+\.[0-9]+\}$|^\$\{PANDOKOS_TEST_IMAGE:\?\}$|` +
		`^\$\{PANDOKOS_RECOGNIZER_IMAGE:-ghcr\.io/pandokos/pandokos-recognizer:[0-9]+\.[0-9]+\}$|^\$\{PANDOKOS_TEST_RECOGNIZER_IMAGE:\?\}$`)
	goRunRE        = regexp.MustCompile(`\bgo (run|install)\s+((?:-[^\s]+\s+)*)(\S+)`)
	exactVersionRE = regexp.MustCompile(`@v\d+\.\d+\.\d+([-+][0-9A-Za-z.+-]+)?$`)
)

// TestEverythingPinned is T-R93: every image of every Compose file of the repository and every FROM
// of every Dockerfile is name:tag@sha256:<64 hex>, except the two variables of the Pandokos image and the two of the
// recognizer's;
// every go run and go install of a module in a workflow or the Makefile names an exact version; no
// workflow uses @latest, @main or @master anywhere. The PostgreSQL and Valkey servers carry the exact version
// as their tag (ADR 0080), not a major that moves: a new patch arrives as a new version, not only a new digest.
func TestEverythingPinned(t *testing.T) {
	t.Run("PostgreSQL and Valkey by their exact version", func(t *testing.T) {
		exact := regexp.MustCompile(`^(postgres|valkey/valkey):` + exactAlpineTag)
		n := 0
		for file, list := range composeImages(t) {
			for _, img := range list {
				if strings.HasPrefix(img, "postgres:") || strings.HasPrefix(img, "valkey/valkey:") {
					n++
					if !exact.MatchString(img) {
						t.Errorf("%s: the image %q is not <name>:<major>.<minor>[.<patch>]-alpine@sha256:<digest>", file, img)
					}
				}
			}
		}
		// The test database and its majors, the drill, the identity providers, Valkey and its Sentinel
		// topology, both reference deployments.
		if n < 12 {
			t.Errorf("%d PostgreSQL and Valkey images: the test would prove nothing", n)
		}
	})

	t.Run("Compose images", func(t *testing.T) {
		images := composeImages(t)
		n := 0
		for file, list := range images {
			for _, img := range list {
				n++
				if !pinnedImageRE.MatchString(img) && !imageVariableRE.MatchString(img) {
					t.Errorf("%s: the image %q is not name:tag@sha256:<digest>", file, img)
				}
			}
		}
		if n < 10 {
			t.Errorf("%d images in %d Compose files: the test would prove nothing", n, len(images))
		}
		// Sprint 8.1: the new Compose files are among them, with images in each.
		for _, f := range []string{"deploy/compose/replicas/compose.yaml", "deploy/compose/replicas/compose.haproxy.yaml", "deploy/compose/replicas/compose.traefik.yaml",
			"test/valkey/compose.yaml", "test/valkey/compose.sentinel.yaml",
			// The supported majors (ADR 0080): each has an image of its own.
			"test/valkey/floor/compose.yaml", "test/db/latest/compose.yaml", "test/db/pg17/compose.yaml", "test/db/pg18/compose.yaml",
			// The override of the recognizer (sprint 16.1).
			"deploy/compose/recognizer/compose.yaml"} {
			if len(images[f]) == 0 {
				t.Errorf("%s has no image of its own among the Compose files of the repository", f)
			}
		}
	})

	t.Run("Dockerfiles", func(t *testing.T) {
		cmd := exec.Command("git", "ls-files")
		cmd.Dir = root(t)
		listed, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		froms := 0
		for _, f := range strings.Split(strings.TrimSpace(string(listed)), "\n") {
			base := path.Base(f)
			if base != "Dockerfile" && !strings.HasPrefix(base, "Dockerfile.") && !strings.HasSuffix(base, ".Dockerfile") {
				continue
			}
			n, bad := unpinnedFroms(read(t, f))
			froms += n
			for _, img := range bad {
				t.Errorf("%s: FROM %s is not name:tag@sha256:<digest>", f, img)
			}
		}
		if froms == 0 {
			t.Error("no FROM of any Dockerfile: the test would prove nothing")
		}
	})

	t.Run("modules run by version", func(t *testing.T) {
		makefile := read(t, "Makefile")
		vars := map[string]string{}
		for _, m := range regexp.MustCompile(`(?m)^([A-Z][A-Z0-9_]*)\s*:?=\s*(\S+)\s*$`).FindAllStringSubmatch(makefile, -1) {
			vars[m[1]] = m[2]
		}
		sources := map[string]string{"Makefile": makefile}
		for name, text := range workflows(t) {
			sources[".github/workflows/"+name] = text
		}
		runs := 0
		for file, text := range sources {
			for _, m := range goRunRE.FindAllStringSubmatch(text, -1) {
				target := m[3]
				if v, ok := strings.CutPrefix(target, "$("); ok {
					target = vars[strings.TrimSuffix(v, ")")]
				}
				if target == "" || strings.HasPrefix(target, "./") || strings.HasPrefix(target, "-") || strings.HasPrefix(target, "$") {
					continue // a package of this repository, or a flag
				}
				runs++
				if !exactVersionRE.MatchString(target) {
					t.Errorf("%s: go %s %s does not name an exact version", file, m[1], target)
				}
			}
			for _, bad := range []string{"@latest", "@main", "@master"} {
				if strings.Contains(text, bad) {
					t.Errorf("%s uses %s", file, bad)
				}
			}
		}
		if runs < 3 {
			t.Errorf("%d modules run by version: the test would prove nothing", runs)
		}
	})
}

// TestBuilderIsPinned: every workflow that sets up a builder names the image of BuildKit by version and digest, the one
// of .github/buildkit/Dockerfile, which Dependabot updates.
func TestBuilderIsPinned(t *testing.T) {
	m := regexp.MustCompile(`(?m)^FROM (\S+)$`).FindStringSubmatch(read(t, ".github/buildkit/Dockerfile"))
	if m == nil || !pinnedImageRE.MatchString(m[1]) || !strings.HasPrefix(m[1], "moby/buildkit:v") {
		t.Fatalf(".github/buildkit/Dockerfile does not name moby/buildkit:v<version>@sha256:<digest>: %v", m)
	}
	builders := map[string]int{}
	for name, text := range workflows(t) {
		for _, step := range regexp.MustCompile(`(?m)^      - `).Split(text, -1) {
			if !strings.Contains(step, "uses: docker/setup-buildx-action@") {
				continue
			}
			builders[name]++
			if image := regexp.MustCompile(`(?m)^          driver-opts: image=(\S+)$`).FindStringSubmatch(step); image == nil || image[1] != m[1] {
				t.Errorf("%s: a builder without \"driver-opts: image=%s\", the image of .github/buildkit/Dockerfile: %v", name, m[1], image)
			}
		}
	}
	if builders["release.yml"] < 2 || builders["ci.yml"] == 0 {
		t.Errorf("the builders of the workflows are %v: the test would prove nothing", builders)
	}
}

// TestSBOMsAreMadeWithoutWritePermissions: in release.yml the SBOMs are made in a job that can only read, another job
// signs them, and what is verified and published waits for both.
func TestSBOMsAreMadeWithoutWritePermissions(t *testing.T) {
	var w struct {
		Permissions map[string]string `yaml:"permissions"`
		Jobs        map[string]struct {
			Needs       any `yaml:"needs"`
			Permissions map[string]string
			Steps       []struct{ Uses, Run string }
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(read(t, ".github/workflows/release.yml")), &w); err != nil {
		t.Fatal(err)
	}
	needs := func(job, other string) bool {
		list, _ := w.Jobs[job].Needs.([]any)
		return slices.Contains(list, any(other))
	}
	var makers, signers []string
	made, signed := 0, 0
	for name, job := range w.Jobs {
		permissions := job.Permissions
		if permissions == nil {
			permissions = w.Permissions
		}
		for _, step := range job.Steps {
			if strings.HasPrefix(step.Uses, "anchore/sbom-action@") {
				made++
				makers = append(makers, name)
				for what, level := range permissions {
					if level != "read" {
						t.Errorf("the job %s makes an SBOM and has %s: %s", name, what, level)
					}
				}
			}
			if strings.Contains(step.Run, "cosign attest --yes --type spdxjson") {
				signed++
				signers = append(signers, name)
			}
		}
	}
	if made != 2 || signed != 2 {
		t.Fatalf("%d SBOMs made and %d signed, want one of each for each image", made, signed)
	}
	for _, signer := range signers {
		for _, maker := range makers {
			if !needs(signer, maker) {
				t.Errorf("the job %s signs an SBOM and does not need %s, which makes it", signer, maker)
			}
		}
		if !needs("verify", signer) {
			t.Errorf("verify does not need %s", signer)
		}
	}
	if !needs("publish", "verify") {
		t.Error("publish does not need verify")
	}
}

// releaseStep and releaseJob are what the tests read of release.yml.
type releaseStep struct {
	ID, Name, Uses, Run string
	If                  string
	With                map[string]any
	Env                 map[string]string
	ContinueOnError     any `yaml:"continue-on-error"`
}

// title is what a test calls a step: its name, or its id, or what it runs.
func (s releaseStep) title() string {
	for _, v := range []string{s.Name, s.ID, s.Uses} {
		if v != "" {
			return v
		}
	}
	return s.Run
}

type releaseJob struct {
	Needs           any
	If              string
	Uses            string
	RunsOn          string `yaml:"runs-on"`
	Permissions     map[string]string
	Timeout         int `yaml:"timeout-minutes"`
	ContinueOnError any `yaml:"continue-on-error"`
	Outputs         map[string]string
	Env             map[string]string
	Steps           []releaseStep
}

// needs lists the jobs that the job waits for.
func (j releaseJob) needs() []string {
	if one, ok := j.Needs.(string); ok {
		return []string{one}
	}
	list, _ := j.Needs.([]any)
	out := make([]string, 0, len(list))
	for _, n := range list {
		s, _ := n.(string)
		out = append(out, s)
	}
	return out
}

// TestReleaseJobsAndTheirPermissions: only a version tag of this repository starts the release; each job has the
// permissions of a closed list; the chart is pushed after the images were verified and the release is created after the
// chart was; two releases wait for each other; a value from outside reaches a script through its environment.
func TestReleaseJobsAndTheirPermissions(t *testing.T) {
	var w struct {
		Name        string
		On          map[string]any `yaml:"on"`
		Permissions map[string]string
		Concurrency struct {
			Group  string
			Cancel any `yaml:"cancel-in-progress"`
		}
		Env  map[string]string
		Jobs map[string]releaseJob
	}
	// A member that this test does not know, such as a shell or a directory of its own, is refused.
	decoder := yaml.NewDecoder(strings.NewReader(read(t, ".github/workflows/release.yml")))
	decoder.KnownFields(true)
	if err := decoder.Decode(&w); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"push": map[string]any{"tags": []any{"v*"}}}; !reflect.DeepEqual(w.On, want) {
		t.Errorf("the release starts on %v, want %v and nothing else", w.On, want)
	}
	if w.Concurrency.Group != "release" || w.Concurrency.Cancel != false {
		t.Errorf("the concurrency group is %+v, want one group \"release\" for every tag, which cancels no run", w.Concurrency)
	}
	if want := map[string]string{"IMAGE": "ghcr.io/pandokos/pandokos", "RECOGNIZER_IMAGE": "ghcr.io/pandokos/pandokos-recognizer",
		"CHART": "ghcr.io/pandokos/charts/pandokos"}; !reflect.DeepEqual(w.Env, want) {
		t.Errorf("the release publishes at %v, want %v", w.Env, want)
	}

	reads := map[string]string{"contents": "read"}
	publishes := map[string]string{"contents": "read", "packages": "write", "id-token": "write", "attestations": "write"}
	verifies := map[string]string{"contents": "read", "packages": "read", "attestations": "read"}
	want := map[string]map[string]string{
		"check-tag": reads, "ci": reads,
		"image": publishes, "recognizer-image": publishes, "chart": publishes,
		"sbom":        {"contents": "read", "packages": "read"},
		"attest-sbom": {"contents": "read", "actions": "read", "packages": "write", "id-token": "write"},
		"verify":      verifies, "verify-chart": verifies,
		"publish": {"contents": "write", "actions": "read"},
	}
	for name, job := range w.Jobs {
		permissions := job.Permissions
		if permissions == nil {
			permissions = w.Permissions
		}
		if !reflect.DeepEqual(permissions, want[name]) {
			t.Errorf("the job %s has the permissions %v, want %v", name, permissions, want[name])
		}
		if name == "check-tag" {
			if job.If != "github.repository == 'pandokos/pandokos'" {
				t.Errorf("check-tag runs if %q", job.If)
			}
		} else if job.If != "" || !slices.Contains(job.needs(), "check-tag") && name != "sbom" && name != "attest-sbom" && name != "verify-chart" {
			t.Errorf("the job %s runs if %q and needs %v: it must wait for check-tag and have no condition of its own", name, job.If, job.needs())
		}
		if job.ContinueOnError != nil {
			t.Errorf("the job %s has continue-on-error", name)
		}
		for _, step := range job.Steps {
			if step.If != "" || step.ContinueOnError != nil {
				t.Errorf("a step of the job %s has a condition or continue-on-error: %+v", name, step)
			}
			if strings.Contains(step.Run, "${{") {
				t.Errorf("a script of the job %s holds an expression, which becomes part of its text; give it through env:\n%s", name, step.Run)
			}
		}
	}
	if len(w.Jobs) != len(want) {
		t.Errorf("release.yml has %d jobs, want %d", len(w.Jobs), len(want))
	}
	for job, needs := range map[string][]string{
		"image": {"ci"}, "recognizer-image": {"ci"}, "sbom": {"image", "recognizer-image"}, "attest-sbom": {"sbom"},
		"verify": {"image", "recognizer-image", "attest-sbom"}, "chart": {"verify"}, "verify-chart": {"chart"},
		"publish": {"image", "recognizer-image", "chart", "verify", "verify-chart"},
	} {
		for _, other := range needs {
			if !slices.Contains(w.Jobs[job].needs(), other) {
				t.Errorf("the job %s does not need %s", job, other)
			}
		}
	}
	for _, job := range []string{"chart", "verify-chart"} {
		if w.Jobs[job].Timeout == 0 {
			t.Errorf("the job %s has no timeout", job)
		}
	}
	// What is signed, attested, verified and named on the page is what this run pushed.
	if got := w.Jobs["chart"].Outputs["digest"]; got != "${{ steps.push.outputs.digest }}" {
		t.Errorf("the digest of the job chart is %q, not the one of its push", got)
	}
	const (
		tag, token              = "${{ github.ref_name }}", "${{ github.token }}"
		image, recognizer       = "${{ needs.image.outputs.digest }}", "${{ needs.recognizer-image.outputs.digest }}"
		pushedChart, built      = "${{ needs.chart.outputs.digest }}", "${{ steps.build.outputs.digest }}"
		identity                = "https://github.com/${{ github.repository }}/.github/workflows/release.yml@${{ github.ref }}"
		issuer                  = "https://token.actions.githubusercontent.com"
		helm, identified, quiet = "local/tools/helm", ` --certificate-identity "$IDENTITY" --certificate-oidc-issuer "$ISSUER"`, " > /dev/null"
	)
	for name, want := range map[string]map[string]string{
		"check-tag": nil, "ci": nil, "image": nil, "recognizer-image": nil,
		"sbom":         {"DIGEST": image, "RECOGNIZER_DIGEST": recognizer},
		"attest-sbom":  {"DIGEST": image, "RECOGNIZER_DIGEST": recognizer, "GH_TOKEN": token},
		"verify":       {"DIGEST": image, "RECOGNIZER_DIGEST": recognizer, "VERSION": "${{ needs.check-tag.outputs.version }}", "IDENTITY": identity, "ISSUER": issuer},
		"chart":        {"TAG": tag, "HELM": helm},
		"verify-chart": {"TAG": tag, "HELM": helm, "CHART_DIGEST": pushedChart, "IDENTITY": identity, "ISSUER": issuer},
		"publish":      {"TAG": tag, "GH_TOKEN": token, "DIGEST": image, "RECOGNIZER_DIGEST": recognizer, "CHART_DIGEST": pushedChart},
	} {
		if got := w.Jobs[name].Env; !reflect.DeepEqual(got, want) {
			t.Errorf("the job %s has the environment %v, want %v", name, got, want)
		}
	}

	// Every step with an environment of its own, and every step that signs, attests or verifies: its environment and
	// the whole of what it runs. "" stands for a script that other tests run.
	type step struct {
		run string
		env map[string]string
	}
	tagged := map[string]string{"TAG": tag, "GH_TOKEN": token}
	withToken := map[string]string{"GH_TOKEN": token}
	wantSteps := map[string]step{
		"check-tag/v": {"", tagged},
		"check-tag/The chart has the version of the tag": {"sh .github/scripts/chart-version.sh", map[string]string{"TAG": tag}},
		"image/tags":                                            {"", tagged},
		"image/Sign the image":                                  {`cosign sign --yes "${IMAGE}@${DIGEST}"`, map[string]string{"DIGEST": built}},
		"recognizer-image/tags":                                 {"", tagged},
		"recognizer-image/Sign the image":                       {`cosign sign --yes "${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}"`, map[string]string{"RECOGNIZER_DIGEST": built}},
		"attest-sbom/Attest the SBOM":                           {`cosign attest --yes --type spdxjson --predicate sbom.spdx.json "${IMAGE}@${DIGEST}"`, nil},
		"attest-sbom/Attest the SBOM of the recognizer":         {`cosign attest --yes --type spdxjson --predicate sbom-recognizer.spdx.json "${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}"`, nil},
		"verify/Verify the signature":                           {`cosign verify "${IMAGE}@${DIGEST}"` + identified + quiet, nil},
		"verify/Verify the SBOM attestation":                    {`cosign verify-attestation "${IMAGE}@${DIGEST}" --type spdxjson` + identified + quiet, nil},
		"verify/Verify the build provenance":                    {`gh attestation verify "oci://${IMAGE}@${DIGEST}" --repo "$GITHUB_REPOSITORY" --cert-identity "$IDENTITY"`, withToken},
		"verify/Verify the signature of the recognizer":         {`cosign verify "${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}"` + identified + quiet, nil},
		"verify/Verify the SBOM attestation of the recognizer":  {`cosign verify-attestation "${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}" --type spdxjson` + identified + quiet, nil},
		"verify/Verify the build provenance of the recognizer":  {`gh attestation verify "oci://${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}" --repo "$GITHUB_REPOSITORY" --cert-identity "$IDENTITY"`, withToken},
		"chart/Refuse a published release":                      {"sh .github/scripts/release-tags.sh", withToken},
		"chart/Sign the chart":                                  {`cosign sign --yes "${CHART}@${CHART_DIGEST}"`, map[string]string{"CHART_DIGEST": "${{ steps.push.outputs.digest }}"}},
		"verify-chart/Verify the signature of the chart":        {`cosign verify "${CHART}@${CHART_DIGEST}"` + identified + quiet, nil},
		"verify-chart/Verify the build provenance of the chart": {`gh attestation verify "oci://${CHART}@${CHART_DIGEST}" --repo "$GITHUB_REPOSITORY" --cert-identity "$IDENTITY"`, withToken},
	}
	got := map[string]step{}
	runs := map[string][]string{}
	for name, job := range w.Jobs {
		for _, s := range job.Steps {
			key := name + "/" + s.title()
			if s.Env != nil || strings.Contains(s.Run, "cosign") || strings.Contains(s.Run, "gh attestation") {
				if _, twice := got[key]; twice {
					t.Errorf("two steps are called %s", key)
				}
				one := step{s.Run, s.Env}
				if want, ok := wantSteps[key]; ok && want.run == "" {
					one.run = ""
				}
				got[key] = one
			}
			if s.Run != "" {
				runs[name] = append(runs[name], s.Run)
			}
		}
	}
	for key, want := range wantSteps {
		if !reflect.DeepEqual(got[key], want) {
			t.Errorf("the step %s is\n%+v, want\n%+v", key, got[key], want)
		}
	}
	for key := range got {
		if _, ok := wantSteps[key]; !ok {
			t.Errorf("a step that signs, verifies or has an environment is not in the list of this test: %s: %+v", key, got[key])
		}
	}
	// The two jobs of the chart run this and nothing else.
	for name, want := range map[string][]string{
		"chart": {"make chart-tools", "sh .github/scripts/release-tags.sh", "sh .github/scripts/package-chart.sh package",
			"set -eu\ndigest=$(sh .github/scripts/push-chart.sh \"package/pandokos-${TAG#v}.tgz\" \"oci://${CHART%/*}\")\necho \"digest=$digest\" >> \"$GITHUB_OUTPUT\"\n",
			wantSteps["chart/Sign the chart"].run},
		"verify-chart": {"make chart-tools", wantSteps["verify-chart/Verify the signature of the chart"].run,
			wantSteps["verify-chart/Verify the build provenance of the chart"].run, `sh .github/scripts/check-chart.sh "oci://${CHART}@${CHART_DIGEST}" pulled`},
	} {
		if !reflect.DeepEqual(runs[name], want) {
			t.Errorf("the job %s runs\n%q, want\n%q", name, runs[name], want)
		}
	}
	attested := map[string]string{}
	for name, job := range w.Jobs {
		for _, step := range job.Steps {
			if strings.HasPrefix(step.Uses, "actions/attest-build-provenance@") {
				subject, _ := step.With["subject-name"].(string)
				digest, _ := step.With["subject-digest"].(string)
				attested[name] = subject + " " + digest
				if step.With["push-to-registry"] != true {
					t.Errorf("the job %s does not push its provenance to the registry", name)
				}
			}
		}
	}
	if want := map[string]string{
		"image":            "${{ env.IMAGE }} ${{ steps.build.outputs.digest }}",
		"recognizer-image": "${{ env.RECOGNIZER_IMAGE }} ${{ steps.build.outputs.digest }}",
		"chart":            "${{ env.CHART }} ${{ steps.push.outputs.digest }}",
	}; !reflect.DeepEqual(attested, want) {
		t.Errorf("the provenance is of %v, want %v", attested, want)
	}

	// A job that pushes asks for the tags itself and before: the outputs of an earlier job are those of the first run
	// when a job is run again.
	pushes := regexp.MustCompile(`\bpush\b|imagetools create|gh release (create|upload|edit)|cosign (copy|attach|upload)`)
	comment := regexp.MustCompile(`(?m)^\s*#.*$`)
	pushing := map[string]int{}
	for name, job := range w.Jobs {
		asked := false
		for _, step := range job.Steps {
			asked = asked || strings.Contains(step.Run, "release-tags.sh")
			n := len(pushes.FindAllString(comment.ReplaceAllString(step.Run, ""), -1))
			if v, ok := step.With["push"]; ok && v != false {
				n++
			}
			if n == 0 {
				continue
			}
			pushing[name] += n
			if !asked {
				t.Errorf("the job %s pushes before it has run release-tags.sh", name)
			}
			if tags, ok := step.With["tags"]; ok && tags != "${{ steps.tags.outputs.tags }}" {
				t.Errorf("the job %s pushes the tags %v, not those of the script", name, tags)
			}
		}
	}
	if want := map[string]int{"image": 1, "recognizer-image": 1, "chart": 1, "publish": 1}; !reflect.DeepEqual(pushing, want) {
		t.Errorf("the jobs push so many times: %v, want %v", pushing, want)
	}
}

// dependabotEntries returns the (ecosystem, directory) pairs of dependabot.yml, of an entry's
// directory or of each item of its directories.
func dependabotEntries(t *testing.T) map[[2]string]bool {
	t.Helper()
	var d struct {
		Updates []struct {
			Ecosystem   string   `yaml:"package-ecosystem"`
			Directory   string   `yaml:"directory"`
			Directories []string `yaml:"directories"`
		} `yaml:"updates"`
	}
	if err := yaml.Unmarshal([]byte(read(t, ".github/dependabot.yml")), &d); err != nil {
		t.Fatal(err)
	}
	out := map[[2]string]bool{}
	for _, u := range d.Updates {
		for _, dir := range append([]string{u.Directory}, u.Directories...) {
			if dir != "" {
				out[[2]string{u.Ecosystem, dir}] = true
			}
		}
	}
	return out
}

// TestDependabotCoverage is T-R94: every directory that holds a go.mod, a Compose file with a
// pinned image, a Dockerfile, a requirements.txt or a package.json, and .github/workflows, has an
// entry of the right ecosystem in dependabot.yml, and no entry names a directory that does not
// exist.
func TestDependabotCoverage(t *testing.T) {
	entries := dependabotEntries(t)
	if len(entries) < 5 {
		t.Fatalf("%d entries read from dependabot.yml", len(entries))
	}
	dir := func(f string) string {
		d := path.Dir(f)
		if d == "." {
			return "/"
		}
		return "/" + d
	}
	need := map[[2]string]string{{"github-actions", "/"}: ".github/workflows"}
	cmd := exec.Command("git", "ls-files")
	cmd.Dir = root(t)
	listed, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range strings.Split(strings.TrimSpace(string(listed)), "\n") {
		base := path.Base(f)
		switch {
		case base == "go.mod":
			need[[2]string{"gomod", dir(f)}] = f
		case base == "requirements.txt":
			need[[2]string{"pip", dir(f)}] = f
		case base == "package.json":
			need[[2]string{"npm", dir(f)}] = f
		case base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile."):
			need[[2]string{"docker", dir(f)}] = f
		}
	}
	for f, images := range composeImages(t) {
		for _, img := range images {
			if strings.Contains(img, "@sha256:") {
				need[[2]string{"docker-compose", dir(f)}] = f
			}
		}
	}
	// Sprint 8.1: the new Compose directories have an entry, named here so that dropping a file does not drop the entry.
	need[[2]string{"docker-compose", "/deploy/compose/replicas"}] = "the replicas reference (sprint 8.1)"
	need[[2]string{"docker-compose", "/test/valkey"}] = "the test Valkey and the Sentinel topology (sprint 8.1)"
	var missing []string
	for key, why := range need {
		if !entries[key] {
			missing = append(missing, key[0]+" "+key[1]+" (for "+why+")")
		}
	}
	sort.Strings(missing)
	for _, m := range missing {
		t.Errorf("dependabot.yml has no entry for %s", m)
	}
	for key := range entries {
		if st, err := os.Stat(filepath.Join(root(t), filepath.FromSlash(strings.TrimPrefix(key[1], "/")))); err != nil || !st.IsDir() {
			t.Errorf("dependabot.yml names the directory %s (%s), which does not exist", key[1], key[0])
		}
	}
}

var verifyCommandRE = regexp.MustCompile(`(?m)\b(cosign (sign|verify|verify-attestation|attest)|gh attestation (verify|download))\b[^\n]*`)

// TestReleaseVerifiesWhatItPublishes is T-R95: release.yml checks the object type of the tag, every
// cosign and gh attestation command names the digest of one of the two images or of the chart, verify scans that reference with the
// thresholds of ci.yml and publish needs verify; each command of "Verifying a release" in the
// container guide names @sha256: and none names a tag alone; each verification of the workflow has
// its command in the guide; ADR 0018 no longer says that binaries are signed.
func TestReleaseVerifiesWhatItPublishes(t *testing.T) {
	release := read(t, ".github/workflows/release.yml")
	ci := read(t, ".github/workflows/ci.yml")

	t.Run("the tag is annotated", func(t *testing.T) {
		job := jobBlock(t, "release.yml", release, "check-tag")
		// The API is used: the checkout of a tag push can leave a lightweight ref locally.
		if !regexp.MustCompile(`cat-file -t|%\(objecttype\)|git/ref/tags/\S*\s+--jq \.object\.type`).MatchString(job) {
			t.Error("check-tag does not test the object type of the tag (gh api .../git/ref/tags/$TAG --jq .object.type)")
		}
	})

	t.Run("the tag's signature is verified", func(t *testing.T) {
		job := jobBlock(t, "release.yml", release, "check-tag")
		if !strings.Contains(job, "gpg.ssh.allowedSignersFile=.github/allowed_signers verify-tag \"$TAG\"") {
			t.Error("check-tag does not verify the tag against .github/allowed_signers (git verify-tag)")
		}
		if i, j := strings.Index(job, "merge-base --is-ancestor"), strings.Index(job, "verify-tag"); i < 0 || j < i {
			t.Error("check-tag verifies the signature before it checks that the commit is on a protected branch, which is what makes the file trustworthy")
		}
		// Each entry names a principal before the key; a line copied from a .pub file (key first) is
		// read by ssh-keygen as an invalid key and no tag would verify.
		entry := regexp.MustCompile(`^\S+@\S+ (?:namespaces="git" )?(?:ssh-ed25519|ecdsa-sha2-nistp256|sk-ssh-ed25519@openssh\.com) [A-Za-z0-9+/]+=*$`)
		var keys int
		for _, line := range strings.Split(read(t, ".github/allowed_signers"), "\n") {
			if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			keys++
			if !entry.MatchString(line) {
				t.Errorf(".github/allowed_signers has an entry that is not \"principal [namespaces=\\\"git\\\"] type key\": %q", line)
			}
		}
		if keys == 0 {
			t.Error(".github/allowed_signers has no key")
		}
	})

	t.Run("every command names the digest", func(t *testing.T) {
		commands := verifyCommandRE.FindAllString(release, -1)
		if len(commands) < 4 {
			t.Errorf("%d cosign and gh attestation commands in release.yml", len(commands))
		}
		second, third := 0, 0
		for _, c := range commands {
			// The recognizer's image is the second one the release publishes (sprint 16.1).
			if strings.Contains(c, "${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}") {
				second++
			} else if strings.Contains(c, "${CHART}@${CHART_DIGEST}") {
				third++
			} else if !strings.Contains(c, "${IMAGE}@${DIGEST}") {
				t.Errorf("a command that does not name the digest of one of the images or of the chart: %s", c)
			}
		}
		// An attestation counts when this workflow made it, at this tag.
		for _, c := range commands {
			if strings.HasPrefix(c, "gh attestation verify") && !strings.Contains(c, `--cert-identity "$IDENTITY"`) {
				t.Errorf("a command that does not name the workflow and the tag: %s", c)
			}
		}
		if second < 4 {
			t.Errorf("%d commands of release.yml name ${RECOGNIZER_IMAGE}@${RECOGNIZER_DIGEST}: it is signed, attested and verified", second)
		}
		// The signature is made and verified, and the provenance is verified; the chart has no SBOM.
		if third != 3 {
			t.Errorf("%d commands of release.yml name ${CHART}@${CHART_DIGEST}, want 3", third)
		}
	})

	t.Run("verify scans the digest and publish needs verify", func(t *testing.T) {
		verify := jobBlock(t, "release.yml", release, "verify")
		scan := regexp.MustCompile(`(?s)uses: anchore/scan-action@[0-9a-f]{40}.*?(?:\n      - |\z)`).FindString(verify)
		if scan == "" {
			t.Fatal("the job verify has no scan step (anchore/scan-action)")
		}
		if !regexp.MustCompile(`image:[^\n]*IMAGE[^\n]*@[^\n]*DIGEST`).MatchString(scan) {
			t.Errorf("the scan of verify is not of ${IMAGE}@${DIGEST}:\n%s", scan)
		}
		ciScan := regexp.MustCompile(`(?s)uses: anchore/scan-action@[0-9a-f]{40}.*?(?:\n      - |\z)`).FindString(ci)
		if ciScan == "" {
			t.Fatal("ci.yml has no scan step")
		}
		for _, key := range []string{"fail-build", "severity-cutoff", "only-fixed"} {
			re := regexp.MustCompile(key + `:\s*(\S+)`)
			a, b := re.FindStringSubmatch(ciScan), re.FindStringSubmatch(scan)
			if a == nil || b == nil || a[1] != b[1] {
				t.Errorf("the scan of verify does not have the %s of the scan of ci.yml (%v and %v)", key, b, a)
			}
		}
		if idx := strings.Index(verify, "Verify the build provenance"); idx < 0 || strings.Index(verify, "anchore/scan-action") < idx {
			t.Error("the scan of verify does not come after the provenance check")
		}
		publish := jobBlock(t, "release.yml", release, "publish")
		if !regexp.MustCompile(`needs:\s*\[[^\]]*\bverify\b`).MatchString(publish) {
			t.Error("publish does not need verify")
		}
	})

	t.Run("the guide verifies by digest", func(t *testing.T) {
		guide := read(t, "docs/operations/container.md")
		i := strings.Index(guide, "\n## Verifying a release")
		if i < 0 {
			t.Fatal("the container guide has no section 'Verifying a release'")
		}
		section := guide[i+1:]
		if j := strings.Index(section[3:], "\n## "); j >= 0 {
			section = section[:j+3]
		}
		// A command can continue on the next lines with a backslash.
		section = regexp.MustCompile(`\\\n\s*`).ReplaceAllString(section, " ")
		got, recognizer, chart := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for _, c := range verifyCommandRE.FindAllStringSubmatch(section, -1) {
			head := c[1]
			got[head] = true
			if strings.Contains(c[0], "pandokos-recognizer@sha256:") {
				recognizer[head] = true
			}
			if strings.Contains(c[0], "ghcr.io/pandokos/charts/pandokos@sha256:") {
				chart[head] = true
			}
			if !strings.Contains(c[0], "@sha256:") {
				t.Errorf("a command of the guide that does not name @sha256: %s", c[0])
			}
			if !regexp.MustCompile(`--cert(ificate)?-identity "https://github\.com/pandokos/pandokos/\.github/workflows/release\.yml@refs/tags/v<version>"`).MatchString(c[0]) {
				t.Errorf("a command of the guide that does not name the release workflow and the tag: %s", c[0])
			}
		}
		for _, c := range verifyCommandRE.FindAllStringSubmatch(release, -1) {
			if strings.HasPrefix(c[1], "cosign sign") || strings.HasPrefix(c[1], "cosign attest") {
				continue // what the pipeline does; the guide verifies
			}
			if !got[c[1]] {
				t.Errorf("the workflow runs %q and the guide has no such command", c[1])
			}
			if strings.Contains(c[0], "RECOGNIZER_IMAGE") && !recognizer[c[1]] {
				t.Errorf("the workflow runs %q on the recognizer's image and the guide has no such command for it", c[1])
			}
			if strings.Contains(c[0], "${CHART}") && !chart[c[1]] {
				t.Errorf("the workflow runs %q on the chart and the guide has no such command for it", c[1])
			}
		}
	})

	t.Run("ADR 0018 does not claim binaries", func(t *testing.T) {
		adr := read(t, "docs/adr/0018-supply-chain.md")
		if strings.Contains(strings.ToLower(adr), "images and binaries") {
			t.Error("ADR 0018 still says that it signs images and binaries")
		}
		if !strings.Contains(adr, "0074") {
			t.Error("ADR 0018 does not point to ADR 0074, which amends it")
		}
	})
}

// patternOf returns the expression of a variable of redact.go that is a regexp.MustCompile of a
// raw string.
func patternOf(t *testing.T, source, name string) string {
	t.Helper()
	m := regexp.MustCompile(`\b` + name + `\s*=\s*regexp\.MustCompile\(` + "`([^`]*)`" + `\)`).FindStringSubmatch(source)
	if m == nil {
		t.Fatalf("internal/telemetry/redact.go has no %s = regexp.MustCompile(`...`)", name)
	}
	return m[1]
}

// TestSecretShapesAreScanned is T-R96: each pattern of a secret Pandokos issues in the redaction of
// the logs (key, session token, signing secret) is, character for character, the regex of a rule of
// .gitleaks.toml.
func TestSecretShapesAreScanned(t *testing.T) {
	source := read(t, "internal/telemetry/redact.go")
	gitleaks := read(t, ".gitleaks.toml")
	for variable, rule := range map[string]string{"keyPattern": "pandokos-key", "sessionPattern": "pandokos-session", "whsecPattern": "pandokos-signing-secret"} {
		pattern := patternOf(t, source, variable)
		m := regexp.MustCompile(`(?s)\[\[rules\]\]\s*id = "` + regexp.QuoteMeta(rule) + `"(.*?)(?:\n\[\[|\z)`).FindStringSubmatch(gitleaks)
		if m == nil {
			t.Errorf(".gitleaks.toml has no rule %s for the pattern %s", rule, variable)
			continue
		}
		re := regexp.MustCompile(`(?m)^regex\s*=\s*'''(.*)'''\s*$`).FindStringSubmatch(m[1])
		if re == nil {
			t.Errorf("the rule %s has no regex = '''...'''", rule)
			continue
		}
		if re[1] != pattern {
			t.Errorf("the rule %s is %q, the pattern %s of redact.go is %q", rule, re[1], variable, pattern)
		}
	}
}

// tomlList returns the raw strings of a list of a block of .gitleaks.toml ("paths", "regexes").
func tomlList(block, name string) []string {
	m := regexp.MustCompile(`(?ms)^` + name + `\s*=\s*\[(.*?)\]\s*$`).FindStringSubmatch(block)
	if m == nil {
		return nil
	}
	var out []string
	for _, v := range regexp.MustCompile(`(?s)'''(.*?)'''`).FindAllStringSubmatch(m[1], -1) {
		out = append(out, v[1])
	}
	return out
}

// TestAllowlistsNameOneValue: an allowlist of .gitleaks.toml that names files allows one value in them and nothing
// else, so a key in the same file is reported. The keys are made here, of the form that Pandokos issues.
func TestAllowlistsNameOneValue(t *testing.T) {
	made := func(n int) string {
		const letters = "abcdefghijklmnopqrstuvwxyz234567"
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			t.Fatal(err)
		}
		for i := range b {
			b[i] = letters[int(b[i])%len(letters)]
		}
		return string(b)
	}
	issued := regexp.MustCompile(patternOf(t, read(t, "internal/telemetry/redact.go"), "keyPattern"))
	// The comments go first: they are between the blocks.
	config := regexp.MustCompile(`(?m)^#.*\n`).ReplaceAllString(read(t, ".gitleaks.toml"), "")
	withPaths := 0
	for _, block := range strings.Split(config, "[[allowlists]]")[1:] {
		description := regexp.MustCompile(`(?m)^description = "(.*)"$`).FindStringSubmatch(block)
		if description == nil {
			t.Fatalf("an allowlist without a description:\n%s", block)
		}
		paths, regexes := tomlList(block, "paths"), tomlList(block, "regexes")
		if len(regexes) == 0 {
			t.Errorf("%s: no regexes: whole files are allowed", description[1])
		}
		value := "pdk_p" + made(16) + "_" + made(59)
		if !issued.MatchString(value) {
			t.Fatal("the key made here does not have the form that Pandokos issues: the test would prove nothing")
		}
		for _, re := range regexes {
			if regexp.MustCompile(re).MatchString(value) {
				t.Errorf("%s: %s allows a key of Pandokos", description[1], re)
			}
		}
		if len(paths) == 0 {
			continue
		}
		withPaths++
		// Without the condition gitleaks takes either of the two: the path alone would be enough.
		if !regexp.MustCompile(`(?m)^condition = "AND"$`).MatchString(block) {
			t.Errorf("%s: no condition = \"AND\": the paths alone are allowed, whatever the files hold", description[1])
		}
		if !regexp.MustCompile(`(?m)^regexTarget = "secret"$`).MatchString(block) {
			t.Errorf("%s: regexTarget is not \"secret\": a line that holds another value too is allowed", description[1])
		}
		for _, re := range append(append([]string(nil), paths...), regexes...) {
			if !strings.HasPrefix(re, "^") || !strings.HasSuffix(re, "$") {
				t.Errorf("%s: %s is not anchored at both ends", description[1], re)
			}
		}
		for _, re := range regexes {
			if _, literal := regexp.MustCompile(strings.TrimSuffix(strings.TrimPrefix(re, "^"), "$")).LiteralPrefix(); !literal {
				t.Errorf("%s: %s is not one value", description[1], re)
			}
		}
	}
	if withPaths == 0 {
		t.Error("no allowlist with paths: the test would prove nothing")
	}
}

// TestScheduledChecks is T-R97: scheduled.yml has a schedule trigger, the jobs fuzz, vuln and image
// and (unless the check of the rulesets moved to the release check list of CONTRIBUTING.md because
// the token cannot read them) settings; every job is conditional on the repository, no job has
// continue-on-error, nothing has a permission beyond contents: read; the govulncheck version equals
// the Makefile's.
func TestScheduledChecks(t *testing.T) {
	text := read(t, ".github/workflows/scheduled.yml")
	if !regexp.MustCompile(`(?m)^  schedule:\s*$`).MatchString(text) || !regexp.MustCompile(`(?m)^\s+- cron: `).MatchString(text) {
		t.Error("scheduled.yml has no schedule trigger with a cron")
	}
	if !strings.Contains(text, "workflow_dispatch") {
		t.Error("scheduled.yml cannot be dispatched by hand")
	}
	jobs := []string{"fuzz", "vuln", "image"}
	if hasJob(text, "settings") {
		jobs = append(jobs, "settings")
	} else if !regexp.MustCompile(`(?is)release.{0,40}check.{0,400}ruleset`).MatchString(read(t, "CONTRIBUTING.md")) {
		t.Error("scheduled.yml has no job settings and the release check list of CONTRIBUTING.md does not name the rulesets")
	}
	if hasJob(text, "settings") {
		job := jobBlock(t, "scheduled.yml", text, "settings")
		if !strings.Contains(job, "/rulesets") {
			t.Error("the job settings does not read the rulesets")
		}
		for _, want := range []string{"Protect main and release branches", "Protect version tags"} {
			if !strings.Contains(job, want) {
				t.Errorf("the job settings does not name the ruleset %q", want)
			}
		}
		if !strings.Contains(job, "active") {
			t.Error("the job settings does not test that the rulesets are active")
		}
	}
	for _, name := range jobs {
		job := jobBlock(t, "scheduled.yml", text, name)
		if !strings.Contains(job, "github.repository == 'pandokos/pandokos'") {
			t.Errorf("the job %s is not conditional on the repository", name)
		}
		if strings.Contains(job, "continue-on-error") {
			t.Errorf("the job %s has continue-on-error", name)
		}
	}
	if strings.Contains(text, "continue-on-error") {
		t.Error("scheduled.yml has continue-on-error")
	}
	if !regexp.MustCompile(`(?m)^permissions:\s*\n  contents: read\s*$`).MatchString(text) {
		t.Error("scheduled.yml has no top-level permissions: contents: read")
	}
	for _, m := range regexp.MustCompile(`(?m)^\s+([a-z-]+): (write|admin)\b`).FindAllStringSubmatch(text, -1) {
		t.Errorf("scheduled.yml grants %s: %s", m[1], m[2])
	}
	for _, m := range regexp.MustCompile(`(?m)^\s+permissions:\s*\n((?:\s+[a-z-]+: \w+\n)+)`).FindAllStringSubmatch(text, -1) {
		for _, l := range strings.Split(strings.TrimSpace(m[1]), "\n") {
			if strings.TrimSpace(l) != "contents: read" {
				t.Errorf("scheduled.yml has a permission beyond contents: read: %s", strings.TrimSpace(l))
			}
		}
	}
	// The newest released recognizer image is scanned too (sprint 16.1).
	scans := 0
	for _, step := range regexp.MustCompile(`(?m)^      - `).Split(text, -1) {
		if strings.Contains(step, "uses: anchore/scan-action@") {
			scans++
		}
	}
	if scans < 2 || !strings.Contains(text, "ghcr.io/pandokos/pandokos-recognizer") {
		t.Errorf("scheduled.yml scans %d images and not the recognizer's", scans)
	}
	want := regexp.MustCompile(`GOVULNCHECK := \S+@(v\S+)`).FindStringSubmatch(read(t, "Makefile"))
	if want == nil {
		t.Fatal("the Makefile has no GOVULNCHECK := module@version")
	}
	got := regexp.MustCompile(`govulncheck@(v[0-9][^\s]*)`).FindAllStringSubmatch(text, -1)
	// make vuln takes the version of the Makefile itself.
	if len(got) == 0 && !regexp.MustCompile(`(?m)run: make vuln\s*$`).MatchString(text) {
		t.Error("scheduled.yml does not run govulncheck by version")
	}
	for _, g := range got {
		if g[1] != want[1] {
			t.Errorf("scheduled.yml runs govulncheck %s, the Makefile %s", g[1], want[1])
		}
	}
}

// unpinnedFroms counts the FROM lines of a Dockerfile that name an external image and returns the
// images that are not pinned by tag and digest. A FROM of a stage defined earlier in the file (and
// scratch) is not an external image.
func unpinnedFroms(dockerfile string) (froms int, unpinned []string) {
	stages := map[string]bool{"scratch": true}
	for _, line := range strings.Split(dockerfile, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.EqualFold(fields[0], "FROM") {
			continue
		}
		i := 1
		for i < len(fields)-1 && strings.HasPrefix(fields[i], "--") {
			i++
		}
		img := fields[i]
		external := !stages[strings.ToLower(img)]
		if len(fields) > i+2 && strings.EqualFold(fields[i+1], "AS") {
			stages[strings.ToLower(fields[i+2])] = true
		}
		if !external {
			continue
		}
		froms++
		if !pinnedImageRE.MatchString(img) {
			unpinned = append(unpinned, img)
		}
	}
	return froms, unpinned
}

// TestUnpinnedFroms checks the helper of T-R93 on a multi-stage fragment: a stage name used by a
// later FROM is not an image, an unpinned external image is reported, and the name of a stage is
// case-insensitive.
func TestUnpinnedFroms(t *testing.T) {
	const digest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	pinned := "golang:1.26@" + digest
	n, bad := unpinnedFroms("FROM " + pinned + " AS build\nRUN x\nFROM scratch\nFROM Build AS test\nFROM --platform=linux/amd64 " + pinned + "\nCOPY --from=build /a /a\n")
	if n != 2 || len(bad) != 0 {
		t.Errorf("a pinned multi-stage file: %d external FROM, unpinned %v", n, bad)
	}
	n, bad = unpinnedFroms("FROM alpine:3 AS base\nFROM base\nFROM debian\n")
	if n != 2 || len(bad) != 2 || bad[0] != "alpine:3" || bad[1] != "debian" {
		t.Errorf("an unpinned file: %d external FROM, unpinned %v", n, bad)
	}
}

// TestDependabotPostgresGroup: the PostgreSQL servers of the test database, of the identity provider
// suite and of the restore drill share their digests (TestDrillComposePins), so one entry of
// dependabot.yml covers the three directories, groups the postgres image in one pull request and ignores
// its new majors (the floor is 16, ADR 0075 and ADR 0080; the other majors: TestSupportedMajors).
func TestDependabotPostgresGroup(t *testing.T) {
	var d struct {
		Updates []struct {
			Ecosystem   string   `yaml:"package-ecosystem"`
			Directory   string   `yaml:"directory"`
			Directories []string `yaml:"directories"`
			Ignore      []struct {
				Name  string   `yaml:"dependency-name"`
				Types []string `yaml:"update-types"`
			} `yaml:"ignore"`
			Groups map[string]struct {
				Patterns []string `yaml:"patterns"`
			} `yaml:"groups"`
		} `yaml:"updates"`
	}
	if err := yaml.Unmarshal([]byte(read(t, ".github/dependabot.yml")), &d); err != nil {
		t.Fatal(err)
	}
	want := []string{"/test/db", "/test/drill", "/test/idp"}
	found := 0
	for _, u := range d.Updates {
		dirs := append([]string(nil), u.Directories...)
		if u.Directory != "" {
			dirs = append(dirs, u.Directory)
		}
		sort.Strings(dirs)
		covers := false
		for _, dir := range dirs {
			for _, w := range want {
				covers = covers || (u.Ecosystem == "docker-compose" && dir == w)
			}
		}
		if !covers {
			continue
		}
		found++
		if strings.Join(dirs, " ") != strings.Join(want, " ") {
			t.Errorf("the entry of %v: want one entry with exactly %v", dirs, want)
		}
		ignored := false
		for _, i := range u.Ignore {
			ignored = ignored || (i.Name == "postgres" && len(i.Types) == 1 && i.Types[0] == "version-update:semver-major")
		}
		if !ignored {
			t.Error("the entry does not ignore new majors of postgres")
		}
		grouped := false
		for _, g := range u.Groups {
			for _, p := range g.Patterns {
				grouped = grouped || p == "postgres"
			}
		}
		if !grouped {
			t.Error("the entry does not group the postgres image")
		}
	}
	if found != 1 {
		t.Errorf("%d docker-compose entries cover %v, want one", found, want)
	}
}

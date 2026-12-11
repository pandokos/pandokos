package repo

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The supported majors of PostgreSQL and Valkey (ADR 0080): every major from the floor to the latest stable
// is supported; the floor and the latest run on every change (the job test of ci.yml), the majors in between
// every night (the job suite of scheduled.yml). Each major has a Compose file of its own over the test
// server's, in a directory of its own, so that Dependabot can bring a new major to the latest and never to
// the others. Each pins its exact version tag and digest, and a pull request that changes the file of a major
// runs the suite on that major (the jobs changed-majors and majors of ci.yml) before the merge.

// majorImage is the image of a service in a Compose file, with its major parsed from the tag.
type majorImage struct {
	Image   string
	Version string // the exact version of the tag, major.minor[.patch]
	Major   int
	Tmpfs   []string
}

// exactAlpineTag is the tag of a server of the tests and of the reference deployments: the exact version the
// digest is, so that an update reads as a version in its pull request and not only as a new digest.
const exactAlpineTag = `((\d+)\.\d+(?:\.\d+)?)-alpine@sha256:[0-9a-f]{64}$`

// serviceMajor reads the image of a service of a Compose file and its major. The image must be
// <name>:<major>.<minor>[.<patch>]-alpine pinned by digest.
func serviceMajor(t *testing.T, file, service, name string) majorImage {
	t.Helper()
	var doc struct {
		Services map[string]struct {
			Image string   `yaml:"image"`
			Tmpfs []string `yaml:"tmpfs"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(read(t, file)), &doc); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	s, ok := doc.Services[service]
	if !ok {
		t.Fatalf("%s has no service %s", file, service)
	}
	m := regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `:` + exactAlpineTag).FindStringSubmatch(s.Image)
	if m == nil {
		t.Fatalf("%s: the image of %s is %q, want %s:<major>.<minor>[.<patch>]-alpine (the exact version) pinned by digest", file, service, s.Image, name)
	}
	n, _ := strconv.Atoi(m[2])
	return majorImage{Image: s.Image, Version: m[1], Major: n, Tmpfs: s.Tmpfs}
}

// intermediates returns the majors of the directories <dir>/<prefix>N that hold a compose.yaml.
func intermediates(t *testing.T, dir, prefix string) []int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root(t), dir))
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	re := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `(\d+)$`)
	for _, e := range entries {
		m := re.FindStringSubmatch(e.Name())
		if !e.IsDir() || m == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(root(t), dir, e.Name(), "compose.yaml")); err != nil {
			t.Errorf("%s/%s has no compose.yaml", dir, e.Name())
			continue
		}
		n, _ := strconv.Atoi(m[1])
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

// dependabotIgnoresMajor reports, for an entry of dependabot.yml that covers dir, whether it ignores the new
// majors of the dependency; found is false when no docker-compose entry covers dir.
func dependabotIgnoresMajor(t *testing.T, dir, dependency string) (ignored, found bool) {
	t.Helper()
	var d struct {
		Updates []struct {
			Ecosystem   string   `yaml:"package-ecosystem"`
			Directory   string   `yaml:"directory"`
			Directories []string `yaml:"directories"`
			Ignore      []struct {
				Name  string   `yaml:"dependency-name"`
				Types []string `yaml:"update-types"`
			} `yaml:"ignore"`
		} `yaml:"updates"`
	}
	if err := yaml.Unmarshal([]byte(read(t, ".github/dependabot.yml")), &d); err != nil {
		t.Fatal(err)
	}
	for _, u := range d.Updates {
		if u.Ecosystem != "docker-compose" {
			continue
		}
		for _, x := range append([]string{u.Directory}, u.Directories...) {
			if x != dir {
				continue
			}
			found = true
			for _, i := range u.Ignore {
				if i.Name != dependency {
					continue
				}
				for _, typ := range i.Types {
					ignored = ignored || typ == "version-update:semver-major"
				}
			}
		}
	}
	return ignored, found
}

// workflowJob is the part of a job of a workflow that the tests below read.
type workflowJob struct {
	If       string            `yaml:"if"`
	Needs    any               `yaml:"needs"`
	Outputs  map[string]string `yaml:"outputs"`
	Strategy struct {
		Matrix workflowMatrix `yaml:"matrix"`
	} `yaml:"strategy"`
	Steps []struct {
		ID   string            `yaml:"id"`
		Uses string            `yaml:"uses"`
		Run  string            `yaml:"run"`
		Env  map[string]string `yaml:"env"`
		With map[string]string `yaml:"with"`
	} `yaml:"steps"`
}

// workflowMatrix is a strategy.matrix: lists of values and include, or one expression (Expr) that yields it.
type workflowMatrix struct {
	Expr     string
	Postgres []string
	Valkey   []string
	Include  []map[string]string
}

func (m *workflowMatrix) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		m.Expr = n.Value
		return nil
	}
	var v struct {
		Postgres []string            `yaml:"postgres"`
		Valkey   []string            `yaml:"valkey"`
		Include  []map[string]string `yaml:"include"`
	}
	if err := n.Decode(&v); err != nil {
		return err
	}
	m.Postgres, m.Valkey, m.Include = v.Postgres, v.Valkey, v.Include
	return nil
}

// changedMajors runs test/changed-majors.sh on a list of changed files and returns its matrix and its any.
func changedMajors(t *testing.T, files ...string) (include []map[string]string, anyMajor string) {
	t.Helper()
	cmd := exec.Command("sh", "test/changed-majors.sh", "-")
	cmd.Dir = root(t)
	cmd.Stdin = strings.NewReader(strings.Join(files, "\n") + "\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("test/changed-majors.sh on %v: %v", files, err)
	}
	var matrix string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		k, v, _ := strings.Cut(l, "=")
		switch k {
		case "matrix":
			matrix = v
		case "any":
			anyMajor = v
		default:
			t.Fatalf("test/changed-majors.sh printed %q, want only matrix= and any=", l)
		}
	}
	var m struct {
		Include []map[string]string `json:"include"`
	}
	if err := json.Unmarshal([]byte(matrix), &m); err != nil {
		t.Fatalf("test/changed-majors.sh printed the matrix %q: %v", matrix, err)
	}
	return m.Include, anyMajor
}

func workflowJobs(t *testing.T, file string) map[string]workflowJob {
	t.Helper()
	var w struct {
		Jobs map[string]workflowJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(read(t, file)), &w); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return w.Jobs
}

// startsWith reports whether a step of the job runs script with the matrix value as the variable.
func startsWith(job workflowJob, script, variable, value string) bool {
	for _, s := range job.Steps {
		if strings.Contains(s.Run, script) && s.Env[variable] == value {
			return true
		}
	}
	return false
}

// goTestCore is the command of the jobs test, majors and suite: every package but internal/modules/llmgateway/limits, which
// goTestLimits runs on its own (its property tests alone take from 12 to 30 minutes with the race detector).
const (
	goTestCore   = "go test -race -count=1 -timeout 30m $(go list ./... | grep -vx github.com/pandokos/pandokos/internal/modules/llmgateway/limits)"
	goTestLimits = "go test -race -count=1 -timeout 45m ./internal/modules/llmgateway/limits/"
)

// runs reports whether a step of the job runs exactly the command.
func runs(job workflowJob, command string) bool {
	for _, s := range job.Steps {
		if strings.TrimSpace(s.Run) == command {
			return true
		}
	}
	return false
}

// TestSupportedMajors holds the layout, the selection by up.sh, the legs of CI, the nightly matrix and
// Dependabot to the policy of ADR 0080, for PostgreSQL and for Valkey.
func TestSupportedMajors(t *testing.T) {
	type product struct {
		name, image, service    string
		base, dir, prefix, upSh string
		variable, matrixKey     string
		otherKey, otherDefault  string // the other product's key in a matrix and the default of its up.sh
		floorFile, latestFile   string
		defaultIsFloor          bool
		ciLeg                   string
		versionedDataFrom       int // from this major the image keeps its data under /var/lib/postgresql/<major>
	}
	products := []product{
		{
			name: "PostgreSQL", image: "postgres", service: "postgres",
			base: "test/db/compose.yaml", dir: "test/db", prefix: "pg", upSh: "test/db/up.sh",
			variable: "PANDOKOS_TEST_PG", matrixKey: "postgres", otherKey: "valkey", otherDefault: "latest",
			floorFile: "test/db/compose.yaml", latestFile: "test/db/latest/compose.yaml",
			defaultIsFloor: true, ciLeg: "pg-latest", versionedDataFrom: 18,
		},
		{
			name: "Valkey", image: "valkey/valkey", service: "valkey",
			base: "test/valkey/compose.yaml", dir: "test/valkey", prefix: "valkey", upSh: "test/valkey/up.sh",
			variable: "PANDOKOS_TEST_VALKEY", matrixKey: "valkey", otherKey: "postgres", otherDefault: "floor",
			floorFile: "test/valkey/floor/compose.yaml", latestFile: "test/valkey/compose.yaml",
			defaultIsFloor: false, ciLeg: "valkey-floor",
		},
	}
	ci := workflowJobs(t, ".github/workflows/ci.yml")
	nightly := workflowJobs(t, ".github/workflows/scheduled.yml")

	// Sprint 8.2: the jobs of the chart and the cluster suite do not take part in the legs of the supported majors:
	// they select neither major (the cluster runs the latest, ADR 0083).
	for _, job := range []string{"chart", "kind"} {
		j := jobText(read(t, ".github/workflows/ci.yml"), job)
		if j == "" {
			t.Errorf("ci.yml has no job %s", job)
			continue
		}
		for _, v := range []string{"PANDOKOS_TEST_PG", "PANDOKOS_TEST_VALKEY"} {
			if strings.Contains(j, v) {
				t.Errorf("the job %s of ci.yml names %s", job, v)
			}
		}
	}

	for _, p := range products {
		t.Run(p.name, func(t *testing.T) {
			floor := serviceMajor(t, p.floorFile, p.service, p.image)
			latest := serviceMajor(t, p.latestFile, p.service, p.image)
			if latest.Major <= floor.Major {
				t.Fatalf("the latest major %d is not above the floor %d", latest.Major, floor.Major)
			}
			mids := intermediates(t, p.dir, p.prefix)

			t.Run("every major from the floor to the latest has its file", func(t *testing.T) {
				want := []int{}
				for n := floor.Major + 1; n < latest.Major; n++ {
					want = append(want, n)
				}
				if strconvInts(mids) != strconvInts(want) {
					t.Errorf("%s has the intermediate majors %v, want exactly %v (directories %s/%sN)", p.dir, mids, want, p.dir, p.prefix)
				}
				for _, n := range mids {
					f := p.dir + "/" + p.prefix + strconv.Itoa(n) + "/compose.yaml"
					if got := serviceMajor(t, f, p.service, p.image); got.Major != n {
						t.Errorf("%s runs major %d, want %d", f, got.Major, n)
					}
				}
			})

			if p.versionedDataFrom > 0 {
				t.Run("each file keeps the data where its image wants it", func(t *testing.T) {
					files := map[string]int{p.latestFile: latest.Major}
					for _, n := range mids {
						files[p.dir+"/"+p.prefix+strconv.Itoa(n)+"/compose.yaml"] = n
					}
					for f, n := range files {
						got := serviceMajor(t, f, p.service, p.image).Tmpfs
						if n >= p.versionedDataFrom {
							if len(got) != 1 || got[0] != "/var/lib/postgresql" || !strings.Contains(read(t, f), "tmpfs: !override") {
								t.Errorf("%s: tmpfs %v, want !override [/var/lib/postgresql]: from %d the image keeps its data under /var/lib/postgresql/<major>", f, got, p.versionedDataFrom)
							}
						} else if len(got) != 0 {
							t.Errorf("%s: tmpfs %v: before %d the base file's /var/lib/postgresql/data is the data directory", f, got, p.versionedDataFrom)
						}
					}
				})
			}

			t.Run("up.sh selects floor, latest and each intermediate", func(t *testing.T) {
				up := read(t, p.upSh)
				defName, otherName, other := "latest", "floor", p.floorFile
				if p.defaultIsFloor {
					defName, otherName, other = "floor", "latest", p.latestFile
				}
				q := regexp.QuoteMeta
				for what, re := range map[string]string{
					"the base file":                        `(?m)^files="-f ` + q(p.base) + `"$`,
					"the default " + defName:               `\$\{` + p.variable + `:-` + defName + `\}`,
					"the default arm, the base file alone": `(?m)^\s*` + defName + `\)\s*;;`,
					"the arm " + otherName:                 `(?m)^\s*` + otherName + `\)\s*files="\$files -f ` + q(other) + `"\s*;;`,
					"the arm of an intermediate":           `(?m)^\s*files="\$files -f ` + q(p.dir+"/"+p.prefix) + `\$` + p.variable + `/compose\.yaml"$`,
				} {
					if !regexp.MustCompile(re).MatchString(up) {
						t.Errorf("%s: %s is missing (%s)", p.upSh, what, re)
					}
				}
			})

			t.Run("CI runs the floor and the latest on every change", func(t *testing.T) {
				job := ci["test"]
				legs := map[string]map[string]string{}
				for _, m := range job.Strategy.Matrix.Include {
					legs[m["name"]] = m
				}
				for _, name := range []string{"floor", "release", p.ciLeg} {
					if legs[name] == nil {
						t.Fatalf("the job test of ci.yml has no leg %s", name)
					}
				}
				want := "latest"
				if !p.defaultIsFloor {
					want = "floor"
				}
				for name, m := range legs {
					if got := m[p.matrixKey]; (name == p.ciLeg) != (got == want) || (name != p.ciLeg && got != "") {
						t.Errorf("leg %s of the job test runs %s %q: only %s runs %q, the others the default of up.sh", name, p.matrixKey, got, p.ciLeg, want)
					}
				}
				if l, r := legs[p.ciLeg], legs["release"]; l["go-version"] != r["go-version"] || l["go-version-file"] != r["go-version-file"] {
					t.Errorf("the leg %s must use the release toolchain, like release", p.ciLeg)
				}
				if !startsWith(job, p.upSh, p.variable, "${{ matrix."+p.matrixKey+" }}") {
					t.Errorf("no step of the job test runs %s with %s from matrix.%s", p.upSh, p.variable, p.matrixKey)
				}
			})

			t.Run("a change to the file of a major runs that major before the merge", func(t *testing.T) {
				// Every Compose file under the product's directory is the file of a major: the base file and
				// one overlay per directory. Each must map to the value of up.sh that starts that major.
				want := map[string]string{p.floorFile: "floor", p.latestFile: "latest"}
				for _, n := range mids {
					want[p.dir+"/"+p.prefix+strconv.Itoa(n)+"/compose.yaml"] = strconv.Itoa(n)
				}
				entries, err := os.ReadDir(filepath.Join(root(t), p.dir))
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range entries {
					f := p.dir + "/" + e.Name() + "/compose.yaml"
					if _, err := os.Stat(filepath.Join(root(t), f)); e.IsDir() && err == nil {
						if _, ok := want[f]; !ok {
							t.Errorf("%s is not the file of a supported major", f)
						}
					}
				}
				for f, value := range want {
					include, anyMajor := changedMajors(t, "README.md", f)
					if anyMajor != "true" || len(include) != 1 || include[0][p.matrixKey] != value || include[0][p.otherKey] != p.otherDefault {
						t.Errorf("a change to %s gives any=%s and the matrix %v, want one entry %s %q with %s %q", f, anyMajor, include, p.matrixKey, value, p.otherKey, p.otherDefault)
					}
				}
			})

			t.Run("the nightly suite runs every major", func(t *testing.T) {
				job, ok := nightly["suite"]
				if !ok {
					t.Fatal("scheduled.yml has no job suite")
				}
				var values []string
				if p.matrixKey == "postgres" {
					values = job.Strategy.Matrix.Postgres
				} else {
					values = job.Strategy.Matrix.Valkey
				}
				want := []string{"floor", "latest"}
				for _, n := range mids {
					want = append(want, strconv.Itoa(n))
				}
				got := append([]string(nil), values...)
				sort.Strings(got)
				sort.Strings(want)
				if strings.Join(got, " ") != strings.Join(want, " ") {
					t.Errorf("the job suite runs %s %v, want %v", p.matrixKey, values, want)
				}
				if !startsWith(job, p.upSh, p.variable, "${{ matrix."+p.matrixKey+" }}") {
					t.Errorf("no step of the job suite runs %s with %s from matrix.%s", p.upSh, p.variable, p.matrixKey)
				}
			})

			t.Run("Dependabot brings a new major to the latest only", func(t *testing.T) {
				dir := func(f string) string { return "/" + filepath.ToSlash(filepath.Dir(f)) }
				if ignored, found := dependabotIgnoresMajor(t, dir(p.latestFile), p.image); !found || ignored {
					t.Errorf("dependabot.yml: %s (latest) found=%v, ignores new majors=%v: want an entry without the ignore rule", dir(p.latestFile), found, ignored)
				}
				dirs := []string{dir(p.floorFile)}
				for _, n := range mids {
					dirs = append(dirs, "/"+p.dir+"/"+p.prefix+strconv.Itoa(n))
				}
				for _, d := range dirs {
					if ignored, found := dependabotIgnoresMajor(t, d, p.image); !found || !ignored {
						t.Errorf("dependabot.yml: %s found=%v, ignores new majors of %s=%v: want both", d, found, p.image, ignored)
					}
				}
			})
		})
	}

	t.Run("the nightly suite is the job test of ci.yml", func(t *testing.T) {
		job := nightly["suite"]
		if job.If != "github.repository == 'pandokos/pandokos'" {
			t.Errorf("the job suite runs on forks: if %q", job.If)
		}
		for _, c := range []string{"go build ./...", goTestCore} {
			if !runs(ci["test"], c) || !runs(job, c) {
				t.Errorf("the jobs test of ci.yml and suite of scheduled.yml do not both run %q", c)
			}
		}
		setup := false
		for _, s := range job.Steps {
			setup = setup || s.With["go-version-file"] == ".go-version"
		}
		if !setup {
			t.Error("the job suite does not use the release toolchain (.go-version)")
		}
	})

	t.Run("the job majors of ci.yml runs the majors whose files changed", func(t *testing.T) {
		if include, anyMajor := changedMajors(t, "README.md", "test/db/up.sh", "test/valkey/compose.sentinel.yaml"); len(include) != 0 || anyMajor != "false" {
			t.Errorf("a change to no file of a major gives any=%s and the matrix %v, want false and no entry", anyMajor, include)
		}
		if include, _ := changedMajors(t, "test/db/compose.yaml", "test/valkey/compose.yaml", "test/db/pg17/compose.yaml"); len(include) != 2 {
			t.Errorf("the floor of PostgreSQL, the latest Valkey and PostgreSQL 17 give the matrix %v, want two entries (floor with latest once, 17)", include)
		}
		detect, ok := ci["changed-majors"]
		if !ok {
			t.Fatal("ci.yml has no job changed-majors")
		}
		history, script := false, false
		for _, s := range detect.Steps {
			history = history || (strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["fetch-depth"] == "0")
			script = script || (s.ID == "majors" && strings.Contains(s.Run, "sh test/changed-majors.sh \"$BASE\" HEAD") &&
				strings.Contains(s.Run, "$GITHUB_OUTPUT") && s.Env["BASE"] == "${{ github.event.pull_request.base.sha || github.event.before }}")
		}
		if !history || !script {
			t.Errorf("the job changed-majors: checkout with the whole history %v, step majors that runs test/changed-majors.sh on the base %v", history, script)
		}
		for _, o := range []string{"matrix", "any"} {
			if got := detect.Outputs[o]; got != "${{ steps.majors.outputs."+o+" }}" {
				t.Errorf("the job changed-majors has the output %s %q", o, got)
			}
		}
		job, ok := ci["majors"]
		if !ok {
			t.Fatal("ci.yml has no job majors")
		}
		if job.Needs != "changed-majors" || job.If != "needs.changed-majors.outputs.any == 'true'" ||
			job.Strategy.Matrix.Expr != "${{ fromJSON(needs.changed-majors.outputs.matrix) }}" {
			t.Errorf("the job majors: needs %v, if %q, matrix %q; want the matrix of changed-majors, skipped when it is empty", job.Needs, job.If, job.Strategy.Matrix.Expr)
		}
		if !startsWith(job, "test/db/up.sh", "PANDOKOS_TEST_PG", "${{ matrix.postgres }}") || !startsWith(job, "test/valkey/up.sh", "PANDOKOS_TEST_VALKEY", "${{ matrix.valkey }}") {
			t.Error("the job majors does not start PostgreSQL and Valkey on the majors of its matrix")
		}
		for _, c := range []string{"go build ./...", goTestCore} {
			if !runs(ci["test"], c) || !runs(job, c) {
				t.Errorf("the jobs test and majors of ci.yml do not both run %q", c)
			}
		}
		if !runs(ci["limits"], goTestLimits) || !runs(job, goTestLimits) {
			t.Errorf("the jobs limits and majors of ci.yml do not both run %q", goTestLimits)
		}
		setup := false
		for _, s := range job.Steps {
			setup = setup || s.With["go-version-file"] == ".go-version"
		}
		if !setup {
			t.Error("the job majors does not use the release toolchain (.go-version)")
		}
	})

	t.Run("internal/modules/llmgateway/limits runs in jobs of its own, on the same legs", func(t *testing.T) {
		for _, pair := range []struct {
			file, main, own string
			jobs            map[string]workflowJob
		}{
			{"ci.yml", "test", "limits", ci},
			{"scheduled.yml", "suite", "suite-limits", nightly},
		} {
			main, own := pair.jobs[pair.main], pair.jobs[pair.own]
			if !reflect.DeepEqual(main.Strategy.Matrix, own.Strategy.Matrix) || main.If != own.If {
				t.Errorf("%s: the job %s does not run on the matrix of the job %s (if %q, %q)", pair.file, pair.own, pair.main, own.If, main.If)
			}
			if !runs(main, goTestCore) || runs(main, goTestLimits) || !runs(own, goTestLimits) || runs(own, goTestCore) {
				t.Errorf("%s: the job %s must run %q alone and the job %s %q", pair.file, pair.main, goTestCore, pair.own, goTestLimits)
			}
			for _, st := range [][3]string{
				{"test/db/up.sh", "PANDOKOS_TEST_PG", "${{ matrix.postgres }}"},
				{"test/valkey/up.sh", "PANDOKOS_TEST_VALKEY", "${{ matrix.valkey }}"},
			} {
				if startsWith(main, st[0], st[1], st[2]) != startsWith(own, st[0], st[1], st[2]) {
					t.Errorf("%s: the jobs %s and %s do not start %s alike", pair.file, pair.main, pair.own, st[0])
				}
			}
		}
	})

	t.Run("the reference deployments change major by a decision", func(t *testing.T) {
		for _, d := range []string{"/deploy/compose", "/deploy/compose/replicas"} {
			for _, dep := range []string{"postgres", "valkey/valkey"} {
				if ignored, found := dependabotIgnoresMajor(t, d, dep); !found || !ignored {
					t.Errorf("dependabot.yml: %s found=%v, ignores new majors of %s=%v: want both", d, found, dep, ignored)
				}
			}
		}
	})

	t.Run("the restore drill goes from the floor to the latest", func(t *testing.T) {
		var drill struct {
			Services map[string]struct {
				Image   string `yaml:"image"`
				Extends struct {
					File    string `yaml:"file"`
					Service string `yaml:"service"`
				} `yaml:"extends"`
			} `yaml:"services"`
		}
		if err := yaml.Unmarshal([]byte(read(t, "test/drill/compose.yaml")), &drill); err != nil {
			t.Fatal(err)
		}
		floor := serviceMajor(t, "test/db/compose.yaml", "postgres", "postgres")
		for _, s := range []string{"source", "target"} {
			if got := drill.Services[s].Image; got != floor.Image {
				t.Errorf("the drill's %s is %q, want the floor %q", s, got, floor.Image)
			}
		}
		next := drill.Services["target-next"]
		if next.Image != "" || next.Extends.File != "../db/latest/compose.yaml" || next.Extends.Service != "postgres" {
			t.Errorf("the drill's target-next: image %q, extends %+v; want no image of its own and extends ../db/latest/compose.yaml, service postgres", next.Image, next.Extends)
		}
	})
}

func strconvInts(v []int) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, " ")
}

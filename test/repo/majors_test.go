package repo

import (
	"os"
	"path/filepath"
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
// the others.

// majorImage is the image of a service in a Compose file, with its major parsed from the tag.
type majorImage struct {
	Image string
	Major int
	Tmpfs []string
}

// serviceMajor reads the image of a service of a Compose file and its major. The image must be
// <name>:<major>-alpine (or <name>:<major>) pinned by digest.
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
	m := regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `:(\d+)(-alpine)?@sha256:[0-9a-f]{64}$`).FindStringSubmatch(s.Image)
	if m == nil {
		t.Fatalf("%s: the image of %s is %q, want %s:<major>-alpine pinned by digest", file, service, s.Image, name)
	}
	n, _ := strconv.Atoi(m[1])
	return majorImage{Image: s.Image, Major: n, Tmpfs: s.Tmpfs}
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
	If       string `yaml:"if"`
	Strategy struct {
		Matrix struct {
			Postgres []string            `yaml:"postgres"`
			Valkey   []string            `yaml:"valkey"`
			Include  []map[string]string `yaml:"include"`
		} `yaml:"matrix"`
	} `yaml:"strategy"`
	Steps []struct {
		Run  string            `yaml:"run"`
		Env  map[string]string `yaml:"env"`
		With map[string]string `yaml:"with"`
	} `yaml:"steps"`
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
		floorFile, latestFile   string
		defaultIsFloor          bool
		ciLeg                   string
		versionedDataFrom       int // from this major the image keeps its data under /var/lib/postgresql/<major>
	}
	products := []product{
		{
			name: "PostgreSQL", image: "postgres", service: "postgres",
			base: "test/db/compose.yaml", dir: "test/db", prefix: "pg", upSh: "test/db/up.sh",
			variable: "PANDOKOS_TEST_PG", matrixKey: "postgres",
			floorFile: "test/db/compose.yaml", latestFile: "test/db/latest/compose.yaml",
			defaultIsFloor: true, ciLeg: "pg-latest", versionedDataFrom: 18,
		},
		{
			name: "Valkey", image: "valkey/valkey", service: "valkey",
			base: "test/valkey/compose.yaml", dir: "test/valkey", prefix: "valkey", upSh: "test/valkey/up.sh",
			variable: "PANDOKOS_TEST_VALKEY", matrixKey: "valkey",
			floorFile: "test/valkey/floor/compose.yaml", latestFile: "test/valkey/compose.yaml",
			defaultIsFloor: false, ciLeg: "valkey-floor",
		},
	}
	ci := workflowJobs(t, ".github/workflows/ci.yml")
	nightly := workflowJobs(t, ".github/workflows/scheduled.yml")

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
		for _, c := range []string{"go build ./...", "go test -race -count=1 -timeout 30m ./..."} {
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

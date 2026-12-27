package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// stepScript returns the script of the step of a job that has the line marker ("- id: v", "- name: Rulesets are active").
func stepScript(t *testing.T, job, marker string) string {
	t.Helper()
	i := strings.Index(job, "      "+marker+"\n")
	if i < 0 {
		t.Fatalf("the job has no step %q", marker)
	}
	step := job[i+len("      "+marker+"\n"):]
	if j := strings.Index(step, "\n      - "); j >= 0 {
		step = step[:j+1]
	}
	if _, line, ok := strings.Cut(step, "        run: "); ok && !strings.HasPrefix(line, "|\n") {
		line, _, _ = strings.Cut(line, "\n")
		return line
	}
	_, body, ok := strings.Cut(step, "        run: |\n")
	if !ok {
		t.Fatalf("the step %q has no script", marker)
	}
	var script strings.Builder
	for _, l := range strings.SplitAfter(body, "\n") {
		script.WriteString(strings.TrimPrefix(l, "          "))
	}
	return script.String()
}

// sandbox is a directory with programs of its own before those of the machine and a git configuration of its own.
type sandbox struct {
	t   *testing.T
	dir string
	env []string
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	w := t.TempDir()
	return &sandbox{t: t, dir: w, env: append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(w, "gitconfig"),
		"PATH="+filepath.Join(w, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))}
}

func (s *sandbox) write(name, text string, mode os.FileMode) {
	s.t.Helper()
	p := filepath.Join(s.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), mode); err != nil {
		s.t.Fatal(err)
	}
}

func (s *sandbox) run(dir string, extra []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = filepath.Join(s.dir, dir), append(append([]string(nil), s.env...), extra...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (s *sandbox) must(dir, name string, args ...string) string {
	s.t.Helper()
	out, err := s.run(dir, nil, name, args...)
	if err != nil {
		s.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

// TestCheckTagNeedsTheSignedName runs the script of check-tag on a repository of its own, where only gh is a stub: a
// signed tag is accepted under the name that was signed and under no other.
func TestCheckTagNeedsTheSignedName(t *testing.T) {
	t.Parallel()
	script := stepScript(t, jobBlock(t, "release.yml", read(t, ".github/workflows/release.yml"), "check-tag"), "- id: v")
	s := newSandbox(t)
	s.write("gitconfig", "[user]\n\tname = m\n\temail = m@example.test\n[init]\n\tdefaultBranch = main\n[gpg]\n\tformat = ssh\n[advice]\n\tdetachedHead = false\n", 0o644)
	s.write("bin/gh", "#!/bin/sh\ngit -C '"+filepath.Join(s.dir, "origin.git")+"' cat-file -t \"refs/tags/${2##*/tags/}\"\n", 0o755)
	s.must(".", "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", "signer")
	pub, err := os.ReadFile(filepath.Join(s.dir, "signer.pub"))
	if err != nil {
		t.Fatal(err)
	}
	s.must(".", "git", "init", "-q", "--bare", "origin.git")
	s.must(".", "git", "clone", "-q", "origin.git", "dev")
	s.write("dev/.github/allowed_signers", "m@example.test namespaces=\"git\" "+string(pub), 0o644)
	s.must("dev", "git", "add", "-A")
	s.must("dev", "git", "commit", "-qm", "a release")
	s.must("dev", "git", "-c", "user.signingkey="+filepath.Join(s.dir, "signer"), "tag", "-s", "-a", "v1.2.3", "-m", "v1.2.3")
	s.must("dev", "git", "push", "-q", "origin", "main", "v1.2.3")
	s.must("dev", "git", "push", "-q", "origin", s.must("dev", "git", "rev-parse", "refs/tags/v1.2.3")+":refs/tags/v1.3.0")
	// The other names are signed as they are pushed. A number of a pre-release has no leading zero.
	for _, tag := range []string{"v1.2.3-rc.1", "v1.2.3-rc.0", "v1.2.3-0a.1", "v1.2.3-rc.01", "v1.2.3-00"} {
		s.must("dev", "git", "-c", "user.signingkey="+filepath.Join(s.dir, "signer"), "tag", "-s", "-a", tag, "-m", tag)
		s.must("dev", "git", "push", "-q", "origin", tag)
	}

	for tag, says := range map[string]string{"v1.2.3": "", "v1.3.0": "names v1.2.3, not v1.3.0", "v1.2.3-rc.1": "", "v1.2.3-rc.0": "", "v1.2.3-0a.1": "",
		"v1.2.3-rc.01": "not a semantic version tag", "v1.2.3-00": "not a semantic version tag"} {
		accepted := says == ""
		dir := "run-" + tag
		s.must(".", "git", "clone", "-q", "origin.git", dir)
		sha := s.must(dir, "git", "rev-parse", "refs/tags/"+tag+"^{commit}")
		out, err := s.run(dir, []string{"TAG=" + tag, "GITHUB_SHA=" + sha, "GITHUB_REPOSITORY=p/p", "GITHUB_OUTPUT=" + filepath.Join(s.dir, tag)},
			"bash", "-e", "-c", script)
		if (err == nil) != accepted {
			t.Errorf("the tag pushed as %s: accepted %v, want %v\n%s", tag, err == nil, accepted, out)
		}
		if !strings.Contains(out, says) {
			t.Errorf("the refusal of %s does not say %q:\n%s", tag, says, out)
		}
	}
}

// TestScheduledChecksTheCreationOfTags runs the steps of scheduled.yml that read the rules of the version tags, with gh
// answering what the API of the rulesets answers. Two rulesets hold those tags: one that nobody bypasses, against a change
// or a deletion, and one with the rule creation and the people who release in its bypass list.
func TestScheduledChecksTheCreationOfTags(t *testing.T) {
	t.Parallel()
	needJQ(t)
	job := jobBlock(t, "scheduled.yml", read(t, ".github/workflows/scheduled.yml"), "settings")
	const (
		protect, restrict = "No one is exempt from the protection of version tags", "The creation of version tags is restricted"
		fixed             = `"rules":[{"type":"deletion"},{"type":"non_fast_forward"},{"type":"update"}]`
		creation          = `"rules":[{"type":"creation"}]`
		all               = `"conditions":{"ref_name":{"include":["refs/tags/v*"],"exclude":[]}}`
		nobody            = `"bypass_actors":[]`
		releasers         = `"bypass_actors":[{"actor_id":1,"actor_type":"User","bypass_mode":"always"}]`
	)
	list := func(second string) string {
		return `[{"id":6,"name":"Protect main and release branches","target":"branch","enforcement":"active"},` +
			`{"id":7,"name":"Protect version tags","target":"tag","enforcement":"active"}` + second + `]`
	}
	both := list(`,{"id":8,"name":"Restrict the creation of version tags","target":"tag","enforcement":"active"}`)
	for _, c := range []struct {
		name, list, first, second string
		protect, restrict         string // what the step says when it fails, "" when it passes
	}{
		{"both rulesets", both, all + "," + fixed + "," + nobody, all + "," + creation + "," + releasers, "", ""},
		{"bypass lists that are not shown", both, all + "," + fixed, all + "," + creation, "", ""},
		{"no second ruleset", list(""), all + "," + fixed + "," + nobody, "", "", "Restrict creations"},
		{"a second ruleset that is off", strings.Replace(both, `"tag","enforcement":"active"}]`, `"tag","enforcement":"disabled"}]`, 1),
			all + "," + fixed + "," + nobody, all + "," + creation, "", "Restrict creations"},
		{"a second ruleset without the rule", both, all + "," + fixed, all + `,"rules":[]`, "", "Restrict creations"},
		{"a second ruleset for other tags", both, all + "," + fixed, strings.Replace(all, "v*", "v1*", 1) + "," + creation, "", "Restrict creations"},
		{"a second ruleset with an exception", both, all + "," + fixed, strings.Replace(all, `"exclude":[]`, `"exclude":["refs/tags/v9*"]`, 1) + "," + creation, "", "Restrict creations"},
		{"a bypass in the first ruleset", both, all + "," + fixed + "," + releasers, all + "," + creation + "," + releasers, "empty bypass list", ""},
		{"a first ruleset without the rule update", both, all + "," + strings.Replace(fixed, `,{"type":"update"}`, "", 1) + "," + nobody, all + "," + creation, "Restrict updates", ""},
		{"creation in the first ruleset only", list(""), all + "," + strings.Replace(fixed, "[", `[{"type":"creation"},`, 1) + "," + releasers, "", "empty bypass list", "Restrict creations"},
		{"an answer that cannot be read", "", "", "", "gh: no answer", "gh: no answer"},
	} {
		s := newSandbox(t)
		s.write("bin/gh", "#!/bin/sh\n[ \"$1 $3\" = 'api --jq' ] || exit 2\nf='"+s.dir+"/'$(echo \"$2\" | tr / _).json\n"+
			"[ -s \"$f\" ] || { echo 'gh: no answer' >&2; exit 1; }\nexec jq -r \"$4\" \"$f\"\n", 0o755)
		for name, answer := range map[string]string{"repos_p_p_rulesets": c.list, "repos_p_p_rulesets_7": c.first, "repos_p_p_rulesets_8": c.second} {
			if answer != "" && name != "repos_p_p_rulesets" {
				answer = "{" + answer + "}"
			}
			s.write(name+".json", answer, 0o644)
		}
		for step, says := range map[string]string{protect: c.protect, restrict: c.restrict} {
			out, err := s.run(".", []string{"GITHUB_REPOSITORY=p/p"}, "bash", "-e", "-c", stepScript(t, job, "- name: "+step))
			if (err == nil) != (says == "") || !strings.Contains(out, says) {
				t.Errorf("%s: the step %q passes %v, want %v, saying %q\n%s", c.name, step, err == nil, says == "", says, out)
			}
		}
	}
	// The settings are the maintainer's: the guide says which they are, and that a release waits for the nightly run.
	guide := strings.Join(strings.Fields(read(t, "CONTRIBUTING.md")), " ")
	for _, want := range []string{"Restrict creations", "`Protect version tags`", "`Restrict the creation of version tags`", "empty bypass list", restrict,
		"it does not hold back a pull request, and a release waits for it"} {
		if !strings.Contains(guide, want) {
			t.Errorf("CONTRIBUTING.md does not say %q", want)
		}
	}
	for name, text := range workflows(t) {
		if name != "scheduled.yml" && strings.Contains(text, "/rulesets") {
			t.Errorf("%s reads the rulesets: a setting of the repository must not stop a pull request", name)
		}
	}
}

// needJQ skips the test, or fails it in CI, when jq is not installed.
func needJQ(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("jq, which answers for gh in this test, is not installed")
		}
		t.Skip("jq, which answers for gh in this test, is not installed")
	}
}

// releaseSandbox is a sandbox with the scripts of the release, a chart whose Chart.yaml has the two versions, and stubs:
// gh answers the list of releases from the files page-*.json, one for each page, and fails where a page is "unreadable";
// helm, cosign and the creation of a release write what they were asked into the file calls.
func releaseSandbox(t *testing.T, version, appVersion string, pages ...string) *sandbox {
	t.Helper()
	needJQ(t)
	s := newSandbox(t)
	scripts, err := filepath.Glob(filepath.Join(root(t), ".github", "scripts", "*.sh"))
	if err != nil || len(scripts) == 0 {
		t.Fatalf("no script in .github/scripts: %v", err)
	}
	for _, f := range scripts {
		s.write(".github/scripts/"+filepath.Base(f), read(t, ".github/scripts/"+filepath.Base(f)), 0o644)
	}
	s.write("deploy/helm/pandokos/Chart.yaml", "apiVersion: v2\nname: pandokos\nversion: "+version+"\nappVersion: "+appVersion+"\n", 0o644)
	s.write("recognizer/model.lock", "name m\ndigest d\n", 0o644)
	for i, p := range pages {
		s.write("page-"+strconv.Itoa(i)+".json", p, 0o644)
	}
	s.write("calls", "", 0o644)
	s.write("bin/gh", `#!/bin/sh
if [ "$1 $2" = "release create" ]; then printf 'gh %s\n' "$*" >> "$SANDBOX/calls"; exit 0; fi
[ "$1 $2 $3 $4" = "api --paginate repos/p/p/releases?per_page=100 --jq" ] || { echo "gh: not expected: $*" >&2; exit 2; }
for f in "$SANDBOX"/page-*.json; do
  if [ "$(cat "$f")" = unreadable ]; then echo "gh: HTTP 502" >&2; exit 1; fi
  jq -r "$5" "$f" || exit 1
done
`, 0o755)
	s.write("bin/cosign", "#!/bin/sh\nprintf 'cosign %s\\n' \"$*\" >> \"$SANDBOX/calls\"\n", 0o755)
	s.write("local/tools/helm", `#!/bin/sh
printf 'helm %s\n' "$*" >> "$SANDBOX/calls"
case "$1" in
package)
  while [ $# -gt 0 ]; do
    case "$1" in --version) v=$2 ;; --destination) d=$2 ;; esac
    shift
  done
  mkdir -p "$d"; : > "$d/pandokos-$v.tgz" ;;
lint) [ -f "$3" ] || { echo "Error: no file $3" >&2; exit 1; } ;;
push) [ -f "$2" ] || { echo "Error: no file $2" >&2; exit 1; }; cat "$SANDBOX/push-says"; exit "$(cat "$SANDBOX/push-exits")" ;;
esac
`, 0o755)
	s.write("push-says", "Pushed: ghcr.io/pandokos/charts/pandokos:x\nDigest: "+chartDigest+"\n", 0o644)
	s.write("push-exits", "0", 0o644)
	s.env = append(s.env, "SANDBOX="+s.dir, "GITHUB_REPOSITORY=p/p", "GITHUB_OUTPUT="+filepath.Join(s.dir, "output"))
	return s
}

var chartDigest = "sha256:" + strings.Repeat("ab", 32)

func (s *sandbox) text(name string) string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil && !os.IsNotExist(err) {
		s.t.Fatal(err)
	}
	return string(b)
}

// releases is a page of the list of releases, as the API gives it. A name can end in "!draft" or "!pre".
func releases(names ...string) string {
	list := make([]string, 0, len(names))
	for _, n := range names {
		name, mark, _ := strings.Cut(n, "!")
		list = append(list, `{"tag_name":"`+name+`","draft":`+strconv.FormatBool(mark == "draft")+`,"prerelease":`+strconv.FormatBool(mark == "pre")+`}`)
	}
	return "[" + strings.Join(list, ",") + "]"
}

// TestLatestNamesTheHighestVersion runs the script that names the tags of a release, alone and from the steps that use
// it: the version, its minor when no higher patch of it was released, and latest when no higher version was. A
// pre-release has its version only.
func TestLatestNamesTheHighestVersion(t *testing.T) {
	t.Parallel()
	release := read(t, ".github/workflows/release.yml")
	for _, c := range []struct {
		name, tag string
		pages     []string
		tags      []string
	}{
		{"a new minor", "v1.1.0", []string{releases("v1.0.0", "v0.7.0")}, []string{"1.1.0", "1.1", "latest"}},
		{"a minor with two digits", "v1.10.0", []string{releases("v1.9.0", "v1.2.0")}, []string{"1.10.0", "1.10", "latest"}},
		{"a patch of the newest minor", "v1.1.1", []string{releases("v1.1.0", "v1.0.0")}, []string{"1.1.1", "1.1", "latest"}},
		{"a patch with two digits", "v1.1.10", []string{releases("v1.1.9", "v1.1.2")}, []string{"1.1.10", "1.1", "latest"}},
		{"a patch of an older minor", "v1.0.1", []string{releases("v1.1.0", "v1.0.0")}, []string{"1.0.1", "1.0"}},
		{"a patch of an older minor, below one with two digits", "v1.2.1", []string{releases("v1.10.0", "v1.2.0")}, []string{"1.2.1", "1.2"}},
		{"a patch of an older major", "v1.9.1", []string{releases("v2.0.0", "v1.9.0")}, []string{"1.9.1", "1.9"}},
		{"an older patch that was never published", "v1.0.1", []string{releases("v1.0.2", "v1.0.0")}, []string{"1.0.1"}},
		{"an older patch, below one with two digits", "v1.0.9", []string{releases("v1.0.10")}, []string{"1.0.9"}},
		{"another minor that begins with the same digits", "v1.1.0", []string{releases("v1.10.5")}, []string{"1.1.0", "1.1"}},
		{"the first release", "v1.0.0", []string{releases()}, []string{"1.0.0", "1.0", "latest"}},
		{"a candidate", "v1.2.0-rc.1", []string{releases("v1.1.0")}, []string{"1.2.0-rc.1"}},
		{"a candidate, first of all", "v1.0.0-rc.1", []string{releases()}, []string{"1.0.0-rc.1"}},
		{"a candidate with a letter after a zero", "v1.2.0-0a.0", []string{releases()}, []string{"1.2.0-0a.0"}},
		{"a final version after its candidate", "v1.0.0", []string{releases("v1.0.0-rc.1!pre", "v0.7.0")}, []string{"1.0.0", "1.0", "latest"}},
		{"a higher version on the second page", "v1.0.1", []string{releases("v1.0.0"), releases("v1.1.0")}, []string{"1.0.1", "1.0"}},
		{"a higher version that is a draft", "v1.0.1", []string{releases("v1.0.0", "v1.1.0!draft")}, []string{"1.0.1", "1.0", "latest"}},
		{"its own draft, of a run that failed", "v1.0.1", []string{releases("v1.0.1!draft", "v1.0.0")}, []string{"1.0.1", "1.0", "latest"}},
		{"a higher version marked as a pre-release", "v1.0.1", []string{releases("v1.1.0!pre", "v1.0.0")}, []string{"1.0.1", "1.0", "latest"}},
		{"names that are not versions", "v1.0.1", []string{releases("v9", "v2.0", "v3.0.0-rc.1", "x-v4.0.0", "v05.0.0", "9.9.9")}, []string{"1.0.1", "1.0", "latest"}},
	} {
		s := releaseSandbox(t, "1.0.0", "1.0.0", c.pages...)
		env := []string{"TAG=" + c.tag, "IMAGE=example.test/i", "RECOGNIZER_IMAGE=example.test/i", "DIGEST=d1", "RECOGNIZER_DIGEST=d2", "CHART=example.test/c", "CHART_DIGEST=d3"}
		out, err := s.run(".", env, "sh", ".github/scripts/release-tags.sh")
		if err != nil || out != strings.Join(c.tags, "\n") {
			t.Errorf("%s: %s gives %q, want %q (%v)", c.name, c.tag, out, c.tags, err)
			continue
		}
		for _, job := range []string{"image", "recognizer-image"} {
			s.write("output", "", 0o644)
			if out, err := s.run(".", env, "bash", "-e", "-c", stepScript(t, jobBlock(t, "release.yml", release, job), "- id: tags")); err != nil {
				t.Fatalf("%s, job %s: %v\n%s", c.name, job, err, out)
			}
			want := "tags<<EOF\n"
			for _, tag := range c.tags {
				want += "example.test/i:" + tag + "\n"
			}
			if got := s.text("output"); got != want+"EOF\n" {
				t.Errorf("%s, job %s: %q, want %q", c.name, job, got, want+"EOF\n")
			}
		}
		// The mark "Latest" of the release page follows the same answer, and a candidate is marked as one.
		if out, err := s.run(".", env, "bash", "-e", "-c", stepScript(t, jobBlock(t, "release.yml", release, "publish"), "- name: Create the release")); err != nil {
			t.Fatalf("%s, job publish: %v\n%s", c.name, err, out)
		}
		created := s.text("calls")
		latest := "--latest=" + strconv.FormatBool(slices.Contains(c.tags, "latest"))
		if !strings.HasPrefix(created, "gh release create "+c.tag+" ") || !strings.Contains(created, " "+latest+" ") ||
			strings.Contains(created, "--prerelease") != strings.Contains(c.tag, "-") {
			t.Errorf("%s: the release is created with %q, want %s and --prerelease for a candidate only", c.name, created, latest)
		}
		for _, line := range []string{"Image: `example.test/i@d1`.", "Recognizer image: `example.test/i@d2`, model `m` (`d`).", "Chart: `oci://example.test/c@d3`."} {
			if !strings.Contains(created, line) {
				t.Errorf("%s: the text of the release does not have %q:\n%s", c.name, line, created)
			}
		}
	}
	guide := strings.Join(strings.Fields(read(t, "docs/operations/container.md")), " ")
	for _, want := range []string{"`latest` names the highest version", "The tags move when the image is pushed, before these checks"} {
		if !strings.Contains(guide, want) {
			t.Errorf("the container guide does not say %q", want)
		}
	}
}

// TestPublishedReleaseIsNotPushedAgain: the script that names the tags refuses a tag that has a release, one that is not a
// version, and a list that it could not read; it then prints no tag, and no step that uses it goes on.
func TestPublishedReleaseIsNotPushedAgain(t *testing.T) {
	t.Parallel()
	release := read(t, ".github/workflows/release.yml")
	for _, c := range []struct {
		name, tag string
		pages     []string
		says      string
	}{
		{"a published version", "v1.0.0", []string{releases("v1.1.0", "v1.0.0")}, "already published"},
		{"a published version on the second page", "v1.0.0", []string{releases("v1.1.0"), releases("v1.0.0")}, "already published"},
		{"a published candidate", "v1.0.0-rc.1", []string{releases("v1.0.0-rc.1!pre")}, "already published"},
		{"a published version marked as a pre-release", "v1.0.0", []string{releases("v1.0.0!pre")}, "already published"},
		{"no answer", "v1.0.0", []string{"unreadable"}, "cannot be read"},
		{"no answer for the second page", "v1.0.0", []string{releases("v0.7.0"), "unreadable"}, "cannot be read"},
		{"an answer that is not a list", "v1.0.0", []string{`{"message":"Not Found"}`}, "cannot be read"},
		{"an empty answer", "v1.0.0", []string{""}, "cannot be read"},
		{"no version", "main", []string{releases()}, "not a version"},
		{"a version without a patch", "v1.0", []string{releases()}, "not a version"},
		{"a version with a leading zero", "v1.01.0", []string{releases()}, "not a version"},
		{"a candidate with a leading zero", "v1.0.0-rc.01", []string{releases()}, "not a version"},
		{"a candidate that is a number with a leading zero", "v1.0.0-01", []string{releases()}, "not a version"},
		{"a version and a line", "v1.0.0\nlatest", []string{releases()}, "not a version"},
		{"a version and a command", "v1.0.0-$(id)", []string{releases()}, "not a version"},
		{"nothing", "", []string{releases()}, "TAG"},
	} {
		s := releaseSandbox(t, "1.0.0", "1.0.0", c.pages...)
		env := []string{"TAG=" + c.tag, "IMAGE=example.test/i", "RECOGNIZER_IMAGE=example.test/i", "DIGEST=d1", "RECOGNIZER_DIGEST=d2", "CHART=example.test/c", "CHART_DIGEST=d3"}
		out, err := s.run(".", env, "sh", "-c", "sh .github/scripts/release-tags.sh 2> says")
		if err == nil || out != "" || !strings.Contains(s.text("says"), c.says) {
			t.Errorf("%s: refused %v, printed %q and said %q, want a refusal that prints nothing and says %q", c.name, err != nil, out, s.text("says"), c.says)
		}
		for job, step := range map[string]string{"image": "- id: tags", "recognizer-image": "- id: tags", "chart": "- name: Refuse a published release", "publish": "- name: Create the release"} {
			if out, err := s.run(".", env, "bash", "-e", "-c", stepScript(t, jobBlock(t, "release.yml", release, job), step)); err == nil {
				t.Errorf("%s: the job %s goes on:\n%s", c.name, job, out)
			}
		}
		if s.text("output") != "" || s.text("calls") != "" {
			t.Errorf("%s: a step went on after the refusal: output %q, calls %q", c.name, s.text("output"), s.text("calls"))
		}
	}
}

// TestChartIsReleasedAsTheTreeSays runs the scripts of the job chart one after the other, as the job does: a final version
// is packaged when the tree has it, a candidate with the version of its tag. A tree with another version and a push
// without a digest stop the job, and nothing is signed.
func TestChartIsReleasedAsTheTreeSays(t *testing.T) {
	t.Parallel()
	release := read(t, ".github/workflows/release.yml")
	job, check := jobBlock(t, "release.yml", release, "chart"), jobBlock(t, "release.yml", release, "check-tag")
	// The tools are downloaded by make, which has its own checks.
	steps := []string{"- name: Refuse a published release", "- name: Package the chart", "- id: push", "- name: Sign the chart"}
	last := -1
	for _, step := range steps {
		i := strings.Index(job, "      "+step+"\n")
		if i <= last {
			t.Fatalf("the step %q is not in the job chart in the order %q", step, steps)
		}
		last = i
	}
	pushed := func(digest string) string {
		return "Pushed: ghcr.io/pandokos/charts/pandokos:x\n" + digest
	}
	for _, c := range []struct {
		name, tag, version, appVersion, push string
		exits                                string
		fails                                string // the step that fails, "" when the chart is signed
	}{
		{"a final version", "v1.0.0", "1.0.0", "1.0.0", "", "0", ""},
		{"a candidate", "v1.0.0-rc.1", "1.0.0", "1.0.0", "", "0", ""},
		{"a tree with another version", "v1.0.1", "1.0.0", "1.0.0", "", "0", "- name: Package the chart"},
		{"a tree with another version of the chart", "v1.0.1", "1.0.0", "1.0.1", "", "0", "- name: Package the chart"},
		{"a tree with another version of the application", "v1.0.1", "1.0.1", "1.0.0", "", "0", "- name: Package the chart"},
		{"a candidate of another version", "v1.1.0-rc.1", "1.0.0", "1.0.0", "", "0", "- name: Package the chart"},
		{"a tree that names a candidate", "v1.0.0-rc.1", "1.0.0-rc.1", "1.0.0-rc.1", "", "0", "- name: Package the chart"},
		{"a tree without a version", "v1.0.0", "", "", "", "0", "- name: Package the chart"},
		{"a push that fails", "v1.0.0", "1.0.0", "1.0.0", pushed("Digest: " + chartDigest + "\n"), "1", "- id: push"},
		{"a push without a digest", "v1.0.0", "1.0.0", "1.0.0", pushed(""), "0", "- id: push"},
		{"a digest that is too short", "v1.0.0", "1.0.0", "1.0.0", pushed("Digest: " + chartDigest[:70] + "\n"), "0", "- id: push"},
		{"a digest that is too long", "v1.0.0", "1.0.0", "1.0.0", pushed("Digest: " + chartDigest + "0\n"), "0", "- id: push"},
		{"a digest that is not hexadecimal", "v1.0.0", "1.0.0", "1.0.0", pushed("Digest: " + chartDigest[:70] + "g\n"), "0", "- id: push"},
		{"a digest of another kind", "v1.0.0", "1.0.0", "1.0.0", pushed("Digest: sha512:" + chartDigest[7:] + "\n"), "0", "- id: push"},
		{"two digests", "v1.0.0", "1.0.0", "1.0.0", pushed("Digest: " + chartDigest + "\nDigest: " + chartDigest + "\n"), "0", "- id: push"},
		{"a digest and more", "v1.0.0", "1.0.0", "1.0.0", pushed("Digest: " + chartDigest + " x\n"), "0", "- id: push"},
	} {
		s := releaseSandbox(t, c.version, c.appVersion, releases("v0.7.0"))
		if c.push != "" {
			s.write("push-says", c.push, 0o644)
		}
		s.write("push-exits", c.exits, 0o644)
		env := []string{"TAG=" + c.tag, "CHART=ghcr.io/pandokos/charts/pandokos", "HELM=local/tools/helm", "CHART_DIGEST=" + chartDigest}
		failed, said := "", ""
		for _, step := range steps {
			out, err := s.run(".", env, "bash", "-e", "-c", stepScript(t, job, step))
			if err != nil {
				failed, said = step, out
				break
			}
		}
		if failed != c.fails {
			t.Errorf("%s: the step that fails is %q, want %q\n%s", c.name, failed, c.fails, said)
		}
		// The job check-tag refuses the same trees, before anything is pushed.
		early := stepScript(t, check, "- name: The chart has the version of the tag")
		if out, err := s.run(".", env, "bash", "-e", "-c", early); (err != nil) != (c.fails == "- name: Package the chart") {
			t.Errorf("%s: check-tag refuses it: %v\n%s", c.name, err != nil, out)
		}
		calls, version := s.text("calls"), strings.TrimPrefix(c.tag, "v")
		if c.fails != "" {
			if strings.Contains(calls, "cosign") || s.text("output") != "" {
				t.Errorf("%s: the job went on after the refusal: output %q, calls\n%s", c.name, s.text("output"), calls)
			}
			if c.fails != "- id: push" && calls != "" {
				t.Errorf("%s: helm ran on a tree that is not the release's:\n%s", c.name, calls)
			}
			continue
		}
		for _, want := range []string{
			"helm package deploy/helm/pandokos --version " + version + " --app-version " + version + " --destination package\n",
			"helm lint --strict package/pandokos-" + version + ".tgz ",
			"helm push package/pandokos-" + version + ".tgz oci://ghcr.io/pandokos/charts\n",
			"cosign sign --yes ghcr.io/pandokos/charts/pandokos@" + chartDigest + "\n",
		} {
			if !strings.Contains(calls, want) {
				t.Errorf("%s: the job did not run %q but\n%s", c.name, want, calls)
			}
		}
		if got := s.text("output"); got != "digest="+chartDigest+"\n" {
			t.Errorf("%s: the output of the push is %q", c.name, got)
		}
	}
}

// TestPublishedChartIsCheckedByWhatItHolds runs the script that reads the published chart: it takes a reference by digest
// only, and refuses a chart of another version or one that names another image.
func TestPublishedChartIsCheckedByWhatItHolds(t *testing.T) {
	t.Parallel()
	const reference = "oci://example.test/c@sha256:"
	shown := func(version, app string) string {
		return "name: pandokos\nversion: " + version + "\nappVersion: " + app + "\n"
	}
	images := func(first, second string) string {
		return "a: b\n          image: \"ghcr.io/pandokos/pandokos" + first + "\"\n          image: \"ghcr.io/pandokos/pandokos-recognizer" + second + "\"\n"
	}
	for _, c := range []struct {
		name, reference, shown, images string
		says                           string // "" when the chart is accepted
	}{
		{"the release", reference + "1", shown("1.0.0", "1.0.0"), images(":1.0.0", ":1.0.0"), ""},
		{"a reference by tag", "oci://example.test/c:1.0.0", shown("1.0.0", "1.0.0"), images(":1.0.0", ":1.0.0"), "digest"},
		{"another version", reference + "1", shown("1.0.1", "1.0.0"), images(":1.0.0", ":1.0.0"), "version"},
		{"another version of the application", reference + "1", shown("1.0.0", "1.0.1"), images(":1.0.0", ":1.0.0"), "appVersion"},
		{"no version", reference + "1", "name: pandokos\n", images(":1.0.0", ":1.0.0"), "version"},
		{"another image", reference + "1", shown("1.0.0", "1.0.0"), images(":1.0.1", ":1.0.0"), "images"},
		{"another image of the recognizer", reference + "1", shown("1.0.0", "1.0.0"), images(":1.0.0", ":0.7.0"), "images"},
		{"one more image", reference + "1", shown("1.0.0", "1.0.0"), images(":1.0.0", ":1.0.0") + "      - image: example.test/x:1.0.0\n", "images"},
		{"no image", reference + "1", shown("1.0.0", "1.0.0"), "a: b\n", "images"},
	} {
		s := newSandbox(t)
		s.write("check-chart.sh", read(t, ".github/scripts/check-chart.sh"), 0o644)
		s.write("shown", c.shown, 0o644)
		s.write("images", c.images, 0o644)
		s.write("helm", `#!/bin/sh
case "$1 $2" in
"show chart") cat shown ;;
"template pandokos") cat images ;;
"pull "*) [ -d "$4" ] || { echo "Error: stat $4: no such file or directory" >&2; exit 1; }; : > "$4/c.tgz" ;;
*) echo "helm: not expected: $*" >&2; exit 2 ;;
esac
`, 0o755)
		out, err := s.run(".", []string{"TAG=v1.0.0", "HELM=./helm"}, "sh", "check-chart.sh", c.reference, "pulled")
		if (err == nil) != (c.says == "") || !strings.Contains(out, c.says) {
			t.Errorf("%s: accepted %v, want %v, saying %q\n%s", c.name, err == nil, c.says == "", c.says, out)
		}
	}
}

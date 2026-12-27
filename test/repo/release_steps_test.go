package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

	for tag, accepted := range map[string]bool{"v1.2.3": true, "v1.3.0": false} {
		dir := "run-" + tag
		s.must(".", "git", "clone", "-q", "origin.git", dir)
		sha := s.must(dir, "git", "rev-parse", "refs/tags/"+tag+"^{commit}")
		out, err := s.run(dir, []string{"TAG=" + tag, "GITHUB_SHA=" + sha, "GITHUB_REPOSITORY=p/p", "GITHUB_OUTPUT=" + filepath.Join(s.dir, tag)},
			"bash", "-e", "-c", script)
		if (err == nil) != accepted {
			t.Errorf("the tag signed as v1.2.3, pushed as %s: accepted %v, want %v\n%s", tag, err == nil, accepted, out)
		}
		if !accepted && !strings.Contains(out, "names v1.2.3, not v1.3.0") {
			t.Errorf("the refusal does not say which name was signed:\n%s", out)
		}
	}
}

// TestScheduledChecksTheCreationOfTags runs the steps of scheduled.yml that read the rules of the version tags, with gh
// answering what the API of the rulesets answers. Two rulesets hold those tags: one that nobody bypasses, against a change
// or a deletion, and one with the rule creation and the people who release in its bypass list.
func TestScheduledChecksTheCreationOfTags(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("jq"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("jq, which answers for gh in this test, is not installed")
		}
		t.Skip("jq, which answers for gh in this test, is not installed")
	}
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

// TestLatestNamesTheHighestVersion runs the steps of release.yml that name the tags of the two images: the version, its
// minor, and latest only when no higher version was released. A pre-release has its version only.
func TestLatestNamesTheHighestVersion(t *testing.T) {
	t.Parallel()
	release := read(t, ".github/workflows/release.yml")
	check := stepScript(t, jobBlock(t, "release.yml", release, "check-tag"), "- id: latest")
	for _, c := range []struct {
		tag, released, latest string
		tags                  []string
	}{
		{"v1.1.0", "v1.0.0 v0.7.0", "true", []string{"1.1.0", "1.1", "latest"}},
		{"v1.10.0", "v1.9.0 v1.2.0", "true", []string{"1.10.0", "1.10", "latest"}},
		{"v1.0.1", "v1.1.0 v1.0.0", "false", []string{"1.0.1", "1.0"}},
		{"v1.0.1", "v1.10.0 v1.0.0", "false", []string{"1.0.1", "1.0"}},
		{"v1.0.0", "", "true", []string{"1.0.0", "1.0", "latest"}},
		{"v1.2.0-rc.1", "v1.1.0", "false", []string{"1.2.0-rc.1"}},
	} {
		s := newSandbox(t)
		s.write("bin/gh", "#!/bin/sh\nfor v in "+c.released+"; do echo \"$v\"; done\n", 0o755)
		prerelease := "false"
		if strings.Contains(c.tag, "-") {
			prerelease = "true"
		}
		output := func(name string) string {
			b, err := os.ReadFile(filepath.Join(s.dir, name))
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		if out, err := s.run(".", []string{"TAG=" + c.tag, "PRERELEASE=" + prerelease, "GITHUB_REPOSITORY=p/p", "GITHUB_OUTPUT=" + filepath.Join(s.dir, "check")},
			"bash", "-e", "-c", check); err != nil {
			t.Fatalf("%s: %v\n%s", c.tag, err, out)
		}
		if got := output("check"); got != "latest="+c.latest+"\n" {
			t.Errorf("%s after %q: %q, want latest=%s", c.tag, c.released, got, c.latest)
		}
		for job, image := range map[string]string{"image": "IMAGE", "recognizer-image": "RECOGNIZER_IMAGE"} {
			script := stepScript(t, jobBlock(t, "release.yml", release, job), "- id: tags")
			if out, err := s.run(".", []string{image + "=example.test/i", "VERSION=" + strings.TrimPrefix(c.tag, "v"), "PRERELEASE=" + prerelease,
				"LATEST=" + c.latest, "GITHUB_OUTPUT=" + filepath.Join(s.dir, job)}, "bash", "-e", "-c", script); err != nil {
				t.Fatalf("%s: %v\n%s", c.tag, err, out)
			}
			want := "tags<<EOF\n"
			for _, tag := range c.tags {
				want += "example.test/i:" + tag + "\n"
			}
			if got := output(job); got != want+"EOF\n" {
				t.Errorf("%s after %q, job %s: %q, want %q", c.tag, c.released, job, got, want+"EOF\n")
			}
		}
	}
	for _, job := range []string{"image", "recognizer-image"} {
		if !strings.Contains(jobBlock(t, "release.yml", release, job), "LATEST: ${{ needs.check-tag.outputs.latest }}") {
			t.Errorf("the job %s does not read the output latest of check-tag", job)
		}
	}
	// The mark "Latest" of the release page follows the same answer.
	publish := jobBlock(t, "release.yml", release, "publish")
	if !strings.Contains(publish, "LATEST: ${{ needs.check-tag.outputs.latest }}") ||
		!regexp.MustCompile(`gh release create (?:[^\n]*\\\n)*[^\n]*--latest="\$LATEST"`).MatchString(publish) {
		t.Error("the job publish does not give the output latest of check-tag to gh release create")
	}
	guide := strings.Join(strings.Fields(read(t, "docs/operations/container.md")), " ")
	for _, want := range []string{"`latest` names the highest version", "The tags move when the image is pushed, before these checks"} {
		if !strings.Contains(guide, want) {
			t.Errorf("the container guide does not say %q", want)
		}
	}
}

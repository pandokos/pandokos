package repo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/test/testutil"
)

// Dependabot resolves the requirements of the recognizer with the Python of .python-version, or else with the newest
// it has, for which a wheel may not exist: the files name the Python of the image.
func TestPythonOfTheRecognizer(t *testing.T) {
	root := testutil.RepoRoot(t)
	docker, err := os.ReadFile(filepath.Join(root, "recognizer", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`(?m)^FROM .*python:(\d+\.\d+)-`).FindSubmatch(docker)
	if found == nil {
		t.Fatal("the image of the recognizer names no Python")
	}
	for _, dir := range []string{"recognizer", "recognizer/build"} {
		b, err := os.ReadFile(filepath.Join(root, dir, ".python-version"))
		if err != nil {
			t.Error(err)
			continue
		}
		if got := strings.TrimSpace(string(b)); got != string(found[1]) {
			t.Errorf("%s/.python-version is %s, the image has %s", dir, got, found[1])
		}
	}
}

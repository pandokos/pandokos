package module_test

import (
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/module"
)

// The consumer of the test declares the interface in its own words, and a null implementation beside it
// (point 1 of the mechanism); its Options has a field of that interface, nil meaning the null one (point 2).

// Renamer is what the consumer asks of whoever offers it.
type Renamer interface{ Rename(s string) string }

type nullRenamer struct{}

func (nullRenamer) Rename(s string) string { return s }

type consumerOptions struct{ Renamer Renamer }

type consumer struct {
	fake
	renamer Renamer
}

func newConsumer(o consumerOptions) *consumer {
	r := o.Renamer
	if r == nil {
		r = nullRenamer{}
	}
	return &consumer{fake: fake{name: "consumer"}, renamer: r}
}

func (c *consumer) Result(s string) string { return "result:" + c.renamer.Rename(s) }

// The provider offers a constructor of the adapter (point 3); it satisfies the consumer's interface
// structurally, and it names nothing of the consumer.
type provider struct{ fake }

func newProvider() *provider { return &provider{fake: fake{name: "provider"}} }

type providerAdapter struct{}

func (providerAdapter) Rename(s string) string { return "renamed-" + s }

func (*provider) ForConsumer() providerAdapter { return providerAdapter{} }

// TestOptionalPort is T-1384: the four points of §5.11 with two modules of the test. Connected, the
// consumer calls the provider's adapter; not connected, the null implementation runs and the consumer's
// result is what it is without the provider; the composition root, here the test, is the only place that
// names both; and no package of the contract imports a module.
func TestOptionalPort(t *testing.T) {
	t.Parallel()
	var _ module.Module = newConsumer(consumerOptions{})
	var _ module.Module = newProvider()

	t.Run("connected", func(t *testing.T) {
		t.Parallel()
		p := newProvider()
		c := newConsumer(consumerOptions{Renamer: p.ForConsumer()})
		if got := c.Result("x"); got != "result:renamed-x" {
			t.Fatalf("the consumer answered %q through the adapter", got)
		}
	})
	t.Run("not connected", func(t *testing.T) {
		t.Parallel()
		c := newConsumer(consumerOptions{})
		if got := c.Result("x"); got != "result:x" {
			t.Fatalf("the consumer answered %q with the null implementation, want it as without the provider", got)
		}
	})
	t.Run("the contract imports no module", func(t *testing.T) {
		t.Parallel()
		// "../admin" joins the list in part C4: until the gateway's handlers leave it, it imports the module's packages.
		for _, dir := range []string{".", "../declare", "../tenantexport", "../tenantmove", "../lifecycle"} {
			pkgs, err := parser.ParseDir(token.NewFileSet(), dir, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, pkg := range pkgs {
				for name, f := range pkg.Files {
					if strings.HasSuffix(name, "_test.go") {
						continue
					}
					for _, im := range f.Imports {
						path, _ := strconv.Unquote(im.Path.Value)
						if strings.Contains(path, "/internal/modules/") {
							t.Errorf("%s imports %s: a mechanism of the kernel names no module", name, path)
						}
					}
				}
			}
		}
	})
}

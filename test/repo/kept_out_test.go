package repo

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const pseudonymizationDir = "internal/modules/pseudonymization"

// TestNothingFindsDataInTheBinary is T-R277: finding personal data is the recognizer's work alone. No package, list or
// expression that finds it is in the module or in the commands.
func TestNothingFindsDataInTheBinary(t *testing.T) {
	t.Run("the packages are gone", func(t *testing.T) {
		for _, dir := range []string{"recognizer2", "test/recognizer2", pseudonymizationDir + "/names",
			pseudonymizationDir + "/pattern", pseudonymizationDir + "/rules", pseudonymizationDir + "/role"} {
			if _, err := os.Stat(filepath.Join(root(t), dir)); !os.IsNotExist(err) {
				t.Errorf("%s exists", dir)
			}
		}
	})

	t.Run("no list is tracked", func(t *testing.T) {
		read := 0
		for _, f := range tracked(t) {
			if !strings.HasPrefix(f, pseudonymizationDir+"/") && !strings.HasPrefix(f, "cmd/") {
				continue
			}
			read++
			if strings.Contains(f, "/testdata/") {
				continue // what a test reads is not in the binary, which embeds the migrations alone
			}
			if slices.Contains([]string{".txt", ".tsv", ".csv", ".jsonl"}, path.Ext(strings.TrimSuffix(f, ".gz"))) {
				t.Errorf("%s is a list", f)
			}
		}
		if read < 50 {
			t.Fatalf("%d files read", read)
		}
	})

	// Every expression of the code of the module, as file and argument. None of them looks for personal data: the
	// shapes of the names a policy gives, the expressions a tenant writes, the name of a scope, and the shapes of what
	// the recognizer says of itself, which ends in log lines and in the next question. One more is a conscious act.
	allowed := []string{
		"policy/validate.go `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`",
		"policy/validate.go `^[a-z][a-z0-9-]{0,62}/[A-Za-z0-9][A-Za-z0-9._:@/+-]{0,127}$`",
		"policy/validate.go `^[A-Z]{2,16}$`",
		"policy/compile.go x.Expression",
		"psgateway/gateway.go `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`",
		"recognizer/catalogue.go `^[a-z][a-z_]{0,39}$`",
		"recognizer/catalogue.go `^[a-z]{2,3}$`",
		"recognizer/catalogue.go `^[A-Z]{2}$`",
		"recognizer/catalogue.go `^([a-z]{2,3})-([A-Z]{2})$`",
		"recognizer/contract.go `^([0-9]{1,4})\\.[0-9]{1,4}$`",
		"recognizer/contract.go `^sha256:[0-9a-f]{64}$`",
		"recognizer/contract.go `^[A-Za-z0-9._-]{1,128}$`",
	}
	var compiled, embedding []string
	err := filepath.WalkDir(filepath.Join(root(t), pseudonymizationDir), func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			return err
		}
		rel, err := filepath.Rel(root(t), file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		fset := token.NewFileSet()
		source, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		parsed, err := parser.ParseFile(fset, file, source, parser.ParseComments)
		if err != nil {
			return err
		}
		for _, group := range parsed.Comments {
			for _, c := range group.List {
				if strings.HasPrefix(c.Text, "//go:embed ") && !strings.HasPrefix(rel, pseudonymizationDir+"/migrations/") {
					embedding = append(embedding, rel+": "+c.Text)
				}
			}
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			fn, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := fn.X.(*ast.Ident); !ok || pkg.Name != "regexp" || fn.Sel.Name == "QuoteMeta" {
				return true
			}
			argument := source[fset.Position(call.Args[0].Pos()).Offset:fset.Position(call.Args[0].End()).Offset]
			compiled = append(compiled, strings.TrimPrefix(rel, pseudonymizationDir+"/")+" "+string(argument))
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("only the migrations are embedded", func(t *testing.T) {
		for _, e := range embedding {
			t.Error(e)
		}
	})

	t.Run("the expressions are those of the list", func(t *testing.T) {
		for _, c := range compiled {
			if !slices.Contains(allowed, c) {
				t.Errorf("an expression that is not on the list: %s", c)
			}
		}
		for _, a := range allowed {
			if !slices.Contains(compiled, a) {
				t.Errorf("on the list and not compiled: %s", a)
			}
		}
	})

	t.Run("no product file names the first contract", func(t *testing.T) {
		old := "/v1/" + "analyze"
		for _, f := range tracked(t) {
			top, _, _ := strings.Cut(f, "/")
			product := []string{"cmd", "internal", "api", "deploy", "recognizer", "examples", ".github", "Makefile", "Dockerfile"}
			if strings.HasSuffix(f, "_test.go") || !slices.Contains(product, top) {
				continue
			}
			b, err := os.ReadFile(filepath.Join(root(t), f))
			if err == nil && strings.Contains(string(b), old) {
				t.Errorf("%s names %s", f, old)
			}
		}
	})
}

// TestTheComparisonNamesNoKind is T-R280: two writings are compared in one way whatever they are. The files of the
// comparison name no kind of data but a name and a token-shaped text, and hold no run of digits; canon imports
// nothing of the module.
func TestTheComparisonNamesNoKind(t *testing.T) {
	kinds := []string{"Phone", "Email", "TaxCode", "IBAN", "Card", "VAT", "Address", "Other", "Place", "BankAccount",
		"IdentityDocument", "IDCode", "Date", "Organization", "Account", "Secret", "NetworkAddress", "URL", "Coordinates",
		"Vehicle"}
	words := []string{"phone", "email", "tax_code", "iban", "card", "vat", "address", "bank_account", "identity_document",
		"id_code", "date", "organization", "account", "secret", "network_address", "url", "coordinates", "vehicle"}
	digits := regexp.MustCompile(`[0-9]{2,}`)
	var files []string
	for _, f := range tracked(t) {
		dir, name := path.Split(f)
		if strings.HasSuffix(name, "_test.go") || !strings.HasSuffix(name, ".go") {
			continue
		}
		if dir == pseudonymizationDir+"/canon/" || f == pseudonymizationDir+"/detect/known.go" ||
			f == pseudonymizationDir+"/detect/holding.go" {
			files = append(files, f)
		}
	}
	if len(files) < 4 {
		t.Fatalf("%d files", len(files))
	}
	for _, f := range files {
		source, err := os.ReadFile(filepath.Join(root(t), f))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, source, 0)
		if err != nil {
			t.Fatal(err)
		}
		canonical := strings.Contains(f, "/canon/")
		ast.Inspect(parsed, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Ident:
				if rest, ok := strings.CutPrefix(x.Name, "Kind"); (ok || canonical) && slices.Contains(kinds, rest) {
					t.Errorf("%s names the kind %s", f, x.Name)
				}
			case *ast.ImportSpec:
				if canonical && strings.Contains(x.Path.Value, "/internal/") {
					t.Errorf("%s imports %s", f, x.Path.Value)
				}
				return false
			case *ast.BasicLit:
				if x.Kind == token.STRING && slices.Contains(words, strings.Trim(x.Value, "\"`")) {
					t.Errorf("%s names a kind: %s", f, x.Value)
				}
				if s, err := strconv.Unquote(x.Value); x.Kind == token.STRING && err == nil && digits.MatchString(s) {
					t.Errorf("%s holds digits: %s", f, x.Value)
				}
			}
			return true
		})
	}
}

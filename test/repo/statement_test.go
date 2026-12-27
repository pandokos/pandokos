package repo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// statementMethods are the methods of store.DB that run a transaction of one statement, and what wraps them.
var statementMethods = map[string]bool{"TenantStatement": true, "TenantStatementLockWait": true, "UnscopedStatement": true, "PlatformStatement": true, "OrganizationStatement": true,
	"tenantStatement": true, "unscopedStatement": true, "platformStatement": true}

// statementMisuses returns one message for each function of the file that takes a store.Statement and does not use
// it exactly once, outside any loop, and for each call of a method of statementMethods whose function is neither
// written in place nor the parameter of a wrapper.
func statementMisuses(fset *token.FileSet, file *ast.File) (out []string, functions int) {
	isStatement := func(e ast.Expr) bool {
		if id, ok := e.(*ast.Ident); ok {
			return id.Name == "Statement" && file.Name.Name == "store"
		}
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		return ok && pkg.Name == "store" && sel.Sel.Name == "Statement"
	}
	check := func(ft *ast.FuncType, body *ast.BlockStmt) {
		if body == nil {
			return
		}
		for _, field := range ft.Params.List {
			if !isStatement(field.Type) {
				continue
			}
			functions++
			at := fset.Position(ft.Pos())
			if len(field.Names) != 1 {
				out = append(out, fmt.Sprintf("%s: a statement that is not used", at))
				continue
			}
			name := field.Names[0].Name
			uses, inLoop := 0, false
			var stack []ast.Node
			ast.Inspect(body, func(n ast.Node) bool {
				if n == nil {
					stack = stack[:len(stack)-1]
					return true
				}
				stack = append(stack, n)
				id, ok := n.(*ast.Ident)
				if !ok || id.Name != name {
					return true
				}
				if len(stack) > 1 {
					if sel, ok := stack[len(stack)-2].(*ast.SelectorExpr); ok && sel.Sel == id {
						return true // a field or a method with the same name
					}
				}
				uses++
				for _, above := range stack {
					switch above.(type) {
					case *ast.ForStmt, *ast.RangeStmt, *ast.FuncLit:
						inLoop = true
					}
				}
				return true
			})
			if uses != 1 {
				out = append(out, fmt.Sprintf("%s: the statement %s is used %d times, want once", at, name, uses))
			}
			if inLoop {
				out = append(out, fmt.Sprintf("%s: the statement %s is used in a loop or an inner function", at, name))
			}
		}
	}
	var enclosing string
	for _, decl := range file.Decls {
		enclosing = ""
		if fn, ok := decl.(*ast.FuncDecl); ok {
			enclosing = fn.Name.Name
			check(fn.Type, fn.Body)
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.FuncLit:
				check(v.Type, v.Body)
			case *ast.CallExpr:
				sel, ok := v.Fun.(*ast.SelectorExpr)
				if !ok || !statementMethods[sel.Sel.Name] || len(v.Args) == 0 {
					return true
				}
				last := v.Args[len(v.Args)-1]
				if _, ok := last.(*ast.FuncLit); ok || statementMethods[enclosing] {
					return true
				}
				out = append(out, fmt.Sprintf("%s: %s takes a function that is not written in place", fset.Position(v.Pos()), sel.Sel.Name))
			}
			return true
		})
	}
	return out, functions
}

// TestStatementClosuresUseTheHandleOnce: the function given to a transaction of one statement, and every helper that
// takes a store.Statement, uses it once. The store refuses a second statement when it runs; this says it before.
func TestStatementClosuresUseTheHandleOnce(t *testing.T) {
	for name, c := range map[string]struct {
		src  string
		want int
	}{
		"once": {`package x
func f() { db.TenantStatement(ctx, id, func(ctx context.Context, q store.Statement) error { return queries.New(q).One(ctx) }) }`, 0},
		"twice": {`package x
func f() { db.TenantStatement(ctx, id, func(ctx context.Context, q store.Statement) error { n := queries.New(q); return n.One(q) }) }`, 1},
		"never": {`package x
func f() { db.UnscopedStatement(ctx, func(ctx context.Context, q store.Statement) error { return nil }) }`, 1},
		"in a loop": {`package x
func f() { db.UnscopedStatement(ctx, func(ctx context.Context, q store.Statement) error { for { queries.New(q) } }) }`, 1},
		"a helper": {`package x
func f(ctx context.Context, q store.Statement) { a(q); b(q) }`, 1},
		"a function made elsewhere": {`package x
func f() { db.PlatformStatement(ctx, fn) }`, 1},
	} {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "x.go", c.src, 0)
		if err != nil {
			t.Fatal(name, err)
		}
		if got, _ := statementMisuses(fset, f); len(got) != c.want {
			t.Errorf("%s: %d misuses, want %d: %v", name, len(got), c.want, got)
		}
	}

	fset := token.NewFileSet()
	functions := 0
	for _, file := range goFiles(t, "cmd", "internal") {
		if strings.HasSuffix(filepath.ToSlash(file), "internal/kernel/store/statement.go") {
			continue // the store itself
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		misuses, n := statementMisuses(fset, f)
		functions += n
		for _, m := range misuses {
			t.Error(m)
		}
	}
	if functions < 17 {
		t.Errorf("only %d functions take a statement: the test proves nothing", functions)
	}
}

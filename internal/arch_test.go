package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const modulePrefix = "privatechat/internal/"

// allowedInternalDeps encodes the strict unidirectional DAG inside internal/.
// Any new reverse/cyclic dependency or layer bypass fails `go test ./...`.
var allowedInternalDeps = map[string]map[string]bool{
	"auth":      {},
	"config":    {},
	"ratelimit": {},
	"hub":       {},
	"bot":       {},
	"store":     {},
	"rtc":       {"config": true},
	"modules":   {"config": true, "store": true},
	"api": {
		"auth":      true,
		"bot":       true,
		"config":    true,
		"hub":       true,
		"modules":   true,
		"ratelimit": true,
		"rtc":       true,
		"store":     true,
	},
}

func TestGoInternalLayerDAGAndNoDirectSQLInAPI(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(wd)
	if err != nil {
		t.Fatal(err)
	}

	fset := token.NewFileSet()
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		pkgName := ent.Name()
		allowed, known := allowedInternalDeps[pkgName]
		if !known {
			t.Errorf("unregistered internal package %q: add it to allowedInternalDeps DAG matrix in internal/arch_test.go", pkgName)
			continue
		}
		pkgDir := filepath.Join(wd, pkgName)
		files, err := os.ReadDir(pkgDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
				continue
			}
			full := filepath.Join(pkgDir, f.Name())
			parsed, err := parser.ParseFile(fset, full, nil, 0)
			if err != nil {
				t.Fatalf("parse %s failed: %v", full, err)
			}
			for _, imp := range parsed.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				if !strings.HasPrefix(p, modulePrefix) {
					continue
				}
				dep := strings.TrimPrefix(p, modulePrefix)
				if !allowed[dep] {
					t.Errorf("DAG violation: internal/%s (%s) must not import internal/%s", pkgName, f.Name(), dep)
				}
			}
			if pkgName == "api" {
				ast.Inspect(parsed, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "DB" {
						pos := fset.Position(call.Pos())
						t.Errorf("Layer violation: %s:%d calls .DB() directly from internal/api; move SQL into internal/store", f.Name(), pos.Line)
					}
					return true
				})
			}
		}
	}
}

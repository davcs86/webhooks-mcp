package wm

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// constants are the names constants.go declares.
func constants(t *testing.T) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "constants.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, decl := range f.Decls {
		if g, ok := decl.(*ast.GenDecl); ok && g.Tok == token.CONST {
			for _, spec := range g.Specs {
				for _, n := range spec.(*ast.ValueSpec).Names {
					names = append(names, n.Name)
				}
			}
		}
	}
	if len(names) == 0 {
		t.Fatal("constants.go declares no constant")
	}
	return names
}

// TestEveryConstantHasAConsumer: each constant is read as wm.<Name> by code under api/ (tests excluded), as
// tests/test_constants.py required of constants.py.
func TestEveryConstantHasAConsumer(t *testing.T) {
	used := map[string]bool{}
	err := filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == "wm" {
					used[sel.Sel.Name] = true
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range constants(t) {
		if !used[name] {
			t.Errorf("wm.%s has no consumer under api/", name)
		}
	}
}

// TestFindingsLogStatesTheConstantCount: docs/context-constitution-findings.md states the count it claims has a consumer.
func TestFindingsLogStatesTheConstantCount(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/context-constitution-findings.md")
	if err != nil {
		t.Fatal(err)
	}
	stated := regexp.MustCompile("All (\\d+) constants in `api/internal/wm/constants.go`").FindAllStringSubmatch(string(raw), -1)
	want := strconv.Itoa(len(constants(t)))
	if len(stated) != 1 || stated[0][1] != want {
		t.Fatalf("the findings log must say once: All %s constants in `api/internal/wm/constants.go` (found %v)", want, stated)
	}
}

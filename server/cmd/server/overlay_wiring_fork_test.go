package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The task overlay builder is h.ConnectedApps. A task's MCP overlay has to come
// from the gateway that holds the Composio keys (H17), so every production
// assignment to TaskService.Composio must hand over h.ConnectedApps, and there
// must be at least one. Test files are skipped: they set their own fake overlays.
func TestTaskOverlayBuilderIsTheGateway(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	assignments := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			for i, lhs := range as.Lhs {
				if !strings.HasSuffix(dottedName(lhs), ".TaskService.Composio") {
					continue
				}
				assignments++
				rhs := ""
				if i < len(as.Rhs) {
					rhs = dottedName(as.Rhs[i])
				}
				if rhs != "h.ConnectedApps" {
					t.Errorf("%s: %s is assigned %q; the task overlay builder must be h.ConnectedApps",
						fset.Position(as.Pos()), dottedName(lhs), rhs)
				}
			}
			return true
		})
	}
	if assignments == 0 {
		t.Fatal("no production assignment to TaskService.Composio; the overlay builder is not wired")
	}
}

// dottedName renders an identifier or selector chain such as h.TaskService.Composio.
// Any other expression renders as "".
func dottedName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		if base := dottedName(x.X); base != "" {
			return base + "." + x.Sel.Name
		}
	}
	return ""
}

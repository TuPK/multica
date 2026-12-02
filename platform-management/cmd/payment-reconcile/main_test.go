package main

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/statement"
)

func TestParseFlags(t *testing.T) {
	o, err := parseFlags([]string{"--statement", "a.csv", "--from", "2025-03-01", "--to", "2025-03-31"})
	if err != nil || o.currency != "vnd" || o.cols != statement.DefaultColumns || o.delimiter != ',' {
		t.Fatalf("%+v %v", o, err)
	}
	for _, args := range [][]string{
		{"--from", "2025-03-01", "--to", "2025-03-31"},
		{"--statement", "a", "--from", "2025-03-01"},
		{"--statement", "a", "--from", "03/01/2025", "--to", "2025-03-31"},
		{"--statement", "a", "--from", "2025-04-01", "--to", "2025-03-31"},
	} {
		if _, err := parseFlags(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestRunNeedsDatabaseURL(t *testing.T) {
	err := run(context.Background(), []string{"--statement", "x", "--from", "2025-03-01", "--to", "2025-03-02"},
		func(string) string { return "" }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("err = %v", err)
	}
}

func TestRenderHidesAccountNumber(t *testing.T) {
	// Fake data. The statement row carries a made-up account number.
	rep := statement.Match(
		[]statement.Txn{{Line: 2, Day: "2025-03-01", Amount: 1234500, Code: "MULABCDEFGH", Reference: statement.Mask("FT1234500067")}},
		nil, nil, "2025-03-01", "2025-03-01")
	var out bytes.Buffer
	render(&out, options{from: "2025-03-01", to: "2025-03-01", currency: "vnd"}, statement.Result{}, rep)
	s := out.String()
	if strings.Contains(s, "1234500067") || !strings.Contains(s, "1.234.500 VND") || !strings.Contains(s, "MULABCDEFGH") {
		t.Errorf("output:\n%s", s)
	}
}

// TestOnlyReads checks the source of this package: every SQL text is a SELECT
// and the only database calls are Query, Begin and Rollback style reads.
func TestOnlyReads(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	forbidden := map[string]bool{"Exec": true, "CopyFrom": true, "SendBatch": true, "Prepare": true, "Commit": true, "LargeObjects": true}
	sqlConsts := 0
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ValueSpec:
			for i, name := range n.Names {
				if !strings.HasPrefix(name.Name, "query") || i >= len(n.Values) {
					continue
				}
				lit, ok := n.Values[i].(*ast.BasicLit)
				if !ok {
					t.Errorf("%s is not a string literal", name.Name)
					continue
				}
				sql, _ := strconv.Unquote(lit.Value)
				if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sql)), "SELECT") {
					t.Errorf("%s is not a SELECT", name.Name)
				}
				sqlConsts++
			}
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && forbidden[sel.Sel.Name] {
				t.Errorf("call to %s at %s", sel.Sel.Name, fset.Position(n.Pos()))
			}
		}
		return true
	})
	if sqlConsts != 2 {
		t.Errorf("found %d query constants, want 2", sqlConsts)
	}
}

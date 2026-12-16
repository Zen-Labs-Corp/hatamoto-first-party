package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var (
	guardBannedWord = regexp.MustCompile(`(?i)\b(pg_advisory\w*|EXCLUDE|BEGIN|COMMIT|ROLLBACK)\b`)
	guardSetStart   = regexp.MustCompile(`(?i)^\s*SET\s`)
)

// TestSQLGuard checks every string constant named *SQL in the non-test files:
// no word the host refuses, no advisory lock, no EXCLUDE constraint, no
// transaction control, no second statement. It finds the constants itself, so
// a new one is covered without being listed.
func TestSQLGuard(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			vs, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range vs.Names {
				if !strings.HasSuffix(name.Name, "SQL") || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				sql, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				checked++
				assertGuardWords(t, sql)
				bare := sqlLiteral.ReplaceAllString(sqlLineComment.ReplaceAllString(sql, ""), "''")
				if m := guardBannedWord.FindString(bare); m != "" {
					t.Errorf("%s: %s holds %q", f, name.Name, m)
				}
				if guardSetStart.MatchString(bare) {
					t.Errorf("%s: %s starts with SET", f, name.Name)
				}
				if strings.Contains(strings.TrimRight(strings.TrimSpace(bare), ";"), ";") {
					t.Errorf("%s: %s holds more than one statement", f, name.Name)
				}
			}
			return true
		})
	}
	if checked == 0 {
		t.Error("no *SQL constant found")
	}
}

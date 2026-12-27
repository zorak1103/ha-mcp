package handlers

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// documentedSuitePattern matches the first cell of a Test Categories table row.
var documentedSuitePattern = regexp.MustCompile("(?m)^\\|\\s*`(Test\\w+)`\\s*\\|")

// integrationTestFuncs holds the test names declared in the integration package.
type integrationTestFuncs struct {
	functions map[string]bool // top-level Test functions
	suites    map[string]bool // the functions that call suite.Run
}

// parseIntegrationTestFuncs reads the integration package's test files. They carry the
// integration build tag, which go/parser does not evaluate.
func parseIntegrationTestFuncs(t *testing.T) integrationTestFuncs {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("integration", "*_test.go"))
	if err != nil {
		t.Fatalf("failed to list integration test files: %v", err)
	}

	found := integrationTestFuncs{
		functions: map[string]bool{},
		suites:    map[string]bool{},
	}
	for _, path := range paths {
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("failed to parse %s: %v", path, err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") {
				continue
			}
			found.functions[fn.Name.Name] = true
			if callsSuiteRun(fn) {
				found.suites[fn.Name.Name] = true
			}
		}
	}
	if len(found.suites) == 0 {
		t.Fatal("found no integration test suites")
	}
	return found
}

// callsSuiteRun reports whether fn contains a suite.Run call.
func callsSuiteRun(fn *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fn, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" {
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "suite" {
				found = true
			}
		}
		return !found
	})
	return found
}

// TestIntegrationDocs_SuiteNamesMatchCode compares the Test Categories tables with the test
// functions. go test -run with a name that does not exist runs nothing and still succeeds, so a
// wrong name in the document looks like a passing run.
func TestIntegrationDocs_SuiteNamesMatchCode(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "integration-tests.md"))
	if err != nil {
		t.Fatalf("failed to read integration-tests.md: %v", err)
	}
	declared := parseIntegrationTestFuncs(t)

	documented := map[string]bool{}
	for _, match := range documentedSuitePattern.FindAllStringSubmatch(string(doc), -1) {
		name := match[1]
		if !declared.functions[name] {
			t.Errorf("documented suite %s is not a test function", name)
		}
		if documented[name] {
			t.Errorf("suite %s is documented twice", name)
		}
		documented[name] = true
	}

	for name := range declared.suites {
		if !documented[name] {
			t.Errorf("suite %s is missing from docs/integration-tests.md", name)
		}
	}
}

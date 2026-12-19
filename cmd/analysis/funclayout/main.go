// Package main provides a go/analysis-based linter that checks function
// layout rules in Go source files:
//
//   - main() must be the first function in the file (when present).
//   - Exported package-level functions must be declared before unexported ones.
//   - init() must be the last function in the file (when present).
//
// Struct methods are not checked here — use funcorder for that.
// Test files (*_test.go) and generated files (a "Code generated ... DO NOT
// EDIT." comment) are excluded.
//
// Usage:
//
//	go vet -vettool=$(which funclayout) ./...
package main

import (
	"go/ast"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/singlechecker"
)

var Analyzer = &analysis.Analyzer{
	Name: "funclayout",
	Doc:  "checks function layout: main() first, exported before unexported, init() last",
	Run:  run,
}

func main() {
	singlechecker.Main(Analyzer)
}

func run(pass *analysis.Pass) (any, error) {
	for _, file := range pass.Files {
		filename := pass.Fset.File(file.Pos()).Name()
		if strings.HasSuffix(filename, "_test.go") || ast.IsGenerated(file) {
			continue
		}
		checkFile(pass, file)
	}
	return nil, nil
}

func checkFile(pass *analysis.Pass, file *ast.File) {
	var firstUnexported *ast.FuncDecl
	var lastInit *ast.FuncDecl
	var seenNonMain bool // true once we see any non-main function

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}

		// main() must be the very first function.
		if fn.Name.Name == "main" {
			if seenNonMain {
				pass.Reportf(
					fn.Pos(),
					"function \"main\" should be the first function in the file",
				)
			}
			continue
		}

		// init() must be the last function.
		if fn.Name.Name == "init" {
			lastInit = fn
			seenNonMain = true
			continue
		}

		seenNonMain = true

		// Any function after init() is a violation.
		if lastInit != nil {
			pass.Reportf(
				fn.Pos(),
				"function %q should be declared before init()",
				fn.Name.Name,
			)
		}

		if !fn.Name.IsExported() {
			if firstUnexported == nil {
				firstUnexported = fn
			}
			continue
		}

		if firstUnexported != nil {
			pass.Reportf(
				fn.Pos(),
				"exported function %q should be declared before unexported function %q",
				fn.Name.Name,
				firstUnexported.Name.Name,
			)
		}
	}
}

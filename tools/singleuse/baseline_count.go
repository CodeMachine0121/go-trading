package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
)

// baselineCount counts the exceptions that stand as baseline in the exceptions file at path. It reads the code rather
// than its lines, so an entry counts however it is laid out.
type baselineCount struct {
	path string
}

// Run writes the count and returns the exit code: 0, or 2 when the file could not be read.
func (c baselineCount) Run(stdout, stderr io.Writer) int {
	file, err := parser.ParseFile(token.NewFileSet(), c.path, nil, parser.SkipObjectResolution)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "singleuse: %v\n", err)
		return 2
	}
	count := 0
	ast.Inspect(file, func(node ast.Node) bool {
		// The declaration of the name is not an entry.
		if declaration, isDeclaration := node.(*ast.GenDecl); isDeclaration && declaration.Tok == token.CONST {
			return false
		}
		if name, isName := node.(*ast.Ident); isName && name.Name == "baseline" {
			count++
		}
		return true
	})
	_, _ = fmt.Fprintln(stdout, count)
	return 0
}

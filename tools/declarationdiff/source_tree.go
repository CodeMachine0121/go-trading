package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var moduleClause = regexp.MustCompile(`(?m)^module\s+(\S+)`)

// sourceTree is the Go code of one commit, by path.
type sourceTree struct {
	module  string
	sources map[string][]byte
}

// newSourceTree reads the commit from git, so neither the working tree nor a checkout is needed.
func newSourceTree(directory, commit string) (sourceTree, error) {
	command := exec.Command("git", "archive", "--format=tar", commit)
	command.Dir = directory
	var stderr bytes.Buffer
	command.Stderr = &stderr
	archive, err := command.Output()
	if err != nil {
		return sourceTree{}, fmt.Errorf("git archive: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	tree := sourceTree{sources: map[string][]byte{}}
	for reader := tar.NewReader(bytes.NewReader(archive)); ; {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return tree, nil
		}
		if err != nil {
			return sourceTree{}, fmt.Errorf("read git archive: %w", err)
		}
		isGo := strings.HasSuffix(header.Name, ".go") && !slices.Contains(strings.Split(header.Name, "/"), "testdata")
		if !isGo && header.Name != "go.mod" {
			continue
		}
		content, err := io.ReadAll(reader)
		if err != nil {
			return sourceTree{}, fmt.Errorf("read %s: %w", header.Name, err)
		}
		if isGo {
			tree.sources[header.Name] = content
		} else if clause := moduleClause.FindSubmatch(content); clause != nil {
			tree.module = string(clause[1])
		}
	}
}

// Declarations returns every top-level declaration by its kind and name. Generated files are left out: what they hold
// follows from the code they are generated from.
func (t sourceTree) Declarations(spelling spellingVo) (map[string][]declarationVo, error) {
	files := []sourceFile{}
	packageNames := map[string]string{}
	for filePath, source := range t.sources {
		positions := token.NewFileSet()
		syntax, err := parser.ParseFile(positions, filePath, source, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		if !strings.HasSuffix(filePath, "_test.go") {
			packageNames[path.Join(t.module, path.Dir(filePath))] = syntax.Name.Name
		}
		if !ast.IsGenerated(syntax) {
			files = append(files, sourceFile{path: filePath, source: source, syntax: syntax, positions: positions})
		}
	}
	slices.SortFunc(files, func(a, b sourceFile) int { return strings.Compare(a.path, b.path) })

	declared := map[string][]declarationVo{}
	for _, file := range files {
		// A package that is not in the tree is somebody else's, and its name in front of another stays.
		ownNames := map[string]bool{}
		for _, imported := range file.syntax.Imports {
			importPath, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file.path, err)
			}
			name, isOwn := packageNames[importPath]
			if isOwn && imported.Name != nil {
				name = imported.Name.Name
			}
			ownNames[name] = isOwn
		}
		for _, declaration := range file.Declarations(ownNames, spelling) {
			declared[declaration.name] = append(declared[declaration.name], declaration)
		}
	}
	return declared, nil
}

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// targetVo is a system the code is built for.
type targetVo struct {
	system       string
	architecture string
}

// List asks go which packages the patterns name and what those import, each after everything it imports itself.
func (t targetVo) List(root string, patterns []string) ([]listedPackageDto, error) {
	command := exec.Command("go", append([]string{"list", "-e", "-deps", "-json=Dir,ImportPath,GoFiles,ImportMap,DepOnly,Error", "--"}, patterns...)...)
	command.Dir = root
	command.Env = append(os.Environ(), "GOOS="+t.system, "GOARCH="+t.architecture, "CGO_ENABLED=0")
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, stderr.String())
	}
	packages := []listedPackageDto{}
	for decoder := json.NewDecoder(bytes.NewReader(output)); ; {
		var listed listedPackageDto
		err := decoder.Decode(&listed)
		if errors.Is(err, io.EOF) {
			return packages, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read go list: %w", err)
		}
		packages = append(packages, listed)
	}
}

// listedPackageDto is what `go list` says of a package.
type listedPackageDto struct {
	Dir        string
	ImportPath string
	GoFiles    []string
	ImportMap  map[string]string
	DepOnly    bool
	Error      *struct{ Err string }
}

// Parse reads the files of the package.
func (d listedPackageDto) Parse(positions *token.FileSet) ([]*ast.File, error) {
	files := make([]*ast.File, 0, len(d.GoFiles))
	for _, name := range d.GoFiles {
		file, err := parser.ParseFile(positions, filepath.Join(d.Dir, name), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, nil
}

// loadedPackageVo is a package of the module with its type information.
type loadedPackageVo struct {
	types     *types.Package
	info      *types.Info
	files     []*ast.File
	positions *token.FileSet
	// root is the folder the file names of findings are relative to.
	root string
}

// sourceLoader reads packages and all they import from source, without building anything.
type sourceLoader struct {
	root      string
	target    targetVo
	positions *token.FileSet
	imported  map[string]*types.Package
}

// newSourceLoader reads the module at root as it is built for the target.
func newSourceLoader(root string, target targetVo) *sourceLoader {
	return &sourceLoader{root: root, target: target, positions: token.NewFileSet(), imported: map[string]*types.Package{"unsafe": types.Unsafe}}
}

// Load returns the packages the patterns name. Of a package that is only imported the function bodies are skipped, and
// what is wrong with it is not this check's business.
func (l *sourceLoader) Load(patterns []string) ([]loadedPackageVo, error) {
	packages, err := l.target.List(l.root, patterns)
	if err != nil {
		return nil, err
	}
	loaded := []loadedPackageVo{}
	for _, listed := range packages {
		if listed.ImportPath == "unsafe" {
			continue
		}
		if listed.Error != nil && !listed.DepOnly {
			return nil, errors.New(listed.Error.Err)
		}
		files, err := listed.Parse(l.positions)
		if err != nil {
			return nil, err
		}
		info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
		config := types.Config{
			Importer: importsOfPackage{imported: l.imported, renamed: listed.ImportMap}, IgnoreFuncBodies: listed.DepOnly,
			Sizes: types.SizesFor("gc", l.target.architecture),
		}
		if listed.DepOnly {
			config.Error = func(error) {}
		}
		checked, err := config.Check(listed.ImportPath, l.positions, files, info)
		l.imported[listed.ImportPath] = checked
		if listed.DepOnly {
			continue
		}
		if err != nil {
			return nil, err
		}
		loaded = append(loaded, loadedPackageVo{types: checked, info: info, files: files, positions: l.positions, root: l.root})
	}
	if len(loaded) == 0 {
		return nil, fmt.Errorf("no package matches %v", patterns)
	}
	return loaded, nil
}

// importsOfPackage finds the packages one package imports (types.Importer).
type importsOfPackage struct {
	imported map[string]*types.Package
	// renamed holds the import paths that stand for another package, as those vendored by the standard library do.
	renamed map[string]string
}

// Import finds an imported package among those checked before.
func (i importsOfPackage) Import(path string) (*types.Package, error) {
	if actual, found := i.renamed[path]; found {
		path = actual
	}
	if imported, found := i.imported[path]; found {
		return imported, nil
	}
	return nil, fmt.Errorf("package %s is not loaded", path)
}

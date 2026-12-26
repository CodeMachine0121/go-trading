package main

import (
	"bytes"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	sourceRoot     = "../../internal"
	decimalLibrary = "github.com/shopspring/decimal"
)

var (
	submittedTypeName  = regexp.MustCompile(`(Request|AssistantArguments?)$`)
	textParameter      = regexp.MustCompile(`\bstring\b|\[\]byte\b`)
	limitedDecimalName = regexp.MustCompile(`^(Optional)?SubmittedDecimals?Vo$`)
)

// A plain decimal reads any number at all, so a new field that used one would quietly bring the problem back. Types are
// followed instead of source text, so a folder, an alias or a wrapper hides nothing.
func TestNoRequestOrAssistantArgumentReadsAnAmountAsAPlainDecimal(t *testing.T) {
	folders := foldersDeclaringSubmittedTypes(t)
	exports := exportDataOf(t, folders)

	submittedTypeCount := 0
	for _, folder := range folders {
		search := newPlainDecimalSearch(t, exports, sourceFilesIn(t, folder))
		submittedTypeCount += len(search.submittedTypes())
		assert.Empty(t, search.findings(), "read it as a submitteddecimal.SubmittedDecimalVo")
	}

	// Fewer means that the search lost sight of some, not that there is less to check.
	assert.GreaterOrEqual(t, submittedTypeCount, 84)
}

func TestThePlainDecimalSearchSeesThroughEveryDisguise(t *testing.T) {
	exports := exportDataOf(t, []string{"../../internal/utilities/submitteddecimal"})
	tests := []struct {
		name     string
		source   string
		expected []string
	}{
		{"nothing to find", "type OrderRequest struct { Name string `json:\"name\"` }", []string{}},
		{"a plain decimal", "type OrderRequest struct { Price decimal.Decimal `json:\"price\"` }", []string{"OrderRequest.Price"}},
		{"two of them", "type OrderRequest struct { Price decimal.Decimal `json:\"price\"`; Fee decimal.Decimal `json:\"fee\"` }",
			[]string{"OrderRequest.Price", "OrderRequest.Fee"}},
		{"one that may be null", "type OrderRequest struct { Price decimal.NullDecimal `json:\"price\"` }", []string{"OrderRequest.Price"}},
		{"in a list", "type OrderRequest struct { Prices []decimal.Decimal `json:\"prices\"` }", []string{"OrderRequest.Prices"}},
		{"in an array of pointers", "type OrderRequest struct { Prices [2]*decimal.Decimal `json:\"prices\"` }",
			[]string{"OrderRequest.Prices"}},
		{"in a map", "type OrderRequest struct { Prices map[string]decimal.Decimal `json:\"prices\"` }",
			[]string{"OrderRequest.Prices"}},
		{"an alias", "type amount = decimal.Decimal; type OrderRequest struct { Price amount `json:\"price\"` }",
			[]string{"OrderRequest.Price"}},
		{"a type of its own", "type amount decimal.Decimal; type OrderRequest struct { Price amount `json:\"price\"` }",
			[]string{"OrderRequest.Price"}},
		{"a named list", "type amounts []decimal.Decimal; type OrderRequest struct { Prices amounts `json:\"prices\"` }",
			[]string{"OrderRequest.Prices"}},
		{"a wrapper", "type amount struct { decimal.Decimal }; type OrderRequest struct { Price amount `json:\"price\"` }",
			[]string{"OrderRequest.Price.Decimal"}},
		{"in a generic type of a library",
			"type OrderRequest struct { Price atomic.Pointer[decimal.Decimal] `json:\"price\"` }", []string{"OrderRequest.Price"}},
		{"in a type that holds itself",
			"type leg struct { Next *leg; Price decimal.Decimal }; type OrderRequest struct { Leg leg `json:\"leg\"` }",
			[]string{"OrderRequest.Leg.Price"}},
		{"in an assistant argument", "type orderAssistantArgument struct { Price decimal.Decimal `json:\"price\"` }",
			[]string{"orderAssistantArgument.Price"}},
		{"read from text by hand",
			"type OrderRequest struct { Price string `json:\"price\"` }; func (r OrderRequest) Read() { _, _ = decimal.NewFromString(r.Price) }",
			[]string{"NewFromString"}},
		{"read from bytes by hand",
			"type OrderRequest struct { Price []byte `json:\"price\"` }; func (r OrderRequest) Read() { _ = new(decimal.Decimal).UnmarshalJSON(r.Price) }",
			[]string{"UnmarshalJSON"}},
		{"a limited one", "type OrderRequest struct { Price submitteddecimal.SubmittedDecimalVo `json:\"price\"`; " +
			"Prices submitteddecimal.SubmittedDecimalsVo `json:\"prices\"`; Other submitteddecimal.OptionalSubmittedDecimalVo `json:\"other\"` }", []string{}},
		{"never read from outside", "type OrderRequest struct { Name string `json:\"name\"`; Price decimal.Decimal `json:\"-\"` }",
			[]string{}},
		{"no body at all", "type OrderRequest struct { Price decimal.Decimal `gorm:\"column:price\"` }", []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := "package example\n\nimport (\n\t\"sync/atomic\"\n\n\t\"github.com/shopspring/decimal\"\n\n" +
				"\t\"github.com/CodeMachine0121/go-trading/internal/utilities/submitteddecimal\"\n)\n\n" +
				"var _, _, _ = atomic.Int32{}, decimal.Zero, submitteddecimal.SubmittedDecimalVo{}\n\n" + tt.source + "\n"

			search := newPlainDecimalSearch(t, exports, map[string]string{"example.go": source})

			assert.Equal(t, tt.expected, search.findings())
		})
	}
}

// plainDecimalSearch looks through the types of one package.
type plainDecimalSearch struct {
	files []*ast.File
	info  *types.Info
	scope *types.Scope
}

func newPlainDecimalSearch(t *testing.T, exports map[string]string, sources map[string]string) plainDecimalSearch {
	t.Helper()
	positions := token.NewFileSet()
	files := make([]*ast.File, 0, len(sources))
	for path, source := range sources {
		file, parseError := parser.ParseFile(positions, path, source, parser.SkipObjectResolution)
		require.NoError(t, parseError)
		files = append(files, file)
	}

	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	config := types.Config{Importer: importer.ForCompiler(positions, "gc", func(path string) (io.ReadCloser, error) {
		return os.Open(exports[path])
	})}
	checked, checkError := config.Check("example", positions, files, info)
	require.NoError(t, checkError)

	return plainDecimalSearch{files: files, info: info, scope: checked.Scope()}
}

// submittedTypes are the structs filled from what somebody outside wrote. One without a json or form tag is not: an
// entity can be named after a request as well.
func (search plainDecimalSearch) submittedTypes() []*types.TypeName {
	submitted := make([]*types.TypeName, 0)
	for _, name := range search.scope.Names() {
		typeName, isType := search.scope.Lookup(name).(*types.TypeName)
		if !isType || !submittedTypeName.MatchString(name) {
			continue
		}
		structure, isStruct := typeName.Type().Underlying().(*types.Struct)
		if !isStruct {
			continue
		}
		for index := range structure.NumFields() {
			if tag := structure.Tag(index); strings.Contains(tag, `json:"`) || strings.Contains(tag, `form:"`) {
				submitted = append(submitted, typeName)
				break
			}
		}
	}

	return submitted
}

// findings names each field that ends in a plain decimal, and each function that reads one from text in a file that
// declares a submitted type.
func (search plainDecimalSearch) findings() []string {
	found := make([]string, 0)
	submitted := search.submittedTypes()
	for _, typeName := range submitted {
		found = append(found, search.plainDecimalsIn(typeName.Type(), typeName.Name(), map[types.Type]bool{})...)
	}

	for _, file := range search.files {
		if !slices.ContainsFunc(submitted, func(typeName *types.TypeName) bool {
			return file.FileStart <= typeName.Pos() && typeName.Pos() < file.FileEnd
		}) {
			continue
		}
		ast.Inspect(file, func(node ast.Node) bool {
			identifier, isIdentifier := node.(*ast.Ident)
			if !isIdentifier {
				return true
			}
			function, isFunction := search.info.Uses[identifier].(*types.Func)
			if isFunction && function.Pkg() != nil && function.Pkg().Path() == decimalLibrary &&
				textParameter.MatchString(function.Signature().Params().String()) {
				found = append(found, function.Name())
			}
			return true
		})
	}

	return found
}

// plainDecimalsIn follows a type through everything that can hold another, and names the fields on the way.
func (search plainDecimalSearch) plainDecimalsIn(holder types.Type, path string, visited map[types.Type]bool) []string {
	holder = types.Unalias(holder)
	if named, isNamed := holder.(*types.Named); isNamed && named.Obj().Pkg() != nil {
		packagePath := named.Obj().Pkg().Path()
		switch {
		case packagePath == decimalLibrary:
			return []string{path}
		case limitedDecimalName.MatchString(named.Obj().Name()):
			return nil
		case packagePath != "example" && !strings.HasPrefix(packagePath, "github.com/CodeMachine0121/go-trading/"):
			// How a library fills its own fields is not for us to say, but what it is asked to hold is.
			found := []string{}
			for argument := range named.TypeArgs().Types() {
				found = append(found, search.plainDecimalsIn(argument, path, visited)...)
			}
			return found
		}
	}

	if visited[holder] {
		return nil
	}
	visited[holder] = true

	switch held := holder.Underlying().(type) {
	case *types.Pointer:
		return search.plainDecimalsIn(held.Elem(), path, visited)
	case *types.Slice:
		return search.plainDecimalsIn(held.Elem(), path, visited)
	case *types.Array:
		return search.plainDecimalsIn(held.Elem(), path, visited)
	case *types.Map:
		return append(search.plainDecimalsIn(held.Key(), path, visited), search.plainDecimalsIn(held.Elem(), path, visited)...)
	case *types.Struct:
		found := []string{}
		for index := range held.NumFields() {
			field := held.Field(index)
			switch {
			case strings.Contains(held.Tag(index), `json:"-"`):
			case field.Pkg() != nil && field.Pkg().Path() == decimalLibrary:
				// A type of our own made from the decimal has the decimal's own fields.
				return []string{path}
			default:
				found = append(found, search.plainDecimalsIn(field.Type(), path+"."+field.Name(), visited)...)
			}
		}
		return found
	}

	return nil
}

func foldersDeclaringSubmittedTypes(t *testing.T) []string {
	t.Helper()
	folders := []string{}
	require.NoError(t, filepath.WalkDir(sourceRoot, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}
		// Out there a Request is what we send, not what somebody sends us.
		if entry.IsDir() && entry.Name() == "infrastructure" {
			return filepath.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, parseError := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if parseError != nil {
			return parseError
		}
		ast.Inspect(file, func(node ast.Node) bool {
			declared, isType := node.(*ast.TypeSpec)
			if isType && submittedTypeName.MatchString(declared.Name.Name) && !slices.Contains(folders, filepath.Dir(path)) {
				folders = append(folders, filepath.Dir(path))
			}
			return true
		})
		return nil
	}))
	require.NotEmpty(t, folders)

	return folders
}

func sourceFilesIn(t *testing.T, folder string) map[string]string {
	t.Helper()
	paths, globError := filepath.Glob(filepath.Join(folder, "*.go"))
	require.NoError(t, globError)
	sources := map[string]string{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		source, readError := os.ReadFile(path)
		require.NoError(t, readError)
		sources[path] = string(source)
	}

	return sources
}

// exportDataOf asks go for the compiled types of everything the folders import.
func exportDataOf(t *testing.T, folders []string) map[string]string {
	t.Helper()
	arguments := []string{"list", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}", "sync/atomic"}
	for _, folder := range folders {
		arguments = append(arguments, "./"+filepath.ToSlash(folder))
	}
	command := exec.CommandContext(t.Context(), "go", arguments...)
	var complaint bytes.Buffer
	command.Stderr = &complaint
	listed, listError := command.Output()
	require.NoError(t, listError, complaint.String())

	exports := map[string]string{}
	for line := range strings.Lines(string(listed)) {
		importPath, exportPath, _ := strings.Cut(strings.TrimSpace(line), "\t")
		exports[importPath] = exportPath
	}

	return exports
}

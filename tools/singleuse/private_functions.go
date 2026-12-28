package main

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// constructorName is the name of a constructor of an unexported type.
var constructorName = regexp.MustCompile(`^new\p{Lu}`)

// functionNameVo names a function or method of the module: "internal/shell.heldShells.drop".
type functionNameVo struct {
	folder   string
	receiver string
	name     string
}

// String is the name as the list of exceptions writes it.
func (f functionNameVo) String() string {
	if f.receiver == "" {
		return f.folder + "." + f.name
	}
	return f.folder + "." + f.receiver + "." + f.name
}

// privateFunctionDomain is an unexported function or method and the places that use it.
type privateFunctionDomain struct {
	name     functionNameVo
	position string
	// callers holds, by the position of each use, what uses the function there.
	callers map[string]functionNameVo
	// isNeededByInterface is set for a method without which its type, or one that embeds it, would not have an
	// interface.
	isNeededByInterface bool
}

// BreaksRule says whether the function should not stand by itself: it has fewer than two uses, and is neither a
// constructor, nor a method an interface needs, nor a method that something else than its own type calls.
func (p privateFunctionDomain) BreaksRule() bool {
	isConstructor := p.name.receiver == "" && constructorName.MatchString(p.name.name)
	if len(p.callers) > 1 || isConstructor || p.isNeededByInterface {
		return false
	}
	for _, caller := range p.callers {
		if p.name.receiver != "" && caller.receiver != p.name.receiver {
			return false
		}
	}
	return true
}

// Problem says what is wrong with a function that breaks the rule.
func (p privateFunctionDomain) Problem() string {
	for position, caller := range p.callers {
		return fmt.Sprintf("%s: %s is used in one place only: %s (%s)", p.position, p.name, caller, position)
	}
	return fmt.Sprintf("%s: %s is not used", p.position, p.name)
}

// privateFunctions are the unexported functions and methods of the module, by their names.
type privateFunctions map[string]*privateFunctionDomain

// Add takes in the functions a package declares and their uses. Generated code and mocks neither declare nor use.
func (p privateFunctions) Add(loaded loadedPackageVo) {
	handwritten := slices.DeleteFunc(slices.Clone(loaded.files), func(file *ast.File) bool {
		return ast.IsGenerated(file) || strings.HasSuffix(loaded.positions.Position(file.Package).Filename, "_mock.go")
	})
	declared := map[types.Object]*privateFunctionDomain{}
	for _, file := range handwritten {
		for _, declaration := range file.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Name.IsExported() || slices.Contains([]string{"main", "init", "_"}, function.Name.Name) {
				continue
			}
			name := loaded.NameOf(function)
			if p[name.String()] == nil {
				p[name.String()] = &privateFunctionDomain{name: name, position: loaded.PositionOf(function.Name), callers: map[string]functionNameVo{}}
			}
			declared[loaded.info.Defs[function.Name]] = p[name.String()]
		}
	}
	for _, method := range loaded.MethodsInterfacesNeed() {
		if function, found := declared[method]; found {
			function.isNeededByInterface = true
		}
	}
	for _, file := range handwritten {
		for _, declaration := range file.Decls {
			caller := loaded.NameOf(declaration)
			ast.Inspect(declaration, func(node ast.Node) bool {
				identifier, isIdentifier := node.(*ast.Ident)
				if !isIdentifier {
					return true
				}
				if used, isFunction := loaded.info.Uses[identifier].(*types.Func); isFunction && declared[used.Origin()] != nil {
					declared[used.Origin()].callers[loaded.PositionOf(identifier)] = caller
				}
				return true
			})
		}
	}
}

// Problems says, in a fixed order, which functions break the rule without an exception, and which exceptions are no
// longer needed.
func (p privateFunctions) Problems(exceptions []exceptionVo) []string {
	excepted := map[string]bool{}
	problems := []string{}
	for _, exception := range exceptions {
		excepted[exception.function] = true
		if function, found := p[exception.function]; !found || !function.BreaksRule() {
			problems = append(problems, fmt.Sprintf("tools/singleuse/exceptions.go: %s needs no exception any more: remove it", exception.function))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(p)) {
		if p[name].BreaksRule() && !excepted[name] {
			problems = append(problems, p[name].Problem())
		}
	}
	return problems
}

// NameOf names a declaration: a function or method, or the first name of a declaration of variables.
func (l loadedPackageVo) NameOf(declaration ast.Decl) functionNameVo {
	folder := filepath.ToSlash(filepath.Dir(l.PositionOf(declaration)))
	switch declared := declaration.(type) {
	case *ast.FuncDecl:
		name := functionNameVo{folder: folder, name: declared.Name.Name}
		if receiver := l.info.Defs[declared.Name].(*types.Func).Signature().Recv(); receiver != nil {
			receiverType := types.Unalias(receiver.Type())
			if pointer, isPointer := receiverType.(*types.Pointer); isPointer {
				receiverType = types.Unalias(pointer.Elem())
			}
			name.receiver = receiverType.(*types.Named).Obj().Name()
		}
		return name
	case *ast.GenDecl:
		for _, specification := range declared.Specs {
			if values, isValues := specification.(*ast.ValueSpec); isValues {
				return functionNameVo{folder: folder, name: values.Names[0].Name}
			}
		}
	}
	return functionNameVo{folder: folder}
}

// PositionOf is the place of a node, its file relative to the root of the module.
func (l loadedPackageVo) PositionOf(node ast.Node) string {
	position := l.positions.Position(node.Pos())
	relative, err := filepath.Rel(l.root, position.Filename)
	if err != nil {
		relative = position.Filename
	}
	return token.Position{Filename: relative, Line: position.Line, Column: position.Column}.String()
}

// MethodsInterfacesNeed are the unexported methods through which a type of the package has an interface of the package.
// An interface of another package cannot need them.
func (l loadedPackageVo) MethodsInterfacesNeed() []types.Object {
	interfaces := []*types.Interface{}
	for _, value := range l.info.Types {
		if described, isInterface := value.Type.Underlying().(*types.Interface); value.IsType() && isInterface {
			interfaces = append(interfaces, described)
		}
	}
	needed := []types.Object{}
	for _, object := range l.info.Defs {
		name, isType := object.(*types.TypeName)
		if !isType || types.IsInterface(name.Type()) {
			continue
		}
		pointer := types.NewPointer(name.Type())
		for _, described := range interfaces {
			if !types.Implements(pointer, described) {
				continue
			}
			for method := range described.Methods() {
				implementation, _, _ := types.LookupFieldOrMethod(pointer, false, l.types, method.Name())
				needed = append(needed, implementation)
			}
		}
	}
	return needed
}

package main

import (
	"fmt"
	"go/ast"
	"go/scanner"
	"go/token"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// spellingVo is how the text of a declaration is written down for comparing.
type spellingVo struct {
	renames        map[string]string
	renamedNames   *regexp.Regexp
	ignoreComments bool
}

// newSpellingVo reads renames as the new name by the old one.
func newSpellingVo(renames map[string]string, ignoreComments bool) spellingVo {
	spelling := spellingVo{renames: renames, ignoreComments: ignoreComments}
	if len(renames) == 0 {
		return spelling
	}
	oldNames := []string{}
	for _, oldName := range slices.Sorted(maps.Keys(renames)) {
		oldNames = append(oldNames, regexp.QuoteMeta(oldName))
	}
	spelling.renamedNames = regexp.MustCompile(`\b(?:` + strings.Join(oldNames, "|") + `)\b`)
	return spelling
}

// Renamed is the text with every renamed name in it replaced once, so that A=B and B=C do not turn an A into a C.
func (s spellingVo) Renamed(text string) string {
	if s.renamedNames == nil {
		return text
	}
	return s.renamedNames.ReplaceAllStringFunc(text, func(oldName string) string { return s.renames[oldName] })
}

// declarationVo is one top-level declaration: its kind and name, the file it is in, and its text.
type declarationVo struct {
	name string
	path string
	text string
}

// sourceFile is one parsed file.
type sourceFile struct {
	path      string
	source    []byte
	syntax    *ast.File
	positions *token.FileSet
}

// Declarations returns what the file declares, without the names of the own packages in front of other names.
func (s sourceFile) Declarations(ownNames map[string]bool, spelling spellingVo) []declarationVo {
	reader := tokenReader{file: s, spelling: spelling, qualifiers: map[int]bool{}}
	ast.Inspect(s.syntax, func(node ast.Node) bool {
		selector, isSelector := node.(*ast.SelectorExpr)
		if !isSelector {
			return true
		}
		// A name the parser found declared in this file is a variable that hides the package.
		if qualifier, isName := selector.X.(*ast.Ident); isName && qualifier.Obj == nil && ownNames[qualifier.Name] {
			reader.qualifiers[s.positions.Position(qualifier.Pos()).Offset] = true
		}
		return true
	})

	declarations := []declarationVo{}
	for _, declaration := range s.syntax.Decls {
		switch declared := declaration.(type) {
		case *ast.FuncDecl:
			name := "func " + declared.Name.Name
			if declared.Recv != nil {
				receiver := strings.TrimLeft(reader.Text(declared.Recv.List[0].Type), "* ")
				receiver, _, _ = strings.Cut(receiver, " ")
				name = "method " + receiver + "." + declared.Name.Name
			}
			declarations = append(declarations, declarationVo{name: spelling.Renamed(name), path: s.path,
				text: reader.Comment(declared.Doc) + reader.Text(declared)})
		case *ast.GenDecl:
			declarations = append(declarations, reader.Specs(declared)...)
		}
	}
	return declarations
}

// tokenReader writes parts of a file down as tokens, so that white space does not count.
type tokenReader struct {
	file     sourceFile
	spelling spellingVo
	// qualifiers are the offsets of the own package names in front of another name.
	qualifiers map[int]bool
}

// Specs returns the types, constants or variables of a declaration one by one, so a group reads like single ones.
func (t tokenReader) Specs(group *ast.GenDecl) []declarationVo {
	declarations := []declarationVo{}
	repeated := ""
	for index, spec := range group.Specs {
		name, text := "", ""
		switch declared := spec.(type) {
		case *ast.TypeSpec:
			name = declared.Name.Name
			text = t.Comment(declared.Doc) + t.Text(declared) + t.Comment(declared.Comment)
		case *ast.ValueSpec:
			names := make([]string, 0, len(declared.Names))
			for _, declaredName := range declared.Names {
				names = append(names, declaredName.Name)
			}
			name = strings.Join(names, ", ")
			text = t.Comment(declared.Doc) + t.Text(declared) + t.Comment(declared.Comment)
			if group.Tok != token.CONST {
				break
			}
			// A constant without a value repeats the one above it, and iota counts the lines: both come from the group.
			if len(declared.Values) > 0 {
				repeated = ""
				if declared.Type != nil {
					repeated = t.Text(declared.Type) + " "
				}
				for _, value := range declared.Values {
					repeated += t.Text(value) + " "
				}
			} else {
				text += " = " + repeated
			}
			if regexp.MustCompile(`\biota\b`).MatchString(repeated) {
				text += fmt.Sprintf(" iota %d", index)
			}
		default:
			continue
		}
		if index == 0 {
			text = t.Comment(group.Doc) + text
		}
		declarations = append(declarations, declarationVo{
			name: t.spelling.Renamed(group.Tok.String() + " " + name), path: t.file.path, text: text,
		})
	}
	return declarations
}

// Comment is the text of a comment, or nothing when there is none or comments do not count.
func (t tokenReader) Comment(comment *ast.CommentGroup) string {
	if comment == nil || t.spelling.ignoreComments {
		return ""
	}
	return t.Text(comment) + " "
}

// Text is the source of the node as tokens with one space between them.
func (t tokenReader) Text(node ast.Node) string {
	start := t.file.positions.Position(node.Pos()).Offset
	source := t.file.source[start:t.file.positions.Position(node.End()).Offset]
	positions := token.NewFileSet()
	scanned := positions.AddFile("", -1, len(source))
	words := scanner.Scanner{}
	words.Init(scanned, source, nil, scanner.ScanComments)

	texts := []string{}
	for {
		position, kind, literal := words.Scan()
		text := literal
		switch {
		case kind == token.COMMENT && t.spelling.ignoreComments:
			continue
		case kind == token.COMMENT || kind == token.IDENT:
			text = t.spelling.Renamed(literal)
		case kind == token.SEMICOLON || kind.IsOperator():
			text = kind.String()
		}
		// The end of a line needs no separator before a closing bracket, nor at the end.
		if last := len(texts) - 1; last >= 0 && (texts[last] == "," || texts[last] == ";") &&
			(kind == token.RPAREN || kind == token.RBRACK || kind == token.RBRACE || kind == token.EOF) {
			texts = texts[:last]
		}
		if kind == token.EOF {
			return strings.Join(texts, " ")
		}
		if kind == token.IDENT && t.qualifiers[start+scanned.Offset(position)] {
			words.Scan()
			continue
		}
		texts = append(texts, text)
	}
}

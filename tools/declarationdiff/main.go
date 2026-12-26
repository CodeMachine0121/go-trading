// Command declarationdiff tells what a commit that moves code changed besides the place of the code. It compares every
// top-level declaration of two commits, with its comments and tags, by name and text, and prints what is added, gone or
// changed. The file a declaration is in, white space and the names of our own packages in front of a name do not count.
//
// Run it inside the repository:
//
//	go run ./tools/declarationdiff [-rename Old=New]... [-ignore-comments] <base> <head>
//
// It does not see a qualifier exchanged for another package of ours with a type of the same name; the compiler and the
// tests do. Package clauses, imports and comments outside declarations are for the reader.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	diff := declarationDiff{directory: ".", renames: map[string]string{}}
	flag.Func("rename", "`Old=New`: a name the commit changed on purpose; may be repeated", func(value string) error {
		oldName, newName, found := strings.Cut(value, "=")
		if !found || oldName == "" || newName == "" {
			return fmt.Errorf("want Old=New")
		}
		diff.renames[oldName] = newName
		return nil
	})
	flag.BoolVar(&diff.ignoreComments, "ignore-comments", false, "compare the code only")
	flag.Parse()
	if flag.NArg() != 2 {
		_, _ = fmt.Fprintln(os.Stderr, "declarationdiff: want two commits: <base> <head>")
		os.Exit(2)
	}
	diff.base, diff.head = flag.Arg(0), flag.Arg(1)
	os.Exit(diff.Run(os.Stdout, os.Stderr))
}

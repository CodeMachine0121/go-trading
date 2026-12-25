package main

import (
	"fmt"
	"io"
	"path/filepath"
)

// singleUseCheck checks the packages the patterns name in the module at directory.
type singleUseCheck struct {
	directory  string
	patterns   []string
	exceptions []exceptionVo
}

// Run writes what breaks the rule and returns the exit code: 0 when the rule is kept, 1 when it is broken, 2 when the
// code could not be read.
func (c singleUseCheck) Run(stdout, stderr io.Writer) int {
	refuse := func(err error) int {
		_, _ = fmt.Fprintf(stderr, "singleuse: %v\n", err)
		return 2
	}
	root, err := filepath.Abs(c.directory)
	if err != nil {
		return refuse(err)
	}
	// go list names folders with their links resolved.
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return refuse(err)
	}
	functions := privateFunctions{}
	// Some files are built for one system only, so the uses on every system the service is built for are put together. That also
	// gives the same answer wherever the check runs.
	for _, target := range []targetVo{{system: "darwin", architecture: "arm64"}, {system: "linux", architecture: "amd64"}} {
		packages, err := newSourceLoader(root, target).Load(c.patterns)
		if err != nil {
			return refuse(fmt.Errorf("%s: %w", target.system, err))
		}
		for _, loaded := range packages {
			functions.Add(loaded)
		}
	}
	problems := functions.Problems(c.exceptions)
	for _, problem := range problems {
		_, _ = fmt.Fprintln(stdout, problem)
	}
	if len(problems) > 0 {
		_, _ = fmt.Fprintf(stdout, "%d problem(s); the rule is in .claude/rules/architecture.md\n", len(problems))
		return 1
	}
	return 0
}

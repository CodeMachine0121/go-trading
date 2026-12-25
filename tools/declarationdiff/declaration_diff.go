package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
)

// declarationDiff compares the declarations of two commits of the repository at directory.
type declarationDiff struct {
	directory string
	base      string
	head      string
	// renames are the names the head changed on purpose, by the name they have in the base.
	renames        map[string]string
	ignoreComments bool
}

// Run writes what differs and returns the exit code: 0 when nothing does, 1 when something does, 2 when a commit could
// not be read.
func (d declarationDiff) Run(stdout, stderr io.Writer) int {
	declared := [2]map[string][]declarationVo{}
	for index, side := range []struct {
		commit   string
		spelling spellingVo
	}{
		{commit: d.base, spelling: spellingVo{renames: d.renames, ignoreComments: d.ignoreComments}},
		{commit: d.head, spelling: spellingVo{ignoreComments: d.ignoreComments}},
	} {
		tree, err := newSourceTree(d.directory, side.commit)
		if err == nil {
			declared[index], err = tree.Declarations(side.spelling)
		}
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "declarationdiff: %s: %v\n", side.commit, err)
			return 2
		}
	}

	differences := 0
	names := maps.Clone(declared[0])
	maps.Copy(names, declared[1])
	for _, name := range slices.Sorted(maps.Keys(names)) {
		// Several declarations can share a name: in two packages, or as var _ and func init.
		gone, added := declared[0][name], []declarationVo{}
		for _, declaration := range declared[1][name] {
			same := slices.IndexFunc(gone, func(other declarationVo) bool { return other.text == declaration.text })
			if same < 0 {
				added = append(added, declaration)
				continue
			}
			gone = slices.Delete(slices.Clone(gone), same, same+1)
		}
		for len(gone) > 0 && len(added) > 0 {
			place := gone[0].path
			if added[0].path != place {
				place += " -> " + added[0].path
			}
			_, _ = fmt.Fprintf(stdout, "changed %s (%s)\n", name, place)
			gone, added = gone[1:], added[1:]
			differences++
		}
		for _, declaration := range gone {
			_, _ = fmt.Fprintf(stdout, "gone    %s (%s)\n", name, declaration.path)
			differences++
		}
		for _, declaration := range added {
			_, _ = fmt.Fprintf(stdout, "added   %s (%s)\n", name, declaration.path)
			differences++
		}
	}
	_, _ = fmt.Fprintf(stdout, "%d differ, of %d names\n", differences, len(names))
	if differences > 0 {
		return 1
	}
	return 0
}

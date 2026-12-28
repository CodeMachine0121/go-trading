// Command singleuse fails when an unexported function or method is used in one place only. The rule it keeps is in
// .claude/rules/architecture.md: such a function belongs inside its only caller, or to the object whose data it works
// on.
//
// Run it from the root of the repository: go run ./tools/singleuse
//
// With -count-baseline and the path of an exceptions file it only prints how many baseline entries that file has, which
// CI compares with the base branch.
package main

import (
	"flag"
	"os"
)

func main() {
	exceptionsPath := flag.String("count-baseline", "", "only count the baseline entries of this exceptions file")
	flag.Parse()
	if *exceptionsPath != "" {
		os.Exit(baselineCount{path: *exceptionsPath}.Run(os.Stdout, os.Stderr))
	}

	check := singleUseCheck{
		directory: ".", patterns: []string{"./cmd/...", "./internal/...", "./tools/..."}, exceptions: agreedExceptions,
	}
	os.Exit(check.Run(os.Stdout, os.Stderr))
}

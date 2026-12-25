// Command singleuse fails when an unexported function or method is used in one place only. The rule it keeps is in
// .claude/rules/architecture.md: such a function belongs inside its only caller, or to the object whose data it works on.
//
// Run it from the root of the repository: go run ./tools/singleuse
package main

import "os"

func main() {
	check := singleUseCheck{
		directory: ".", patterns: []string{"./cmd/...", "./internal/...", "./tools/..."}, exceptions: agreedExceptions,
	}
	os.Exit(check.Run(os.Stdout, os.Stderr))
}

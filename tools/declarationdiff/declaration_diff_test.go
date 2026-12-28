package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	marketBefore = `package domains

import "example.com/shop/vo"

// MarketDomain knows when a market is open.
type MarketDomain struct {
	Hours vo.HoursVo ` + "`json:\"hours\"`" + `
}

// IsOpen answers for one hour.
func (m MarketDomain) IsOpen(hour vo.HourVo) bool {
	if hour == vo.Noon {
		return true // always
	}
	return m.Hours.Has(hour,
		vo.Strict,
	)
}
`
	marketMoved = `package market

// MarketDomain knows when a market is open.
type MarketDomain struct {
	Hours HoursVo ` + "`json:\"hours\"`" + `
}

// IsOpen answers for one hour.
func (m MarketDomain) IsOpen(hour HourVo) bool {
	if hour == Noon {
		return true // always
	}
	return m.Hours.Has(hour, Strict)
}
`
	hours = `

type (
	HourVo  int
	HoursVo struct{ hours []HourVo }
)

func (h HoursVo) Has(hour HourVo, strict bool) bool { return strict }

const (
	Midnight HourVo = iota
	Noon
)

const Strict = true
`
)

func TestDeclarationDiff__Run(t *testing.T) {
	before := map[string]string{"domains/market_domain.go": marketBefore, "vo/hours_vo.go": "package vo" + hours}
	moved := func(edits ...string) map[string]string {
		market := marketMoved
		for index := 0; index < len(edits); index += 2 {
			require.Contains(t, market, edits[index])
			market = string(bytes.ReplaceAll([]byte(market), []byte(edits[index]), []byte(edits[index+1])))
		}
		return map[string]string{"market/domain.go": market, "market/vo.go": "package market" + hours}
	}
	tests := []struct {
		name           string
		before         map[string]string
		after          map[string]string
		renames        map[string]string
		ignoreComments bool
		wantCode       int
		wantOutput     string
	}{
		{name: "no change", before: before, after: before, wantOutput: "0 differ, of 8 names\n"},
		{name: "a file moved to another package, qualifiers dropped", before: before, after: moved(),
			wantOutput: "0 differ, of 8 names\n"},
		{name: "one line changed inside a moved function", before: before, after: moved("return true", "return false"), wantCode: 1,
			wantOutput: "changed method MarketDomain.IsOpen (domains/market_domain.go -> market/domain.go)\n1 differ, of 8 names\n"},
		{name: "a tag changed", before: before, after: moved(`json:"hours"`, `json:"Hours"`), wantCode: 1,
			wantOutput: "changed type MarketDomain (domains/market_domain.go -> market/domain.go)\n1 differ, of 8 names\n"},
		{name: "a comment changed", before: before, after: moved("answers for one", "tells for one"), wantCode: 1,
			wantOutput: "changed method MarketDomain.IsOpen (domains/market_domain.go -> market/domain.go)\n1 differ, of 8 names\n"},
		{name: "a comment changed and comments do not count", before: before, after: moved("answers for one", "tells for one", " // always", ""),
			ignoreComments: true, wantOutput: "0 differ, of 8 names\n"},
		{name: "a declaration that gains its first comment, and comments do not count",
			before:         map[string]string{"a.go": "package a\n\ntype A int\n\nfunc B() {}\n"},
			after:          map[string]string{"a.go": "package a\n\n// A counts.\ntype A int\n\n// B does nothing.\nfunc B() {}\n"},
			ignoreComments: true, wantOutput: "0 differ, of 2 names\n"},
		{name: "a line changed and comments do not count", before: before, after: moved("return true", "return false"),
			ignoreComments: true, wantCode: 1,
			wantOutput: "changed method MarketDomain.IsOpen (domains/market_domain.go -> market/domain.go)\n1 differ, of 8 names\n"},
		{name: "a rename that was announced", before: before, after: moved("MarketDomain", "VenueDomain"),
			renames: map[string]string{"MarketDomain": "VenueDomain"}, wantOutput: "0 differ, of 8 names\n"},
		{name: "a new name that is the old name of another rename",
			before:  map[string]string{"a.go": "package a\n\nvar A = 1\n\nvar B = 2\n"},
			after:   map[string]string{"a.go": "package a\n\nvar B = 1\n\nvar C = 2\n"},
			renames: map[string]string{"A": "B", "B": "C"}, wantOutput: "0 differ, of 2 names\n"},
		{name: "a rename that was not announced", before: before, after: moved("MarketDomain", "VenueDomain"), wantCode: 1,
			wantOutput: "gone    method MarketDomain.IsOpen (domains/market_domain.go)\nadded   method VenueDomain.IsOpen (market/domain.go)\n" +
				"gone    type MarketDomain (domains/market_domain.go)\nadded   type VenueDomain (market/domain.go)\n4 differ, of 10 names\n"},
		{name: "one of two functions with the same name changed",
			before:   map[string]string{"a/a.go": "package a\n\nfunc init() {}\n", "b/b.go": "package b\n\nfunc init() {}\n"},
			after:    map[string]string{"a/a.go": "package a\n\nfunc init() {}\n", "b/b.go": "package b\n\nfunc init() { panic(1) }\n"},
			wantCode: 1, wantOutput: "changed func init (b/b.go)\n1 differ, of 1 names\n"},
		{name: "a group taken apart",
			before:     map[string]string{"a.go": "package a\n\nvar (\n\t// A is first.\n\tA = 1\n\tB = 2 // second\n)\n"},
			after:      map[string]string{"a.go": "package a\n\n// A is first.\nvar A = 1\n\nvar B = 2 // second\n"},
			wantOutput: "0 differ, of 2 names\n"},
		{name: "a constant that counts moved within its group",
			before:   map[string]string{"a.go": "package a\n\nconst (\n\tA = iota\n\tB\n\tC\n)\n"},
			after:    map[string]string{"a.go": "package a\n\nconst (\n\tA = iota\n\tC\n\tB\n)\n"},
			wantCode: 1, wantOutput: "changed const B (a.go)\nchanged const C (a.go)\n2 differ, of 3 names\n"},
		{name: "a constant whose repeated value changed",
			before:   map[string]string{"a.go": "package a\n\nconst (\n\tA = 1\n\tB\n)\n"},
			after:    map[string]string{"a.go": "package a\n\nconst (\n\tA = 2\n\tB\n)\n"},
			wantCode: 1, wantOutput: "changed const A (a.go)\nchanged const B (a.go)\n2 differ, of 2 names\n"},
		{name: "a package of somebody else stays in front of a name",
			before:   map[string]string{"a.go": "package a\n\nimport \"strings\"\n\nvar A = strings.ToUpper\n"},
			after:    map[string]string{"a.go": "package a\n\nvar A = ToUpper\n"},
			wantCode: 1, wantOutput: "changed var A (a.go)\n1 differ, of 1 names\n"},
		{name: "a variable that hides a package is no package",
			before: map[string]string{"vo/a.go": "package vo\n", "a.go": "package a\n\nimport \"example.com/shop/vo\"\n\nvar _ vo.X\n\n" +
				"func A(vo struct{ B int }) int { return vo.B }\n"},
			after:    map[string]string{"vo/a.go": "package vo\n", "a.go": "package a\n\nvar _ X\n\nfunc A(vo struct{ B int }) int { return B }\n"},
			wantCode: 1, wantOutput: "changed func A (a.go)\n1 differ, of 2 names\n"},
		{name: "a package imported under another name",
			before:     map[string]string{"interface/a.go": "package _interface\n", "a.go": "package a\n\nimport own \"example.com/shop/interface\"\n\nvar A own.X\n"},
			after:      map[string]string{"interface/a.go": "package _interface\n", "a.go": "package a\n\nimport \"example.com/shop/interface\"\n\nvar A _interface.X\n"},
			wantOutput: "0 differ, of 1 names\n"},
		{name: "a method of a generic type",
			before:   map[string]string{"a.go": "package a\n\ntype Box[T any] struct{}\n\nfunc (b *Box[T]) Open() {}\n"},
			after:    map[string]string{"a.go": "package a\n\ntype Box[T any] struct{}\n\nfunc (b *Box[T]) Open() { panic(1) }\n"},
			wantCode: 1, wantOutput: "changed method Box.Open (a.go)\n1 differ, of 2 names\n"},
		{name: "generated code and test data do not count",
			before: map[string]string{"a.go": "package a\n"},
			after: map[string]string{"a.go": "package a\n", "a_mock.go": "// Code generated by MockGen. DO NOT EDIT.\n\npackage a\n\nvar A = 1\n",
				"testdata/a.go": "not Go"},
			wantOutput: "0 differ, of 0 names\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := t.TempDir()
			git := func(arguments ...string) {
				command := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com",
					"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, arguments...)...)
				command.Dir = repository
				output, err := command.CombinedOutput()
				require.NoError(t, err, string(output))
			}
			git("init", "-q")
			for _, commit := range []struct {
				name  string
				files map[string]string
			}{{"before", tt.before}, {"after", tt.after}} {
				git("rm", "-rqf", "--ignore-unmatch", ".")
				require.NoError(t, os.WriteFile(filepath.Join(repository, "go.mod"), []byte("module example.com/shop\n"), 0o600))
				for path, content := range commit.files {
					require.NoError(t, os.MkdirAll(filepath.Join(repository, filepath.Dir(path)), 0o700))
					require.NoError(t, os.WriteFile(filepath.Join(repository, path), []byte(content), 0o600))
				}
				git("add", "-A")
				git("commit", "-q", "--allow-empty", "-m", commit.name)
				git("tag", commit.name)
			}

			var stdout, stderr bytes.Buffer
			code := declarationDiff{directory: repository, base: "before", head: "after", renames: tt.renames,
				ignoreComments: tt.ignoreComments}.Run(&stdout, &stderr)

			assert.Empty(t, stderr.String())
			assert.Equal(t, tt.wantOutput, stdout.String())
			assert.Equal(t, tt.wantCode, code)
		})
	}
}

func TestDeclarationDiff__RunRefusesACommitItCannotRead(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := declarationDiff{directory: t.TempDir(), base: "before", head: "after"}.Run(&stdout, &stderr)

	assert.Equal(t, 2, code)
	assert.Empty(t, stdout.String())
	assert.Contains(t, stderr.String(), "declarationdiff: before: git archive: ")
}

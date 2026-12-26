package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const internalImportPrefix = "github.com/CodeMachine0121/go-trading/internal/"

// featureLevels are the levels of the architecture rules, 「誰可以 import 誰」. A feature imports lower levels only.
var featureLevels = map[string]int{
	"market": 0, "user": 0, "requestadmission": 0, "replica": 0,
	"connectorauthorization": 1, "telegramdelivery": 1, "tradingsymbol": 1,
	"binancetradingkey": 2, "kcandle": 2,
	"contractmarketdata": 3,
	"contractkcandle":    4,
	"chartdrawing":       5, "contractorderflow": 5, "kcandlesummary": 5, "livefollow": 5, "position": 5, "watchlist": 5,
	"pendingmessage": 6, "strategyscript": 6,
	"autoorder": 7, "indicator": 7, "tradingstrategy": 7,
	"backtest": 8, "strategybot": 8,
	"assistant": 9, "symbolscreening": 9, "tradejournal": 9,
}

var (
	// sharedFolders may be used by every feature and use only each other.
	sharedFolders = []string{"domainerror", "utilities"}
	// outerFolders use the features. No feature may use them, and what they use themselves is not checked here.
	outerFolders = []string{"application", "config", "controller", "domain", "infrastructure", "job", "testsupport"}
	// externalTestImports are the tests in a <feature>_test package that use a folder their feature may not, each with
	// exactly those folders. Such a test would close a circle inside its package. An entry nobody needs any more fails,
	// so the list ends empty.
	externalTestImports = map[string][]string{
		"autoorder/edges_usecase_test.go":       {"domain/models/vo"},
		"autoorder/limit_entry_usecase_test.go": {"domain/models/vo"},
		"autoorder/usecase_test.go": {
			"domain/interface/mocks", "domain/models/entities", "domain/models/vo", "domain/service",
		},
		"indicator/script_failure_delivery_test.go": {"infrastructure/script"},
		"pendingmessage/usecase_test.go": {
			"domain/interface/mocks", "domain/models/domains", "domain/models/entities", "domain/models/vo", "domain/service",
		},
		"strategyscript/authorship_domain_test.go": {"domain/models/domains", "indicator"},
		"strategyscript/usecase_test.go": {
			"domain/interface/mocks", "domain/models/entities", "domain/models/vo", "domain/service", "tradingstrategy",
		},
		"strategyscript/delivery_test.go": {
			"domain/interface/mocks", "domain/models/entities", "domain/models/vo", "domain/service", "tradingstrategy",
		},
		"tradingstrategy/usecase_test.go": {
			"domain/interface/mocks", "domain/models/entities", "domain/models/vo", "domain/service",
		},
		"tradingstrategy/delivery_test.go": {
			"domain/interface/mocks", "domain/models/entities", "domain/models/vo", "domain/service",
		},
	}
)

// The compiler refuses only a circle. An import that goes up is the first half of one, and the second half may be
// written much later.
func TestNoFeatureImportsAnOldLayerOrOneThatIsNotLower(t *testing.T) {
	check := importLevelCheck{internal: os.DirFS("../../internal"), externalTestImports: externalTestImports}

	findings, checkError := check.Findings()

	require.NoError(t, checkError)
	assert.Empty(t, findings)
	assert.NotEmpty(t, check.Features(), "no feature was found, so nothing was checked")
}

func TestTheImportLevelCheckFindsWhatMayNotBe(t *testing.T) {
	tests := []struct {
		name     string
		file     string
		source   string
		expected []string
	}{
		{"a lower feature", "kcandle/usecase.go", imports("kcandle", "market"), nil},
		{"shared folders", "market/domain.go", imports("market", "domainerror", "utilities/nullabledecimal"), nil},
		{"a library and the standard library", "market/domain.go",
			"package market\n\nimport (\n\t_ \"time\"\n\n\t_ \"github.com/shopspring/decimal\"\n)\n", nil},
		{"a higher feature", "market/domain.go", imports("market", "kcandle"),
			[]string{"market/domain.go imports kcandle, which is not on a lower level"}},
		{"a feature on the same level", "indicator/usecase.go", imports("indicator", "tradingstrategy"),
			[]string{"indicator/usecase.go imports tradingstrategy, which is not on a lower level"}},
		{"an old layer", "market/domain.go", imports("market", "domain/models/vo"),
			[]string{"market/domain.go imports domain/models/vo, which no feature may use"}},
		{"the infrastructure", "kcandle/usecase.go", imports("kcandle", "infrastructure/postgres"),
			[]string{"kcandle/usecase.go imports infrastructure/postgres, which no feature may use"}},
		{"a folder inside a feature", "market/rules/domain.go", imports("rules", "kcandle"),
			[]string{"market/rules/domain.go imports kcandle, which is not on a lower level"}},
		{"a test beside the code", "market/domain_test.go", imports("market", "kcandle"),
			[]string{"market/domain_test.go imports kcandle, which is not on a lower level"}},
		{"help for tests, in a test", "kcandle/usecase_test.go", imports("kcandle", "testsupport"), nil},
		{"help for tests, in the program", "kcandle/usecase.go", imports("kcandle", "testsupport"),
			[]string{"kcandle/usecase.go imports testsupport, which no feature may use"}},
		{"a shared folder that uses a feature", "utilities/clock/clock.go", imports("clock", "market"),
			[]string{"utilities/clock/clock.go imports market, which is not on a lower level"}},
		{"an old layer that uses a feature", "application/run.go", imports("application", "market"), nil},
		{"a folder nobody gave a level", "helpers/domain.go", imports("helpers"),
			[]string{"helpers has no level: add it to the architecture rules and to this test"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			check := importLevelCheck{internal: fstest.MapFS{tt.file: &fstest.MapFile{Data: []byte(tt.source)}}}

			findings, checkError := check.Findings()

			require.NoError(t, checkError)
			assert.Equal(t, tt.expected, findings)
		})
	}
}

func TestATestFromOutsideThePackageUsesOnlyWhatIsListedForIt(t *testing.T) {
	const file = "strategyscript/usecase_test.go"
	tests := []struct {
		name     string
		files    map[string]string
		listed   map[string][]string
		expected []string
	}{
		{"a higher feature that is listed", map[string]string{file: imports("strategyscript_test", "strategybot")},
			map[string][]string{file: {"strategybot"}}, nil},
		{"what every test may use", map[string]string{file: imports("strategyscript_test", "strategyscript", "market", "testsupport")},
			nil, nil},
		{"a higher feature that is not listed", map[string]string{file: imports("strategyscript_test", "strategybot")}, nil,
			[]string{"strategyscript/usecase_test.go imports strategybot, which is not on a lower level"}},
		{"an old layer that is not listed", map[string]string{file: imports("strategyscript_test", "strategybot", "domain/models/vo")},
			map[string][]string{file: {"strategybot"}},
			[]string{"strategyscript/usecase_test.go imports domain/models/vo, which no feature may use"}},
		{"listed, but inside the package", map[string]string{file: imports("strategyscript", "strategybot")},
			map[string][]string{file: {"strategybot"}},
			[]string{"strategyscript/usecase_test.go imports strategybot, which is not on a lower level",
				"strategyscript/usecase_test.go is listed with strategybot and does not need it"}},
		{"listed, but in a shared folder", map[string]string{"utilities/clock/clock_test.go": imports("clock_test", "market")},
			map[string][]string{"utilities/clock/clock_test.go": {"market"}},
			[]string{"utilities/clock/clock_test.go imports market, which is not on a lower level",
				"utilities/clock/clock_test.go is listed with market and does not need it"}},
		{"listed, but no longer used", map[string]string{file: imports("strategyscript_test", "market")},
			map[string][]string{file: {"market", "strategybot"}, "strategyscript/gone_test.go": {"strategybot"}},
			[]string{"strategyscript/gone_test.go is listed with strategybot and does not need it",
				"strategyscript/usecase_test.go is listed with market and does not need it",
				"strategyscript/usecase_test.go is listed with strategybot and does not need it"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			internal := fstest.MapFS{}
			for name, source := range tt.files {
				internal[name] = &fstest.MapFile{Data: []byte(source)}
			}

			findings, checkError := importLevelCheck{internal: internal, externalTestImports: tt.listed}.Findings()

			require.NoError(t, checkError)
			assert.Equal(t, tt.expected, findings)
		})
	}
}

// imports writes a file that imports folders of internal.
func imports(packageName string, folders ...string) string {
	source := "package " + packageName + "\n"
	for _, folder := range folders {
		source += "\nimport _ " + strconv.Quote(internalImportPrefix+folder) + "\n"
	}
	return source
}

// importLevelCheck reads the imports of every feature and shared folder below internal.
type importLevelCheck struct {
	internal            fs.FS
	externalTestImports map[string][]string
}

// forbiddenImport is an import a file may not have, unless the file is a test outside its package that is listed with it.
type forbiddenImport struct {
	file           string
	folder         string
	reason         string
	isExternalTest bool
}

// Features are the features that have a folder.
func (c importLevelCheck) Features() []string {
	features := []string{}
	for feature := range featureLevels {
		if folder, statError := fs.Stat(c.internal, feature); statError == nil && folder.IsDir() {
			features = append(features, feature)
		}
	}

	return features
}

func (c importLevelCheck) Findings() ([]string, error) {
	folders, readError := fs.ReadDir(c.internal, ".")
	if readError != nil {
		return nil, readError
	}

	var findings []string
	needed := map[string][]string{}
	for _, folder := range folders {
		level, isFeature := featureLevels[folder.Name()]
		switch {
		case isFeature:
		case slices.Contains(sharedFolders, folder.Name()):
			level = -1
		case slices.Contains(outerFolders, folder.Name()):
			continue
		default:
			findings = append(findings, folder.Name()+" has no level: add it to the architecture rules and to this test")
			continue
		}

		forbidden, folderError := c.forbiddenImportsIn(folder.Name(), level)
		if folderError != nil {
			return nil, folderError
		}
		for _, found := range forbidden {
			if isFeature && found.isExternalTest && slices.Contains(c.externalTestImports[found.file], found.folder) {
				needed[found.file] = append(needed[found.file], found.folder)
				continue
			}
			findings = append(findings, fmt.Sprintf("%s imports %s, which %s", found.file, found.folder, found.reason))
		}
	}
	for _, file := range slices.Sorted(maps.Keys(c.externalTestImports)) {
		for _, imported := range c.externalTestImports[file] {
			if !slices.Contains(needed[file], imported) {
				findings = append(findings, file+" is listed with "+imported+" and does not need it")
			}
		}
	}

	return findings, nil
}

func (c importLevelCheck) forbiddenImportsIn(folder string, level int) ([]forbiddenImport, error) {
	var forbidden []forbiddenImport
	walkError := fs.WalkDir(c.internal, folder, func(file string, entry fs.DirEntry, entryError error) error {
		if entryError != nil || entry.IsDir() || path.Ext(file) != ".go" {
			return entryError
		}
		source, readError := fs.ReadFile(c.internal, file)
		if readError != nil {
			return readError
		}
		parsed, parseError := parser.ParseFile(token.NewFileSet(), file, source, parser.ImportsOnly)
		if parseError != nil {
			return parseError
		}
		isTest := strings.HasSuffix(file, "_test.go")
		isExternalTest := isTest && strings.HasSuffix(parsed.Name.Name, "_test")

		for _, spec := range parsed.Imports {
			imported, unquoteError := strconv.Unquote(spec.Path.Value)
			if unquoteError != nil {
				return unquoteError
			}
			target, isOurs := strings.CutPrefix(imported, internalImportPrefix)
			owner, _, _ := strings.Cut(target, "/")
			targetLevel, isFeature := featureLevels[owner]
			switch {
			case !isOurs, owner == folder, slices.Contains(sharedFolders, owner), isTest && owner == "testsupport":
			case !isFeature:
				forbidden = append(forbidden, forbiddenImport{file, target, "no feature may use", isExternalTest})
			case targetLevel >= level:
				forbidden = append(forbidden, forbiddenImport{file, target, "is not on a lower level", isExternalTest})
			}
		}
		return nil
	})

	return forbidden, walkError
}

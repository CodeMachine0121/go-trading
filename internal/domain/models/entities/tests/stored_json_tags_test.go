package entities_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/connectorauthorization"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

const jsonSerializerSetting = "serializer:json"

// entitiesHoldingJson are the entities with a column written by the JSON serializer; the test fails when one is missing.
var entitiesHoldingJson = []any{
	backtest.BacktestRun{},
	backtest.BacktestRunResult{},
	chartdrawing.ChartDrawingBoard{},
	connectorauthorization.ConnectorClient{},
	symbolscreening.SymbolScreeningCandidate{},
	symbolscreening.SymbolScreeningProfile{},
	symbolscreening.SymbolScreeningRun{},
}

// Without a tag the Go field name is the stored key, so renaming a field would leave its old rows unread.
func TestEverythingStoredAsJsonNamesItsKeys(t *testing.T) {
	storedColumnCount := 0
	visited := map[reflect.Type]bool{}
	for _, entity := range entitiesHoldingJson {
		for field := range reflect.TypeOf(entity).Fields() {
			if strings.Contains(field.Tag.Get("gorm"), jsonSerializerSetting) {
				storedColumnCount++
				requireNamedKeys(t, field.Type, visited)
			}
		}
	}

	assert.Equal(t, 11, storedColumnCount)
	assert.Equal(t, declaredJsonColumnCount(t), storedColumnCount, "an entity with a JSON column is not checked")
	assert.NotEmpty(t, visited, "no stored type was recognised, so no key was checked")
}

// declaredJsonColumnCount reads the sources, because reflection cannot list the entities of a package. It reads all of
// internal, so an entity is counted in whichever folder it lives.
func declaredJsonColumnCount(t *testing.T) int {
	t.Helper()
	count := 0
	walkError := filepath.WalkDir(filepath.Join("..", "..", "..", ".."),
		func(path string, entry fs.DirEntry, entryError error) error {
			if entryError != nil {
				return entryError
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			source, readError := os.ReadFile(path)
			count += strings.Count(string(source), jsonSerializerSetting)

			return readError
		})
	require.NoError(t, walkError)

	return count
}

func requireNamedKeys(t *testing.T, storedType reflect.Type, visited map[reflect.Type]bool) {
	t.Helper()
	if storedType.Kind() == reflect.Pointer || storedType.Kind() == reflect.Slice || storedType.Kind() == reflect.Map {
		requireNamedKeys(t, storedType.Elem(), visited)

		return
	}
	// Library types such as decimals and times decide their own spelling.
	isOwnStruct := storedType.Kind() == reflect.Struct && strings.Contains(storedType.PkgPath(), "/internal/")
	if !isOwnStruct || visited[storedType] {
		return
	}
	visited[storedType] = true

	// A type with its own marshaler never writes its fields as keys, but what they hold is still stored.
	writesItsOwnKeys := reflect.PointerTo(storedType).Implements(reflect.TypeFor[json.Marshaler]())
	for field := range storedType.Fields() {
		key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		fieldName := storedType.Name() + "." + field.Name
		switch {
		case field.Anonymous:
			assert.Empty(t, key, "%s is embedded: a tag would nest its keys", fieldName)
		case !writesItsOwnKeys && field.IsExported():
			assert.NotEmpty(t, key, "%s is stored without a json tag", fieldName)
		}
		requireNamedKeys(t, field.Type, visited)
	}
}

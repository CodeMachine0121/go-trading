package dto_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// storedSample is one value as a database column holds it, beside the recorded file it was written to.
type storedSample struct {
	fileName string
	value    any
}

// storedSamples are made up; no row of a real user may enter the repository.
func storedSamples() []storedSample {
	return slices.Concat(storedRunRequestSamples(), storedRunResultSamples(), storedScreeningAndDrawingSamples())
}

func sampleTime(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 8, 30, 0, 0, time.UTC)
}

func sampleAmount(amount string) decimal.Decimal {
	return decimal.RequireFromString(amount)
}

func pointerTo[T any](value T) *T {
	return &value
}

// storedSampleBytes reads the recorded file; UPDATE_GOLDEN rewrites it, except in CI, which must not approve its own change.
func storedSampleBytes(t *testing.T, sample storedSample) []byte {
	t.Helper()
	samplePath := filepath.Join("testdata", "stored", sample.fileName)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.Empty(t, os.Getenv("CI"), "UPDATE_GOLDEN must not be set in CI")
		encoded, encodeError := json.MarshalIndent(sample.value, "", "  ")
		require.NoError(t, encodeError)
		require.NoError(t, os.MkdirAll(filepath.Dir(samplePath), 0o755))
		require.NoError(t, os.WriteFile(samplePath, append(encoded, '\n'), 0o600))
	}

	recorded, readError := os.ReadFile(samplePath)
	require.NoError(t, readError)

	return recorded
}

// Reading alone would let Symbol become symbol, because decoding ignores the case of a key; writing the value again and
// comparing it with the record does not.
func TestStoredJsonIsReadAndWrittenAsRecorded(t *testing.T) {
	for _, sample := range storedSamples() {
		t.Run(sample.fileName, func(t *testing.T) {
			recorded := storedSampleBytes(t, sample)

			decoded := reflect.New(reflect.TypeOf(sample.value))
			require.NoError(t, json.Unmarshal(recorded, decoded.Interface()))
			assert.Equal(t, sample.value, decoded.Elem().Interface(), "an old row reads differently")

			encoded, encodeError := json.Marshal(sample.value)
			require.NoError(t, encodeError)
			assert.JSONEq(t, string(recorded), string(encoded), "a new row is written differently")
		})
	}
}

// A field added without a sample fails here, so the samples keep covering everything that is stored.
func TestStoredSamplesFillEveryField(t *testing.T) {
	declared := map[string]bool{}
	filled := map[string]bool{}
	for _, sample := range storedSamples() {
		declareFields(reflect.TypeOf(sample.value), declared, map[reflect.Type]bool{})
		markFilledFields(reflect.ValueOf(sample.value), filled)
	}

	for field := range declared {
		assert.True(t, filled[field], "%s is stored but no sample gives it a value", field)
	}
	assert.NotEmpty(t, declared)
}

// isStoredStruct leaves out library types such as decimals and times, which decide their own spelling.
func isStoredStruct(candidate reflect.Type) bool {
	return candidate.Kind() == reflect.Struct && strings.Contains(candidate.PkgPath(), "/internal/")
}

func declareFields(declaredType reflect.Type, declared map[string]bool, visited map[reflect.Type]bool) {
	if declaredType.Kind() == reflect.Pointer || declaredType.Kind() == reflect.Slice || declaredType.Kind() == reflect.Map {
		declareFields(declaredType.Elem(), declared, visited)

		return
	}
	if !isStoredStruct(declaredType) || visited[declaredType] {
		return
	}
	visited[declaredType] = true
	for field := range declaredType.Fields() {
		declared[declaredType.Name()+"."+field.Name] = true
		declareFields(field.Type, declared, visited)
	}
}

func markFilledFields(value reflect.Value, filled map[string]bool) {
	switch {
	case value.Kind() == reflect.Pointer && !value.IsNil():
		markFilledFields(value.Elem(), filled)
	case value.Kind() == reflect.Slice:
		for index := range value.Len() {
			markFilledFields(value.Index(index), filled)
		}
	case value.Kind() == reflect.Map:
		for _, element := range value.Seq2() {
			markFilledFields(element, filled)
		}
	case isStoredStruct(value.Type()):
		for index := range value.NumField() {
			if value.Field(index).IsZero() {
				continue
			}
			filled[value.Type().Name()+"."+value.Type().Field(index).Name] = true
			markFilledFields(value.Field(index), filled)
		}
	}
}

// Nothing given is written out as nothing given, never left out, apart from the fields added after the first runs were stored.
func TestAStoredRequestWritesItsEmptyFieldsToo(t *testing.T) {
	scriptKeys := []string{
		"Symbol", "AggregationInterval", "StartTime", "EndTime", "Script", "Parameters", "ParameterValues",
		"InitialCapital", "PositionSizingMode", "PositionSizingValue", "TradingMode", "StopLossPercentage",
		"TakeProfitPercentage", "Leverage", "MaintenanceMarginRate", "EntryCostPercentage", "ExitCostPercentage",
		"SlippagePercentage", "FillTiming", "ValidationStartTime", "TimeAllowance", "DefaultWarmupBarCount",
	}
	tradingStrategyKeys := []string{
		"Symbol", "StartTime", "EndTime", "SignalSources", "TradingStrategyMarketDataKind", "BuyCondition", "SellCondition",
		"InitialCapital", "PositionSizingMode", "PositionSizingValue", "TradingMode", "StopLossPercentage",
		"TakeProfitPercentage", "Leverage", "MaintenanceMarginRate", "EntryCostPercentage", "ExitCostPercentage",
		"SlippagePercentage", "FillTiming", "ValidationStartTime", "TimeAllowance", "DefaultWarmupBarCount",
	}
	testCases := []struct {
		name         string
		value        any
		expectedKeys []string
	}{
		{name: "spot script", value: backtest.BacktestRequestDto{}, expectedKeys: scriptKeys},
		{name: "contract script", value: backtest.ContractBacktestRequestDto{}, expectedKeys: scriptKeys},
		{name: "spot trading strategy", value: backtest.TradingStrategyBacktestRequestDto{}, expectedKeys: tradingStrategyKeys},
		{
			name: "contract trading strategy", value: backtest.ContractTradingStrategyBacktestRequestDto{},
			expectedKeys: tradingStrategyKeys,
		},
		{name: "signal source", value: backtest.ResolvedSignalSourceDto{}, expectedKeys: []string{
			"Label", "AggregationInterval", "Script", "MarketDataKind", "Parameters", "ParameterValues",
		}},
		{name: "script parameter", value: strategyscript.StrategyScriptParameterWriteDto{}, expectedKeys: []string{
			"Name", "Kind", "DefaultValue",
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			encoded, encodeError := json.Marshal(testCase.value)
			require.NoError(t, encodeError)
			fields := map[string]json.RawMessage{}
			require.NoError(t, json.Unmarshal(encoded, &fields))

			keys := make([]string, 0, len(fields))
			for key := range fields {
				keys = append(keys, key)
			}
			assert.ElementsMatch(t, testCase.expectedKeys, keys)
		})
	}
}

package script_test

import (
	"bytes"
	"encoding/gob"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/infrastructure/script"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// scriptFailurePrefix is the sentinel's own text, which every failure starts with exactly once.
const scriptFailurePrefix = "indicator script failed: "

// The sentence is all the script's author has to repair the script with, so every word of it is held.
func TestWorkerNamesTheCauseOfEachFailure(t *testing.T) {
	header := workerRequestHeader{MarketKind: "kCandle", ExecutionTimeout: 2 * time.Second}
	asking := func(script string, resultType string) func(*testing.T) io.Reader {
		return func(t *testing.T) io.Reader {
			t.Helper()

			return sealedInput(t, header, workerRequest{
				Script: script, ResultType: resultType, Input: candlesWithClosePrices(100),
			})
		}
	}

	testCases := []struct {
		name     string
		input    func(*testing.T) io.Reader
		expected string
	}{
		{
			name:     "no header",
			input:    func(*testing.T) io.Reader { return strings.NewReader("") },
			expected: "算式執行失敗：算式隔間讀不到要算的內容：EOF",
		},
		{
			name:     "a header with no request behind it",
			input:    func(t *testing.T) io.Reader { return sealedInput(t, header) },
			expected: "算式執行失敗：算式隔間讀不到要算的內容：EOF",
		},
		{name: "not a script", input: asking("this is not go", "float"), expected: "算式無法解讀：1:1: expected 'package', found this"},
		{
			name: "a script using a name it never declared",
			input: asking(`
package main

import "indicator"

func Calculate(data []indicator.KCandle) map[string]float64 {
	return map[string]float64{"close": missing}
}
`, "float"),
			expected: "算式無法解讀：7:37: undefined: missing",
		},
		{name: "a script with no entry point", input: asking("package main\n\nfunc Other() {}\n", "float"), expected: "算式必須提供 Calculate 進入點：1:28: undefined selector: main.Calculate"},
		{
			name: "a script that renames the data package",
			input: asking(`
package main

import market "indicator"

func Calculate(data []market.KCandle) map[string]float64 {
	return map[string]float64{"close": 1}
}
`, "float"),
			expected: "算式必須提供 Calculate 進入點：1:43: undefined: indicator",
		},
		{
			name: "a script reading past its candles",
			input: asking(`
package main

import "indicator"

func Calculate(data []indicator.KCandle) map[string]float64 {
	return map[string]float64{"close": data[len(data)].Close}
}
`, "float"),
			expected: "算式執行失敗：reflect: slice index out of range",
		},
		{name: "a kind of value nobody knows", input: asking(lastClosePriceScript, "text"), expected: "指標值種類只能是 float、floatList、bool、boolList、signal 其中之一"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var output bytes.Buffer

			exitCode := script.NewIndicatorScriptWorker().Serve(testCase.input(t), &output)

			require.Equal(t, 0, exitCode)
			var response workerResponse
			require.NoError(t, gob.NewDecoder(&output).Decode(&response))
			assert.True(t, response.HasFailure)
			assert.False(t, response.HasUndeclaredParameter)
			assert.Equal(t, scriptFailurePrefix+testCase.expected, response.FailureMessage)
		})
	}
}

func TestCompartmentThatCannotStartNamesTheCause(t *testing.T) {
	isolation := isolationWith(2 * time.Second)
	missingWorker := filepath.Join(t.TempDir(), "missing-worker")
	isolation.WorkerCommand = []string{missingWorker}

	_, err := script.NewYaegiIndicatorScriptProxy(isolation).Execute(
		t.Context(), lastClosePriceScript, resultTypeOf(t, "float"),
		candlesWithClosePrices(100), noStrategyScriptParameters(t))

	require.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
	assert.Equal(t,
		scriptFailurePrefix+"算式執行失敗：算式隔間無法啟動：fork/exec "+missingWorker+": no such file or directory",
		err.Error())
}

// A worker started under limits lower than the ones it is asked to set is refused by the system, as only a privileged
// process may raise them.
func TestCompartmentThatCannotSetItsLimitsNamesTheCause(t *testing.T) {
	requireMemoryCap(t)
	if os.Geteuid() == 0 {
		t.Skip("a privileged process may raise any limit")
	}

	for _, testCase := range []struct{ name, lowerLimit, expected string }{
		{"processor time", "ulimit -t 1", "算式執行失敗：算式隔間無法設定處理器時間上限：operation not permitted"},
		{"memory", "ulimit -d 262144", "算式執行失敗：算式隔間無法設定記憶體上限：operation not permitted"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			isolation := isolationWith(2 * time.Second)
			isolation.WorkerCommand = []string{"/bin/sh", "-c", testCase.lowerLimit + ` && exec "$0"`, os.Args[0]}

			_, err := script.NewYaegiIndicatorScriptProxy(isolation).Execute(
				t.Context(), lastClosePriceScript, resultTypeOf(t, "float"),
				candlesWithClosePrices(100), noStrategyScriptParameters(t))

			require.ErrorIs(t, err, strategyscript.ErrIndicatorScriptFailed)
			assert.Equal(t, scriptFailurePrefix+testCase.expected, err.Error())
		})
	}
}

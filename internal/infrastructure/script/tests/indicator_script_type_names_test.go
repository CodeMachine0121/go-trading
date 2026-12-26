package script_test

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/script"
)

// The interpreter names our own types by package when a script misuses one, and its author reads that sentence. The
// sentences are frozen: moving or renaming one of the six types a script can name must not reach them.
func TestABrokenScriptIsAnsweredWithTheSameTypeNames(t *testing.T) {
	values := []struct{ expression, shownType string }{
		{"indicator.KCandle{}", "vo.KCandleVo"},
		{"data[0]", "vo.ContractKCandleVo"},
		{"data[0].Mark", "vo.PriceLineVo"},
		{"data[0].Footprint", "vo.OrderFlowFootprintVo"},
		{"data[0].Footprint.Levels[0]", "vo.OrderFlowPriceLevelVo"},
		{"indicator.Buy", "vo.SignalVo"},
	}
	misuses := []struct{ name, statement, expected string }{
		{"assignment", "var number float64 = VALUE; _ = number",
			"算式無法解讀：11:23: cannot use type TYPE as type float64 in assignment"},
		{"map literal", `return map[string]float64{"close": VALUE}`,
			"算式無法解讀：11:37: cannot use type TYPE as type float64 in map literal"},
		{"list literal", "numbers := []float64{VALUE}; _ = numbers",
			"算式無法解讀：11:23: cannot use type TYPE as type float64 in array or slice literal"},
		{"operation", "sum := VALUE + 1; _ = sum",
			"算式無法解讀：11:9: invalid operation: mismatched types TYPE and untyped int"},
		{"call", "size := math.Abs(VALUE); _ = size",
			"算式無法解讀：11:19: cannot use type TYPE as type float64"},
		{"conversion", "number := float64(VALUE); _ = number",
			"算式無法解讀：11:20: cannot convert expression of type TYPE to type float64"},
		{"pointer to it", "value := VALUE\n\tpointer := &value\n\tvar number float64 = pointer\n\t_ = number",
			"算式無法解讀：13:23: cannot use type *TYPE as type float64 in assignment"},
		{"found out while running", "var value interface{} = VALUE\n\tnumber := value.(float64)\n\t_ = number",
			"算式執行失敗：12:12: interface conversion: interface {} is TYPE, not float64"},
	}

	for _, value := range values {
		for _, misuse := range misuses {
			t.Run(value.shownType+": "+misuse.name, func(t *testing.T) {
				assert.Equal(t, strings.ReplaceAll(misuse.expected, "TYPE", value.shownType),
					failureOfContractScript(t, strings.ReplaceAll(misuse.statement, "VALUE", value.expression)))
			})
		}
	}

	for _, whole := range []struct{ name, statement, expected string }{
		{"every candle", "var numbers []float64 = data; _ = numbers",
			"算式無法解讀：11:26: cannot use type []vo.ContractKCandleVo as type []float64 in assignment"},
		{"a function of ours", "read := indicator.Data; var number float64 = read; _ = number",
			"算式無法解讀：11:47: cannot use type func() []vo.ContractKCandleVo as type float64 in assignment"},
		{"a number in place of a candle", "data[0] = 1", "算式無法解讀：11:12: cannot convert untyped int to vo.ContractKCandleVo"},
		{"two of ours", "var side indicator.Signal = indicator.KCandle{}; _ = side",
			"算式無法解讀：11:30: cannot use type vo.KCandleVo as type vo.SignalVo in assignment"},
		{"a type of the script's own", "type KCandleVo string; var number float64 = KCandleVo(`a`); _ = number",
			"算式無法解讀：11:46: cannot use type main.KCandleVo as type float64 in assignment"},
	} {
		t.Run(whole.name, func(t *testing.T) {
			assert.Equal(t, whole.expected, failureOfContractScript(t, whole.statement))
		})
	}
}

// failureOfContractScript runs a contract script with this statement in it and returns what its author is told.
func failureOfContractScript(t *testing.T, statement string) string {
	t.Helper()
	bars := contractBarsWithClosePrices(100)
	bars[0].Footprint.Levels = []contractkcandle.OrderFlowPriceLevelVo{{}}
	var output bytes.Buffer
	exitCode := script.NewIndicatorScriptWorker().Serve(sealedContractInput(t, workerContractRequest{
		ResultType: "float", Input: bars, Script: fmt.Sprintf(`package main

import (
	"indicator"
	"math"
)

var _ = math.Pi

func Calculate(data []indicator.ContractKCandle) map[string]float64 {
	%s
	return nil
}
`, statement),
	}), &output)

	require.Equal(t, 0, exitCode)
	var response workerResponse
	require.NoError(t, gob.NewDecoder(&output).Decode(&response))
	require.True(t, response.HasFailure)

	return strings.TrimPrefix(response.FailureMessage, scriptFailurePrefix)
}

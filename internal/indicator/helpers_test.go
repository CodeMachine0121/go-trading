package indicator

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

const queryMaxResults = 1000

// What the tests of the scripts, of the calculation and of the replays all look for in a refusal.
const orderFlowOnlyForContracts = "訂單流價位寬度只提供給合約行情種類的策略腳本"

func at(hour int, minute int) time.Time {
	return time.Date(2026, 8, 29, hour, minute, 0, 0, time.UTC)
}

func kCandleAt(openTime time.Time, closePrice string) kcandle.KCandle {
	return kcandle.KCandle{
		Symbol:              "BTCUSDT",
		OpenTime:            openTime,
		Open:                decimal.RequireFromString("100"),
		High:                decimal.RequireFromString("120"),
		Low:                 decimal.RequireFromString("90"),
		Close:               decimal.RequireFromString(closePrice),
		Volume:              decimal.RequireFromString("11"),
		QuoteVolume:         decimal.NewNullDecimal(decimal.RequireFromString("1200")),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(decimal.RequireFromString("5")),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(decimal.RequireFromString("600")),
	}
}

// namingStrategyScript runs the saved strategy script with this identifier.
func namingStrategyScript(t *testing.T, strategyScriptID uint) strategyscript.RunSubjectDomain {
	t.Helper()

	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(strategyScriptID, "", "", nil)
	require.NoError(t, subjectError)

	return runSubjectDomain
}

// carrying is how these tests say "run this algorithm, which was never saved".
func carrying(t *testing.T, script string) strategyscript.RunSubjectDomain {
	t.Helper()

	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(0, script, "", nil)
	require.NoError(t, subjectError)

	return runSubjectDomain
}

func numberParameter(name string, defaultValue float64) strategyscript.StrategyScriptParameterWriteDto {
	return strategyscript.StrategyScriptParameterWriteDto{Name: name, Kind: "number", DefaultValue: defaultValue}
}

func orderFlowPriceStepParameter(name string, defaultValue float64) strategyscript.StrategyScriptParameterWriteDto {
	return strategyscript.StrategyScriptParameterWriteDto{Name: name, Kind: "orderFlowPriceStep", DefaultValue: defaultValue}
}

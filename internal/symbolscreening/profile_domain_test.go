package symbolscreening

import (
	"fmt"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

func aScreeningProfileWrite() SymbolScreeningProfileWriteDto {
	return SymbolScreeningProfileWriteDto{Name: "趨勢 V3", StrategyScriptID: 108, AggregationInterval: "4h"}
}

func aContractSignalScript() strategyscript.RunnableStrategyScriptDto {
	return strategyscript.RunnableStrategyScriptDto{
		Script: "package main", ResultType: "signal", MarketDataKind: "contractKCandle",
		Parameters: []strategyscript.StrategyScriptParameterWriteDto{{Name: "讀取根數", Kind: "lookbackCount", DefaultValue: 300}},
	}
}

func TestSymbolScreeningProfileFillsTheDefaults(t *testing.T) {
	profile, profileError := NewSymbolScreeningProfileDomain(7, aScreeningProfileWrite())

	require.NoError(t, profileError)
	stored := profile.ToEntity()
	assert.Equal(t, 730, stored.HistoryDays)
	assert.Equal(t, 3, stored.SegmentCount)
	assert.Equal(t, 6, stored.MinimumTradeCount)
	assert.True(t, decimal.NewFromInt(20_000_000).Equal(stored.MinimumAverageDailyQuoteVolume))
	assert.True(t, decimal.NewFromInt(1).Equal(stored.Leverage))
	assert.True(t, decimal.RequireFromString("0.05").Equal(stored.EntryCostPercentage))
	assert.True(t, decimal.RequireFromString("0.05").Equal(stored.SlippagePercentage))
	assert.Equal(t, "longOnly", stored.TradingMode)
	assert.Empty(t, stored.BaselineSymbols)
}

func TestSymbolScreeningProfileRefusesFiguresScreeningCannotUse(t *testing.T) {
	oneSegment := 1
	testCases := []struct {
		name            string
		change          func(writeDto *SymbolScreeningProfileWriteDto)
		expectedMessage string
	}{
		{name: "fifteen minutes", change: func(writeDto *SymbolScreeningProfileWriteDto) {
			writeDto.AggregationInterval = "15m"
		}, expectedMessage: "看盤間隔只能是每 4 小時或每天"},
		{name: "a single segment", change: func(writeDto *SymbolScreeningProfileWriteDto) {
			writeDto.SegmentCount = &oneSegment
		}, expectedMessage: "區段數要介於 2 到 6"},
		{name: "no name", change: func(writeDto *SymbolScreeningProfileWriteDto) {
			writeDto.Name = "  "
		}, expectedMessage: "名稱要有 1 到 128 個字"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aScreeningProfileWrite()
			testCase.change(&writeDto)

			_, profileError := NewSymbolScreeningProfileDomain(7, writeDto)

			require.ErrorIs(t, profileError, ErrSymbolScreeningValidation)
			assert.Contains(t, profileError.Error(), testCase.expectedMessage)
		})
	}
}

func TestSymbolScreeningProfileAcceptsOnlyAContractSignalScriptWithoutOrderFlow(t *testing.T) {
	testCases := []struct {
		name            string
		change          func(script *strategyscript.RunnableStrategyScriptDto)
		expectedMessage string
	}{
		{name: "for spot", change: func(script *strategyscript.RunnableStrategyScriptDto) {
			script.MarketDataKind = "kCandle"
		}, expectedMessage: "策略腳本必須吃合約行情"},
		{name: "needs order flow", change: func(script *strategyscript.RunnableStrategyScriptDto) {
			script.Parameters = append(script.Parameters,
				strategyscript.StrategyScriptParameterWriteDto{Name: "價位寬度", Kind: "orderFlowPriceStep", DefaultValue: 10})
		}, expectedMessage: "篩選用行情沒有逐筆成交明細"},
		{name: "only numbers", change: func(script *strategyscript.RunnableStrategyScriptDto) {
			script.ResultType = "float"
		}, expectedMessage: "策略腳本必須產出買賣信號"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			profile, profileError := NewSymbolScreeningProfileDomain(7, aScreeningProfileWrite())
			require.NoError(t, profileError)
			script := aContractSignalScript()
			testCase.change(&script)

			acceptError := profile.AcceptScript(script)

			require.ErrorIs(t, acceptError, ErrSymbolScreeningValidation)
			assert.Contains(t, acceptError.Error(), testCase.expectedMessage)
		})
	}

	t.Run("a contract signal script", func(t *testing.T) {
		profile, profileError := NewSymbolScreeningProfileDomain(7, aScreeningProfileWrite())
		require.NoError(t, profileError)

		assert.NoError(t, profile.AcceptScript(aContractSignalScript()))
	})
}

func TestSymbolScreeningProfileSnapshotCarriesTheScriptAsItIsNow(t *testing.T) {
	profile, profileError := NewSymbolScreeningProfileDomain(7, aScreeningProfileWrite())
	require.NoError(t, profileError)

	snapshot := profile.ToSnapshot(aContractSignalScript())

	assert.Equal(t, "package main", snapshot.Script)
	assert.Equal(t, 730, snapshot.HistoryDays)
	assert.Equal(t, "趨勢 V3", snapshot.ProfileName)
}

func TestSymbolScreeningProfileRefusesAChartScript(t *testing.T) {
	profile, profileError := NewSymbolScreeningProfileDomain(7, aScreeningProfileWrite())
	require.NoError(t, profileError)
	script := aContractSignalScript()
	script.Usage = "chart"

	acceptError := profile.AcceptScript(script)

	require.ErrorIs(t, acceptError, ErrSymbolScreeningValidation)
	assert.Contains(t, acceptError.Error(), "這支策略腳本是圖表用，不能用於篩選")
}

// A stored usage no one can read is refused too, rather than read as either usage.
func TestAnUnreadableStoredUsageIsRefusedForScreening(t *testing.T) {
	profile, profileError := NewSymbolScreeningProfileDomain(7, aScreeningProfileWrite())
	require.NoError(t, profileError)
	script := aContractSignalScript()
	script.Usage = "sideways"

	require.ErrorIs(t, profile.AcceptScript(script), ErrSymbolScreeningValidation)
}

func distinctSymbols(count int) string {
	symbols := make([]string, 0, count)
	for index := range count {
		symbols = append(symbols, fmt.Sprintf("COIN%dUSDT", index))
	}

	return strings.Join(symbols, ",")
}

func TestSymbolScreeningSymbolListTidiesWhatWasPasted(t *testing.T) {
	testCases := []struct {
		name            string
		pasted          string
		expectedSymbols []string
	}{
		{name: "case and full-width commas", pasted: "xrpusdt, DOGEUSDT，linkusdt",
			expectedSymbols: []string{"XRPUSDT", "DOGEUSDT", "LINKUSDT"}},
		{name: "repeats and blanks", pasted: "ADAUSDT,adausdt,,", expectedSymbols: []string{"ADAUSDT"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			symbolList, listError := NewSymbolScreeningSymbolListDomain(testCase.pasted, 20, false)

			require.NoError(t, listError)
			assert.Equal(t, testCase.expectedSymbols, symbolList.Symbols())
		})
	}
}

func TestSymbolScreeningSymbolListRefusesWhatCannotBeScreened(t *testing.T) {
	testCases := []struct {
		name            string
		pasted          string
		expectedMessage string
	}{
		{name: "nothing left after tidying", pasted: " , ，", expectedMessage: "沒有任何標的"},
		{name: "one over the limit", pasted: distinctSymbols(21), expectedMessage: "一次最多 20 個標的"},
		{name: "a dash", pasted: "BTC-USDT", expectedMessage: "BTC-USDT 只能有英文字母與數字"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, listError := NewSymbolScreeningSymbolListDomain(testCase.pasted, 20, false)

			require.ErrorIs(t, listError, ErrSymbolScreeningValidation)
			assert.Contains(t, listError.Error(), testCase.expectedMessage)
		})
	}
}

func TestSymbolScreeningSymbolListAcceptsExactlyTheLimit(t *testing.T) {
	symbolList, listError := NewSymbolScreeningSymbolListDomain(distinctSymbols(20), 20, false)

	require.NoError(t, listError)
	assert.Len(t, symbolList.Symbols(), 20)
}

func TestSymbolScreeningSymbolListMayBeEmptyForABaseline(t *testing.T) {
	symbolList, listError := NewSymbolScreeningSymbolListDomain("", 10, true)

	require.NoError(t, listError)
	assert.Empty(t, symbolList.Symbols())
}

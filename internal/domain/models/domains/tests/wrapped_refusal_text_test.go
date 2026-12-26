package domains_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// These refusals come from a rule several features share and are passed on under the asking feature's own sentinel. The
// sentence is shown to people, and the sentinel chooses the status code.
func TestSharedRulesRefuseInTheirOwnWordsUnderTheAskingFeaturesSentinel(t *testing.T) {
	leverageOf := func(kind market.MarketDataKindVo, leverage string) func(*testing.T) error {
		return func(t *testing.T) error {
			t.Helper()
			marketDataKind, kindError := market.NewMarketDataKindDomain(string(kind))
			require.NoError(t, kindError)
			_, refusal := domains.NewStrategyBotMarketDataKindDomain(marketDataKind).Leverage(decimal.RequireFromString(leverage))

			return refusal
		}
	}
	botPlannedWith := func(plan dto.PositionPlanSettingsDto) func(*testing.T) error {
		return func(*testing.T) error {
			_, refusal := domains.NewStrategyBotDomain(dto.StrategyBotWriteDto{
				OwnerID: 1, Name: "早盤突破", Symbols: []string{"BTCUSDT"}, TradingStrategyID: 9,
				TriggerIntervalMinutes: 5, PositionPlan: plan,
			})

			return refusal
		}
	}

	testCases := []struct {
		name             string
		refuse           func(*testing.T) error
		expectedSentinel error
		expectedText     string
	}{
		{
			name: "a backtest sized by an unknown mode",
			refuse: func(*testing.T) error {
				requestDto := backtestRequest()
				requestDto.PositionSizingMode = "martingale"
				_, refusal := domains.NewBacktestDomain(requestDto, backtestMaxCandleCount, backtestNow)

				return refusal
			},
			expectedSentinel: domains.ErrBacktestValidation,
			expectedText:     "backtest validation failed: 每次開倉押多少只能是 allIn、percentage、fixedAmount 其中之一",
		},
		{
			name: "a spot bot asking to borrow", refuse: leverageOf(market.MarketDataKindKCandle, "3"),
			expectedSentinel: domains.ErrStrategyBotValidation, expectedText: "strategy bot validation failed: 這個系統只重演現貨，開不了槓桿——現貨是拿現金換東西，沒有人借錢給你",
		},
		{
			name: "a spot bot below one times", refuse: leverageOf(market.MarketDataKindKCandle, "0.5"),
			expectedSentinel: domains.ErrStrategyBotValidation, expectedText: "strategy bot validation failed: 槓桿倍數不得小於 1 倍",
		},
		{
			name: "a contract bot below one times", refuse: leverageOf(market.MarketDataKindContractKCandle, "0.5"),
			expectedSentinel: domains.ErrStrategyBotValidation, expectedText: "strategy bot validation failed: 槓桿倍數不得小於 1 倍",
		},
		{
			name: "a bot sized by an unknown mode",
			refuse: botPlannedWith(dto.PositionPlanSettingsDto{
				Capital: decimal.NewFromInt(1000), SizingMode: "martingale",
			}),
			expectedSentinel: domains.ErrStrategyBotValidation, expectedText: "strategy bot validation failed: 每次開倉押多少只能是 allIn、percentage、fixedAmount 其中之一",
		},
		{
			name: "a bot sized by an impossible figure",
			refuse: botPlannedWith(dto.PositionPlanSettingsDto{
				Capital: decimal.NewFromInt(1000), SizingMode: "percentage", SizingValue: decimal.NewFromInt(150),
			}),
			expectedSentinel: domains.ErrStrategyBotValidation, expectedText: "strategy bot validation failed: 百分比必須大於零且不超過一百",
		},
		{
			name: "a bot leaving at an impossible distance",
			refuse: botPlannedWith(dto.PositionPlanSettingsDto{
				Capital: decimal.NewFromInt(1000), StopLossPercentage: decimal.NewFromInt(-1),
			}),
			expectedSentinel: domains.ErrStrategyBotValidation, expectedText: "strategy bot validation failed: 停損距離不得為負",
		},
		{
			name: "a script parameter of an unknown kind",
			refuse: func(*testing.T) error {
				_, refusal := strategyscript.NewStrategyScriptParametersDomain(
					[]strategyscript.StrategyScriptParameterWriteDto{{Name: "period", Kind: "text"}})

				return refusal
			},
			expectedSentinel: strategyscript.ErrStrategyScriptParameterValidation, expectedText: `strategy script parameter validation failed: 參數種類 "text" 不在可宣告的種類之內：lookbackCount、number、boolean、orderFlowPriceStep`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			refusal := testCase.refuse(t)

			require.ErrorIs(t, refusal, testCase.expectedSentinel)
			assert.Equal(t, testCase.expectedText, refusal.Error())
			_, namesField := domains.BacktestFieldName(refusal)
			assert.False(t, namesField)
		})
	}
}

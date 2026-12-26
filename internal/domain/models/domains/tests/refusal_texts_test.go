package domains_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func marketDataKindOf(t *testing.T, kind market.MarketDataKindVo) market.MarketDataKindDomain {
	t.Helper()
	marketDataKind, declarationError := market.NewMarketDataKindDomain(string(kind))
	require.NoError(t, declarationError)

	return marketDataKind
}

// These refusals are due to be wrapped by their callers instead. A person reads the text and the status code follows
// the sentinel, so both are pinned whole.
func TestRefusalsKeepTheirTextAndTheirSentinel(t *testing.T) {
	spot := marketDataKindOf(t, market.MarketDataKindKCandle)
	contract := marketDataKindOf(t, market.MarketDataKindContractKCandle)
	retainingScript := func(held market.MarketDataKindDomain, requested string) error {
		_, refusal := strategyscript.NewStrategyScriptMarketDataKindDomain(held).Retaining(requested)

		return refusal
	}
	retainingTradingStrategy := func(held market.MarketDataKindDomain, requested string) error {
		_, refusal := tradingstrategy.NewTradingStrategyMarketDataKindDomain(held).Retaining(requested)

		return refusal
	}
	retainingStrategyBot := func(held market.MarketDataKindDomain, requested string) error {
		_, refusal := domains.NewStrategyBotMarketDataKindDomain(held).Retaining(requested)

		return refusal
	}
	leverage := func(bot market.MarketDataKindDomain, declared string) error {
		_, refusal := domains.NewStrategyBotMarketDataKindDomain(bot).Leverage(decimal.RequireFromString(declared))

		return refusal
	}
	_, missingSpecification := backtest.NewReplayContractTradingRulesDomain(tradingsymbol.ContractTradingSymbol{}, false, nil)
	enablingAutoOrderWithoutMarkets := func(botMarketDataKind string) error {
		return domains.NewStrategyBotAutoOrderDomain(entities.StrategyBot{MarketDataKind: botMarketDataKind}).
			RequireEnableable(binancetradingkey.BinanceTradingKeyStatusDto{Configured: true})
	}

	testCases := []struct {
		name             string
		refusal          error
		expectedText     string
		expectedSentinel error
	}{
		{
			name: "a spot script switched to contract", refusal: retainingScript(spot, "contractKCandle"),
			expectedText:     "strategy script validation failed: 行情種類建立後不得更換——這支策略腳本吃的是 K 線；要吃合約行情請另建一支",
			expectedSentinel: strategyscript.ErrStrategyScriptValidation,
		},
		{
			name: "a contract script switched to spot", refusal: retainingScript(contract, "kCandle"),
			expectedText:     "strategy script validation failed: 行情種類建立後不得更換——這支策略腳本吃的是合約行情；要吃 K 線請另建一支",
			expectedSentinel: strategyscript.ErrStrategyScriptValidation,
		},
		{
			name: "a script switched to an unknown kind", refusal: retainingScript(spot, "options"),
			expectedText:     "strategy script validation failed: 行情種類只能是 kCandle、contractKCandle 其中之一",
			expectedSentinel: strategyscript.ErrStrategyScriptValidation,
		},
		{
			name: "a spot trading strategy switched to contract", refusal: retainingTradingStrategy(spot, "contractKCandle"),
			expectedText:     "trading strategy validation failed: 行情種類建立後不得更換——這份交易策略吃的是 K 線；要吃合約行情請另建一份",
			expectedSentinel: tradingstrategy.ErrTradingStrategyValidation,
		},
		{
			name: "a contract trading strategy switched to spot", refusal: retainingTradingStrategy(contract, "kCandle"),
			expectedText:     "trading strategy validation failed: 行情種類建立後不得更換——這份交易策略吃的是合約行情；要吃 K 線請另建一份",
			expectedSentinel: tradingstrategy.ErrTradingStrategyValidation,
		},
		{
			name: "a trading strategy switched to an unknown kind", refusal: retainingTradingStrategy(spot, "options"),
			expectedText:     "trading strategy validation failed: 行情種類只能是 kCandle、contractKCandle 其中之一",
			expectedSentinel: tradingstrategy.ErrTradingStrategyValidation,
		},
		{
			name: "a spot bot switched to contract", refusal: retainingStrategyBot(spot, "contractKCandle"),
			expectedText:     "strategy bot validation failed: 行情種類建立後不得更換——這台機器人吃的是 K 線；要吃合約行情請另建一台",
			expectedSentinel: domains.ErrStrategyBotValidation,
		},
		{
			name: "a contract bot switched to spot", refusal: retainingStrategyBot(contract, "kCandle"),
			expectedText:     "strategy bot validation failed: 行情種類建立後不得更換——這台機器人吃的是合約行情；要吃 K 線請另建一台",
			expectedSentinel: domains.ErrStrategyBotValidation,
		},
		{
			name: "a bot switched to an unknown kind", refusal: retainingStrategyBot(spot, "options"),
			expectedText:     "strategy bot validation failed: 行情種類只能是 kCandle、contractKCandle 其中之一",
			expectedSentinel: domains.ErrStrategyBotValidation,
		},
		{
			name: "a spot script run on contract candles", refusal: strategyscript.NewStrategyScriptMarketDataKindDomain(spot).RequireRunnableAs(market.MarketDataKindContractKCandle),
			expectedText:     "strategy script market data kind mismatch: 這支策略腳本吃的是 K 線，不能拿來做這一種指標計算",
			expectedSentinel: strategyscript.ErrStrategyScriptMarketDataKindMismatch,
		},
		{
			name: "a contract script run on spot candles", refusal: strategyscript.NewStrategyScriptMarketDataKindDomain(contract).RequireRunnableAs(market.MarketDataKindKCandle),
			expectedText:     "strategy script market data kind mismatch: 這支策略腳本吃的是合約行情，不能拿來做這一種指標計算",
			expectedSentinel: strategyscript.ErrStrategyScriptMarketDataKindMismatch,
		},
		{
			name: "a spot script replayed on contract candles", refusal: strategyscript.NewStrategyScriptMarketDataKindDomain(spot).RequireReplayableAs(market.MarketDataKindContractKCandle),
			expectedText:     "strategy script market data kind mismatch: 這支策略腳本吃的是 K 線，不能拿來做這一種重演",
			expectedSentinel: strategyscript.ErrStrategyScriptMarketDataKindMismatch,
		},
		{
			name: "a contract script replayed on spot candles", refusal: strategyscript.NewStrategyScriptMarketDataKindDomain(contract).RequireReplayableAs(market.MarketDataKindKCandle),
			expectedText:     "strategy script market data kind mismatch: 這支策略腳本吃的是合約行情，不能拿來做這一種重演",
			expectedSentinel: strategyscript.ErrStrategyScriptMarketDataKindMismatch,
		},
		{
			name: "a spot bot following a contract trading strategy", refusal: domains.NewStrategyBotMarketDataKindDomain(spot).RequireFollowing(contract),
			expectedText:     "strategy bot validation failed: 這台機器人吃的是 K 線，那份交易策略吃的是合約行情——機器人只能引用行情種類相同的交易策略",
			expectedSentinel: domains.ErrStrategyBotValidation,
		},
		{
			name: "a contract bot following a spot trading strategy", refusal: domains.NewStrategyBotMarketDataKindDomain(contract).RequireFollowing(spot),
			expectedText:     "strategy bot validation failed: 這台機器人吃的是合約行情，那份交易策略吃的是 K 線——機器人只能引用行情種類相同的交易策略",
			expectedSentinel: domains.ErrStrategyBotValidation,
		},
		{
			name: "a spot bot that borrows", refusal: leverage(spot, "5"),
			expectedText:     "strategy bot validation failed: 這個系統只重演現貨，開不了槓桿——現貨是拿現金換東西，沒有人借錢給你",
			expectedSentinel: domains.ErrStrategyBotValidation,
		},
		{
			name: "a contract bot below one times", refusal: leverage(contract, "0.5"),
			expectedText:     "strategy bot validation failed: 槓桿倍數不得小於 1 倍",
			expectedSentinel: domains.ErrStrategyBotValidation,
		},
		{
			name: "a contract without a trading specification", refusal: missingSpecification,
			expectedText:     "backtest validation failed: 這個合約標的還沒有交易規格，說不出它的倉位什麼時候撐不住——請先把它加入合約追蹤名單，等規格刷新之後再重演",
			expectedSentinel: backtest.ErrBacktestValidation,
		},
		{
			name: "a contract bot on a key without contract trading", refusal: enablingAutoOrderWithoutMarkets("contractKCandle"),
			expectedText:     "strategy bot auto order market not covered: 這組幣安交易金鑰沒有合約交易權限",
			expectedSentinel: domains.ErrStrategyBotAutoOrderMarketNotCovered,
		},
		{
			name: "a spot bot on a key without spot trading", refusal: enablingAutoOrderWithoutMarkets("kCandle"),
			expectedText:     "strategy bot auto order market not covered: 這組幣安交易金鑰沒有現貨交易權限",
			expectedSentinel: domains.ErrStrategyBotAutoOrderMarketNotCovered,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.EqualError(t, testCase.refusal, testCase.expectedText)
			assert.ErrorIs(t, testCase.refusal, testCase.expectedSentinel)
		})
	}
}

package indicator

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=indicator -self_package=github.com/CodeMachine0121/go-trading/internal/indicator -mock_names=IContractIndicatorScriptProxy=MockContractIndicatorScriptProxy,IIndicatorScriptProxy=MockIndicatorScriptProxy,IReplayProgressSink=MockReplayProgressSink,ITradingSymbolReader=MockTradingSymbolReader

// IContractIndicatorScriptProxy runs an indicator script over contract bars; it is separate from IIndicatorScriptProxy because contract scripts have a different entry point.
type IContractIndicatorScriptProxy interface {
	Execute(
		executionContext context.Context,
		script string,
		resultType strategyscript.IndicatorResultTypeDomain,
		contractKCandles []contractkcandle.ContractKCandleVo,
		parameters strategyscript.StrategyScriptParametersDomain,
	) (map[string]IndicatorValueVo, error)
	// ExecuteForEachCandle runs the script once per bar over the bars up to it, no more than the declared look-back as a live round reads, in order; the first failure aborts with no partial result.
	ExecuteForEachCandle(
		executionContext context.Context,
		script string,
		resultType strategyscript.IndicatorResultTypeDomain,
		contractKCandles []contractkcandle.ContractKCandleVo,
		parameters strategyscript.StrategyScriptParametersDomain,
		progress IReplayProgressSink,
	) ([]map[string]IndicatorValueVo, error)
}

// IIndicatorScriptProxy runs an indicator script over K candles and returns one value per indicator name in the declared kind.
type IIndicatorScriptProxy interface {
	Execute(
		executionContext context.Context,
		script string,
		resultType strategyscript.IndicatorResultTypeDomain,
		kCandles []kcandle.KCandleVo,
		parameters strategyscript.StrategyScriptParametersDomain,
	) (map[string]IndicatorValueVo, error)
	// ExecuteForEachCandle runs the script once per candle over the candles up to it, no more than the declared look-back as a live round reads, compiling once so replays stay affordable; the first failure aborts with no partial result.
	ExecuteForEachCandle(
		executionContext context.Context,
		script string,
		resultType strategyscript.IndicatorResultTypeDomain,
		kCandles []kcandle.KCandleVo,
		parameters strategyscript.StrategyScriptParametersDomain,
		progress IReplayProgressSink,
	) ([]map[string]IndicatorValueVo, error)
}

// IReplayProgressSink hears how far a replay has got, bar by bar, so a run that outlives its request can be watched.
type IReplayProgressSink interface {
	ReplayAdvanced(completedBarCount int, totalBarCount int)
}

// ITradingSymbolReader tells the indicator calculation which market a spot symbol trades on.
type ITradingSymbolReader interface {
	// FindBySymbol returns false when nobody registered the symbol.
	FindBySymbol(executionContext context.Context, symbol string) (tradingsymbol.TradingSymbol, bool, error)
}

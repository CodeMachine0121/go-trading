package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

//go:generate go tool mockgen -source=i_indicator_script_proxy.go -destination=mocks/mock_i_indicator_script_proxy.go -package=mocks

// IIndicatorScriptProxy runs an indicator script over K candles and returns one value per indicator name in the declared kind.
type IIndicatorScriptProxy interface {
	Execute(
		executionContext context.Context,
		script string,
		resultType strategyscript.IndicatorResultTypeDomain,
		kCandles []kcandle.KCandleVo,
		parameters strategyscript.StrategyScriptParametersDomain,
	) (map[string]vo.IndicatorValueVo, error)
	// ExecuteForEachCandle runs the script once per candle over the candles up to it, no more than the declared look-back as a live round reads, compiling once so replays stay affordable; the first failure aborts with no partial result.
	ExecuteForEachCandle(
		executionContext context.Context,
		script string,
		resultType strategyscript.IndicatorResultTypeDomain,
		kCandles []kcandle.KCandleVo,
		parameters strategyscript.StrategyScriptParametersDomain,
		progress IReplayProgressSink,
	) ([]map[string]vo.IndicatorValueVo, error)
}

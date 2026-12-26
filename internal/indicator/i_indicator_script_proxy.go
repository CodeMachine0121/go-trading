package indicator

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

//go:generate go tool mockgen -source=i_indicator_script_proxy.go -destination=i_indicator_script_proxy_mock.go -package=indicator -self_package=github.com/CodeMachine0121/go-trading/internal/indicator -mock_names=IIndicatorScriptProxy=MockIndicatorScriptProxy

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

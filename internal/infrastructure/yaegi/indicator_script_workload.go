package yaegi

// IndicatorScriptWorkload distinguishes interactive requests, bot rounds, and background batches for compartment
// scheduling.
type IndicatorScriptWorkload string

const (
	InteractiveIndicatorScriptWorkload     IndicatorScriptWorkload = "interactive"
	StrategyBotIndicatorScriptWorkload     IndicatorScriptWorkload = "strategy_bot"
	BackgroundBatchIndicatorScriptWorkload IndicatorScriptWorkload = "background_batch"
)

func (i IndicatorScriptWorkload) normalized() IndicatorScriptWorkload {
	switch i {
	case StrategyBotIndicatorScriptWorkload, BackgroundBatchIndicatorScriptWorkload:
		return i
	default:
		return InteractiveIndicatorScriptWorkload
	}
}

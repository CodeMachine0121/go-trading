package script

// IndicatorScriptWorkload distinguishes interactive requests, bot rounds, and background batches for compartment scheduling.
type IndicatorScriptWorkload string

const (
	InteractiveIndicatorScriptWorkload     IndicatorScriptWorkload = "interactive"
	StrategyBotIndicatorScriptWorkload     IndicatorScriptWorkload = "strategy_bot"
	BackgroundBatchIndicatorScriptWorkload IndicatorScriptWorkload = "background_batch"
)

func (workload IndicatorScriptWorkload) normalized() IndicatorScriptWorkload {
	switch workload {
	case StrategyBotIndicatorScriptWorkload, BackgroundBatchIndicatorScriptWorkload:
		return workload
	default:
		return InteractiveIndicatorScriptWorkload
	}
}

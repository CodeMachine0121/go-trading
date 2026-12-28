package backtest

// BacktestRunKindVo is what a run replays; it is stored, so its values never change.
type BacktestRunKindVo string

const (
	BacktestRunSpotScript              BacktestRunKindVo = "spotScript"
	BacktestRunContractScript          BacktestRunKindVo = "contractScript"
	BacktestRunSpotTradingStrategy     BacktestRunKindVo = "spotTradingStrategy"
	BacktestRunContractTradingStrategy BacktestRunKindVo = "contractTradingStrategy"
)

// NewBacktestRunKindVo reads a stored kind; anything unrecognised reads as empty, which no replay matches.
func NewBacktestRunKindVo(kind string) BacktestRunKindVo {
	switch BacktestRunKindVo(kind) {
	case BacktestRunSpotScript, BacktestRunContractScript,
		BacktestRunSpotTradingStrategy, BacktestRunContractTradingStrategy:
		return BacktestRunKindVo(kind)
	default:
		return ""
	}
}

// BacktestRunStatusVo is how far a run has come; it is stored, so its values never change.
type BacktestRunStatusVo string

const (
	BacktestRunQueued    BacktestRunStatusVo = "queued"
	BacktestRunRunning   BacktestRunStatusVo = "running"
	BacktestRunSucceeded BacktestRunStatusVo = "succeeded"
	BacktestRunFailed    BacktestRunStatusVo = "failed"
	BacktestRunCancelled BacktestRunStatusVo = "cancelled"
)

// NewBacktestRunStatusVo reads a stored status; anything unrecognised reads as failed, whose worst case is a re-run.
func NewBacktestRunStatusVo(status string) BacktestRunStatusVo {
	switch BacktestRunStatusVo(status) {
	case BacktestRunQueued, BacktestRunRunning, BacktestRunSucceeded, BacktestRunCancelled:
		return BacktestRunStatusVo(status)
	default:
		return BacktestRunFailed
	}
}

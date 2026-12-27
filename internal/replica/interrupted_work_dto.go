package replica

import "fmt"

// InterruptedWorkDto counts work found cut off because the replica doing it is gone.
type InterruptedWorkDto struct {
	Answers              int
	HistorySyncs         int
	ContractHistorySyncs int
	BacktestRuns         int
	SymbolScreeningRuns  int
}

// Counts says how much of every kind was found, for the log.
func (interrupted InterruptedWorkDto) Counts() string {
	return fmt.Sprintf(
		"%d answer(s), %d history sync(s), %d contract history sync(s), %d backtest run(s), %d symbol screening run(s)",
		interrupted.Answers, interrupted.HistorySyncs, interrupted.ContractHistorySyncs, interrupted.BacktestRuns,
		interrupted.SymbolScreeningRuns)
}

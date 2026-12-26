package backtest

import (
	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

// sweepProgressSink relays one cell's bar count as a share of the whole sweep, so a sweep reports a single 0 to 100 across its cells.
type sweepProgressSink struct {
	whole     indicator.IReplayProgressSink
	cellIndex int
	cellCount int
}

// newSweepProgressSink returns nil when nobody listens, so the proxy is not called for nothing.
func newSweepProgressSink(
	whole indicator.IReplayProgressSink, cellIndex int, cellCount int,
) indicator.IReplayProgressSink {
	if whole == nil {
		return nil
	}

	return sweepProgressSink{whole: whole, cellIndex: cellIndex, cellCount: cellCount}
}

func (sweepProgressSink sweepProgressSink) ReplayAdvanced(completedBarCount int, totalBarCount int) {
	sweepProgressSink.whole.ReplayAdvanced(
		sweepProgressSink.cellIndex*totalBarCount+completedBarCount,
		sweepProgressSink.cellCount*totalBarCount)
}

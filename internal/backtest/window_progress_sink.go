package backtest

import (
	"github.com/CodeMachine0121/go-trading/internal/indicator"
)

// windowProgressSink counts each finished walk-forward window as many bars as a runner lets pass between progress writes, so a run that only ever reports a few windows still writes every step.
type windowProgressSink struct {
	whole         indicator.IReplayProgressSink
	barsPerWindow int
}

func (windowProgressSink windowProgressSink) ReplayAdvanced(completedWindowCount int, windowCount int) {
	windowProgressSink.whole.ReplayAdvanced(
		completedWindowCount*windowProgressSink.barsPerWindow, windowCount*windowProgressSink.barsPerWindow)
}

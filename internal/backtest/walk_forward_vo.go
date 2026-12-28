package backtest

import "time"

// WalkForwardSelectionMetricVo is the summary figure each walk-forward window picks its best cell by.
type WalkForwardSelectionMetricVo string

const (
	// WalkForwardSelectionTotalReturnRate picks the highest total return; it is the default.
	WalkForwardSelectionTotalReturnRate WalkForwardSelectionMetricVo = "totalReturnRate"
	// WalkForwardSelectionMaximumDrawdown picks the lowest maximum drawdown.
	WalkForwardSelectionMaximumDrawdown WalkForwardSelectionMetricVo = "maximumDrawdown"
	// WalkForwardSelectionWinRate picks the highest win rate.
	WalkForwardSelectionWinRate WalkForwardSelectionMetricVo = "winRate"
)

// WalkForwardWindowVo is one walk-forward window: a tuning stretch and the validation stretch right after it, both ends
// included, in UTC.
type WalkForwardWindowVo struct {
	TuningStartTime     time.Time
	TuningEndTime       time.Time
	ValidationStartTime time.Time
	ValidationEndTime   time.Time
}

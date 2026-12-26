package backtest

import "time"

// WalkForwardWindowVo is one walk-forward window: a tuning stretch and the validation stretch right after it, both ends included, in UTC.
type WalkForwardWindowVo struct {
	TuningStartTime     time.Time
	TuningEndTime       time.Time
	ValidationStartTime time.Time
	ValidationEndTime   time.Time
}

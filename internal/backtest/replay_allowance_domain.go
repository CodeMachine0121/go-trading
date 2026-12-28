package backtest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// ErrBacktestTimeAllowanceSpent marks a replay that exceeded its run-time allowance; partial results are never
// returned.
var ErrBacktestTimeAllowanceSpent = errors.New("backtest time allowance spent")

// BacktestTimeAllowanceSpent words ErrBacktestTimeAllowanceSpent with the allowance and what to change.
func BacktestTimeAllowanceSpent(allowance time.Duration) error {
	return fmt.Errorf("%w: 重演在 %s 秒內沒跑完，已中止——請縮短期間，或改用粗一點的彙總刻度",
		ErrBacktestTimeAllowanceSpent, strconv.FormatFloat(allowance.Seconds(), 'f', -1, 64))
}

// errReplayTimeAllowanceSpent tells the replay's own allowance running out apart from the caller giving up.
var errReplayTimeAllowanceSpent = errors.New("replay time allowance spent")

// ReplayAllowanceDomain is the time one whole replay may take, reading plus every script run; zero leaves only the
// caller's context to bound it.
type ReplayAllowanceDomain struct {
	duration time.Duration
}

func NewReplayAllowanceDomain(duration time.Duration) ReplayAllowanceDomain {
	return ReplayAllowanceDomain{duration: max(duration, 0)}
}

func (r ReplayAllowanceDomain) Bound(
	ctx context.Context,
) (context.Context, context.CancelFunc) {
	if r.duration == 0 {
		return context.WithCancel(ctx)
	}

	return context.WithTimeoutCause(ctx, r.duration, errReplayTimeAllowanceSpent)
}

// RefusalFor names the allowance first, even when it ran out while the replay waited for a compartment.
func (r ReplayAllowanceDomain) RefusalFor(ctx context.Context, err error) error {
	if errors.Is(context.Cause(ctx), errReplayTimeAllowanceSpent) {
		return BacktestTimeAllowanceSpent(r.duration)
	}

	return err
}

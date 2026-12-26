package backtest

import (
	"fmt"
	"strings"
)

// declarableFillTimings is also the order offered in the error message.
var declarableFillTimings = []FillTimingVo{FillTimingClose, FillTimingNextOpen}

// BacktestFillTimingDomain is whether a replay fills signals at the signalling bar's close or the next bar's open; it is per replay, never saved on a strategy.
type BacktestFillTimingDomain struct {
	value FillTimingVo
}

// NewBacktestFillTimingDomain defaults an empty declaration to the close.
func NewBacktestFillTimingDomain(declared string) (BacktestFillTimingDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declared)
	if normalizedDeclaration == "" {
		return BacktestFillTimingDomain{value: FillTimingClose}, nil
	}

	for _, declarableFillTiming := range declarableFillTimings {
		if strings.EqualFold(string(declarableFillTiming), normalizedDeclaration) {
			return BacktestFillTimingDomain{value: declarableFillTiming}, nil
		}
	}

	return BacktestFillTimingDomain{}, fmt.Errorf(
		"成交時點只能是 %s（收盤成交）或 %s（下一格開盤成交）",
		FillTimingClose, FillTimingNextOpen)
}

func (fillTimingDomain BacktestFillTimingDomain) Value() FillTimingVo {
	if fillTimingDomain.value == "" {
		return FillTimingClose
	}

	return fillTimingDomain.value
}

func (fillTimingDomain BacktestFillTimingDomain) FillsAtNextOpen() bool {
	return fillTimingDomain.value == FillTimingNextOpen
}

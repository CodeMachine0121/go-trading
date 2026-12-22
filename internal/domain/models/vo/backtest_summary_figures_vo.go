package vo

import "github.com/CodeMachine0121/go-trading/internal/domain/models/dto"

// BacktestSummaryFiguresVo holds the four figures a spot and a contract summary share, which is all walk-forward selection reads.
type BacktestSummaryFiguresVo struct {
	TotalReturnRate float64
	MaximumDrawdown float64
	// WinRate is nil when nothing closed.
	WinRate           *float64
	PositionOpenCount int
}

// NewBacktestSummaryFiguresVo reads the one summary present; an empty summary reads as all zero.
func NewBacktestSummaryFiguresVo(summaryDto dto.ParameterSweepSummaryDto) BacktestSummaryFiguresVo {
	switch {
	case summaryDto.Contract != nil:
		return BacktestSummaryFiguresVo{
			TotalReturnRate:   summaryDto.Contract.TotalReturnRate,
			MaximumDrawdown:   summaryDto.Contract.MaximumDrawdown,
			WinRate:           summaryDto.Contract.WinRate,
			PositionOpenCount: summaryDto.Contract.PositionOpenCount,
		}
	case summaryDto.Spot != nil:
		return BacktestSummaryFiguresVo{
			TotalReturnRate:   summaryDto.Spot.TotalReturnRate,
			MaximumDrawdown:   summaryDto.Spot.MaximumDrawdown,
			WinRate:           summaryDto.Spot.WinRate,
			PositionOpenCount: summaryDto.Spot.PositionOpenCount,
		}
	default:
		return BacktestSummaryFiguresVo{}
	}
}

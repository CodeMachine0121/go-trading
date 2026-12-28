package backtest

// BacktestExecutionModeVo is how a spot replay spends its money; see DcaPlanDomain.
type BacktestExecutionModeVo string

const (
	// BacktestExecutionModeSinglePosition is the default: one capital, one position at a time.
	BacktestExecutionModeSinglePosition BacktestExecutionModeVo = "singlePosition"
	// BacktestExecutionModeDcaAccumulation starts from nothing and only buys, out of recurring deposits.
	BacktestExecutionModeDcaAccumulation BacktestExecutionModeVo = "dcaAccumulation"
)

// BacktestSummaryFiguresVo holds the four figures a spot and a contract summary share, which is all walk-forward
// selection reads.
type BacktestSummaryFiguresVo struct {
	TotalReturnRate float64
	MaximumDrawdown float64
	// WinRate is nil when nothing closed.
	WinRate           *float64
	PositionOpenCount int
}

// NewBacktestSummaryFiguresVo reads the one summary present; an empty summary reads as all zero.
func NewBacktestSummaryFiguresVo(summaryDto ParameterSweepSummaryDto) BacktestSummaryFiguresVo {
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

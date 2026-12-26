package domains

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// DcaPerformanceDomain turns one account's cash flows and purchases, or a whole portfolio's added together, into the accumulation report.
type DcaPerformanceDomain struct {
	ledger         *CashFlowLedgerDomain
	completeMonths []backtest.ReplayMonthVo
	depositDtos    []backtest.DcaDepositDto
	orderDtos      []backtest.DcaOrderDto
}

func NewDcaPerformanceDomain(
	ledger *CashFlowLedgerDomain,
	completeMonths []backtest.ReplayMonthVo,
	depositDtos []backtest.DcaDepositDto,
	orderDtos []backtest.DcaOrderDto,
) DcaPerformanceDomain {
	return DcaPerformanceDomain{
		ledger:         ledger,
		completeMonths: completeMonths,
		depositDtos:    depositDtos,
		orderDtos:      orderDtos,
	}
}

// ToDto leaves the baseline comparison to the caller, since only a single symbol has one.
func (performanceDomain DcaPerformanceDomain) ToDto() backtest.DcaReportDto {
	reportDto := backtest.DcaReportDto{
		TotalDepositedCapital: performanceDomain.ledger.TotalDepositedCapital(),
		TimeWeightedReturn:    performanceDomain.ledger.TimeWeightedReturn(),
		MoneyWeightedReturn:   performanceDomain.ledger.MoneyWeightedReturn(),
		MonthlyStats:          make([]backtest.MonthlyStatDto, 0, len(performanceDomain.completeMonths)),
		Deposits:              performanceDomain.depositDtos,
		Orders:                performanceDomain.orderDtos,
	}

	gainingMonthCount := 0
	for _, month := range performanceDomain.completeMonths {
		monthlyStatDto := performanceDomain.ledger.MonthlyStatDto(month)
		boughtUnits := decimal.Zero
		for _, orderDto := range performanceDomain.orderDtos {
			if month.Holds(orderDto.Time) {
				monthlyStatDto.Deployed = monthlyStatDto.Deployed.Add(orderDto.Amount)
				boughtUnits = boughtUnits.Add(orderDto.Units)
			}
		}
		if boughtUnits.IsPositive() {
			monthlyStatDto.AverageEntryPrice = decimal.NewNullDecimal(monthlyStatDto.Deployed.Div(boughtUnits))
		}
		if monthlyStatDto.MonthlyReturnRate > 0 {
			gainingMonthCount++
		}
		reportDto.MonthlyStats = append(reportDto.MonthlyStats, monthlyStatDto)
	}
	if len(performanceDomain.completeMonths) > 0 {
		monthlyWinRate := float64(gainingMonthCount) / float64(len(performanceDomain.completeMonths))
		reportDto.MonthlyWinRate = &monthlyWinRate
	}

	return reportDto
}

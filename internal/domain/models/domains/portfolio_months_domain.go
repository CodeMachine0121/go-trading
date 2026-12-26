package domains

import (
	"slices"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// PortfolioMonthsDomain joins the complete months of every symbol: all cover the same requested stretch, but one may be missing some of a month's candles.
type PortfolioMonthsDomain struct {
	months []backtest.ReplayMonthVo
}

func NewPortfolioMonthsDomain() *PortfolioMonthsDomain {
	return &PortfolioMonthsDomain{months: make([]backtest.ReplayMonthVo, 0)}
}

func (monthsDomain *PortfolioMonthsDomain) Add(symbolMonths []backtest.ReplayMonthVo) {
	for _, symbolMonth := range symbolMonths {
		monthIndex := slices.IndexFunc(monthsDomain.months, func(month backtest.ReplayMonthVo) bool {
			return month.Month == symbolMonth.Month
		})
		if monthIndex < 0 {
			monthsDomain.months = append(monthsDomain.months, symbolMonth)
			continue
		}
		monthsDomain.months[monthIndex] = monthsDomain.months[monthIndex].Covering(symbolMonth)
	}
	slices.SortFunc(monthsDomain.months, func(one backtest.ReplayMonthVo, other backtest.ReplayMonthVo) int {
		return one.FirstOpenTime.Compare(other.FirstOpenTime)
	})
}

// Months are oldest first.
func (monthsDomain *PortfolioMonthsDomain) Months() []backtest.ReplayMonthVo {
	return monthsDomain.months
}

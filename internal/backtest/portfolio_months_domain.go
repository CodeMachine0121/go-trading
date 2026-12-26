package backtest

import (
	"slices"
)

// PortfolioMonthsDomain joins the complete months of every symbol: all cover the same requested stretch, but one may be missing some of a month's candles.
type PortfolioMonthsDomain struct {
	months []ReplayMonthVo
}

func NewPortfolioMonthsDomain() *PortfolioMonthsDomain {
	return &PortfolioMonthsDomain{months: make([]ReplayMonthVo, 0)}
}

func (monthsDomain *PortfolioMonthsDomain) Add(symbolMonths []ReplayMonthVo) {
	for _, symbolMonth := range symbolMonths {
		monthIndex := slices.IndexFunc(monthsDomain.months, func(month ReplayMonthVo) bool {
			return month.Month == symbolMonth.Month
		})
		if monthIndex < 0 {
			monthsDomain.months = append(monthsDomain.months, symbolMonth)
			continue
		}
		monthsDomain.months[monthIndex] = monthsDomain.months[monthIndex].Covering(symbolMonth)
	}
	slices.SortFunc(monthsDomain.months, func(one ReplayMonthVo, other ReplayMonthVo) int {
		return one.FirstOpenTime.Compare(other.FirstOpenTime)
	})
}

// Months are oldest first.
func (monthsDomain *PortfolioMonthsDomain) Months() []ReplayMonthVo {
	return monthsDomain.months
}

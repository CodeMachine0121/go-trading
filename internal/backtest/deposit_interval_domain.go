package backtest

import (
	"fmt"
	"strings"
	"time"
)

// DepositIntervalDomain cuts the calendar into deposit periods; every date it takes and gives is a UTC midnight standing for a market's own date.
type DepositIntervalDomain struct {
	value DepositIntervalVo
}

// NewDepositIntervalDomain defaults an empty declaration to monthly.
func NewDepositIntervalDomain(declared string) (DepositIntervalDomain, error) {
	switch normalizedDeclaration := strings.TrimSpace(declared); {
	case normalizedDeclaration == "", strings.EqualFold(normalizedDeclaration, string(DepositIntervalMonthly)):
		return DepositIntervalDomain{value: DepositIntervalMonthly}, nil
	case strings.EqualFold(normalizedDeclaration, string(DepositIntervalWeekly)):
		return DepositIntervalDomain{value: DepositIntervalWeekly}, nil
	}

	return DepositIntervalDomain{}, fmt.Errorf("入金週期只能是 %s（每月）或 %s（每週）",
		DepositIntervalMonthly, DepositIntervalWeekly)
}

func (depositIntervalDomain DepositIntervalDomain) PeriodStartOf(date time.Time) time.Time {
	if depositIntervalDomain.value == DepositIntervalWeekly {
		daysSinceMonday := (int(date.Weekday()) + 6) % 7

		return date.AddDate(0, 0, -daysSinceMonday)
	}

	return time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// PeriodEndOf is the first date of the period after the one starting on periodStart.
func (depositIntervalDomain DepositIntervalDomain) PeriodEndOf(periodStart time.Time) time.Time {
	if depositIntervalDomain.value == DepositIntervalWeekly {
		return periodStart.AddDate(0, 0, 7)
	}

	return periodStart.AddDate(0, 1, 0)
}

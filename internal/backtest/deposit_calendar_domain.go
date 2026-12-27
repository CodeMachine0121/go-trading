package backtest

import (
	"fmt"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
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

// DepositPeriodCalendarDomain places every replayed candle in its deposit period, by the market's own dates; trading days are simply the dates that have candles.
type DepositPeriodCalendarDomain struct {
	places         []candlePeriodPlace
	completeMonths []ReplayMonthVo
}

type candlePeriodPlace struct {
	receivesDeposit bool
	forcesPurchase  bool
	continuesPeriod bool
}

// NewDepositPeriodCalendarDomain judges the requested stretch by date rather than time of day, so an end at midnight on 31 December still covers December.
func NewDepositPeriodCalendarDomain(
	plan DcaPlanDomain, market market.MarketDomain, candleOpenTimes []time.Time, startTime time.Time, endTime time.Time,
) DepositPeriodCalendarDomain {
	candleDates := make([]time.Time, 0, len(candleOpenTimes))
	for _, candleOpenTime := range candleOpenTimes {
		candleDates = append(candleDates, market.CalendarDateOf(candleOpenTime))
	}
	// Dates after the requested end are never replayed, so a period still holding a session there is unfinished.
	firstDateAfterStretch := market.CalendarDateOf(endTime).AddDate(0, 0, 1)

	places := make([]candlePeriodPlace, len(candleOpenTimes))
	for firstIndex, nextIndex := 0, 0; firstIndex < len(candleDates); firstIndex = nextIndex {
		periodStart := plan.depositInterval.PeriodStartOf(candleDates[firstIndex])
		periodEnd := plan.depositInterval.PeriodEndOf(periodStart)
		lastIndexPerTradingDay := make([]int, 0)
		for ; nextIndex < len(candleDates) && candleDates[nextIndex].Before(periodEnd); nextIndex++ {
			places[nextIndex].continuesPeriod = true
			if nextIndex > firstIndex && candleDates[nextIndex].Equal(candleDates[nextIndex-1]) {
				lastIndexPerTradingDay[len(lastIndexPerTradingDay)-1] = nextIndex
				continue
			}
			lastIndexPerTradingDay = append(lastIndexPerTradingDay, nextIndex)
		}
		places[firstIndex].receivesDeposit = true
		places[nextIndex-1].continuesPeriod = false

		if plan.forcedPurchaseDayCount > 0 && !market.HoldsSessionBetween(firstDateAfterStretch, periodEnd) {
			decidingDay := max(0, len(lastIndexPerTradingDay)-plan.forcedPurchaseDayCount)
			places[lastIndexPerTradingDay[decidingDay]].forcesPurchase = true
		}
	}

	monthly := DepositIntervalDomain{value: DepositIntervalMonthly}
	startDate := market.CalendarDateOf(startTime)
	completeMonths := make([]ReplayMonthVo, 0)
	for candleIndex, candleDate := range candleDates {
		monthStart := monthly.PeriodStartOf(candleDate)
		if market.HoldsSessionBetween(monthStart, startDate) ||
			market.HoldsSessionBetween(firstDateAfterStretch, monthly.PeriodEndOf(monthStart)) {
			continue
		}
		month := monthStart.Format("2006-01")
		if len(completeMonths) == 0 || completeMonths[len(completeMonths)-1].Month != month {
			completeMonths = append(completeMonths,
				ReplayMonthVo{Month: month, FirstOpenTime: candleOpenTimes[candleIndex]})
		}
		completeMonths[len(completeMonths)-1].LastOpenTime = candleOpenTimes[candleIndex]
	}

	return DepositPeriodCalendarDomain{places: places, completeMonths: completeMonths}
}

func (calendarDomain DepositPeriodCalendarDomain) ReceivesDepositAt(candleIndex int) bool {
	return calendarDomain.places[candleIndex].receivesDeposit
}

// ForcesPurchaseAfter reports that whatever is left of the period's budget has to be spent once this candle is over, and that the next candle still belongs to the period.
func (calendarDomain DepositPeriodCalendarDomain) ForcesPurchaseAfter(candleIndex int) bool {
	place := calendarDomain.places[candleIndex]

	return place.forcesPurchase && place.continuesPeriod
}

// ForcesPurchaseAtClose reports the same on the period's last candle, whose close is the last price the period has.
func (calendarDomain DepositPeriodCalendarDomain) ForcesPurchaseAtClose(candleIndex int) bool {
	place := calendarDomain.places[candleIndex]

	return place.forcesPurchase && !place.continuesPeriod
}

// CompleteMonths are the calendar months the requested stretch covers whole, oldest first, whatever the deposit interval.
func (calendarDomain DepositPeriodCalendarDomain) CompleteMonths() []ReplayMonthVo {
	return calendarDomain.completeMonths
}

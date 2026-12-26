package domains

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// DepositPeriodCalendarDomain places every replayed candle in its deposit period, by the market's own dates; trading days are simply the dates that have candles.
type DepositPeriodCalendarDomain struct {
	places         []candlePeriodPlace
	completeMonths []backtest.ReplayMonthVo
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

	monthly := DepositIntervalDomain{value: backtest.DepositIntervalMonthly}
	startDate := market.CalendarDateOf(startTime)
	completeMonths := make([]backtest.ReplayMonthVo, 0)
	for candleIndex, candleDate := range candleDates {
		monthStart := monthly.PeriodStartOf(candleDate)
		if market.HoldsSessionBetween(monthStart, startDate) ||
			market.HoldsSessionBetween(firstDateAfterStretch, monthly.PeriodEndOf(monthStart)) {
			continue
		}
		month := monthStart.Format("2006-01")
		if len(completeMonths) == 0 || completeMonths[len(completeMonths)-1].Month != month {
			completeMonths = append(completeMonths,
				backtest.ReplayMonthVo{Month: month, FirstOpenTime: candleOpenTimes[candleIndex]})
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
func (calendarDomain DepositPeriodCalendarDomain) CompleteMonths() []backtest.ReplayMonthVo {
	return calendarDomain.completeMonths
}

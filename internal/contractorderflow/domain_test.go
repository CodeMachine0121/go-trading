package contractorderflow

import (
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

var orderFlowMorning = time.Date(2026, 10, 13, 9, 0, 0, 0, time.UTC)

func orderFlowStep(t *testing.T, width float64) OrderFlowPriceStepDomain {
	t.Helper()

	priceStep, err := NewOrderFlowPriceStepDomain(width)
	require.NoError(t, err)

	return priceStep
}

var orderFlowIntervals = map[string]time.Duration{"1m": time.Minute, "1h": time.Hour, "1d": 24 * time.Hour}

// orderFlowBars are finished bars of one contract, side by side.
type orderFlowBars struct {
	interval time.Duration
	bars     []contractkcandle.ContractKCandleVo
}

// orderFlowBarsHolding are the bars at the given interval that hold every minute from first to last (inclusive).
func orderFlowBarsHolding(interval string, first time.Time, last time.Time) orderFlowBars {
	held := orderFlowBars{interval: orderFlowIntervals[interval]}
	for openTime := first.Truncate(held.interval); !openTime.After(last); openTime = openTime.Add(held.interval) {
		held.bars = append(held.bars, contractkcandle.ContractKCandleVo{
			KCandleVo: kcandle.KCandleVo{Symbol: "BTCUSDT", OpenTimeUnixSeconds: openTime.Unix()},
		})
	}

	return held
}

// reach is from the first bar's open to the last bar's close.
func (o orderFlowBars) reach(priceStep OrderFlowPriceStepDomain) (OrderFlowReachDomain, error) {
	start := time.Unix(o.bars[0].OpenTimeUnixSeconds, 0).UTC()

	return NewOrderFlowReachDomain(
		"BTCUSDT", priceStep, o.interval, start, start.Add(time.Duration(len(o.bars))*o.interval))
}

type orderFlowTrade struct {
	at       time.Time
	price    string
	quantity float64
	buyer    bool
}

// gatheredDay tallies the trades into one whole UTC day, the way a day's archive arrives.
func gatheredDay(
	t *testing.T, priceStep OrderFlowPriceStepDomain, day time.Time, trades ...orderFlowTrade,
) ContractOrderFlowDayDomain {
	t.Helper()

	ledger := NewOrderFlowMinuteLedgerDomain(priceStep)
	for _, trade := range trades {
		ledger.Record(ContractAggregatedTradeVo{
			Price: decimal.RequireFromString(trade.price), Quantity: trade.quantity,
			TradeCount: 1, TradeTime: trade.at, BuyerIsTaker: trade.buyer,
		})
	}

	dayStart := day.Truncate(24 * time.Hour)

	return NewContractOrderFlowDayDomain(priceStep, dayStart).Extending(ledger, dayStart.Add(24*time.Hour))
}

func footprintsOf(
	t *testing.T, held orderFlowBars, priceStep OrderFlowPriceStepDomain,
	days ...ContractOrderFlowDayDomain,
) []contractkcandle.OrderFlowFootprintVo {
	t.Helper()

	reach, err := held.reach(priceStep)
	require.NoError(t, err)
	bars, err := reach.Footprinting(held.bars, days)
	require.NoError(t, err)

	footprints := make([]contractkcandle.OrderFlowFootprintVo, 0, len(bars))
	for _, bar := range bars {
		footprints = append(footprints, bar.Footprint)
	}

	return footprints
}

func TestContractOrderFlowDayDomain_AMinuteIsTalliedByPriceLevel(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	held := orderFlowBarsHolding("1m", orderFlowMorning, orderFlowMorning)
	day := gatheredDay(t, priceStep, orderFlowMorning,
		orderFlowTrade{at: orderFlowMorning.Add(5 * time.Second), price: "84157", quantity: 2, buyer: true},
		orderFlowTrade{at: orderFlowMorning.Add(10 * time.Second), price: "84151", quantity: 1, buyer: false},
		orderFlowTrade{at: orderFlowMorning.Add(20 * time.Second), price: "84163", quantity: 3, buyer: true},
	)

	footprints := footprintsOf(t, held, priceStep, day)

	assert.Equal(t, []contractkcandle.OrderFlowFootprintVo{{
		PriceStep: 10,
		Levels: []contractkcandle.OrderFlowPriceLevelVo{
			{Price: 84150, BuyVolume: 2, SellVolume: 1, TradeCount: 2},
			{Price: 84160, BuyVolume: 3, SellVolume: 0, TradeCount: 1},
		},
		Delta:          4,
		PointOfControl: 84150,
	}}, footprints)
}

func TestContractOrderFlowDayDomain_ATradeOnTheCloseBelongsToTheNextBar(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	held := orderFlowBarsHolding("1m", orderFlowMorning, orderFlowMorning.Add(time.Minute))
	day := gatheredDay(t, priceStep, orderFlowMorning,
		orderFlowTrade{at: orderFlowMorning.Add(time.Minute), price: "84157", quantity: 2, buyer: true},
	)

	footprints := footprintsOf(t, held, priceStep, day)

	require.Len(t, footprints, 2)
	assert.Empty(t, footprints[0].Levels, "09:00 那一格沒有這筆成交")
	assert.Equal(t, []contractkcandle.OrderFlowPriceLevelVo{{Price: 84150, BuyVolume: 2, TradeCount: 1}}, footprints[1].Levels)
}

func TestContractOrderFlowDayDomain_ACoarserBarAddsTheSameLevelAcrossItsMinutes(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	held := orderFlowBarsHolding("1h", orderFlowMorning, orderFlowMorning.Add(59*time.Minute))
	day := gatheredDay(t, priceStep, orderFlowMorning,
		orderFlowTrade{at: orderFlowMorning, price: "84150", quantity: 2, buyer: true},
		orderFlowTrade{at: orderFlowMorning.Add(30 * time.Minute), price: "84155", quantity: 2, buyer: true},
	)

	footprints := footprintsOf(t, held, priceStep, day)

	require.Len(t, footprints, 1)
	assert.Equal(t, []contractkcandle.OrderFlowPriceLevelVo{{Price: 84150, BuyVolume: 4, TradeCount: 2}}, footprints[0].Levels)
}

func TestContractOrderFlowDayDomain_ABarWithNoTradesHasAnEmptyFootprintAtThisRunsStep(t *testing.T) {
	priceStep := orderFlowStep(t, 25)
	held := orderFlowBarsHolding("1m", orderFlowMorning, orderFlowMorning)

	footprints := footprintsOf(t, held, priceStep, gatheredDay(t, priceStep, orderFlowMorning))

	require.Len(t, footprints, 1)
	assert.Empty(t, footprints[0].Levels)
	assert.Equal(t, 0.0, footprints[0].Delta)
	assert.Equal(t, 0.0, footprints[0].PointOfControl)
	assert.Equal(t, 25.0, footprints[0].PriceStep)
}

func TestContractOrderFlowDayDomain_ThePointOfControlIsTheBusiestLevel(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	held := orderFlowBarsHolding("1m", orderFlowMorning, orderFlowMorning)
	day := gatheredDay(t, priceStep, orderFlowMorning,
		orderFlowTrade{at: orderFlowMorning, price: "100", quantity: 1, buyer: true},
		orderFlowTrade{at: orderFlowMorning, price: "110", quantity: 5, buyer: false},
		orderFlowTrade{at: orderFlowMorning, price: "120", quantity: 2, buyer: true},
	)

	footprints := footprintsOf(t, held, priceStep, day)

	assert.Equal(t, 110.0, footprints[0].PointOfControl)
	assert.Equal(t, -2.0, footprints[0].Delta)
}

func TestContractOrderFlowDayDomain_DaysMayBeGivenInAnyOrder(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	lateNight := time.Date(2026, 10, 12, 23, 59, 0, 0, time.UTC)
	held := orderFlowBarsHolding("1m", lateNight, lateNight.Add(time.Minute))
	firstDay := gatheredDay(t, priceStep, lateNight, orderFlowTrade{at: lateNight, price: "100", quantity: 1, buyer: true})
	secondDay := gatheredDay(t, priceStep, lateNight.Add(time.Minute),
		orderFlowTrade{at: lateNight.Add(time.Minute), price: "200", quantity: 1, buyer: true})

	footprints := footprintsOf(t, held, priceStep, secondDay, firstDay)

	require.Len(t, footprints, 2)
	assert.Equal(t, 100.0, footprints[0].Levels[0].Price)
	assert.Equal(t, 200.0, footprints[1].Levels[0].Price)
}

// tradesAtLevels puts one trade on each of that many consecutive levels within one minute.
func tradesAtLevels(minute time.Time, levelCount int) []orderFlowTrade {
	trades := make([]orderFlowTrade, 0, levelCount)
	for level := range levelCount {
		trades = append(trades, orderFlowTrade{at: minute, price: fmt.Sprint(level), quantity: 1, buyer: true})
	}

	return trades
}

func TestOrderFlowReachDomain_ABarMayHoldAThousandLevelsButNoMore(t *testing.T) {
	priceStep := orderFlowStep(t, 1)
	held := orderFlowBarsHolding("1m", orderFlowMorning, orderFlowMorning)
	reach, err := held.reach(priceStep)
	require.NoError(t, err)

	_, thousandError := reach.Footprinting(held.bars,
		[]ContractOrderFlowDayDomain{gatheredDay(t, priceStep, orderFlowMorning, tradesAtLevels(orderFlowMorning, 1000)...)})
	_, overError := reach.Footprinting(held.bars,
		[]ContractOrderFlowDayDomain{gatheredDay(t, priceStep, orderFlowMorning, tradesAtLevels(orderFlowMorning, 1001)...)})

	assert.NoError(t, thousandError)
	require.ErrorIs(t, overError, ErrContractOrderFlowRefused)
	assert.Contains(t, overError.Error(), "訂單流價位寬度太細，一格至多 1000 個價位")
}

func TestOrderFlowReachDomain_ARunMayHoldTwoMillionLevelsButNoMore(t *testing.T) {
	priceStep := orderFlowStep(t, 1)
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	// Two thousand full minutes make exactly two million levels; one more trade in the next minute is one too many.
	trades := make([]orderFlowTrade, 0, 2_000_001)
	for minute := range 2000 {
		trades = append(trades, tradesAtLevels(start.Add(time.Duration(minute)*time.Minute), 1000)...)
	}
	exactly := gatheredDays(t, priceStep, start, trades...)
	oneMore := gatheredDays(t, priceStep, start,
		append(trades, orderFlowTrade{at: start.Add(2000 * time.Minute), price: "1", quantity: 1, buyer: true})...)

	exactBars := orderFlowBarsHolding("1m", start, start.Add(1999*time.Minute))
	exactReach, _ := exactBars.reach(priceStep)
	_, exactError := exactReach.Footprinting(exactBars.bars, exactly)
	overBars := orderFlowBarsHolding("1m", start, start.Add(2000*time.Minute))
	overReach, _ := overBars.reach(priceStep)
	_, overError := overReach.Footprinting(overBars.bars, oneMore)

	assert.NoError(t, exactError)
	require.ErrorIs(t, overError, ErrContractOrderFlowRefused)
	assert.Contains(t, overError.Error(), "一次至多 2000000 個價位")
}

// gatheredDays tallies trades spanning several days into one whole day each.
func gatheredDays(
	t *testing.T, priceStep OrderFlowPriceStepDomain, start time.Time, trades ...orderFlowTrade,
) []ContractOrderFlowDayDomain {
	t.Helper()

	ledger := NewOrderFlowMinuteLedgerDomain(priceStep)
	for _, trade := range trades {
		ledger.Record(ContractAggregatedTradeVo{
			Price: decimal.RequireFromString(trade.price), Quantity: trade.quantity,
			TradeCount: 1, TradeTime: trade.at, BuyerIsTaker: trade.buyer,
		})
	}

	days := make([]ContractOrderFlowDayDomain, 0, 3)
	for day := start.Truncate(24 * time.Hour); day.Before(start.Add(72 * time.Hour)); day = day.Add(24 * time.Hour) {
		days = append(days, NewContractOrderFlowDayDomain(priceStep, day).Extending(ledger, day.Add(24*time.Hour)))
	}

	return days
}

func TestOrderFlowReachDomain_ReachesThirtyOneCalendarDaysButNoMore(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	// From 00:00 on the 1st to the close of the last bar at 24:00 on the 31st is thirty-one days.
	first := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	thirtyOne := orderFlowBarsHolding("1d", first, time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC))
	thirtyTwo := orderFlowBarsHolding("1d", first, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))

	reach, thirtyOneError := thirtyOne.reach(priceStep)
	_, thirtyTwoError := thirtyTwo.reach(priceStep)

	require.NoError(t, thirtyOneError)
	assert.Len(t, reach.Days(), 31)
	require.ErrorIs(t, thirtyTwoError, ErrContractOrderFlowRefused)
	assert.Contains(t, thirtyTwoError.Error(), "訂單流一次至多涵蓋 31 天")
}

func TestOrderFlowReachDomain_AReachSpansTheDaysItsBarsTouch(t *testing.T) {
	lateNight := time.Date(2026, 10, 12, 23, 30, 0, 0, time.UTC)
	held := orderFlowBarsHolding("1h", lateNight.Add(-30*time.Minute), lateNight.Add(89*time.Minute))

	reach, err := held.reach(orderFlowStep(t, 10))

	require.NoError(t, err)
	assert.Equal(t, []time.Time{
		time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC),
	}, reach.Days())
	assert.Equal(t, time.Date(2026, 10, 13, 1, 0, 0, 0, time.UTC), reach.End())
}

func TestContractOrderFlowDayDomain_ADayGrowsOnlyByTheMinutesItDidNotHave(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	firstLedger := NewOrderFlowMinuteLedgerDomain(priceStep)
	firstLedger.Record(ContractAggregatedTradeVo{Price: decimal.NewFromInt(100), Quantity: 1, TradeCount: 1, TradeTime: orderFlowMorning, BuyerIsTaker: true})
	day := NewContractOrderFlowDayDomain(priceStep, orderFlowMorning).Extending(firstLedger, orderFlowMorning.Add(time.Minute))

	secondLedger := NewOrderFlowMinuteLedgerDomain(priceStep)
	// The first minute is already held, so a second account of it is ignored.
	secondLedger.Record(ContractAggregatedTradeVo{Price: decimal.NewFromInt(100), Quantity: 9, TradeCount: 1, TradeTime: orderFlowMorning, BuyerIsTaker: true})
	secondLedger.Record(ContractAggregatedTradeVo{Price: decimal.NewFromInt(100), Quantity: 1, TradeCount: 1, TradeTime: orderFlowMorning.Add(time.Minute), BuyerIsTaker: false})
	extended := day.Extending(secondLedger, orderFlowMorning.Add(2*time.Minute))

	held := orderFlowBarsHolding("1m", orderFlowMorning, orderFlowMorning.Add(time.Minute))
	footprints := footprintsOf(t, held, priceStep, extended)

	assert.False(t, day.Covers(orderFlowMorning.Add(2*time.Minute)))
	assert.True(t, extended.Covers(orderFlowMorning.Add(2*time.Minute)))
	assert.Equal(t, 1.0, footprints[0].Levels[0].BuyVolume)
	assert.Equal(t, 1.0, footprints[1].Levels[0].SellVolume)
}

func TestContractOrderFlowDayDomain_AWholeDayCoversAnyMomentAfterIt(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	day := gatheredDay(t, priceStep, orderFlowMorning)

	assert.True(t, day.Covers(orderFlowMorning.Add(72*time.Hour)))
	assert.Equal(t, time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC), day.CoveredUntil())
	assert.Equal(t, time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC), day.DayStart())
}

func TestOrderFlowMinuteLedgerDomain_AnInterruptedFetchTrustsOnlyTheMinutesBeforeItsLatestTrade(t *testing.T) {
	ledger := NewOrderFlowMinuteLedgerDomain(orderFlowStep(t, 10))
	ledger.Record(ContractAggregatedTradeVo{Price: decimal.NewFromInt(100), Quantity: 1, TradeTime: orderFlowMorning.Add(3*time.Minute + 59*time.Second)})

	assert.Equal(t, orderFlowMorning.Add(3*time.Minute), ledger.CompleteUntil(orderFlowMorning))
	assert.Equal(t, orderFlowMorning.Add(5*time.Minute), ledger.CompleteUntil(orderFlowMorning.Add(5*time.Minute)),
		"沒有比起點更新的成交時，可信到起點為止")
}

func TestContractOrderFlowDayDomain_ARememberedDayGrowsInSizeWithWhatItHolds(t *testing.T) {
	priceStep := orderFlowStep(t, 1)
	empty := gatheredDay(t, priceStep, orderFlowMorning)
	busy := gatheredDay(t, priceStep, orderFlowMorning, tradesAtLevels(orderFlowMorning, 100)...)

	assert.Greater(t, busy.EstimatedBytes(), empty.EstimatedBytes()+100*16)
}

func TestContractOrderFlowDayDomain_ARecordFoldingSeveralFillsCountsThemAll(t *testing.T) {
	priceStep := orderFlowStep(t, 10)
	ledger := NewOrderFlowMinuteLedgerDomain(priceStep)
	ledger.Record(ContractAggregatedTradeVo{Price: decimal.NewFromInt(100), Quantity: 1, TradeCount: 3, TradeTime: orderFlowMorning, BuyerIsTaker: true})
	day := NewContractOrderFlowDayDomain(priceStep, orderFlowMorning).Extending(ledger, orderFlowMorning.Add(time.Minute))

	footprints := footprintsOf(t, orderFlowBarsHolding("1m", orderFlowMorning, orderFlowMorning), priceStep, day)

	assert.Equal(t, int64(3), footprints[0].Levels[0].TradeCount)
}

func TestOrderFlowPriceStepDomain_Levels(t *testing.T) {
	testCases := []struct {
		name          string
		priceStep     float64
		price         string
		expectedPrice float64
	}{
		{name: "往下取到寬度的整數倍", priceStep: 10, price: "84157", expectedPrice: 84150},
		{name: "正好在邊界上屬於那一個價位", priceStep: 10, price: "84160", expectedPrice: 84160},
		{name: "小數寬度的邊界不被浮點誤差推到下一格", priceStep: 0.1, price: "0.3", expectedPrice: 0.3},
		{name: "邊界下一點點屬於下面那一格", priceStep: 0.1, price: "0.2999", expectedPrice: 0.2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			priceStep, err := NewOrderFlowPriceStepDomain(testCase.priceStep)
			require.NoError(t, err)

			level := priceStep.LevelOf(decimal.RequireFromString(testCase.price))

			assert.Equal(t, testCase.expectedPrice, priceStep.PriceOf(level))
		})
	}
}

func TestOrderFlowPriceStepDomain_StepsWithTheSameWidthShareAKey(t *testing.T) {
	ten, _ := NewOrderFlowPriceStepDomain(10)
	alsoTen, _ := NewOrderFlowPriceStepDomain(10.0)
	twentyFive, _ := NewOrderFlowPriceStepDomain(25)

	assert.Equal(t, ten.Key(), alsoTen.Key())
	assert.NotEqual(t, ten.Key(), twentyFive.Key())
}

func TestOrderFlowPriceStepDomain_IsNoFinerThanEightDecimals(t *testing.T) {
	_, finestError := NewOrderFlowPriceStepDomain(0.00000001)
	_, tooFineError := NewOrderFlowPriceStepDomain(0.000000009)

	assert.NoError(t, finestError)
	require.Error(t, tooFineError)
	assert.Contains(t, tooFineError.Error(), "是訂單流價位寬度，至少 0.00000001")
}

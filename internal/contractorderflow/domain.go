package contractorderflow

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
)

// ErrContractOrderFlowRefused is a request for order flow that can never be met as asked (too long a stretch, too many price levels); retrying the same thing will not help.
var ErrContractOrderFlowRefused = errors.New("contract order flow refused")

// ErrContractOrderFlowUnavailable means the venue's trade history could not be read; trying again later may work.
var ErrContractOrderFlowUnavailable = errors.New("讀不到訂單流")

// ErrContractOrderFlowNotReady means the order flow was not gathered within the time allowed; what was gathered is kept, so a later attempt continues from there.
var ErrContractOrderFlowNotReady = errors.New("訂單流還沒備齊")

// orderFlowDayLength is one UTC calendar day, the unit the venue's archive is published in.
const orderFlowDayLength = 24 * time.Hour

// Estimated in-memory footprint used to keep remembered order flow within its budget.
const (
	orderFlowLevelBytes  = 32
	orderFlowMinuteBytes = 48
	orderFlowDayBytes    = 128
)

// ContractOrderFlowDayDomain is one symbol's trades for one UTC day, tallied by minute at one price step, as far as they have been gathered; it never changes, so remembered days are shared safely and extending one yields a new value.
type ContractOrderFlowDayDomain struct {
	priceStep OrderFlowPriceStepDomain
	dayStart  time.Time
	// coveredUntil is exclusive: every minute before it is whole.
	coveredUntil time.Time
	// minutes are oldest first and hold only minutes that traded.
	minutes []orderFlowMinute
}

// orderFlowMinute holds one minute's traded levels, lowest first.
type orderFlowMinute struct {
	openUnix int64
	levels   []orderFlowLevel
}

type orderFlowLevel struct {
	level int64
	orderFlowTally
}

// NewContractOrderFlowDayDomain is a day nothing has been gathered for yet.
func NewContractOrderFlowDayDomain(priceStep OrderFlowPriceStepDomain, day time.Time) ContractOrderFlowDayDomain {
	dayStart := day.UTC().Truncate(orderFlowDayLength)

	return ContractOrderFlowDayDomain{priceStep: priceStep, dayStart: dayStart, coveredUntil: dayStart}
}

// Extending adds the ledger's whole minutes from where this day stopped up to coveredUntil (capped at the day's end); minutes already held are never replaced.
func (dayDomain ContractOrderFlowDayDomain) Extending(
	ledger *OrderFlowMinuteLedgerDomain, coveredUntil time.Time,
) ContractOrderFlowDayDomain {
	newCoveredUntil := dayDomain.NeededUntil(coveredUntil)
	if !newCoveredUntil.After(dayDomain.coveredUntil) {
		return dayDomain
	}

	addedMinutes := make([]orderFlowMinute, 0, len(ledger.tallies))
	for minuteOpen, tallies := range ledger.tallies {
		if minuteOpen < dayDomain.coveredUntil.Unix() || minuteOpen >= newCoveredUntil.Unix() {
			continue
		}

		levels := make([]orderFlowLevel, 0, len(tallies))
		for level, tally := range tallies {
			levels = append(levels, orderFlowLevel{level: level, orderFlowTally: *tally})
		}
		slices.SortFunc(levels, func(former, latter orderFlowLevel) int {
			return cmp.Compare(former.level, latter.level)
		})
		addedMinutes = append(addedMinutes, orderFlowMinute{openUnix: minuteOpen, levels: levels})
	}
	slices.SortFunc(addedMinutes, func(former, latter orderFlowMinute) int {
		return cmp.Compare(former.openUnix, latter.openUnix)
	})

	extended := dayDomain
	extended.minutes = append(slices.Clip(dayDomain.minutes), addedMinutes...)
	extended.coveredUntil = newCoveredUntil

	return extended
}

// ReadsFromArchive is true for a day that has ended and has nothing gathered yet; a day already partly read live carries on live, so its minutes never come from two sources.
func (dayDomain ContractOrderFlowDayDomain) ReadsFromArchive(now time.Time) bool {
	return dayDomain.dayStart.Before(now.UTC().Truncate(orderFlowDayLength)) && !dayDomain.coveredUntil.After(dayDomain.dayStart)
}

// ArchiveMayStillBeComing is true only for yesterday: the venue publishes a day's archive about a day late, so a missing file then is expected and the day is read live instead; older missing files are a failure.
func (dayDomain ContractOrderFlowDayDomain) ArchiveMayStillBeComing(now time.Time) bool {
	return !dayDomain.dayStart.Before(now.UTC().Truncate(orderFlowDayLength).Add(-orderFlowDayLength))
}

// Covers reports whether every minute up to until (or the whole day, if until is later) is held.
func (dayDomain ContractOrderFlowDayDomain) Covers(until time.Time) bool {
	return !dayDomain.coveredUntil.Before(dayDomain.NeededUntil(until))
}

func (dayDomain ContractOrderFlowDayDomain) CoveredUntil() time.Time {
	return dayDomain.coveredUntil
}

func (dayDomain ContractOrderFlowDayDomain) PriceStep() OrderFlowPriceStepDomain {
	return dayDomain.priceStep
}

func (dayDomain ContractOrderFlowDayDomain) DayStart() time.Time {
	return dayDomain.dayStart
}

// EstimatedBytes approximates the memory this day holds, for the remembered order flow's budget.
func (dayDomain ContractOrderFlowDayDomain) EstimatedBytes() int64 {
	estimatedBytes := int64(orderFlowDayBytes)
	for _, minute := range dayDomain.minutes {
		estimatedBytes += orderFlowMinuteBytes + int64(len(minute.levels))*orderFlowLevelBytes
	}

	return estimatedBytes
}

// NeededUntil keeps a moment inside this day: how far into the day a reach ending then needs trades, since a day never holds minutes of the next.
func (dayDomain ContractOrderFlowDayDomain) NeededUntil(moment time.Time) time.Time {
	dayEnd := dayDomain.dayStart.Add(orderFlowDayLength)
	if moment.After(dayEnd) {
		return dayEnd
	}

	return moment.UTC()
}

// OrderFlowMinuteLedgerDomain tallies trades, arriving oldest first, into minute × price level; it only grows while one fetch streams through it, then hands its minutes to a ContractOrderFlowDayDomain.
type OrderFlowMinuteLedgerDomain struct {
	priceStep OrderFlowPriceStepDomain
	// tallies is minute open (Unix seconds) → level → tally.
	tallies         map[int64]orderFlowTallies
	latestTradeTime time.Time
}

// orderFlowTally is what traded at one level in one stretch of time.
type orderFlowTally struct {
	buyVolume  float64
	sellVolume float64
	tradeCount int64
}

// orderFlowTallies is what traded in one stretch of time, by price level.
type orderFlowTallies map[int64]*orderFlowTally

// at is the level's tally, started empty when nothing traded there yet.
func (tallies orderFlowTallies) at(level int64) *orderFlowTally {
	tally, hasLevel := tallies[level]
	if !hasLevel {
		tally = &orderFlowTally{}
		tallies[level] = tally
	}

	return tally
}

// footprint lists the levels lowest first; the busiest is kept on the lower level when two tie.
func (tallies orderFlowTallies) footprint(priceStep OrderFlowPriceStepDomain) contractkcandle.OrderFlowFootprintVo {
	footprint := contractkcandle.OrderFlowFootprintVo{
		PriceStep: priceStep.Value(),
		Levels:    make([]contractkcandle.OrderFlowPriceLevelVo, 0, len(tallies)),
	}
	busiestVolume := 0.0
	for _, level := range slices.Sorted(maps.Keys(tallies)) {
		tally := tallies[level]
		price := priceStep.PriceOf(level)
		footprint.Levels = append(footprint.Levels, contractkcandle.OrderFlowPriceLevelVo{
			Price:      price,
			BuyVolume:  tally.buyVolume,
			SellVolume: tally.sellVolume,
			TradeCount: tally.tradeCount,
		})
		footprint.Delta += tally.buyVolume - tally.sellVolume
		if levelVolume := tally.buyVolume + tally.sellVolume; levelVolume > busiestVolume {
			busiestVolume = levelVolume
			footprint.PointOfControl = price
		}
	}

	return footprint
}

func NewOrderFlowMinuteLedgerDomain(priceStep OrderFlowPriceStepDomain) *OrderFlowMinuteLedgerDomain {
	return &OrderFlowMinuteLedgerDomain{
		priceStep: priceStep,
		tallies:   map[int64]orderFlowTallies{},
	}
}

// Record files a trade under the minute it happened in (a trade at 09:01:00.000 opens 09:01) and the level its price rounds down to.
func (ledgerDomain *OrderFlowMinuteLedgerDomain) Record(trade ContractAggregatedTradeVo) {
	tradeTime := trade.TradeTime.UTC()
	minuteOpen := tradeTime.Truncate(time.Minute).Unix()
	levels, hasMinute := ledgerDomain.tallies[minuteOpen]
	if !hasMinute {
		levels = orderFlowTallies{}
		ledgerDomain.tallies[minuteOpen] = levels
	}

	tally := levels.at(ledgerDomain.priceStep.LevelOf(trade.Price))
	if trade.BuyerIsTaker {
		tally.buyVolume += trade.Quantity
	} else {
		tally.sellVolume += trade.Quantity
	}
	tally.tradeCount += max(trade.TradeCount, 1)

	if tradeTime.After(ledgerDomain.latestTradeTime) {
		ledgerDomain.latestTradeTime = tradeTime
	}
}

// CompleteUntil is how far an interrupted fetch can be trusted: trades arrive oldest first, so every minute before the latest trade's minute is whole, and that minute may not be. Without trades it is the given start.
func (ledgerDomain *OrderFlowMinuteLedgerDomain) CompleteUntil(start time.Time) time.Time {
	latestMinute := ledgerDomain.latestTradeTime.Truncate(time.Minute)
	if latestMinute.After(start) {
		return latestMinute
	}

	return start
}

// orderFlowMinimumPriceStep is the finest width allowed: the venue quotes no contract finer than eight decimals, and a finer step would push a price's level index past what an int64 holds.
var orderFlowMinimumPriceStep = decimal.New(1, -8)

// OrderFlowPriceStepDomain is how wide one footprint price level is; it works in decimals so a price on a level boundary (0.3 at width 0.1) lands on that level rather than the one below.
type OrderFlowPriceStepDomain struct {
	step decimal.Decimal
}

// NewOrderFlowPriceStepDomain keeps the shortest decimal that reads back as the float, so 0.1 is exactly one tenth.
func NewOrderFlowPriceStepDomain(value float64) (OrderFlowPriceStepDomain, error) {
	step := decimal.NewFromFloat(value)
	if !step.IsPositive() {
		return OrderFlowPriceStepDomain{}, errors.New("是訂單流價位寬度，必須大於零")
	}
	if step.LessThan(orderFlowMinimumPriceStep) {
		return OrderFlowPriceStepDomain{}, errors.New("是訂單流價位寬度，至少 0.00000001")
	}

	return OrderFlowPriceStepDomain{step: step}, nil
}

// LevelOf counts whole steps below the price: the price rounded down to a multiple of the width, as an index.
func (priceStepDomain OrderFlowPriceStepDomain) LevelOf(price decimal.Decimal) int64 {
	return price.Div(priceStepDomain.step).Floor().IntPart()
}

// PriceOf is the lower edge of a level, computed in decimals so 3 × 0.1 reads 0.3.
func (priceStepDomain OrderFlowPriceStepDomain) PriceOf(level int64) float64 {
	return decimal.NewFromInt(level).Mul(priceStepDomain.step).InexactFloat64()
}

func (priceStepDomain OrderFlowPriceStepDomain) Value() float64 {
	return priceStepDomain.step.InexactFloat64()
}

// Key names the width canonically, so 10 and 10.0 share remembered footprints.
func (priceStepDomain OrderFlowPriceStepDomain) Key() string {
	return priceStepDomain.step.String()
}

const (
	// orderFlowMaximumDays bounds how much trade history one run may fetch.
	orderFlowMaximumDays = 31
	// orderFlowMaximumLevelsPerBar keeps a bar readable; more means the price step is too fine.
	orderFlowMaximumLevelsPerBar = 1000
	// orderFlowMaximumLevelsPerRun keeps one run inside the script compartment's memory cap.
	orderFlowMaximumLevelsPerRun = 2_000_000
)

// OrderFlowReachDomain is the order flow one run needs: the UTC days its bars span and the price step to tally at; it turns gathered days into each bar's footprint.
type OrderFlowReachDomain struct {
	symbol    string
	priceStep OrderFlowPriceStepDomain
	interval  time.Duration
	// start is the first bar's open; end is the last bar's close.
	start time.Time
	end   time.Time
}

// NewOrderFlowReachDomain refuses a stretch spanning more UTC days than one run may hold; shared by the bars a run reads and the stretch a replay asks for before anything is read.
func NewOrderFlowReachDomain(
	symbol string, priceStep OrderFlowPriceStepDomain, interval time.Duration, start time.Time, end time.Time,
) (OrderFlowReachDomain, error) {
	reachDomain := OrderFlowReachDomain{symbol: symbol, priceStep: priceStep, interval: interval, start: start, end: end}
	if dayCount := len(reachDomain.Days()); dayCount > orderFlowMaximumDays {
		return OrderFlowReachDomain{}, fmt.Errorf(
			"%w: 訂單流一次至多涵蓋 %d 天，這一次要 %d 天（從回看或暖機的第一格算起）；"+
				"請縮短時間、改用較細的彙總刻度，或宣告較小的回看根數（沒宣告時重演會先讀預設的暖機）",
			ErrContractOrderFlowRefused, orderFlowMaximumDays, dayCount)
	}

	return reachDomain, nil
}

// NeedsNothing is true for the zero reach, the one of a run whose script declares no order flow.
func (reachDomain OrderFlowReachDomain) NeedsNothing() bool {
	return reachDomain.end.IsZero()
}

// Days are the UTC day starts the bars touch, oldest first.
func (reachDomain OrderFlowReachDomain) Days() []time.Time {
	firstDay := reachDomain.start.Truncate(orderFlowDayLength)
	lastDay := reachDomain.end.Add(-time.Nanosecond).Truncate(orderFlowDayLength)

	days := make([]time.Time, 0, orderFlowMaximumDays)
	for day := firstDay; !day.After(lastDay); day = day.Add(orderFlowDayLength) {
		days = append(days, day)
	}

	return days
}

// orderFlowLiveSettling is how long after the last bar closes its trades are trusted to be all there on the live venue; reading sooner could miss the last instant's trades and remember the minute as whole.
const orderFlowLiveSettling = 3 * time.Second

// LiveSettledAt is the earliest moment the live venue is trusted to hold every trade before the last bar's close.
func (reachDomain OrderFlowReachDomain) LiveSettledAt() time.Time {
	return reachDomain.end.Add(orderFlowLiveSettling)
}

// End is the last bar's close; nothing at or after it is needed.
func (reachDomain OrderFlowReachDomain) End() time.Time {
	return reachDomain.end
}

func (reachDomain OrderFlowReachDomain) Symbol() string {
	return reachDomain.symbol
}

func (reachDomain OrderFlowReachDomain) PriceStep() OrderFlowPriceStepDomain {
	return reachDomain.priceStep
}

// Footprinting gives each bar the trades of its own minutes (open included, close excluded), the same level in different minutes added together; the days must cover every bar.
func (reachDomain OrderFlowReachDomain) Footprinting(
	bars []contractkcandle.ContractKCandleVo, days []ContractOrderFlowDayDomain,
) ([]contractkcandle.ContractKCandleVo, error) {
	earliestFirstDays := slices.Clone(days)
	slices.SortFunc(earliestFirstDays, func(former, latter ContractOrderFlowDayDomain) int {
		return former.dayStart.Compare(latter.dayStart)
	})
	minutes := make([]orderFlowMinute, 0)
	for _, day := range earliestFirstDays {
		minutes = append(minutes, day.minutes...)
	}

	intervalSeconds := int64(reachDomain.interval / time.Second)
	footprintedBars := make([]contractkcandle.ContractKCandleVo, 0, len(bars))
	levelCount := 0
	nextMinute := 0
	for _, bar := range bars {
		barClose := bar.OpenTimeUnixSeconds + intervalSeconds
		for nextMinute < len(minutes) && minutes[nextMinute].openUnix < bar.OpenTimeUnixSeconds {
			nextMinute++
		}

		tallies := orderFlowTallies{}
		for ; nextMinute < len(minutes) && minutes[nextMinute].openUnix < barClose; nextMinute++ {
			for _, minuteLevel := range minutes[nextMinute].levels {
				tally := tallies.at(minuteLevel.level)
				tally.buyVolume += minuteLevel.buyVolume
				tally.sellVolume += minuteLevel.sellVolume
				tally.tradeCount += minuteLevel.tradeCount
			}
		}

		if len(tallies) > orderFlowMaximumLevelsPerBar {
			return nil, fmt.Errorf(
				"%w: 訂單流價位寬度太細，一格至多 %d 個價位（%s 那一格有 %d 個），請放寬價位寬度",
				ErrContractOrderFlowRefused, orderFlowMaximumLevelsPerBar,
				time.Unix(bar.OpenTimeUnixSeconds, 0).UTC().Format(time.RFC3339), len(tallies))
		}
		levelCount += len(tallies)
		if levelCount > orderFlowMaximumLevelsPerRun {
			return nil, fmt.Errorf(
				"%w: 訂單流價位寬度太細或時間太長，一次至多 %d 個價位，請放寬價位寬度或縮短時間",
				ErrContractOrderFlowRefused, orderFlowMaximumLevelsPerRun)
		}

		footprintedBar := bar
		footprintedBar.Footprint = tallies.footprint(reachDomain.priceStep)
		footprintedBars = append(footprintedBars, footprintedBar)
	}

	return footprintedBars, nil
}

package backtest

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// ContractBacktestAccountDomain holds a contract replay's free cash, at most one isolated position, finished round
// trips and the count of openings the venue's rules blocked.
type ContractBacktestAccountDomain struct {
	positionTerms       position.ContractPositionTermsDomain
	availableCash       decimal.Decimal
	openPosition        position.ContractPositionDomain
	hasOpenPosition     bool
	positionOpenCount   int
	blockedOpeningCount int
	closedTrades        []position.ContractClosedTradeVo
}

func NewContractBacktestAccountDomain(
	initialCapital decimal.Decimal, positionTerms position.ContractPositionTermsDomain,
) *ContractBacktestAccountDomain {
	return &ContractBacktestAccountDomain{
		positionTerms: positionTerms,
		availableCash: initialCapital,
		closedTrades:  make([]position.ContractClosedTradeVo, 0),
	}
}

// SettleFundingWithin applies the bar's own settlements (from its open up to but excluding its close) to the position
// carried into it; a settlement without a mark price uses the bar's mark close.
func (c *ContractBacktestAccountDomain) SettleFundingWithin(
	bucket contractkcandle.ContractKCandleDto, settlements []contractmarketdata.ContractFundingRateSettlement,
) {
	if !c.hasOpenPosition {
		return
	}

	for _, settlement := range settlements {
		markPrice := bucket.MarkClose
		if settlement.MarkPrice.Valid {
			markPrice = settlement.MarkPrice.Decimal
		}

		c.openPosition.SettleFunding(settlement.FundingRate, markPrice)
	}
}

// ApplyExitLevels closes the open position if the bar reached its stop, liquidation price or take profit.
func (c *ContractBacktestAccountDomain) ApplyExitLevels(
	bucket contractkcandle.ContractKCandleDto, candleTime time.Time,
) {
	if !c.hasOpenPosition {
		return
	}

	closedTrade, isExited := c.openPosition.ExitOn(bucket, candleTime)
	if !isExited {
		return
	}

	c.settleOpenPosition(closedTrade)
}

// Apply keeps a position already facing the target way, otherwise closes it first and opens from the resulting cash, so
// an unaffordable reversal leaves the account flat.
func (c *ContractBacktestAccountDomain) Apply(
	targetPosition position.TargetPositionVo, candleTime time.Time, closePrice decimal.Decimal,
) {
	if targetPosition == position.TargetPositionUnchanged {
		return
	}

	targetDirection := position.PositionDirectionLong
	if targetPosition == position.TargetPositionShort {
		targetDirection = position.PositionDirectionShort
	}
	wantsPosition := targetPosition != position.TargetPositionFlat

	if c.hasOpenPosition {
		if wantsPosition && c.openPosition.Direction() == targetDirection {
			return
		}

		c.settleOpenPosition(
			c.openPosition.ClosedBySignalAt(candleTime, closePrice))
	}

	if !wantsPosition {
		return
	}

	openedPosition, openingOutcome := c.positionTerms.OpenFor(
		targetDirection, candleTime, closePrice, c.availableCash)
	if openingOutcome == position.ContractOpeningBlockedByTradingRules {
		c.blockedOpeningCount++
	}
	if openingOutcome != position.ContractOpeningOpened {
		return
	}

	c.availableCash = c.availableCash.
		Sub(openedPosition.OpeningMargin()).Sub(openedPosition.EntryCost())
	c.openPosition = openedPosition
	c.hasOpenPosition = true
	c.positionOpenCount++
}

// settleOpenPosition is shared by level exits and signal exits.
func (c *ContractBacktestAccountDomain) settleOpenPosition(
	closedTrade position.ContractClosedTradeVo,
) {
	c.closedTrades = append(c.closedTrades, closedTrade)
	c.availableCash = c.availableCash.
		Add(c.openPosition.CashReturnedFor(closedTrade))
	c.hasOpenPosition = false
}

func (c *ContractBacktestAccountDomain) EquityAt(price decimal.Decimal) decimal.Decimal {
	if !c.hasOpenPosition {
		return c.availableCash
	}

	return c.availableCash.Add(c.openPosition.ValueAt(price))
}

// OpenPositionEntryTime is when the position still held at the end was opened; false when nothing is held.
func (c *ContractBacktestAccountDomain) OpenPositionEntryTime() (time.Time, bool) {
	return c.openPosition.EntryTime(), c.hasOpenPosition
}

// ClosedTradeDtos returns finished round trips earliest first.
func (c *ContractBacktestAccountDomain) ClosedTradeDtos() []position.ContractClosedTradeDto {
	closedTradeDtos := make([]position.ContractClosedTradeDto, 0, len(c.closedTrades))
	for _, closedTrade := range c.closedTrades {
		closedTradeDtos = append(closedTradeDtos, closedTrade.ToDto())
	}

	return closedTradeDtos
}

// SummaryDto covers trade-derived figures only (equity, return and drawdown come from the curve), all counted from the
// trade list rather than running totals.
func (c *ContractBacktestAccountDomain) SummaryDto() ContractBacktestSummaryDto {
	summaryDto := ContractBacktestSummaryDto{
		PositionOpenCount:    c.positionOpenCount,
		BlockedOpeningCount:  c.blockedOpeningCount,
		TotalTransactionCost: decimal.Zero,
		TotalFundingFee:      decimal.Zero,
	}

	winCountByDirection := map[position.PositionDirectionVo]int{}
	outcomes := make([]position.TradeOutcomeVo, 0, len(c.closedTrades))
	for _, closedTrade := range c.closedTrades {
		outcomes = append(outcomes, closedTrade.ToOutcomeVo())
		summaryDto.TotalTransactionCost = summaryDto.TotalTransactionCost.
			Add(closedTrade.EntryCost).Add(closedTrade.ExitCost)
		summaryDto.TotalFundingFee = summaryDto.TotalFundingFee.Add(closedTrade.FundingFee)

		switch closedTrade.ExitReason {
		case position.TradeExitReasonStopLoss:
			summaryDto.StopLossExitCount++
		case position.TradeExitReasonTakeProfit:
			summaryDto.TakeProfitExitCount++
		case position.TradeExitReasonLiquidation:
			summaryDto.LiquidationExitCount++
		}

		if closedTrade.Direction == position.PositionDirectionShort {
			summaryDto.ShortTradeCount++
		} else {
			summaryDto.LongTradeCount++
		}
		if closedTrade.IsWin() {
			winCountByDirection[closedTrade.Direction]++
		}
	}

	if c.hasOpenPosition {
		summaryDto.TotalTransactionCost = summaryDto.TotalTransactionCost.
			Add(c.openPosition.EntryCost())
		summaryDto.TotalFundingFee = summaryDto.TotalFundingFee.
			Add(c.openPosition.FundingFeePaid())
	}

	summaryDto.BacktestTradeStatisticsDto = NewBacktestTradeStatisticsDomain(outcomes).ToDto()

	// A side with no finished trades has no win rate, so "no trades" is not read as "every trade lost".
	shareOf := func(winCount int, tradeCount int) *float64 {
		if tradeCount == 0 {
			return nil
		}

		share := float64(winCount) / float64(tradeCount)

		return &share
	}

	summaryDto.WinRate = shareOf(
		winCountByDirection[position.PositionDirectionLong]+winCountByDirection[position.PositionDirectionShort],
		len(c.closedTrades))
	summaryDto.LongWinRate = shareOf(
		winCountByDirection[position.PositionDirectionLong], summaryDto.LongTradeCount)
	summaryDto.ShortWinRate = shareOf(
		winCountByDirection[position.PositionDirectionShort], summaryDto.ShortTradeCount)

	return summaryDto
}

// ContractBacktestSimulationDomain replays a contract account bar by bar as pure arithmetic, kept separate from the
// spot simulation because it follows venue rules.
type ContractBacktestSimulationDomain struct {
	contractBacktest ContractBacktestDomain
	buckets          []contractkcandle.ContractKCandleDto
	// signals holds exactly one opinion per bar.
	signals     []position.SignalDomain
	settlements []contractmarketdata.ContractFundingRateSettlement
}

func NewContractBacktestSimulationDomain(
	contractBacktest ContractBacktestDomain,
	buckets []contractkcandle.ContractKCandleDto,
	signals []position.SignalDomain,
	settlements []contractmarketdata.ContractFundingRateSettlement,
) ContractBacktestSimulationDomain {
	return ContractBacktestSimulationDomain{
		contractBacktest: contractBacktest,
		buckets:          buckets,
		signals:          signals,
		settlements:      settlements,
	}
}

// ToDto walks each bar as funding, then exit levels, then the bar's signal at its close, so ambiguous intrabar moves
// never favour the strategy.
func (c ContractBacktestSimulationDomain) ToDto() ContractBacktestResultDto {
	contractBacktest, backtest := c.contractBacktest, c.contractBacktest.backtest
	account := NewContractBacktestAccountDomain(backtest.initialCapital, contractBacktest.positionTerms)
	equityCurve := NewBacktestEquityCurveDomain(backtest.initialCapital)
	buyAndHold := NewBacktestBuyAndHoldDomain(backtest.initialCapital,
		contractBacktest.positionTerms.TransactionCosts(), contractBacktest.positionTerms.Slippage())
	fundingSchedule := NewFundingScheduleDomain(c.settlements)

	for bucketIndex, bucket := range c.buckets {
		bucketStart := bucket.OpenTime.UTC()
		settlementsOfBucket := fundingSchedule.TakeWithin(bucketStart, bucketStart.Add(backtest.interval.Duration()))

		// Next-open fills: settlements at or before the open are paid by the carried position, then the previous bar's
		// signal fills at the open, then later settlements and exit levels apply; the last bar's signal is never
		// filled.
		if backtest.fillTiming.FillsAtNextOpen() {
			settledAtOpen := slices.IndexFunc(settlementsOfBucket,
				func(settlement contractmarketdata.ContractFundingRateSettlement) bool {
					return settlement.SettlementTime.After(bucketStart)
				})
			if settledAtOpen < 0 {
				settledAtOpen = len(settlementsOfBucket)
			}

			account.SettleFundingWithin(bucket, settlementsOfBucket[:settledAtOpen])
			if bucketIndex > 0 {
				account.Apply(
					contractBacktest.tradingMode.TargetFor(c.signals[bucketIndex-1]),
					bucketStart, bucket.Open)
				buyAndHold.FillAt(bucket.Open)
			}
			account.SettleFundingWithin(bucket, settlementsOfBucket[settledAtOpen:])
			account.ApplyExitLevels(bucket, bucketStart)
			equityCurve.Record(bucketStart, account.EquityAt(bucket.Close))
			buyAndHold.Record(bucketStart, bucket.Close)

			continue
		}

		account.SettleFundingWithin(bucket, settlementsOfBucket)
		account.ApplyExitLevels(bucket, bucketStart)
		account.Apply(
			contractBacktest.tradingMode.TargetFor(c.signals[bucketIndex]),
			bucketStart, bucket.Close)
		buyAndHold.FillAt(bucket.Close)
		equityCurve.Record(bucketStart, account.EquityAt(bucket.Close))
		buyAndHold.Record(bucketStart, bucket.Close)
	}

	summaryDto := account.SummaryDto()
	summaryDto.InitialCapital = backtest.initialCapital
	summaryDto.FinalEquity = equityCurve.FinalEquity()
	summaryDto.TotalReturnRate = equityCurve.TotalReturnRate()
	summaryDto.MaximumDrawdown = equityCurve.MaximumDrawdown()
	summaryDto.BacktestRiskAdjustedReturnDto = equityCurve.RiskAdjustedReturnDto(market.RoundTheClockTradingDaysPerYear)
	summaryDto.BacktestBuyAndHoldBenchmarkDto = buyAndHold.ToDto(equityCurve.FinalEquity())
	summaryDto.MaintenanceMarginBasis = contractBacktest.tradingRules.MaintenanceMarginBasisDto()

	equityPointDtos := equityCurve.PointDtos()
	openPositionEntryTime := (*time.Time)(nil)
	if entryTime, isHolding := account.OpenPositionEntryTime(); isHolding {
		openPositionEntryTime = &entryTime
	}

	return ContractBacktestResultDto{
		OpenPositionEntryTime: openPositionEntryTime,
		TradingMode:           string(contractBacktest.tradingMode.Value()),
		FillTiming:            string(backtest.fillTiming.Value()),
		Leverage:              contractBacktest.positionTerms.Leverage(),
		StartTime:             equityPointDtos[0].OpenTime,
		EndTime:               equityPointDtos[len(equityPointDtos)-1].OpenTime,
		UsedCandleCount:       len(c.buckets),
		Summary:               summaryDto,
		ClosedTrades:          account.ClosedTradeDtos(),
		EquityCurve:           equityPointDtos,
	}
}

// FundingScheduleDomain hands out settlements bar by bar, oldest first; the bars asked for must only move forward.
type FundingScheduleDomain struct {
	settlements []contractmarketdata.ContractFundingRateSettlement
	next        int
}

func NewFundingScheduleDomain(settlements []contractmarketdata.ContractFundingRateSettlement) *FundingScheduleDomain {
	earliestFirst := slices.Clone(settlements)
	slices.SortFunc(earliestFirst, func(former, latter contractmarketdata.ContractFundingRateSettlement) int {
		return former.SettlementTime.Compare(latter.SettlementTime)
	})

	return &FundingScheduleDomain{settlements: earliestFirst}
}

// TakeWithin passes over anything before startTime, which no bar will ask for again; endTime itself is left out.
func (f *FundingScheduleDomain) TakeWithin(
	startTime time.Time, endTime time.Time,
) []contractmarketdata.ContractFundingRateSettlement {
	for f.next < len(f.settlements) &&
		f.settlements[f.next].SettlementTime.Before(startTime) {
		f.next++
	}
	first := f.next
	for f.next < len(f.settlements) &&
		f.settlements[f.next].SettlementTime.Before(endTime) {
		f.next++
	}

	return f.settlements[first:f.next]
}

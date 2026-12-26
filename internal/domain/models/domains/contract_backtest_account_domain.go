package domains

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// ContractBacktestAccountDomain holds a contract replay's free cash, at most one isolated position, finished round trips and the count of openings the venue's rules blocked.
type ContractBacktestAccountDomain struct {
	positionTerms       position.ContractPositionTermsDomain
	availableCash       decimal.Decimal
	openPosition        position.ContractBacktestPositionDomain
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

// SettleFundingWithin applies the bar's own settlements (from its open up to but excluding its close) to the position carried into it; a settlement without a mark price uses the bar's mark close.
func (accountDomain *ContractBacktestAccountDomain) SettleFundingWithin(
	bucket contractkcandle.KCandleContractDto, settlements []contractmarketdata.ContractFundingRateSettlement,
) {
	if !accountDomain.hasOpenPosition {
		return
	}

	for _, settlement := range settlements {
		markPrice := bucket.MarkClose
		if settlement.MarkPrice.Valid {
			markPrice = settlement.MarkPrice.Decimal
		}

		accountDomain.openPosition.SettleFunding(settlement.FundingRate, markPrice)
	}
}

// ApplyExitLevels closes the open position if the bar reached its stop, liquidation price or take profit.
func (accountDomain *ContractBacktestAccountDomain) ApplyExitLevels(
	bucket contractkcandle.KCandleContractDto, candleTime time.Time,
) {
	if !accountDomain.hasOpenPosition {
		return
	}

	closedTrade, isExited := accountDomain.openPosition.ExitOn(bucket, candleTime)
	if !isExited {
		return
	}

	accountDomain.settleOpenPosition(closedTrade)
}

// Apply keeps a position already facing the target way, otherwise closes it first and opens from the resulting cash, so an unaffordable reversal leaves the account flat.
func (accountDomain *ContractBacktestAccountDomain) Apply(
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

	if accountDomain.hasOpenPosition {
		if wantsPosition && accountDomain.openPosition.Direction() == targetDirection {
			return
		}

		accountDomain.settleOpenPosition(
			accountDomain.openPosition.ClosedBySignalAt(candleTime, closePrice))
	}

	if !wantsPosition {
		return
	}

	openedPosition, openingOutcome := accountDomain.positionTerms.OpenFor(
		targetDirection, candleTime, closePrice, accountDomain.availableCash)
	if openingOutcome == position.ContractOpeningBlockedByTradingRules {
		accountDomain.blockedOpeningCount++
	}
	if openingOutcome != position.ContractOpeningOpened {
		return
	}

	accountDomain.availableCash = accountDomain.availableCash.
		Sub(openedPosition.OpeningMargin()).Sub(openedPosition.EntryCost())
	accountDomain.openPosition = openedPosition
	accountDomain.hasOpenPosition = true
	accountDomain.positionOpenCount++
}

// settleOpenPosition is shared by level exits and signal exits.
func (accountDomain *ContractBacktestAccountDomain) settleOpenPosition(
	closedTrade position.ContractClosedTradeVo,
) {
	accountDomain.closedTrades = append(accountDomain.closedTrades, closedTrade)
	accountDomain.availableCash = accountDomain.availableCash.
		Add(accountDomain.openPosition.CashReturnedFor(closedTrade))
	accountDomain.hasOpenPosition = false
}

func (accountDomain *ContractBacktestAccountDomain) EquityAt(price decimal.Decimal) decimal.Decimal {
	if !accountDomain.hasOpenPosition {
		return accountDomain.availableCash
	}

	return accountDomain.availableCash.Add(accountDomain.openPosition.ValueAt(price))
}

// OpenPositionEntryTime is when the position still held at the end was opened; false when nothing is held.
func (accountDomain *ContractBacktestAccountDomain) OpenPositionEntryTime() (time.Time, bool) {
	return accountDomain.openPosition.EntryTime(), accountDomain.hasOpenPosition
}

// ClosedTradeDtos returns finished round trips earliest first.
func (accountDomain *ContractBacktestAccountDomain) ClosedTradeDtos() []position.ContractClosedTradeDto {
	closedTradeDtos := make([]position.ContractClosedTradeDto, 0, len(accountDomain.closedTrades))
	for _, closedTrade := range accountDomain.closedTrades {
		closedTradeDtos = append(closedTradeDtos, closedTrade.ToDto())
	}

	return closedTradeDtos
}

// SummaryDto covers trade-derived figures only (equity, return and drawdown come from the curve), all counted from the trade list rather than running totals.
func (accountDomain *ContractBacktestAccountDomain) SummaryDto() backtest.ContractBacktestSummaryDto {
	summaryDto := backtest.ContractBacktestSummaryDto{
		PositionOpenCount:    accountDomain.positionOpenCount,
		BlockedOpeningCount:  accountDomain.blockedOpeningCount,
		TotalTransactionCost: decimal.Zero,
		TotalFundingFee:      decimal.Zero,
	}

	winCountByDirection := map[position.PositionDirectionVo]int{}
	outcomes := make([]position.TradeOutcomeVo, 0, len(accountDomain.closedTrades))
	for _, closedTrade := range accountDomain.closedTrades {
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

	if accountDomain.hasOpenPosition {
		summaryDto.TotalTransactionCost = summaryDto.TotalTransactionCost.
			Add(accountDomain.openPosition.EntryCost())
		summaryDto.TotalFundingFee = summaryDto.TotalFundingFee.
			Add(accountDomain.openPosition.FundingFeePaid())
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
		len(accountDomain.closedTrades))
	summaryDto.LongWinRate = shareOf(
		winCountByDirection[position.PositionDirectionLong], summaryDto.LongTradeCount)
	summaryDto.ShortWinRate = shareOf(
		winCountByDirection[position.PositionDirectionShort], summaryDto.ShortTradeCount)

	return summaryDto
}

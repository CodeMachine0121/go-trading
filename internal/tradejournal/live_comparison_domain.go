package tradejournal

import (
	"slices"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// liveComparisonInitialCapital is a fixed stake chosen only so win rates can be compared; it says nothing about the person's money.
var liveComparisonInitialCapital = decimal.NewFromInt(10000)

// ContractTradeLiveComparisonDomain groups a strategy's closed live trades by symbol and sets each group beside a replay of its stretch.
type ContractTradeLiveComparisonDomain struct {
	closedTrades []ContractTradeRecordDto
	takerFeeRate decimal.Decimal
}

func NewContractTradeLiveComparisonDomain(
	closedTrades []ContractTradeRecordDto, takerFeeRate decimal.Decimal,
) ContractTradeLiveComparisonDomain {
	return ContractTradeLiveComparisonDomain{closedTrades: closedTrades, takerFeeRate: takerFeeRate}
}

// Plan replays each symbol from its first entry to its last exit at the leverage of its latest trade, all in and paying the taker rate both ways.
func (comparisonDomain ContractTradeLiveComparisonDomain) Plan() ContractTradeComparisonPlanDto {
	tradesBySymbol := map[string][]ContractTradeRecordDto{}
	symbols := []string{}
	for _, trade := range comparisonDomain.closedTrades {
		if _, isGrouped := tradesBySymbol[trade.Symbol]; !isGrouped {
			symbols = append(symbols, trade.Symbol)
		}
		tradesBySymbol[trade.Symbol] = append(tradesBySymbol[trade.Symbol], trade)
	}
	slices.Sort(symbols)

	groups := make([]ContractTradeComparisonGroupDto, 0, len(symbols))
	for _, symbol := range symbols {
		trades := tradesBySymbol[symbol]
		startTime := trades[0].OpenedAt
		endTime := *trades[0].ClosedAt
		latestTrade := trades[0]
		for _, trade := range trades {
			if trade.OpenedAt.Before(startTime) {
				startTime = trade.OpenedAt
			}
			if trade.ClosedAt.After(endTime) {
				endTime = *trade.ClosedAt
			}
			if trade.ClosedAt.After(*latestTrade.ClosedAt) {
				latestTrade = trade
			}
		}

		tally := NewContractTradeResultsDomain(trades).Tally()
		groups = append(groups, ContractTradeComparisonGroupDto{
			Symbol: symbol,
			Live: ContractTradeLiveFiguresDto{
				ContractTradeComparisonFiguresDto: ContractTradeComparisonFiguresDto{
					ClosedTradeCount: tally.TradeCount(),
					WinRate:          tally.WinRate(),
					LongWinRate:      tally.OfDirection(position.PositionDirectionLong).WinRate(),
					ShortWinRate:     tally.OfDirection(position.PositionDirectionShort).WinRate(),
				},
				AverageEntrySlippagePercentage: tally.AverageEntrySlippagePercentage(),
				EntrySlippageTradeCount:        tally.EntrySlippageTradeCount(),
			},
			BacktestRequest: backtest.ContractTradingStrategyBacktestRequestDto{
				Symbol:              symbol,
				StartTime:           startTime,
				EndTime:             endTime,
				InitialCapital:      liveComparisonInitialCapital,
				PositionSizingMode:  string(position.PositionSizingModeAllIn),
				EntryCostPercentage: comparisonDomain.takerFeeRate,
				ExitCostPercentage:  comparisonDomain.takerFeeRate,
				Leverage:            latestTrade.Leverage,
				// The replay faces the directions the person actually traded.
				TradingMode: string(position.NewContractTradingModeDomainFacing(
					tally.OfDirection(position.PositionDirectionLong).TradeCount() > 0,
					tally.OfDirection(position.PositionDirectionShort).TradeCount() > 0).Value()),
			},
		})
	}

	allTrades := NewContractTradeResultsDomain(comparisonDomain.closedTrades).Tally()

	return ContractTradeComparisonPlanDto{
		Groups:                         groups,
		AverageEntrySlippagePercentage: allTrades.AverageEntrySlippagePercentage(),
		EntrySlippageTradeCount:        allTrades.EntrySlippageTradeCount(),
	}
}

// ComposeForDeletedTradingStrategy keeps the live figures and says why nothing was replayed.
func (comparisonDomain ContractTradeLiveComparisonDomain) ComposeForDeletedTradingStrategy(
	groups []ContractTradeComparisonGroupDto,
) []ContractTradeLiveComparisonRowDto {
	attempts := make([]ContractTradeBacktestAttemptDto, len(groups))
	for index := range attempts {
		attempts[index].FailureReason = "交易策略已刪除，無法重演"
	}

	return comparisonDomain.Compose(groups, attempts)
}

// Compose lines each group up with how its replay went, in the same order.
func (comparisonDomain ContractTradeLiveComparisonDomain) Compose(
	groups []ContractTradeComparisonGroupDto, attempts []ContractTradeBacktestAttemptDto,
) []ContractTradeLiveComparisonRowDto {
	rows := make([]ContractTradeLiveComparisonRowDto, 0, len(groups))
	for index, group := range groups {
		row := ContractTradeLiveComparisonRowDto{
			Symbol:    group.Symbol,
			StartTime: group.BacktestRequest.StartTime,
			EndTime:   group.BacktestRequest.EndTime,
			Leverage:  group.BacktestRequest.Leverage,
			Live:      group.Live,
		}

		if index < len(attempts) {
			attempt := attempts[index]
			if attempt.FailureReason != "" {
				row.BacktestUnavailableReason = attempt.FailureReason
			} else {
				summary := attempt.Result.Summary
				row.Backtest = &ContractTradeComparisonFiguresDto{
					ClosedTradeCount: len(attempt.Result.ClosedTrades),
					WinRate:          summary.WinRate,
					LongWinRate:      summary.LongWinRate,
					ShortWinRate:     summary.ShortWinRate,
				}
			}
		}

		rows = append(rows, row)
	}

	return rows
}

// SpotTradeLiveComparisonDomain groups a spot strategy's closed live trades by symbol and sets each group beside a replay of its stretch.
type SpotTradeLiveComparisonDomain struct {
	closedTrades []SpotTradeRecordDto
}

func NewSpotTradeLiveComparisonDomain(closedTrades []SpotTradeRecordDto) SpotTradeLiveComparisonDomain {
	return SpotTradeLiveComparisonDomain{closedTrades: closedTrades}
}

// Plan replays each symbol from its first buy to its last sell, all in and without costs, since spot keeps no fee rates.
func (comparisonDomain SpotTradeLiveComparisonDomain) Plan() SpotTradeComparisonPlanDto {
	tradesBySymbol := map[string][]SpotTradeRecordDto{}
	symbols := []string{}
	for _, trade := range comparisonDomain.closedTrades {
		if _, isGrouped := tradesBySymbol[trade.Symbol]; !isGrouped {
			symbols = append(symbols, trade.Symbol)
		}
		tradesBySymbol[trade.Symbol] = append(tradesBySymbol[trade.Symbol], trade)
	}
	slices.Sort(symbols)

	groups := make([]SpotTradeComparisonGroupDto, 0, len(symbols))
	for _, symbol := range symbols {
		trades := tradesBySymbol[symbol]
		startTime := trades[0].OpenedAt
		endTime := *trades[0].ClosedAt
		for _, trade := range trades {
			if trade.OpenedAt.Before(startTime) {
				startTime = trade.OpenedAt
			}
			if trade.ClosedAt.After(endTime) {
				endTime = *trade.ClosedAt
			}
		}

		tally := NewSpotTradeResultsDomain(trades).Tally()
		groups = append(groups, SpotTradeComparisonGroupDto{
			Symbol: symbol,
			Market: trades[0].Market,
			Live: SpotTradeLiveFiguresDto{
				SpotTradeComparisonFiguresDto: SpotTradeComparisonFiguresDto{
					ClosedTradeCount: tally.TradeCount(),
					WinRate:          tally.WinRate(),
				},
				AverageEntrySlippagePercentage: tally.AverageEntrySlippagePercentage(),
				EntrySlippageTradeCount:        tally.EntrySlippageTradeCount(),
			},
			BacktestRequest: backtest.TradingStrategyBacktestRequestDto{
				Symbol:             symbol,
				StartTime:          startTime,
				EndTime:            endTime,
				InitialCapital:     liveComparisonInitialCapital,
				PositionSizingMode: string(position.PositionSizingModeAllIn),
			},
		})
	}

	allTrades := NewSpotTradeResultsDomain(comparisonDomain.closedTrades).Tally()

	return SpotTradeComparisonPlanDto{
		Groups:                         groups,
		AverageEntrySlippagePercentage: allTrades.AverageEntrySlippagePercentage(),
		EntrySlippageTradeCount:        allTrades.EntrySlippageTradeCount(),
	}
}

// ComposeForDeletedTradingStrategy keeps the live figures and says why nothing was replayed.
func (comparisonDomain SpotTradeLiveComparisonDomain) ComposeForDeletedTradingStrategy(
	groups []SpotTradeComparisonGroupDto,
) []SpotTradeLiveComparisonRowDto {
	attempts := make([]SpotTradeBacktestAttemptDto, len(groups))
	for index := range attempts {
		attempts[index].FailureReason = "交易策略已刪除，無法重演"
	}

	return comparisonDomain.Compose(groups, attempts)
}

// Compose lines each group up with how its replay went, in the same order.
func (comparisonDomain SpotTradeLiveComparisonDomain) Compose(
	groups []SpotTradeComparisonGroupDto, attempts []SpotTradeBacktestAttemptDto,
) []SpotTradeLiveComparisonRowDto {
	rows := make([]SpotTradeLiveComparisonRowDto, 0, len(groups))
	for index, group := range groups {
		row := SpotTradeLiveComparisonRowDto{
			Symbol:    group.Symbol,
			Market:    group.Market,
			StartTime: group.BacktestRequest.StartTime,
			EndTime:   group.BacktestRequest.EndTime,
			Live:      group.Live,
		}

		if index < len(attempts) {
			attempt := attempts[index]
			if attempt.FailureReason != "" {
				row.BacktestUnavailableReason = attempt.FailureReason
			} else {
				row.Backtest = &SpotTradeComparisonFiguresDto{
					ClosedTradeCount: len(attempt.Result.ClosedTrades),
					WinRate:          attempt.Result.Summary.WinRate,
				}
			}
		}

		rows = append(rows, row)
	}

	return rows
}

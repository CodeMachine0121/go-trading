package tradejournal

import (
	"context"
	"slices"

	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
)

// FollowedStrategyUseCase reads the trading strategies that trades of either journal say they followed.
type FollowedStrategyUseCase struct {
	tradingStrategyRepository tradingstrategy.ITradingStrategyRepository
}

func NewFollowedStrategyUseCase(tradingStrategyRepository tradingstrategy.ITradingStrategyRepository) *FollowedStrategyUseCase {
	return &FollowedStrategyUseCase{tradingStrategyRepository: tradingStrategyRepository}
}

// ReadsContracts tells a contract strategy from a spot one. It reads only the viewer's strategies, so a missing one and a
// foreign one are the same not found.
func (followedStrategyUseCase *FollowedStrategyUseCase) ReadsContracts(
	executionContext context.Context, viewerID uint, tradingStrategyID uint,
) (bool, error) {
	tradingStrategies, findError := followedStrategyUseCase.tradingStrategyRepository.FindSummariesByOwnerAndIDs(
		executionContext, viewerID, []uint{tradingStrategyID})
	if findError != nil {
		return false, findError
	}
	if len(tradingStrategies) == 0 {
		return false, tradingstrategy.TradingStrategyNotFound(tradingStrategyID)
	}
	marketDataKind, _ := market.NewMarketDataKindDomain(tradingStrategies[0].MarketDataKind)

	return marketDataKind.IsContract(), nil
}

// NamesOf takes nil for a trade that followed no strategy, and reads nothing when none did. Names that cannot be read mark
// nothing deleted, so no trade is wrongly shown as orphaned.
func (followedStrategyUseCase *FollowedStrategyUseCase) NamesOf(
	executionContext context.Context, ownerID uint, tradingStrategyIDs []*uint,
) tradingstrategy.TradingStrategyNamesDomain {
	followedStrategyIDs := []uint{}
	for _, tradingStrategyID := range tradingStrategyIDs {
		if tradingStrategyID != nil && !slices.Contains(followedStrategyIDs, *tradingStrategyID) {
			followedStrategyIDs = append(followedStrategyIDs, *tradingStrategyID)
		}
	}
	if len(followedStrategyIDs) == 0 {
		return tradingstrategy.NewTradingStrategyNamesDomain(nil, true)
	}

	tradingStrategies, findError := followedStrategyUseCase.tradingStrategyRepository.FindSummariesByOwnerAndIDs(
		executionContext, ownerID, followedStrategyIDs)

	return tradingstrategy.NewTradingStrategyNamesDomain(tradingStrategies, findError == nil)
}

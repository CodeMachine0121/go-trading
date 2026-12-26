package tradingstrategy

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// It deliberately cannot reach scripts or bots; the application layer joins those checks in.
type TradingStrategyService struct {
	tradingStrategyRepository ITradingStrategyRepository
}

func NewTradingStrategyService(
	tradingStrategyRepository ITradingStrategyRepository,
) *TradingStrategyService {
	return &TradingStrategyService{tradingStrategyRepository: tradingStrategyRepository}
}

// CreateTradingStrategy saves a new trading strategy, refusing one that breaks a rule before anything is written.
func (tradingStrategyService *TradingStrategyService) CreateTradingStrategy(
	executionContext context.Context, writeDto TradingStrategyWriteDto,
) (TradingStrategyDto, error) {
	// Clearing the ID stops a create from overwriting an existing (possibly foreign) strategy.
	writeDto.ID = 0

	tradingStrategyDomain, validationError := NewTradingStrategyDomain(writeDto)
	if validationError != nil {
		return TradingStrategyDto{}, validationError
	}

	savedTradingStrategy, saveError := tradingStrategyService.tradingStrategyRepository.Save(
		executionContext, tradingStrategyDomain.ToEntity())
	if saveError != nil {
		return TradingStrategyDto{}, saveError
	}

	return savedTradingStrategy.ToDto(), nil
}

// ListTradingStrategies returns the owner's trading strategies by name; having none is an empty list.
func (tradingStrategyService *TradingStrategyService) ListTradingStrategies(
	executionContext context.Context, ownerID uint,
) ([]TradingStrategyDto, error) {
	tradingStrategies, findError := tradingStrategyService.tradingStrategyRepository.FindAllByOwner(
		executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	tradingStrategyDtos := make([]TradingStrategyDto, 0, len(tradingStrategies))
	for _, tradingStrategy := range tradingStrategies {
		tradingStrategyDtos = append(tradingStrategyDtos, tradingStrategy.ToDto())
	}

	return tradingStrategyDtos, nil
}

// GetTradingStrategy returns the viewer's own trading strategy; bot rounds read it as the bot's owner, so a round runs exactly what the owner sees.
func (tradingStrategyService *TradingStrategyService) GetTradingStrategy(
	executionContext context.Context, viewerID uint, id uint,
) (TradingStrategyDto, error) {
	tradingStrategy, findError := tradingStrategyService.findOwnedTradingStrategy(
		executionContext, viewerID, id)
	if findError != nil {
		return TradingStrategyDto{}, findError
	}

	return tradingStrategy.ToDto(), nil
}

// UpdateTradingStrategy rewrites the viewer's strategy under the create rules; the caller checks for running bots.
func (tradingStrategyService *TradingStrategyService) UpdateTradingStrategy(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyDto, error) {
	_, tradingStrategyDomain, rewriteError := tradingStrategyService.preparedRewrite(
		executionContext, viewerID, writeDto)
	if rewriteError != nil {
		return TradingStrategyDto{}, rewriteError
	}

	savedTradingStrategy, saveError := tradingStrategyService.tradingStrategyRepository.Save(
		executionContext, tradingStrategyDomain.ToEntity())
	if saveError != nil {
		return TradingStrategyDto{}, saveError
	}

	return savedTradingStrategy.ToDto(), nil
}

// InspectTradingStrategyRewrite applies every rule a rewrite would, writes nothing, and returns the strategy as it stands.
func (tradingStrategyService *TradingStrategyService) InspectTradingStrategyRewrite(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategyDto, error) {
	storedTradingStrategy, _, rewriteError := tradingStrategyService.preparedRewrite(
		executionContext, viewerID, writeDto)
	if rewriteError != nil {
		return TradingStrategyDto{}, rewriteError
	}

	return storedTradingStrategy.ToDto(), nil
}

// preparedRewrite checks ownership before content, so a stranger's strategy reads as missing.
func (tradingStrategyService *TradingStrategyService) preparedRewrite(
	executionContext context.Context, viewerID uint, writeDto TradingStrategyWriteDto,
) (TradingStrategy, TradingStrategyDomain, error) {
	storedTradingStrategy, findError := tradingStrategyService.findOwnedTradingStrategy(
		executionContext, viewerID, writeDto.ID)
	if findError != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, findError
	}

	// The owner always comes from storage, so a strategy cannot change hands.
	writeDto.OwnerID = storedTradingStrategy.OwnerID

	// Omitting the market data kind keeps the stored one; naming the other kind is refused.
	storedMarketDataKind, storedKindError := market.NewMarketDataKindDomain(
		storedTradingStrategy.MarketDataKind)
	if storedKindError != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, storedKindError
	}

	retainedMarketDataKind, retainError := NewTradingStrategyMarketDataKindDomain(storedMarketDataKind).
		Retaining(writeDto.MarketDataKind)
	if retainError != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, retainError
	}
	writeDto.MarketDataKind = string(retainedMarketDataKind.Value())

	tradingStrategyDomain, validationError := NewTradingStrategyDomain(writeDto)
	if validationError != nil {
		return TradingStrategy{}, TradingStrategyDomain{}, validationError
	}

	return storedTradingStrategy, tradingStrategyDomain, nil
}

// DeleteTradingStrategy removes the viewer's strategy; the caller checks whether anything still follows it.
func (tradingStrategyService *TradingStrategyService) DeleteTradingStrategy(
	executionContext context.Context, viewerID uint, id uint,
) error {
	if _, findError := tradingStrategyService.findOwnedTradingStrategy(
		executionContext, viewerID, id); findError != nil {
		return findError
	}

	return tradingStrategyService.tradingStrategyRepository.Delete(executionContext, id)
}

// findOwnedTradingStrategy answers a stranger exactly as for a missing strategy, so identifiers cannot be probed for existence.
func (tradingStrategyService *TradingStrategyService) findOwnedTradingStrategy(
	executionContext context.Context, viewerID uint, id uint,
) (TradingStrategy, error) {
	tradingStrategy, findError := tradingStrategyService.tradingStrategyRepository.FindOne(
		executionContext, id)
	if findError != nil {
		return TradingStrategy{}, findError
	}

	if tradingStrategy.OwnerID != viewerID {
		return TradingStrategy{}, TradingStrategyNotFound(id)
	}

	return tradingStrategy, nil
}

// ReadNamesUsingStrategyScript names the trading strategies with a signal source naming the script.
func (tradingStrategyService *TradingStrategyService) ReadNamesUsingStrategyScript(
	executionContext context.Context, strategyScriptID uint,
) ([]string, error) {
	return tradingStrategyService.tradingStrategyRepository.FindNamesByStrategyScript(executionContext, strategyScriptID)
}

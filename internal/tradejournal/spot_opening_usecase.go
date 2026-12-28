package tradejournal

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// SpotTradeOpeningUseCase works out the spot trade a person is about to record, and stores nothing.
type SpotTradeOpeningUseCase struct {
	tradingSymbolReader     ITradingSymbolReader
	followedStrategyUseCase *FollowedStrategyUseCase
	ownedTradeTagUseCase    *OwnedTradeTagUseCase
	tradeJournalLinkUseCase *TradeJournalLinkUseCase
	now                     func() time.Time
}

func NewSpotTradeOpeningUseCase(
	tradingSymbolReader ITradingSymbolReader,
	followedStrategyUseCase *FollowedStrategyUseCase,
	ownedTradeTagUseCase *OwnedTradeTagUseCase,
	tradeJournalLinkUseCase *TradeJournalLinkUseCase,
	now func() time.Time,
) *SpotTradeOpeningUseCase {
	return &SpotTradeOpeningUseCase{
		tradingSymbolReader:     tradingSymbolReader,
		followedStrategyUseCase: followedStrategyUseCase,
		ownedTradeTagUseCase:    ownedTradeTagUseCase,
		tradeJournalLinkUseCase: tradeJournalLinkUseCase,
		now:                     now,
	}
}

// Open copies the round a journal link named onto the trade; a round that can no longer be read or belongs to the
// contract journal simply leaves no source.
func (u *SpotTradeOpeningUseCase) Open(
	ctx context.Context, viewerID uint, writeDto SpotTradeRecordWriteDto,
) (SpotTradeRecordDomain, error) {
	linkRound := u.tradeJournalLinkUseCase.GetOwnedRoundIfRemembered(
		ctx, viewerID, writeDto.JournalLinkIdentifier)

	spotSymbol, err := market.NewTradingSymbolDomain(strings.TrimSpace(writeDto.Symbol))
	if err != nil {
		return SpotTradeRecordDomain{}, fmt.Errorf("%w: %w", ErrSpotTradeValidation, err)
	}

	tradingSymbol, isRegistered, err := u.tradingSymbolReader.FindBySymbol(
		ctx, spotSymbol.Value())
	if err != nil {
		return SpotTradeRecordDomain{}, err
	}
	if !isRegistered {
		return SpotTradeRecordDomain{}, fmt.Errorf(
			"%w: 找不到這個現貨標的 %s", ErrSpotTradeValidation, spotSymbol.Value())
	}

	if writeDto.TradingStrategyID != nil {
		readsContracts, strategyError := u.followedStrategyUseCase.ReadsContracts(
			ctx, viewerID, *writeDto.TradingStrategyID)
		if strategyError != nil {
			return SpotTradeRecordDomain{}, strategyError
		}
		if readsContracts {
			return SpotTradeRecordDomain{}, fmt.Errorf("%w: 只能指名 K 線（現貨）交易策略", ErrSpotTradeValidation)
		}
	}

	setupTags, err := u.ownedTradeTagUseCase.ListByIDs(ctx, viewerID, writeDto.SetupTagIDs)
	if err != nil {
		return SpotTradeRecordDomain{}, err
	}

	now := u.now()
	recordDomain, err := NewOpeningSpotTradeRecordDomain(SpotTradeOpeningDto{
		OwnerID: viewerID, Symbol: spotSymbol.Value(), Market: tradingSymbol.Market, Trade: writeDto,
		Fills: writeDto.Fills(now), SetupTags: setupTags,
	}, now)
	if err != nil {
		return SpotTradeRecordDomain{}, err
	}

	if linkRound != nil && !linkRound.IsContract() {
		recordDomain.WithSource(*linkRound)
	}

	return recordDomain, nil
}

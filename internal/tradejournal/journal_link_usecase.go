package tradejournal

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// TradeJournalLinkUseCase mints the link a bot message carries and reads its round back; both journals open links through it.
type TradeJournalLinkUseCase struct {
	opaqueIdentifierProxy          user.IOpaqueIdentifierProxy
	strategyBotRunRecordRepository strategybot.IStrategyBotRunRecordRepository
	strategyBotRepository          strategybot.IStrategyBotRepository
	frontendBaseUrl                string
}

func NewTradeJournalLinkUseCase(
	opaqueIdentifierProxy user.IOpaqueIdentifierProxy,
	strategyBotRunRecordRepository strategybot.IStrategyBotRunRecordRepository,
	strategyBotRepository strategybot.IStrategyBotRepository,
	frontendBaseUrl string,
) *TradeJournalLinkUseCase {
	return &TradeJournalLinkUseCase{
		opaqueIdentifierProxy:          opaqueIdentifierProxy,
		strategyBotRunRecordRepository: strategyBotRunRecordRepository,
		strategyBotRepository:          strategyBotRepository,
		frontendBaseUrl:                frontendBaseUrl,
	}
}

// OfferJournalLink leaves the round unchanged when no identifier can be minted, since a missing link must never cost the person the signal.
func (linkUseCase *TradeJournalLinkUseCase) OfferJournalLink(round strategybot.StrategyBotRoundDto) strategybot.StrategyBotRoundDto {
	linkDomain := NewTradeJournalLinkDomain(round)
	if !linkDomain.IsOffered() {
		return round
	}

	identifier, mintError := linkUseCase.opaqueIdentifierProxy.Mint()
	if mintError != nil {
		log.Printf("strategy bot round for %s: sent without a journal link: %v", round.Symbol, mintError)

		return round
	}

	round.JournalLinkIdentifier = identifier.Value
	round.JournalLinkUrl = linkDomain.UrlFor(linkUseCase.frontendBaseUrl, identifier.Value)

	return round
}

// FindOwnedRound answers the same not-found for a forgotten round and for somebody else's bot, so links cannot be probed.
func (linkUseCase *TradeJournalLinkUseCase) FindOwnedRound(
	executionContext context.Context, viewerID uint, journalLinkIdentifier string,
) (JournalLinkRoundDto, error) {
	runRecord, isRemembered, findError := linkUseCase.strategyBotRunRecordRepository.FindByJournalLinkIdentifier(
		executionContext, journalLinkIdentifier)
	if findError != nil {
		return JournalLinkRoundDto{}, findError
	}
	if !isRemembered {
		return JournalLinkRoundDto{}, fmt.Errorf("%w: 這一輪的建議已不在紀錄中", ErrJournalLinkNotFound)
	}

	strategyBot, botError := linkUseCase.strategyBotRepository.FindByID(executionContext, runRecord.StrategyBotID)
	if errors.Is(botError, strategybot.ErrStrategyBotNotFound) || (botError == nil && strategyBot.OwnerID != viewerID) {
		return JournalLinkRoundDto{}, fmt.Errorf("%w: 找不到這一輪的建議", ErrJournalLinkNotFound)
	}
	if botError != nil {
		return JournalLinkRoundDto{}, botError
	}

	return JournalLinkRoundDto{
		StrategyBotID:            strategyBot.ID,
		StrategyBotName:          strategyBot.Name,
		Symbol:                   runRecord.Symbol,
		MarketDataKind:           strategyBot.MarketDataKind,
		TradingStrategyID:        strategyBot.TradingStrategyID,
		RunNumber:                runRecord.RunNumber,
		RanAt:                    runRecord.RanAt.UTC(),
		Result:                   runRecord.Result,
		ReferencePrice:           runRecord.ReferencePrice,
		SuggestedStake:           runRecord.SuggestedStake,
		SuggestedQuantity:        runRecord.SuggestedQuantity,
		SuggestedDirection:       runRecord.SuggestedDirection,
		SuggestedLeverage:        runRecord.SuggestedLeverage,
		SuggestedStopLossPrice:   runRecord.SuggestedStopLossPrice,
		SuggestedTakeProfitPrice: runRecord.SuggestedTakeProfitPrice,
	}, nil
}

// FindOwnedRoundIfRemembered is nil for a blank identifier or a round that can no longer be read, so a trade can still be recorded without its source.
func (linkUseCase *TradeJournalLinkUseCase) FindOwnedRoundIfRemembered(
	executionContext context.Context, viewerID uint, journalLinkIdentifier string,
) *JournalLinkRoundDto {
	if journalLinkIdentifier == "" {
		return nil
	}

	linkRound, linkError := linkUseCase.FindOwnedRound(executionContext, viewerID, journalLinkIdentifier)
	if linkError != nil {
		return nil
	}

	return &linkRound
}

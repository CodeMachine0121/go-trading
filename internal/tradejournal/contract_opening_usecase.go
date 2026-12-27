package tradejournal

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ContractTradeOpeningUseCase works out the contract trade a person is about to record, and stores nothing.
type ContractTradeOpeningUseCase struct {
	contractTradingSymbolReader   IContractTradingSymbolReader
	followedStrategyUseCase       *FollowedStrategyUseCase
	ownedTradeTagUseCase          *OwnedTradeTagUseCase
	tradeJournalSettingRepository ITradeJournalSettingRepository
	tradeJournalLinkService       *TradeJournalLinkService
	now                           func() time.Time
}

func NewContractTradeOpeningUseCase(
	contractTradingSymbolReader IContractTradingSymbolReader,
	followedStrategyUseCase *FollowedStrategyUseCase,
	ownedTradeTagUseCase *OwnedTradeTagUseCase,
	tradeJournalSettingRepository ITradeJournalSettingRepository,
	tradeJournalLinkService *TradeJournalLinkService,
	now func() time.Time,
) *ContractTradeOpeningUseCase {
	return &ContractTradeOpeningUseCase{
		contractTradingSymbolReader:   contractTradingSymbolReader,
		followedStrategyUseCase:       followedStrategyUseCase,
		ownedTradeTagUseCase:          ownedTradeTagUseCase,
		tradeJournalSettingRepository: tradeJournalSettingRepository,
		tradeJournalLinkService:       tradeJournalLinkService,
		now:                           now,
	}
}

// Open copies the round a journal link named onto the trade; a round that can no longer be read or belongs to the spot
// journal simply leaves no source.
func (openingUseCase *ContractTradeOpeningUseCase) Open(
	executionContext context.Context, viewerID uint, writeDto ContractTradeRecordWriteDto,
) (ContractTradeRecordDomain, error) {
	linkRound := openingUseCase.tradeJournalLinkService.FindOwnedRoundIfRemembered(
		executionContext, viewerID, writeDto.JournalLinkIdentifier)

	contractSymbol, symbolError := market.NewTradingSymbolDomain(strings.TrimSpace(writeDto.Symbol))
	if symbolError != nil {
		return ContractTradeRecordDomain{}, fmt.Errorf("%w: %w", ErrContractTradeValidation, symbolError)
	}

	_, isRegistered, symbolFindError := openingUseCase.contractTradingSymbolReader.FindBySymbol(
		executionContext, contractSymbol.Value())
	if symbolFindError != nil {
		return ContractTradeRecordDomain{}, symbolFindError
	}
	if !isRegistered {
		return ContractTradeRecordDomain{}, fmt.Errorf(
			"%w: 找不到這個合約標的 %s", ErrContractTradeValidation, contractSymbol.Value())
	}

	if writeDto.TradingStrategyID != nil {
		readsContracts, strategyError := openingUseCase.followedStrategyUseCase.ReadsContracts(
			executionContext, viewerID, *writeDto.TradingStrategyID)
		if strategyError != nil {
			return ContractTradeRecordDomain{}, strategyError
		}
		if !readsContracts {
			return ContractTradeRecordDomain{}, fmt.Errorf("%w: 只能指名合約交易策略", ErrContractTradeValidation)
		}
	}

	setupTags, tagError := openingUseCase.ownedTradeTagUseCase.ListByIDs(executionContext, viewerID, writeDto.SetupTagIDs)
	if tagError != nil {
		return ContractTradeRecordDomain{}, tagError
	}

	setting, _, settingError := openingUseCase.tradeJournalSettingRepository.FindOneByUser(executionContext, viewerID)
	if settingError != nil {
		return ContractTradeRecordDomain{}, settingError
	}

	now := openingUseCase.now()
	recordDomain, validationError := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
		OwnerID: viewerID, Symbol: contractSymbol.Value(), Trade: writeDto,
		Fills: setting.ToDomain().PricedFills(writeDto.Fills(), now), SetupTags: setupTags,
	}, now)
	if validationError != nil {
		return ContractTradeRecordDomain{}, validationError
	}

	if linkRound != nil && linkRound.IsContract() {
		recordDomain.WithSource(*linkRound)
	}

	return recordDomain, nil
}

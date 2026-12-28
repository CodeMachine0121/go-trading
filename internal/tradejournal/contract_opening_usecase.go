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
	tradeJournalLinkUseCase       *TradeJournalLinkUseCase
	now                           func() time.Time
}

func NewContractTradeOpeningUseCase(
	contractTradingSymbolReader IContractTradingSymbolReader,
	followedStrategyUseCase *FollowedStrategyUseCase,
	ownedTradeTagUseCase *OwnedTradeTagUseCase,
	tradeJournalSettingRepository ITradeJournalSettingRepository,
	tradeJournalLinkUseCase *TradeJournalLinkUseCase,
	now func() time.Time,
) *ContractTradeOpeningUseCase {
	return &ContractTradeOpeningUseCase{
		contractTradingSymbolReader:   contractTradingSymbolReader,
		followedStrategyUseCase:       followedStrategyUseCase,
		ownedTradeTagUseCase:          ownedTradeTagUseCase,
		tradeJournalSettingRepository: tradeJournalSettingRepository,
		tradeJournalLinkUseCase:       tradeJournalLinkUseCase,
		now:                           now,
	}
}

// Open copies the round a journal link named onto the trade; a round that can no longer be read or belongs to the spot
// journal simply leaves no source.
func (u *ContractTradeOpeningUseCase) Open(
	ctx context.Context, viewerID uint, writeDto ContractTradeRecordWriteDto,
) (ContractTradeRecordDomain, error) {
	linkRound := u.tradeJournalLinkUseCase.GetOwnedRoundIfRemembered(
		ctx, viewerID, writeDto.JournalLinkIdentifier)

	contractSymbol, err := market.NewTradingSymbolDomain(strings.TrimSpace(writeDto.Symbol))
	if err != nil {
		return ContractTradeRecordDomain{}, fmt.Errorf("%w: %w", ErrContractTradeValidation, err)
	}

	_, isRegistered, err := u.contractTradingSymbolReader.FindBySymbol(
		ctx, contractSymbol.Value())
	if err != nil {
		return ContractTradeRecordDomain{}, err
	}
	if !isRegistered {
		return ContractTradeRecordDomain{}, fmt.Errorf(
			"%w: 找不到這個合約標的 %s", ErrContractTradeValidation, contractSymbol.Value())
	}

	if writeDto.TradingStrategyID != nil {
		readsContracts, strategyError := u.followedStrategyUseCase.ReadsContracts(
			ctx, viewerID, *writeDto.TradingStrategyID)
		if strategyError != nil {
			return ContractTradeRecordDomain{}, strategyError
		}
		if !readsContracts {
			return ContractTradeRecordDomain{}, fmt.Errorf("%w: 只能指名合約交易策略", ErrContractTradeValidation)
		}
	}

	setupTags, err := u.ownedTradeTagUseCase.ListByIDs(ctx, viewerID, writeDto.SetupTagIDs)
	if err != nil {
		return ContractTradeRecordDomain{}, err
	}

	setting, _, err := u.tradeJournalSettingRepository.FindByUser(ctx, viewerID)
	if err != nil {
		return ContractTradeRecordDomain{}, err
	}

	now := u.now()
	recordDomain, err := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
		OwnerID: viewerID, Symbol: contractSymbol.Value(), Trade: writeDto,
		Fills: setting.ToDomain().PricedFills(writeDto.Fills(), now), SetupTags: setupTags,
	}, now)
	if err != nil {
		return ContractTradeRecordDomain{}, err
	}

	if linkRound != nil && linkRound.IsContract() {
		recordDomain.WithSource(*linkRound)
	}

	return recordDomain, nil
}

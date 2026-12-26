package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/tradejournal"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

var journalEntryAt = time.Date(2026, 9, 25, 14, 3, 0, 0, time.UTC)

type contractTradeJournalApplicationUnderTest struct {
	application                             *application.ContractTradeJournalApplication
	journalService                          *service.ContractTradeJournalService
	contractTradeRecordRepository           *mocks.MockIContractTradeRecordRepository
	tradeTagRepository                      *mocks.MockITradeTagRepository
	tradeJournalSettingRepository           *mocks.MockITradeJournalSettingRepository
	tradingStrategyRepository               *tradingstrategy.MockTradingStrategyRepository
	contractTradingSymbolRepository         *tradingsymbol.MockContractTradingSymbolRepository
	contractMaintenanceMarginTierRepository *contractmarketdata.MockContractMaintenanceMarginTierRepository
	contractFundingRateSettlementRepository *contractmarketdata.MockContractFundingRateSettlementRepository
	kCandleContractRepository               *contractkcandle.MockKCandleContractRepository
	strategyBotRepository                   *strategybot.MockStrategyBotRepository
	strategyBotRunRecordRepository          *strategybot.MockStrategyBotRunRecordRepository
}

func newContractTradeJournalApplicationUnderTest(t *testing.T) contractTradeJournalApplicationUnderTest {
	mockController := gomock.NewController(t)
	fixture := contractTradeJournalApplicationUnderTest{
		contractTradeRecordRepository:           mocks.NewMockIContractTradeRecordRepository(mockController),
		tradeTagRepository:                      mocks.NewMockITradeTagRepository(mockController),
		tradeJournalSettingRepository:           mocks.NewMockITradeJournalSettingRepository(mockController),
		tradingStrategyRepository:               tradingstrategy.NewMockTradingStrategyRepository(mockController),
		contractTradingSymbolRepository:         tradingsymbol.NewMockContractTradingSymbolRepository(mockController),
		contractMaintenanceMarginTierRepository: contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController),
		contractFundingRateSettlementRepository: contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController),
		kCandleContractRepository:               contractkcandle.NewMockKCandleContractRepository(mockController),
		strategyBotRepository:                   strategybot.NewMockStrategyBotRepository(mockController),
		strategyBotRunRecordRepository:          strategybot.NewMockStrategyBotRunRecordRepository(mockController),
	}
	now := func() time.Time { return journalMoment }

	fixture.journalService = service.NewContractTradeJournalService(
		fixture.contractTradeRecordRepository, fixture.tradeTagRepository, fixture.tradeJournalSettingRepository,
		fixture.tradingStrategyRepository, fixture.contractTradingSymbolRepository,
		fixture.contractMaintenanceMarginTierRepository, fixture.contractFundingRateSettlementRepository,
		fixture.kCandleContractRepository, now)
	fixture.application = application.NewContractTradeJournalApplication(fixture.journalService,
		service.NewTradeJournalLinkService(user.NewMockOpaqueIdentifierProxy(mockController),
			fixture.strategyBotRunRecordRepository, fixture.strategyBotRepository, "https://console.example"))

	return fixture
}

// quietMarket answers every market read with nothing, so a test only arranges the reads it is about.
func (fixture contractTradeJournalApplicationUnderTest) quietMarket() {
	fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.ContractTradingSymbol{}, true, nil).AnyTimes()
	fixture.contractTradingSymbolRepository.EXPECT().FindBySymbols(gomock.Any(), gomock.Any()).
		DoAndReturn(registeredContracts).AnyTimes()
	fixture.contractFundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractFundingRateSettlement{}, nil).AnyTimes()
	fixture.kCandleContractRepository.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).
		Return([]contractkcandle.KCandleContract{}, nil).AnyTimes()
	fixture.kCandleContractRepository.EXPECT().FindPriceExtremesInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(kcandle.PriceExtremesVo{}, nil).AnyTimes()
	fixture.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return([]contractmarketdata.ContractMaintenanceMarginTier{}, nil).AnyTimes()
}

// registeredContracts answers every asked contract as registered, without a specification.
func registeredContracts(_ context.Context, symbols []string) ([]tradingsymbol.ContractTradingSymbol, error) {
	contractTradingSymbols := []tradingsymbol.ContractTradingSymbol{}
	for _, symbol := range symbols {
		contractTradingSymbols = append(contractTradingSymbols, tradingsymbol.ContractTradingSymbol{Symbol: symbol})
	}

	return contractTradingSymbols, nil
}

func (fixture contractTradeJournalApplicationUnderTest) withoutFeeRates() {
	fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(gomock.Any(), journalOwnerID).
		Return(tradejournal.TradeJournalSetting{}, false, nil).AnyTimes()
}

func journalFill(id uint, kind tradejournal.ContractTradeFillKindVo, filledAt time.Time, price string, quantity string) tradejournal.ContractTradeFill {
	return tradejournal.ContractTradeFill{
		ID: id, Kind: string(kind), FilledAt: filledAt, Price: decimal.RequireFromString(price),
		Quantity: decimal.RequireFromString(quantity), Liquidity: "taker",
	}
}

func aStoredOpenTrade() tradejournal.ContractTradeRecord {
	return tradejournal.ContractTradeRecord{
		ID: 27, OwnerID: journalOwnerID, Symbol: "BTCUSDT", Direction: "long", Leverage: decimal.NewFromInt(10),
		Status: string(tradejournal.ContractTradeStatusOpen), OpenedAt: journalEntryAt,
		Fills: []tradejournal.ContractTradeFill{journalFill(1, tradejournal.ContractTradeFillKindEntry, journalEntryAt, "97905", "0.051")},
	}
}

func aStoredClosedTrade() tradejournal.ContractTradeRecord {
	record := aStoredOpenTrade()
	closedAt := journalEntryAt.Add(26 * time.Hour)
	record.Status = string(tradejournal.ContractTradeStatusClosed)
	record.ClosedAt = &closedAt
	record.Fills = append(record.Fills, journalFill(2, tradejournal.ContractTradeFillKindExit, closedAt, "100420", "0.051"))

	return record
}

func aLongWrite() tradejournal.ContractTradeRecordWriteDto {
	return tradejournal.ContractTradeRecordWriteDto{
		Symbol: "btcusdt", Direction: "long", Leverage: decimal.NewFromInt(10),
		FirstEntryFill: tradejournal.ContractTradeFillWriteDto{
			Kind: "entry", FilledAt: &journalEntryAt,
			Price: decimal.RequireFromString("97905"), Quantity: decimal.RequireFromString("0.030"),
		},
	}
}

func echoCreated(_ context.Context, record tradejournal.ContractTradeRecord) (tradejournal.ContractTradeRecord, error) {
	record.ID = 31
	return record, nil
}

func echoSaved(_ context.Context, record tradejournal.ContractTradeRecord) (tradejournal.ContractTradeRecord, error) {
	return record, nil
}

func TestContractTradeJournalApplicationRecordTrade(t *testing.T) {
	t.Run("a long is recorded for the person, priced at their taker rate", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(gomock.Any(), journalOwnerID).
			Return(tradejournal.TradeJournalSetting{TakerFeeRate: percentage("0.05")}, true, nil)
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Len(0)).Return([]tradejournal.TradeTag{}, nil)
		fixture.contractTradeRecordRepository.EXPECT().
			FindOpenByOwnerSymbolDirection(gomock.Any(), journalOwnerID, "BTCUSDT", "long").
			Return(tradejournal.ContractTradeRecord{}, false, nil)
		fixture.contractTradeRecordRepository.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(echoCreated)
		fixture.quietMarket()

		recordDto, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, aLongWrite())

		require.NoError(t, err)
		assert.Equal(t, uint(31), recordDto.ID)
		assert.Equal(t, "BTCUSDT", recordDto.Symbol)
		assert.Equal(t, "open", recordDto.Status)
		require.Len(t, recordDto.Fills, 1)
		assert.Equal(t, "1.47", recordDto.Fills[0].Fee.StringFixed(2))
		assert.Equal(t, "0.03", recordDto.Position.String())
		assert.Nil(t, recordDto.TradingStrategyID)
	})

	t.Run("an unknown contract is refused", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), "ABCUSDT").
			Return(tradingsymbol.ContractTradingSymbol{}, false, nil)
		write := aLongWrite()
		write.Symbol = "ABCUSDT"

		_, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, write)

		require.ErrorIs(t, err, tradejournal.ErrContractTradeValidation)
		assert.Contains(t, err.Error(), "找不到這個合約標的 ABCUSDT")
	})

	t.Run("a blank symbol is refused", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		write := aLongWrite()
		write.Symbol = " "

		_, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, write)

		require.ErrorIs(t, err, tradejournal.ErrContractTradeValidation)
	})

	t.Run("a second open long on the same contract points at the first", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.withoutFeeRates()
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return([]tradejournal.TradeTag{}, nil)
		fixture.contractTradeRecordRepository.EXPECT().
			FindOpenByOwnerSymbolDirection(gomock.Any(), journalOwnerID, "BTCUSDT", "long").
			Return(aStoredOpenTrade(), true, nil)

		_, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, aLongWrite())

		require.ErrorIs(t, err, tradejournal.ErrContractTradeOpenPositionExists)
		assert.Contains(t, err.Error(), "BTCUSDT 做多 已有持倉中的 #27，請在那一筆加倉")
	})

	t.Run("the person's own contract strategy is linked", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.withoutFeeRates()
		strategy := tradingstrategy.TradingStrategy{ID: 12, OwnerID: journalOwnerID, Name: "BTC 趨勢跟隨", MarketDataKind: "contractKCandle"}
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(gomock.Any(), journalOwnerID, []uint{12}).
			Return([]tradingstrategy.TradingStrategy{strategy}, nil).Times(2)
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return([]tradejournal.TradeTag{}, nil)
		fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(tradejournal.ContractTradeRecord{}, false, nil)
		fixture.contractTradeRecordRepository.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(echoCreated)
		write := aLongWrite()
		write.TradingStrategyID = new(uint(12))

		recordDto, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, write)

		require.NoError(t, err)
		assert.Equal(t, uint(12), *recordDto.TradingStrategyID)
		assert.Equal(t, "BTC 趨勢跟隨", recordDto.TradingStrategyName)
	})

	t.Run("a spot strategy or somebody else's strategy cannot be linked", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(gomock.Any(), journalOwnerID, []uint{13}).
			Return([]tradingstrategy.TradingStrategy{{ID: 13, OwnerID: journalOwnerID, MarketDataKind: "kCandle"}}, nil)
		// Somebody else's strategy and a missing one both read as absent among the person's own.
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(gomock.Any(), journalOwnerID, []uint{14}).
			Return([]tradingstrategy.TradingStrategy{}, nil)
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(gomock.Any(), journalOwnerID, []uint{15}).
			Return([]tradingstrategy.TradingStrategy{}, nil)
		spotWrite, strangerWrite, missingWrite := aLongWrite(), aLongWrite(), aLongWrite()
		spotWrite.TradingStrategyID = new(uint(13))
		strangerWrite.TradingStrategyID = new(uint(14))
		missingWrite.TradingStrategyID = new(uint(15))

		_, spotError := fixture.application.RecordTrade(context.Background(), journalOwnerID, spotWrite)
		_, strangerError := fixture.application.RecordTrade(context.Background(), journalOwnerID, strangerWrite)
		_, missingError := fixture.application.RecordTrade(context.Background(), journalOwnerID, missingWrite)

		require.ErrorIs(t, spotError, tradejournal.ErrContractTradeValidation)
		assert.Contains(t, spotError.Error(), "只能指名合約交易策略")
		require.ErrorIs(t, strangerError, tradingstrategy.ErrTradingStrategyNotFound)
		require.ErrorIs(t, missingError, tradingstrategy.ErrTradingStrategyNotFound)
	})

	t.Run("somebody else's tag cannot be put on the trade", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), []uint{6}).
			Return([]tradejournal.TradeTag{{ID: 6, OwnerID: 99, Kind: "setup", Name: "突破"}}, nil)
		write := aLongWrite()
		write.SetupTagIDs = []uint{6}

		_, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, write)

		require.ErrorIs(t, err, tradejournal.ErrTradeTagNotFound)
	})

	t.Run("rule breaks and storage failures stop the recording", func(t *testing.T) {
		for name, arrange := range map[string]func(fixture contractTradeJournalApplicationUnderTest) (tradejournal.ContractTradeRecordWriteDto, error){
			"reading the contract": func(fixture contractTradeJournalApplicationUnderTest) (tradejournal.ContractTradeRecordWriteDto, error) {
				fixture.contractTradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
					Return(tradingsymbol.ContractTradingSymbol{}, false, errStorageDown)
				return aLongWrite(), errStorageDown
			},
			"reading tags": func(fixture contractTradeJournalApplicationUnderTest) (tradejournal.ContractTradeRecordWriteDto, error) {
				fixture.quietMarket()
				fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, errStorageDown)
				return aLongWrite(), errStorageDown
			},
			"reading fee rates": func(fixture contractTradeJournalApplicationUnderTest) (tradejournal.ContractTradeRecordWriteDto, error) {
				fixture.quietMarket()
				fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, nil)
				fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(gomock.Any(), gomock.Any()).
					Return(tradejournal.TradeJournalSetting{}, false, errStorageDown)
				return aLongWrite(), errStorageDown
			},
			"a leverage below one": func(fixture contractTradeJournalApplicationUnderTest) (tradejournal.ContractTradeRecordWriteDto, error) {
				fixture.quietMarket()
				fixture.withoutFeeRates()
				fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, nil)
				write := aLongWrite()
				write.Leverage = decimal.RequireFromString("0.5")
				return write, tradejournal.ErrContractTradeValidation
			},
			"looking for an open trade": func(fixture contractTradeJournalApplicationUnderTest) (tradejournal.ContractTradeRecordWriteDto, error) {
				fixture.quietMarket()
				fixture.withoutFeeRates()
				fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, nil)
				fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(tradejournal.ContractTradeRecord{}, false, errStorageDown)
				return aLongWrite(), errStorageDown
			},
			"a race lost to the open-trade rule": func(fixture contractTradeJournalApplicationUnderTest) (tradejournal.ContractTradeRecordWriteDto, error) {
				fixture.quietMarket()
				fixture.withoutFeeRates()
				fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, nil)
				fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(tradejournal.ContractTradeRecord{}, false, nil)
				fixture.contractTradeRecordRepository.EXPECT().Create(gomock.Any(), gomock.Any()).
					Return(tradejournal.ContractTradeRecord{}, tradejournal.ContractTradeOpenPositionExists("BTCUSDT", "做多", 0))
				return aLongWrite(), tradejournal.ErrContractTradeOpenPositionExists
			},
		} {
			t.Run(name, func(t *testing.T) {
				fixture := newContractTradeJournalApplicationUnderTest(t)
				write, expectedError := arrange(fixture)

				_, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, write)

				require.ErrorIs(t, err, expectedError)
			})
		}
	})
}

func TestContractTradeJournalApplicationChangesATrade(t *testing.T) {
	t.Run("selling everything back closes the trade", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.withoutFeeRates()
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(aStoredOpenTrade(), nil)
		fixture.contractTradeRecordRepository.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(echoSaved)
		exitAt := journalEntryAt.Add(26 * time.Hour)

		recordDto, err := fixture.application.AddFill(context.Background(), journalOwnerID, 27, tradejournal.ContractTradeFillWriteDto{
			Kind: "exit", FilledAt: &exitAt, Price: decimal.RequireFromString("100420"), Quantity: decimal.RequireFromString("0.051"),
		})

		require.NoError(t, err)
		assert.Equal(t, "closed", recordDto.Status)
		require.NotNil(t, recordDto.ClosedAt)
		assert.True(t, recordDto.ClosedAt.Equal(exitAt))
		assert.True(t, recordDto.Plan.Locked)
		assert.Equal(t, "100420", recordDto.AverageExitPrice.Decimal.String())
		assert.True(t, recordDto.Outcome.FeeRateMissing)
	})

	t.Run("a fill left without a time is dated now", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.withoutFeeRates()
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(aStoredOpenTrade(), nil)
		fixture.contractTradeRecordRepository.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(echoSaved)

		recordDto, err := fixture.application.AddFill(context.Background(), journalOwnerID, 27, tradejournal.ContractTradeFillWriteDto{
			Kind: "entry", Price: decimal.RequireFromString("97960"), Quantity: decimal.RequireFromString("0.021"),
		})

		require.NoError(t, err)
		assert.True(t, recordDto.Fills[1].FilledAt.Equal(journalMoment))
	})

	t.Run("somebody else's trade answers not found to every change", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		strangersTrade := aStoredOpenTrade()
		strangersTrade.OwnerID = 99
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(strangersTrade, nil).AnyTimes()
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
		ctx := context.Background()

		_, addError := fixture.application.AddFill(ctx, journalOwnerID, 27, tradejournal.ContractTradeFillWriteDto{})
		_, amendError := fixture.application.AmendFill(ctx, journalOwnerID, 27, 1, tradejournal.ContractTradeFillWriteDto{})
		_, removeError := fixture.application.RemoveFill(ctx, journalOwnerID, 27, 1)
		_, planError := fixture.application.AmendPlan(ctx, journalOwnerID, 27, tradejournal.ContractTradePlanWriteDto{})
		_, noteError := fixture.application.AddNote(ctx, journalOwnerID, 27, "hi")
		_, reviewError := fixture.application.WriteReview(ctx, journalOwnerID, 27, tradejournal.ContractTradeReviewWriteDto{})
		_, tagError := fixture.application.AssignSetupTags(ctx, journalOwnerID, 27, nil)
		_, getError := fixture.application.GetTrade(ctx, journalOwnerID, 27)
		deleteError := fixture.application.DeleteTrade(ctx, journalOwnerID, 27)

		for _, err := range []error{addError, amendError, removeError, planError, noteError, reviewError, tagError, getError, deleteError} {
			require.ErrorIs(t, err, tradejournal.ErrContractTradeNotFound)
			assert.Contains(t, err.Error(), "找不到這筆交易")
		}
	})

	t.Run("a closed trade's plan stays as it was", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.withoutFeeRates()
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(aStoredClosedTrade(), nil)

		_, err := fixture.application.AmendPlan(context.Background(), journalOwnerID, 27, tradejournal.ContractTradePlanWriteDto{
			PlannedStopLossPrice: percentage("96380")})

		require.ErrorIs(t, err, tradejournal.ErrContractTradeLocked)
	})

	t.Run("an open trade's fill, plan, note and tags change", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.withoutFeeRates()
		stored := aStoredOpenTrade()
		stored.Fills = append(stored.Fills, journalFill(2, tradejournal.ContractTradeFillKindEntry, journalEntryAt.Add(time.Minute), "97960", "0.021"))
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(stored, nil).AnyTimes()
		fixture.contractTradeRecordRepository.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(echoSaved).AnyTimes()
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), []uint{8}).
			Return([]tradejournal.TradeTag{{ID: 8, OwnerID: journalOwnerID, Kind: "setup", Name: "突破"}}, nil)
		ctx := context.Background()

		amended, amendError := fixture.application.AmendFill(ctx, journalOwnerID, 27, 1, tradejournal.ContractTradeFillWriteDto{
			Kind: "entry", FilledAt: &journalEntryAt, Price: decimal.RequireFromString("97900"), Quantity: decimal.RequireFromString("0.051")})
		removed, removeError := fixture.application.RemoveFill(ctx, journalOwnerID, 27, 2)
		planned, planError := fixture.application.AmendPlan(ctx, journalOwnerID, 27, tradejournal.ContractTradePlanWriteDto{
			PlannedStopLossPrice: percentage("96380"), EntryReason: "突破前高"})
		noted, noteError := fixture.application.AddNote(ctx, journalOwnerID, 27, "加碼太急")
		tagged, tagError := fixture.application.AssignSetupTags(ctx, journalOwnerID, 27, []uint{8})

		require.NoError(t, amendError)
		require.NoError(t, removeError)
		require.NoError(t, planError)
		require.NoError(t, noteError)
		require.NoError(t, tagError)
		assert.Equal(t, "97900", amended.Fills[0].Price.String())
		assert.Len(t, removed.Fills, 1)
		assert.Equal(t, "突破前高", planned.Plan.EntryReason)
		assert.Equal(t, "加碼太急", noted.Notes[0].Content)
		assert.Equal(t, "突破", tagged.SetupTags[0].Name)
	})

	t.Run("a closed trade is reviewed with its mistakes", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.withoutFeeRates()
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(aStoredClosedTrade(), nil)
		fixture.contractTradeRecordRepository.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(echoSaved)
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), []uint{4}).
			Return([]tradejournal.TradeTag{{ID: 4, OwnerID: journalOwnerID, Kind: "mistake", Name: "提早出場"}}, nil)

		recordDto, err := fixture.application.WriteReview(context.Background(), journalOwnerID, 27,
			tradejournal.ContractTradeReviewWriteDto{WentWrong: "提早出場", ExecutionScore: 4, MistakeTagIDs: []uint{4}})

		require.NoError(t, err)
		assert.Equal(t, "reviewed", recordDto.Status)
		require.NotNil(t, recordDto.Review)
		assert.Equal(t, 4, recordDto.Review.ExecutionScore)
		assert.Equal(t, "提早出場", recordDto.MistakeTags[0].Name)
	})

	t.Run("a deleted trade answers not found to every change and is never saved", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(12)).
			Return(tradejournal.ContractTradeRecord{}, tradejournal.ContractTradeNotFound(12)).AnyTimes()
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
		ctx := context.Background()

		_, addError := fixture.application.AddFill(ctx, journalOwnerID, 12, tradejournal.ContractTradeFillWriteDto{})
		_, amendError := fixture.application.AmendFill(ctx, journalOwnerID, 12, 1, tradejournal.ContractTradeFillWriteDto{})
		_, removeError := fixture.application.RemoveFill(ctx, journalOwnerID, 12, 1)
		_, planError := fixture.application.AmendPlan(ctx, journalOwnerID, 12, tradejournal.ContractTradePlanWriteDto{})
		_, noteError := fixture.application.AddNote(ctx, journalOwnerID, 12, "事後補記")
		_, reviewError := fixture.application.WriteReview(ctx, journalOwnerID, 12, tradejournal.ContractTradeReviewWriteDto{})
		_, tagError := fixture.application.AssignSetupTags(ctx, journalOwnerID, 12, nil)
		_, getError := fixture.application.GetTrade(ctx, journalOwnerID, 12)
		deleteError := fixture.application.DeleteTrade(ctx, journalOwnerID, 12)

		for _, err := range []error{addError, amendError, removeError, planError, noteError, reviewError, tagError, getError, deleteError} {
			require.ErrorIs(t, err, tradejournal.ErrContractTradeNotFound)
			assert.Contains(t, err.Error(), "找不到這筆交易")
		}
	})

	t.Run("failures while changing come back as they are", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(40)).Return(tradejournal.ContractTradeRecord{}, tradejournal.ContractTradeNotFound(40))
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(aStoredOpenTrade(), nil).AnyTimes()
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(gomock.Any(), journalOwnerID).
			Return(tradejournal.TradeJournalSetting{}, false, errStorageDown)
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, errStorageDown).Times(2)
		ctx := context.Background()

		_, missingError := fixture.application.AddNote(ctx, journalOwnerID, 40, "x")
		_, settingError := fixture.application.AddNote(ctx, journalOwnerID, 27, "x")
		_, reviewTagError := fixture.application.WriteReview(ctx, journalOwnerID, 27, tradejournal.ContractTradeReviewWriteDto{})
		_, setupTagError := fixture.application.AssignSetupTags(ctx, journalOwnerID, 27, []uint{1})

		require.ErrorIs(t, missingError, tradejournal.ErrContractTradeNotFound)
		require.ErrorIs(t, settingError, errStorageDown)
		require.ErrorIs(t, reviewTagError, errStorageDown)
		require.ErrorIs(t, setupTagError, errStorageDown)
	})

	t.Run("a refused change or a failed save writes nothing more", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.withoutFeeRates()
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(aStoredOpenTrade(), nil).Times(2)
		fixture.contractTradeRecordRepository.EXPECT().Save(gomock.Any(), gomock.Any()).Return(tradejournal.ContractTradeRecord{}, errStorageDown)

		_, blankNoteError := fixture.application.AddNote(context.Background(), journalOwnerID, 27, " ")
		_, saveError := fixture.application.AddNote(context.Background(), journalOwnerID, 27, "ok")

		require.ErrorIs(t, blankNoteError, tradejournal.ErrContractTradeValidation)
		require.ErrorIs(t, saveError, errStorageDown)
	})

	t.Run("a changed fee rate leaves fills already recorded as they were", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		stored := aStoredOpenTrade()
		stored.Fills[0].Fee = decimal.RequireFromString("1.47")
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(gomock.Any(), journalOwnerID).
			Return(tradejournal.TradeJournalSetting{TakerFeeRate: percentage("0.04")}, true, nil)
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(stored, nil)
		fixture.contractTradeRecordRepository.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(echoSaved)

		recordDto, err := fixture.application.AddNote(context.Background(), journalOwnerID, 27, "費率改了")

		require.NoError(t, err)
		assert.Equal(t, "1.47", recordDto.Fills[0].Fee.String())
	})

	t.Run("the person's own trade is kept on record as deleted at this moment", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(33)).Return(aStoredClosedTrade(), nil)
		fixture.contractTradeRecordRepository.EXPECT().MarkDeleted(gomock.Any(), uint(33), journalMoment.UTC()).Return(nil)

		require.NoError(t, fixture.application.DeleteTrade(context.Background(), journalOwnerID, 33))
	})

	t.Run("a trade deleted by a concurrent request is not found", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(33)).Return(aStoredClosedTrade(), nil)
		fixture.contractTradeRecordRepository.EXPECT().MarkDeleted(gomock.Any(), uint(33), gomock.Any()).
			Return(tradejournal.ContractTradeNotFound(33))

		err := fixture.application.DeleteTrade(context.Background(), journalOwnerID, 33)

		require.ErrorIs(t, err, tradejournal.ErrContractTradeNotFound)
	})

	t.Run("someone else's trade is not found and stays untouched", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		othersTrade := aStoredClosedTrade()
		othersTrade.OwnerID = journalOwnerID + 1
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(33)).Return(othersTrade, nil)

		err := fixture.application.DeleteTrade(context.Background(), journalOwnerID, 33)

		require.ErrorIs(t, err, tradejournal.ErrContractTradeNotFound)
	})
}

func TestContractTradeJournalApplicationGetTrade(t *testing.T) {
	t.Run("the detail brings funding, excursions, the floating profit and a liquidation estimate", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		stored := aStoredOpenTrade()
		stored.PlannedStopLossPrice = percentage("96380")
		stored.TradingStrategyID = new(uint(12))
		specifiedAt := journalMoment
		// The contract read for the market facts also sets the trading rules, so it is read once.
		fixture.contractTradingSymbolRepository.EXPECT().FindBySymbols(gomock.Any(), []string{"BTCUSDT"}).Return(
			[]tradingsymbol.ContractTradingSymbol{{
				Symbol: "BTCUSDT", TickSize: percentage("0.1"), MaintenanceMarginRate: percentage("0.005"), SpecificationUpdatedAt: &specifiedAt,
			}}, nil).Times(1)
		fixture.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), "BTCUSDT").Return(nil, nil)
		fixture.contractFundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), []kcandle.SymbolTimeWindowVo{
			{Symbol: "BTCUSDT", StartTime: journalEntryAt, EndTime: journalMoment},
		}).Return(
			[]contractmarketdata.ContractFundingRateSettlement{{
				Symbol: "BTCUSDT", SettlementTime: time.Date(2026, 9, 25, 16, 0, 0, 0, time.UTC),
				FundingRate: decimal.RequireFromString("0.0001"), MarkPrice: percentage("100000"),
			}}, nil)
		fixture.kCandleContractRepository.EXPECT().FindLatestBySymbols(gomock.Any(), []string{"BTCUSDT"}).
			Return([]contractkcandle.KCandleContract{{Symbol: "BTCUSDT", Close: decimal.RequireFromString("98500")}}, nil)
		fixture.kCandleContractRepository.EXPECT().FindPriceExtremesInRange(gomock.Any(), "BTCUSDT", journalEntryAt, journalMoment).
			Return(kcandle.PriceExtremesVo{HighestPrice: decimal.RequireFromString("100960"), LowestPrice: decimal.RequireFromString("97110"), Has: true}, nil)
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(stored, nil)
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(gomock.Any(), journalOwnerID, []uint{12}).
			Return([]tradingstrategy.TradingStrategy{}, nil)

		recordDto, err := fixture.application.GetTrade(context.Background(), journalOwnerID, 27)

		require.NoError(t, err)
		outcome := recordDto.Outcome
		assert.Equal(t, "-0.51", outcome.Funding.Amount.StringFixed(2))
		assert.True(t, outcome.Excursion.Available)
		assert.Equal(t, "30.35", outcome.FloatingProfit.Amount.StringFixed(2))
		assert.True(t, outcome.LiquidationPrice.Available)
		assert.True(t, recordDto.TradingStrategyDeleted)
	})

	t.Run("failed market reads only leave their own figures unavailable", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.contractTradingSymbolRepository.EXPECT().FindBySymbols(gomock.Any(), gomock.Any()).Return(nil, errStorageDown)
		fixture.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
		fixture.contractFundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), gomock.Any()).Return(nil, errStorageDown)
		fixture.kCandleContractRepository.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).Return(nil, errStorageDown)
		fixture.kCandleContractRepository.EXPECT().FindPriceExtremesInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(kcandle.PriceExtremesVo{}, errStorageDown)
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(aStoredOpenTrade(), nil)

		recordDto, err := fixture.application.GetTrade(context.Background(), journalOwnerID, 27)

		require.NoError(t, err)
		assert.Equal(t, "noSettlementData", recordDto.Outcome.Funding.UnavailableReason)
		assert.Equal(t, "noLatestPrice", recordDto.Outcome.FloatingProfit.UnavailableReason)
		assert.Equal(t, "noMarketData", recordDto.Outcome.Excursion.UnavailableReason)
		assert.Equal(t, "noTradingSpecification", recordDto.Outcome.LiquidationPrice.UnavailableReason)
	})

	t.Run("margin tiers that cannot be read leave no estimate", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.contractMaintenanceMarginTierRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).Return(nil, errStorageDown)
		fixture.quietMarket()
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(aStoredOpenTrade(), nil)

		recordDto, err := fixture.application.GetTrade(context.Background(), journalOwnerID, 27)

		require.NoError(t, err)
		assert.Equal(t, "noTradingSpecification", recordDto.Outcome.LiquidationPrice.UnavailableReason)
	})

	t.Run("a long holding reads every settlement of its window in one call", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		settlements := make([]contractmarketdata.ContractFundingRateSettlement, 1001)
		for index := range settlements {
			settlements[index] = contractmarketdata.ContractFundingRateSettlement{
				Symbol: "BTCUSDT", SettlementTime: journalEntryAt.Add(time.Duration(index+1) * time.Minute), FundingRate: decimal.Zero,
			}
		}
		fixture.contractFundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), gomock.Any()).
			Return(settlements, nil).Times(1)
		fixture.quietMarket()
		fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(aStoredOpenTrade(), nil)

		recordDto, err := fixture.application.GetTrade(context.Background(), journalOwnerID, 27)

		require.NoError(t, err)
		assert.Equal(t, 1001, recordDto.Outcome.Funding.SettlementCount)
	})
}

func TestContractTradeJournalApplicationListTrades(t *testing.T) {
	t.Run("the list narrows as asked and names the linked strategies", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		linked := aStoredOpenTrade()
		linked.TradingStrategyID = new(uint(12))
		orphaned := aStoredClosedTrade()
		orphaned.ID = 26
		orphaned.TradingStrategyID = new(uint(13))
		openedSince := journalMoment.AddDate(0, 0, -7)
		fixture.contractTradeRecordRepository.EXPECT().FindPageByOwner(gomock.Any(), journalOwnerID, tradejournal.TradeListFilterVo{
			Status: "open", Symbol: "BTCUSDT", OpenedSince: &openedSince, Limit: 20,
		}).Return([]tradejournal.ContractTradeRecord{linked, orphaned}, int64(2), nil)
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(gomock.Any(), journalOwnerID, []uint{12, 13}).
			Return([]tradingstrategy.TradingStrategy{{ID: 12, Name: "BTC 趨勢跟隨"}}, nil)

		page, err := fixture.application.ListTrades(context.Background(), journalOwnerID,
			tradejournal.ContractTradeListQueryDto{Status: "open", Symbol: "btcusdt", Period: "7d"})

		require.NoError(t, err)
		assert.Equal(t, int64(2), page.TotalCount)
		assert.Equal(t, "BTC 趨勢跟隨", page.Trades[0].TradingStrategyName)
		assert.False(t, page.Trades[0].TradingStrategyDeleted)
		assert.True(t, page.Trades[1].TradingStrategyDeleted)
		assert.Equal(t, "notComputed", page.Trades[0].Outcome.Excursion.UnavailableReason)
	})

	t.Run("the limit is capped and names that cannot be read orphan nothing", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		linked := aStoredOpenTrade()
		linked.TradingStrategyID = new(uint(12))
		fixture.contractTradeRecordRepository.EXPECT().FindPageByOwner(gomock.Any(), journalOwnerID, tradejournal.TradeListFilterVo{Limit: 200}).
			Return([]tradejournal.ContractTradeRecord{linked}, int64(1), nil)
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(gomock.Any(), journalOwnerID, []uint{12}).
			Return(nil, errStorageDown)

		page, err := fixture.application.ListTrades(context.Background(), journalOwnerID, tradejournal.ContractTradeListQueryDto{Limit: 500})

		require.NoError(t, err)
		assert.False(t, page.Trades[0].TradingStrategyDeleted)
	})

	t.Run("an unknown status, symbol or period is refused, and a failed read comes back", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.contractTradeRecordRepository.EXPECT().FindPageByOwner(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, int64(0), errStorageDown)

		_, statusError := fixture.application.ListTrades(context.Background(), journalOwnerID, tradejournal.ContractTradeListQueryDto{Status: "planned"})
		_, symbolError := fixture.application.ListTrades(context.Background(), journalOwnerID, tradejournal.ContractTradeListQueryDto{Symbol: "BTC\x00USDT"})
		_, periodError := fixture.application.ListTrades(context.Background(), journalOwnerID, tradejournal.ContractTradeListQueryDto{Period: "1y"})
		_, readError := fixture.application.ListTrades(context.Background(), journalOwnerID, tradejournal.ContractTradeListQueryDto{})

		require.ErrorIs(t, statusError, tradejournal.ErrContractTradeValidation)
		assert.Contains(t, statusError.Error(), "狀態只有 open、closed 與 reviewed")
		require.ErrorIs(t, symbolError, tradejournal.ErrContractTradeValidation)
		require.ErrorIs(t, periodError, tradejournal.ErrContractTradeValidation)
		require.ErrorIs(t, readError, errStorageDown)
	})
}

func TestContractTradeJournalApplicationGivesEachTradeOnlyItsOwnSettlements(t *testing.T) {
	fixture := newContractTradeJournalApplicationUnderTest(t)
	earlier := aStoredClosedTrade()
	earlier.ID = 20
	earlierClosedAt := journalEntryAt.Add(-20 * time.Hour)
	earlier.OpenedAt = journalEntryAt.Add(-30 * time.Hour)
	earlier.ClosedAt = &earlierClosedAt
	earlier.Fills[0].FilledAt = earlier.OpenedAt
	earlier.Fills[1].FilledAt = earlierClosedAt
	later := aStoredClosedTrade()
	stillOpen := aStoredOpenTrade()
	stillOpen.ID = 21
	stillOpen.Direction = "short"
	fixture.contractFundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), gomock.Any()).Return(
		[]contractmarketdata.ContractFundingRateSettlement{
			{Symbol: "BTCUSDT", SettlementTime: journalEntryAt.Add(2 * time.Hour), FundingRate: decimal.RequireFromString("0.0001"), MarkPrice: percentage("100000")},
		}, nil)
	fixture.quietMarket()
	fixture.contractTradeRecordRepository.EXPECT().FindPageByOwner(gomock.Any(), journalOwnerID, gomock.Any()).
		Return([]tradejournal.ContractTradeRecord{later, earlier, stillOpen}, int64(3), nil)

	page, err := fixture.application.ListTrades(context.Background(), journalOwnerID, tradejournal.ContractTradeListQueryDto{})

	require.NoError(t, err)
	require.Len(t, page.Trades, 3)
	assert.Equal(t, 1, page.Trades[0].Outcome.Funding.SettlementCount)
	assert.Equal(t, "noSettlementData", page.Trades[1].Outcome.Funding.UnavailableReason)
}

func TestContractTradeJournalApplicationGetStatistics(t *testing.T) {
	t.Run("the last thirty days of closed trades by default", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		closedSince := journalMoment.AddDate(0, 0, -30)
		winning := aStoredClosedTrade()
		winning.PlannedStopLossPrice = percentage("96380")
		losing := aStoredClosedTrade()
		losing.ID = 28
		losing.Fills[1].Price = decimal.RequireFromString("97000")
		fixture.contractTradeRecordRepository.EXPECT().FindClosedByOwner(gomock.Any(), journalOwnerID, &closedSince).
			Return([]tradejournal.ContractTradeRecord{winning, losing}, nil)

		statistics, err := fixture.application.GetStatistics(context.Background(), journalOwnerID, "")

		require.NoError(t, err)
		assert.Equal(t, "30d", statistics.Period)
		assert.Equal(t, 2, statistics.ClosedTradeCount)
		assert.InDelta(t, 0.5, *statistics.WinRate, 0.0001)
		assert.Equal(t, 1, statistics.RExcludedCount)
	})

	t.Run("an unknown period is refused and a failed read comes back", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.contractTradeRecordRepository.EXPECT().FindClosedByOwner(gomock.Any(), journalOwnerID, nil).Return(nil, errStorageDown)

		_, periodError := fixture.application.GetStatistics(context.Background(), journalOwnerID, "1y")
		_, readError := fixture.application.GetStatistics(context.Background(), journalOwnerID, "all")

		require.ErrorIs(t, periodError, tradejournal.ErrContractTradeValidation)
		require.ErrorIs(t, readError, errStorageDown)
	})
}

func theBotAndItsRound() (strategybot.StrategyBot, strategybot.StrategyBotRunRecord) {
	return strategybot.StrategyBot{ID: 3, OwnerID: journalOwnerID, Name: "BTC 趨勢跟隨", WatchedSymbols: []strategybot.StrategyBotWatchedSymbol{{Symbol: "BTCUSDT"}}, TradingStrategyID: 12,
			MarketDataKind: string(market.MarketDataKindContractKCandle)},
		strategybot.StrategyBotRunRecord{
			StrategyBotID: 3, Symbol: "BTCUSDT", RunNumber: 412, RanAt: journalEntryAt.Add(-3 * time.Minute),
			SuggestedDirection: "long", SuggestedLeverage: percentage("10"),
			SuggestedStopLossPrice: percentage("96380"), SuggestedTakeProfitPrice: percentage("100785"),
			ReferencePrice: percentage("97850"), SuggestedQuantity: percentage("0.051"),
			JournalLinkIdentifier: "round-link-1",
		}
}

func TestContractTradeJournalApplicationPrepareJournalLink(t *testing.T) {
	t.Run("a spot bot's link does not open in the contract journal", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		strategyBot, runRecord := theBotAndItsRound()
		strategyBot.MarketDataKind = string(market.MarketDataKindKCandle)
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "round-link-1").Return(runRecord, true, nil)
		fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(strategyBot, nil)

		_, err := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "round-link-1")

		require.ErrorIs(t, err, tradejournal.ErrJournalLinkNotFound)
		assert.Contains(t, err.Error(), "這條連結屬於現貨交易日誌")
	})

	t.Run("the round as it was fills in a new trade", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		strategyBot, runRecord := theBotAndItsRound()
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "round-link-1").Return(runRecord, true, nil)
		fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(strategyBot, nil)
		fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), journalOwnerID, "BTCUSDT", "long").
			Return(tradejournal.ContractTradeRecord{}, false, nil)

		prefill, err := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "round-link-1")

		require.NoError(t, err)
		assert.Equal(t, "newTrade", prefill.Mode)
		assert.Equal(t, "BTCUSDT", prefill.Symbol)
		assert.Equal(t, "long", prefill.Direction)
		assert.Equal(t, "10", prefill.Leverage.Decimal.String())
		assert.Equal(t, "96380", prefill.PlannedStopLossPrice.Decimal.String())
		assert.Equal(t, "100785", prefill.PlannedTakeProfitPrice.Decimal.String())
		assert.Equal(t, uint(12), *prefill.TradingStrategyID)
		assert.Equal(t, "97850", prefill.EntryPrice.Decimal.String())
		assert.Equal(t, "0.051", prefill.Quantity.Decimal.String())
		assert.True(t, prefill.EntryPriceNeedsConfirmation)
		assert.Equal(t, 412, prefill.RunNumber)
		assert.Equal(t, "BTC 趨勢跟隨", prefill.StrategyBotName)
		assert.Empty(t, prefill.MissingReferenceReason)
	})

	t.Run("holding the symbol already turns it into an entry fill for that trade", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		strategyBot, runRecord := theBotAndItsRound()
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "round-link-1").Return(runRecord, true, nil)
		fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(strategyBot, nil)
		fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), journalOwnerID, "BTCUSDT", "long").
			Return(aStoredOpenTrade(), true, nil)

		prefill, err := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "round-link-1")

		require.NoError(t, err)
		assert.Equal(t, "addEntryFill", prefill.Mode)
		assert.Equal(t, uint(27), *prefill.TargetTradeID)
		assert.Equal(t, "97850", prefill.EntryPrice.Decimal.String())
	})

	t.Run("a round from before reference prices were kept says so", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		strategyBot, runRecord := theBotAndItsRound()
		runRecord.ReferencePrice = decimal.NullDecimal{}
		runRecord.SuggestedQuantity = decimal.NullDecimal{}
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "round-link-1").Return(runRecord, true, nil)
		fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(strategyBot, nil)
		fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(tradejournal.ContractTradeRecord{}, false, nil)

		prefill, err := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "round-link-1")

		require.NoError(t, err)
		assert.False(t, prefill.EntryPrice.Valid)
		assert.Equal(t, "roundPredatesReferencePrices", prefill.MissingReferenceReason)
	})

	t.Run("a forgotten round, somebody else's bot or a deleted bot answers not found", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		strategyBot, runRecord := theBotAndItsRound()
		strangersBot := strategyBot
		strangersBot.OwnerID = 99
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "gone").Return(strategybot.StrategyBotRunRecord{}, false, nil)
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "round-link-1").Return(runRecord, true, nil).Times(2)
		gomock.InOrder(
			fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(strangersBot, nil),
			fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(strategybot.StrategyBot{}, strategybot.StrategyBotNotFound(3)),
		)

		_, forgottenError := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "gone")
		_, strangerError := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "round-link-1")
		_, deletedError := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "round-link-1")

		require.ErrorIs(t, forgottenError, tradejournal.ErrJournalLinkNotFound)
		assert.Contains(t, forgottenError.Error(), "這一輪的建議已不在紀錄中")
		require.ErrorIs(t, strangerError, tradejournal.ErrJournalLinkNotFound)
		assert.Contains(t, strangerError.Error(), "找不到這一輪的建議")
		require.ErrorIs(t, deletedError, tradejournal.ErrJournalLinkNotFound)
	})

	t.Run("storage failures come back as they are", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		strategyBot, runRecord := theBotAndItsRound()
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "a").Return(strategybot.StrategyBotRunRecord{}, false, errStorageDown)
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "round-link-1").Return(runRecord, true, nil).Times(2)
		gomock.InOrder(
			fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(strategybot.StrategyBot{}, errStorageDown),
			fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(strategyBot, nil),
		)
		fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(tradejournal.ContractTradeRecord{}, false, errStorageDown)

		_, runError := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "a")
		_, botError := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "round-link-1")
		_, openError := fixture.application.PrepareJournalLink(context.Background(), journalOwnerID, "round-link-1")

		require.ErrorIs(t, runError, errStorageDown)
		require.ErrorIs(t, botError, errStorageDown)
		require.ErrorIs(t, openError, errStorageDown)
	})
}

func TestContractTradeJournalApplicationRecordsWhereATradeCameFrom(t *testing.T) {
	t.Run("saving from a link keeps the round's suggestion and measures the slippage", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.withoutFeeRates()
		strategyBot, runRecord := theBotAndItsRound()
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, nil)
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "round-link-1").Return(runRecord, true, nil)
		fixture.strategyBotRepository.EXPECT().FindOne(gomock.Any(), uint(3)).Return(strategyBot, nil)
		fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(tradejournal.ContractTradeRecord{}, false, nil)
		fixture.contractTradeRecordRepository.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(echoCreated)
		write := aLongWrite()
		write.JournalLinkIdentifier = "round-link-1"

		recordDto, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, write)

		require.NoError(t, err)
		require.NotNil(t, recordDto.Source)
		assert.Equal(t, 412, recordDto.Source.RunNumber)
		assert.Equal(t, "BTC 趨勢跟隨", recordDto.Source.StrategyBotName)
		assert.Equal(t, "97850", recordDto.Source.ReferencePrice.Decimal.String())
		assert.Equal(t, "96380", recordDto.Source.SuggestedStopLossPrice.Decimal.String())
		assert.Equal(t, "100785", recordDto.Source.SuggestedTakeProfitPrice.Decimal.String())
		require.NotNil(t, recordDto.Outcome.EntrySlippagePercentage)
		assert.InDelta(t, 0.06, *recordDto.Outcome.EntrySlippagePercentage, 0.005)
	})

	t.Run("a link forgotten since the page opened still records the trade, without a source", func(t *testing.T) {
		fixture := newContractTradeJournalApplicationUnderTest(t)
		fixture.quietMarket()
		fixture.withoutFeeRates()
		fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return(nil, nil)
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(gomock.Any(), "gone").
			Return(strategybot.StrategyBotRunRecord{}, false, nil)
		fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(tradejournal.ContractTradeRecord{}, false, nil)
		fixture.contractTradeRecordRepository.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(echoCreated)
		write := aLongWrite()
		write.JournalLinkIdentifier = "gone"

		recordDto, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, write)

		require.NoError(t, err)
		assert.Nil(t, recordDto.Source)
	})
}

func aClosedTradeOn(id uint, symbol string, openedAt time.Time, closedAt time.Time) tradejournal.ContractTradeRecord {
	record := aStoredClosedTrade()
	record.ID = id
	record.Symbol = symbol
	record.OpenedAt = openedAt
	record.ClosedAt = &closedAt
	record.Fills[0].FilledAt = openedAt
	record.Fills[1].FilledAt = closedAt

	return record
}

func TestContractTradeJournalApplicationReadsMarketFactsOncePerPage(t *testing.T) {
	closedAt := journalEntryAt.Add(26 * time.Hour)
	testCases := []struct {
		name    string
		records []tradejournal.ContractTradeRecord
		arrange func(fixture contractTradeJournalApplicationUnderTest)
		verify  func(t *testing.T, page tradejournal.ContractTradeRecordPageDto)
	}{
		{
			name: "two symbols and one open trade cost one read of each kind",
			records: []tradejournal.ContractTradeRecord{
				aStoredOpenTrade(),
				aClosedTradeOn(26, "BTCUSDT", journalEntryAt.Add(-10*time.Hour), closedAt),
				aClosedTradeOn(25, "ETHUSDT", journalEntryAt, closedAt),
			},
			arrange: func(fixture contractTradeJournalApplicationUnderTest) {
				fixture.contractTradingSymbolRepository.EXPECT().FindBySymbols(gomock.Any(), []string{"BTCUSDT", "ETHUSDT"}).
					DoAndReturn(registeredContracts).Times(1)
				fixture.contractFundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), []kcandle.SymbolTimeWindowVo{
					{Symbol: "BTCUSDT", StartTime: journalEntryAt.Add(-10 * time.Hour), EndTime: journalMoment},
					{Symbol: "ETHUSDT", StartTime: journalEntryAt, EndTime: closedAt},
				}).Return([]contractmarketdata.ContractFundingRateSettlement{}, nil).Times(1)
				fixture.kCandleContractRepository.EXPECT().FindLatestBySymbols(gomock.Any(), []string{"BTCUSDT"}).
					Return([]contractkcandle.KCandleContract{{Symbol: "BTCUSDT", Close: decimal.RequireFromString("98500")}}, nil).Times(1)
			},
			verify: func(t *testing.T, page tradejournal.ContractTradeRecordPageDto) {
				require.Len(t, page.Trades, 3)
				assert.Equal(t, "30.35", page.Trades[0].Outcome.FloatingProfit.Amount.StringFixed(2))
			},
		},
		{
			name:    "a page with nothing open and no strategy reads no latest price and no names",
			records: []tradejournal.ContractTradeRecord{aClosedTradeOn(25, "ETHUSDT", journalEntryAt, closedAt)},
			arrange: func(fixture contractTradeJournalApplicationUnderTest) {
				fixture.contractTradingSymbolRepository.EXPECT().FindBySymbols(gomock.Any(), gomock.Any()).
					DoAndReturn(registeredContracts).Times(1)
				fixture.contractFundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), gomock.Any()).
					Return([]contractmarketdata.ContractFundingRateSettlement{}, nil).Times(1)
				fixture.kCandleContractRepository.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).Times(0)
				fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(gomock.Any(), gomock.Any(), gomock.Any()).Times(0)
			},
			verify: func(t *testing.T, page tradejournal.ContractTradeRecordPageDto) {
				require.Len(t, page.Trades, 1)
				assert.False(t, page.Trades[0].TradingStrategyDeleted)
			},
		},
		{
			name: "unreadable settlements and prices are reported missing, not zero",
			records: []tradejournal.ContractTradeRecord{
				aStoredOpenTrade(),
				aClosedTradeOn(25, "ETHUSDT", journalEntryAt, closedAt),
			},
			arrange: func(fixture contractTradeJournalApplicationUnderTest) {
				fixture.contractTradingSymbolRepository.EXPECT().FindBySymbols(gomock.Any(), gomock.Any()).Return(nil, errStorageDown)
				fixture.contractFundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), gomock.Any()).
					Return(nil, errStorageDown)
				fixture.kCandleContractRepository.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).Return(nil, errStorageDown)
			},
			verify: func(t *testing.T, page tradejournal.ContractTradeRecordPageDto) {
				require.Len(t, page.Trades, 2)
				assert.Equal(t, "noLatestPrice", page.Trades[0].Outcome.FloatingProfit.UnavailableReason)
				assert.Equal(t, "noSettlementData", page.Trades[1].Outcome.Funding.UnavailableReason)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newContractTradeJournalApplicationUnderTest(t)
			testCase.arrange(fixture)
			fixture.contractTradeRecordRepository.EXPECT().FindPageByOwner(gomock.Any(), journalOwnerID, gomock.Any()).
				Return(testCase.records, int64(len(testCase.records)), nil)

			page, err := fixture.application.ListTrades(context.Background(), journalOwnerID, tradejournal.ContractTradeListQueryDto{})

			require.NoError(t, err)
			testCase.verify(t, page)
		})
	}
}

func TestContractTradeJournalApplicationStatisticsReadFundingOverTheWholeHolding(t *testing.T) {
	fixture := newContractTradeJournalApplicationUnderTest(t)
	openedAt := journalMoment.AddDate(0, 0, -40)
	closedAt := journalMoment.AddDate(0, 0, -5)
	longHeld := aClosedTradeOn(30, "BTCUSDT", openedAt, closedAt)
	closedSince := journalMoment.AddDate(0, 0, -30)
	fixture.contractTradeRecordRepository.EXPECT().FindClosedByOwner(gomock.Any(), journalOwnerID, &closedSince).
		Return([]tradejournal.ContractTradeRecord{longHeld}, nil)
	fixture.contractTradingSymbolRepository.EXPECT().FindBySymbols(gomock.Any(), gomock.Any()).DoAndReturn(registeredContracts)
	// The window starts at the opening, not at the start of the period, so funding paid before the period still counts.
	fixture.contractFundingRateSettlementRepository.EXPECT().FindInSymbolWindows(gomock.Any(), []kcandle.SymbolTimeWindowVo{
		{Symbol: "BTCUSDT", StartTime: openedAt, EndTime: closedAt},
	}).Return([]contractmarketdata.ContractFundingRateSettlement{}, nil).Times(1)

	statistics, err := fixture.application.GetStatistics(context.Background(), journalOwnerID, "30d")

	require.NoError(t, err)
	assert.Equal(t, 1, statistics.ClosedTradeCount)
}

func TestContractTradeJournalApplicationRecordsSeveralFillsAtOnce(t *testing.T) {
	fillAt := func(offset time.Duration) *time.Time {
		filledAt := journalEntryAt.Add(offset)
		return &filledAt
	}
	testCases := []struct {
		name             string
		additionalFills  []tradejournal.ContractTradeFillWriteDto
		expectedError    error
		expectedCreates  int
		expectedPosition string
	}{
		{
			name: "the first fill and the further ones are created as one trade",
			additionalFills: []tradejournal.ContractTradeFillWriteDto{
				{Kind: "entry", FilledAt: fillAt(time.Minute), Price: decimal.RequireFromString("98000"), Quantity: decimal.RequireFromString("0.011")},
				{Kind: "exit", FilledAt: fillAt(time.Hour), Price: decimal.RequireFromString("99000"), Quantity: decimal.RequireFromString("0.020")},
			},
			expectedCreates:  1,
			expectedPosition: "0.021",
		},
		{
			name: "one fill the trade cannot take stores nothing",
			additionalFills: []tradejournal.ContractTradeFillWriteDto{
				{Kind: "entry", FilledAt: fillAt(time.Minute), Price: decimal.RequireFromString("98000"), Quantity: decimal.RequireFromString("0.011")},
				{Kind: "exit", FilledAt: fillAt(time.Hour), Price: decimal.RequireFromString("99000"), Quantity: decimal.RequireFromString("0.050")},
			},
			expectedError:   tradejournal.ErrContractTradeValidation,
			expectedCreates: 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newContractTradeJournalApplicationUnderTest(t)
			fixture.quietMarket()
			fixture.withoutFeeRates()
			fixture.tradeTagRepository.EXPECT().FindByIDs(gomock.Any(), gomock.Any()).Return([]tradejournal.TradeTag{}, nil)
			fixture.contractTradeRecordRepository.EXPECT().FindOpenByOwnerSymbolDirection(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(tradejournal.ContractTradeRecord{}, false, nil).Times(testCase.expectedCreates)
			createdFillCount := 0
			fixture.contractTradeRecordRepository.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(
				func(executionContext context.Context, record tradejournal.ContractTradeRecord) (tradejournal.ContractTradeRecord, error) {
					createdFillCount = len(record.Fills)
					return echoCreated(executionContext, record)
				}).Times(testCase.expectedCreates)
			write := aLongWrite()
			write.AdditionalFills = testCase.additionalFills

			recordDto, err := fixture.application.RecordTrade(context.Background(), journalOwnerID, write)

			if testCase.expectedError != nil {
				require.ErrorIs(t, err, testCase.expectedError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 3, createdFillCount)
			assert.Equal(t, testCase.expectedPosition, recordDto.Position.String())
		})
	}
}

func TestContractTradeJournalApplicationAddsSeveralFillsAtOnce(t *testing.T) {
	addedAt := journalEntryAt.Add(time.Hour)
	exitAt := journalEntryAt.Add(26 * time.Hour)
	testCases := []struct {
		name          string
		stored        tradejournal.ContractTradeRecord
		fills         []tradejournal.ContractTradeFillWriteDto
		expectedError error
		expectedSaves int
		expectedFills int
	}{
		{
			name:   "every fill lands in one save and the detail is worked out once",
			stored: aStoredOpenTrade(),
			fills: []tradejournal.ContractTradeFillWriteDto{
				{Kind: "entry", FilledAt: &addedAt, Price: decimal.RequireFromString("97960"), Quantity: decimal.RequireFromString("0.021")},
				{Kind: "exit", FilledAt: &exitAt, Price: decimal.RequireFromString("100420"), Quantity: decimal.RequireFromString("0.072")},
			},
			expectedSaves: 1,
			expectedFills: 3,
		},
		{
			name:   "a fill the trade cannot take saves none of them",
			stored: aStoredOpenTrade(),
			fills: []tradejournal.ContractTradeFillWriteDto{
				{Kind: "entry", FilledAt: &addedAt, Price: decimal.RequireFromString("97960"), Quantity: decimal.RequireFromString("0.021")},
				{Kind: "exit", FilledAt: &exitAt, Price: decimal.RequireFromString("100420"), Quantity: decimal.RequireFromString("0.500")},
			},
			expectedError: tradejournal.ErrContractTradeValidation,
		},
		{
			name:          "an empty batch is refused",
			stored:        aStoredOpenTrade(),
			fills:         []tradejournal.ContractTradeFillWriteDto{},
			expectedError: tradejournal.ErrContractTradeValidation,
		},
		{
			name:   "a closed trade takes no batch",
			stored: aStoredClosedTrade(),
			fills: []tradejournal.ContractTradeFillWriteDto{
				{Kind: "entry", FilledAt: &addedAt, Price: decimal.RequireFromString("97960"), Quantity: decimal.RequireFromString("0.021")},
			},
			expectedError: tradejournal.ErrContractTradeLocked,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newContractTradeJournalApplicationUnderTest(t)
			fixture.withoutFeeRates()
			fixture.contractTradeRecordRepository.EXPECT().FindOne(gomock.Any(), uint(27)).Return(testCase.stored, nil)
			fixture.contractTradeRecordRepository.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(echoSaved).
				Times(testCase.expectedSaves)
			// The excursion is read only by the detail, so it counts how many times the detail was worked out.
			fixture.kCandleContractRepository.EXPECT().FindPriceExtremesInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				Return(kcandle.PriceExtremesVo{}, nil).Times(testCase.expectedSaves)
			fixture.quietMarket()

			recordDto, err := fixture.application.AddFills(context.Background(), journalOwnerID, 27, testCase.fills)

			if testCase.expectedError != nil {
				require.ErrorIs(t, err, testCase.expectedError)
				return
			}
			require.NoError(t, err)
			assert.Len(t, recordDto.Fills, testCase.expectedFills)
			assert.Equal(t, "closed", recordDto.Status)
		})
	}
}

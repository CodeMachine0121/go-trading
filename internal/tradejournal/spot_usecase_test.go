package tradejournal

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategybot"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/indicatortest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/tradingsymboltest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// journalQueryMaxResults is how many candles a replay beside a journal may read.
const journalQueryMaxResults = 1000

var journalBuyAt = time.Date(2026, 9, 24, 1, 5, 0, 0, time.UTC)

type spotTradeJournalUseCaseUnderTest struct {
	useCase                        *SpotTradeJournalUseCase
	spotTradeRecordRepository      *MockSpotTradeRecordRepository
	tradeTagRepository             *MockTradeTagRepository
	tradingStrategyRepository      *tradingstrategy.MockTradingStrategyRepository
	tradingSymbolRepository        *tradingsymbol.MockTradingSymbolRepository
	kCandleRepository              *kcandle.MockKCandleRepository
	strategyBotRepository          *strategybot.MockStrategyBotRepository
	strategyBotRunRecordRepository *strategybot.MockStrategyBotRunRecordRepository
}

func newSpotTradeJournalUseCaseUnderTest(t *testing.T) spotTradeJournalUseCaseUnderTest {
	mockController := gomock.NewController(t)
	fixture := spotTradeJournalUseCaseUnderTest{
		spotTradeRecordRepository:      NewMockSpotTradeRecordRepository(t),
		tradeTagRepository:             NewMockTradeTagRepository(t),
		tradingStrategyRepository:      tradingstrategy.NewMockTradingStrategyRepository(t),
		tradingSymbolRepository:        tradingsymbol.NewMockTradingSymbolRepository(t),
		kCandleRepository:              kcandle.NewMockKCandleRepository(mockController),
		strategyBotRepository:          strategybot.NewMockStrategyBotRepository(t),
		strategyBotRunRecordRepository: strategybot.NewMockStrategyBotRunRecordRepository(t),
	}
	now := func() time.Time { return journalMoment }
	fixture.tradeTagRepository.EXPECT().FindByIDs(mock.Anything, mock.MatchedBy(func(ids []uint) bool { return len(ids) == 0 })).Return(nil, nil).Maybe()

	fixture.useCase = spotTradeJournalOver(Deps{
		SpotTradeRecords:  fixture.spotTradeRecordRepository,
		TradeTags:         fixture.tradeTagRepository,
		TradingStrategies: fixture.tradingStrategyRepository,
		TradingSymbols:    fixture.tradingSymbolRepository,
		KCandles:          fixture.kCandleRepository,
		JournalLinks: NewTradeJournalLinkUseCase(user.NewMockOpaqueIdentifierProxy(t),
			fixture.strategyBotRunRecordRepository, fixture.strategyBotRepository, "https://console.example"),
		Now: now,
	})

	return fixture
}

// quietMarket answers every spot market read with nothing, so a test only arranges the reads it is about.
func (fixture spotTradeJournalUseCaseUnderTest) quietMarket() {
	fixture.kCandleRepository.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	fixture.kCandleRepository.EXPECT().FindPriceExtremesInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(kcandle.PriceExtremesVo{}, nil).AnyTimes()
}

func (fixture spotTradeJournalUseCaseUnderTest) knowsSymbol(symbol string, market string) {
	fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, symbol).
		Return(tradingsymbol.TradingSymbol{Symbol: symbol, Market: market}, true, nil).Maybe()
}

// createsWhatItIsGiven hands back the trade as stored, with identifiers filled in.
func (fixture spotTradeJournalUseCaseUnderTest) createsWhatItIsGiven() {
	fixture.spotTradeRecordRepository.EXPECT().FindOpenByOwnerSymbol(mock.Anything, mock.Anything, mock.Anything).
		Return(SpotTradeRecord{}, false, nil).Maybe()
	fixture.spotTradeRecordRepository.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, record SpotTradeRecord) (SpotTradeRecord, error) {
			record.ID = 5
			for index := range record.Fills {
				record.Fills[index].ID = uint(index + 1)
			}
			return record, nil
		}).Maybe()
}

// savesWhatItIsGiven hands back the trade as saved.
func (fixture spotTradeJournalUseCaseUnderTest) savesWhatItIsGiven() {
	fixture.spotTradeRecordRepository.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, record SpotTradeRecord) (SpotTradeRecord, error) {
			return record, nil
		}).Maybe()
}

func spotFillAt(id uint, kind SpotTradeFillKindVo, filledAt time.Time, price string, quantity string) SpotTradeFill {
	return SpotTradeFill{
		ID: id, SpotTradeRecordID: 5, Kind: string(kind), FilledAt: filledAt,
		Price: decimal.RequireFromString(price), Quantity: decimal.RequireFromString(quantity),
	}
}

func aHeldTaiwanTrade() SpotTradeRecord {
	return SpotTradeRecord{
		ID: 5, OwnerID: journalOwnerID, Symbol: "2330", Market: "taiwanStock", Status: "open", OpenedAt: journalBuyAt,
		Fills: []SpotTradeFill{spotFillAt(1, SpotTradeFillKindBuy, journalBuyAt, "1050", "1000")},
	}
}

func aTaiwanBuy(price string, quantity string) SpotTradeFillWriteDto {
	filledAt := journalBuyAt

	return SpotTradeFillWriteDto{
		FilledAt: &filledAt, Price: decimal.RequireFromString(price), Quantity: decimal.RequireFromString(quantity),
	}
}

func TestSpotTradeJournalUseCaseRecordTrade(t *testing.T) {
	t.Run("a Taiwan stock buy is recorded as a holding counted in New Taiwan dollars", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.createsWhatItIsGiven()

		trade, err := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: " 2330 ", FirstBuyFill: aTaiwanBuy("1050", "1000")})

		require.NoError(t, err)
		assert.Equal(t, "open", trade.Status)
		assert.Equal(t, "taiwanStock", trade.Market)
		assert.Equal(t, "TWD", trade.Currency)
		assert.Equal(t, "1000", trade.Holding.String())
		assert.Equal(t, "1050", trade.AverageBuyPrice.String())
		assert.False(t, trade.AverageSellPrice.Valid)
		assert.Equal(t, "buy", trade.Fills[0].Kind)
		assert.True(t, trade.Fills[0].Fee.IsZero())
		assert.Equal(t, "noLatestPrice", trade.Outcome.FloatingProfit.UnavailableReason)
	})

	t.Run("a crypto buy with no time is recorded now and counted in USDT", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		fixture.knowsSymbol("BTCUSDT", "crypto")
		fixture.createsWhatItIsGiven()

		trade, err := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "btcusdt", FirstBuyFill: SpotTradeFillWriteDto{
				Price: decimal.RequireFromString("97900"), Quantity: decimal.RequireFromString("0.05")}})

		require.NoError(t, err)
		assert.Equal(t, "USDT", trade.Currency)
		assert.True(t, trade.Fills[0].FilledAt.Equal(journalMoment))
	})

	t.Run("a symbol already held points at the trade to add to", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.spotTradeRecordRepository.EXPECT().FindOpenByOwnerSymbol(mock.Anything, journalOwnerID, "2330").
			Return(aHeldTaiwanTrade(), true, nil).Once()

		_, err := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000")})

		openHolding, isOpenHolding := errors.AsType[SpotTradeOpenHoldingExistsError](err)
		require.True(t, isOpenHolding)
		assert.Equal(t, uint(5), openHolding.OpenTradeID)
		assert.Contains(t, err.Error(), "2330 已有持有中的 #5，請在那一筆加買進")
	})

	t.Run("an unknown symbol, a leverage and part of a share are refused", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "ABCXYZ").
			Return(tradingsymbol.TradingSymbol{}, false, nil).Once()

		_, unknownError := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "ABCXYZ", FirstBuyFill: aTaiwanBuy("1", "1")})
		_, leverageError := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000"),
			Leverage: decimal.NewNullDecimal(decimal.NewFromInt(10))})
		_, shareError := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000.5")})
		_, blankError := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "  ", FirstBuyFill: aTaiwanBuy("1050", "1000")})

		require.ErrorIs(t, unknownError, ErrSpotTradeValidation)
		assert.Contains(t, unknownError.Error(), "找不到這個現貨標的 ABCXYZ")
		require.ErrorIs(t, leverageError, ErrSpotTradeValidation)
		assert.Contains(t, leverageError.Error(), "現貨只有先買後賣，沒有槓桿")
		require.ErrorIs(t, shareError, ErrSpotTradeValidation)
		assert.Contains(t, shareError.Error(), "台股數量以股計，必須是整數")
		require.ErrorIs(t, blankError, ErrSpotTradeValidation)
	})

	t.Run("only the person's own spot trading strategy can be named", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.createsWhatItIsGiven()
		ownSpot, ownContract, strangers := uint(11), uint(12), uint(13)
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(mock.Anything, journalOwnerID, []uint{ownSpot}).
			Return([]tradingstrategy.TradingStrategy{{ID: ownSpot, OwnerID: journalOwnerID, Name: "台積電波段", MarketDataKind: "kCandle"}}, nil).Maybe()
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(mock.Anything, journalOwnerID, []uint{ownContract}).
			Return([]tradingstrategy.TradingStrategy{{ID: ownContract, OwnerID: journalOwnerID, MarketDataKind: "contractKCandle"}}, nil).Once()
		// Somebody else's strategy is absent among the person's own.
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(mock.Anything, journalOwnerID, []uint{strangers}).
			Return([]tradingstrategy.TradingStrategy{}, nil).Once()

		trade, ownError := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000"), TradingStrategyID: &ownSpot})
		_, contractError := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000"), TradingStrategyID: &ownContract})
		_, strangerError := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000"), TradingStrategyID: &strangers})

		require.NoError(t, ownError)
		assert.Equal(t, "台積電波段", trade.TradingStrategyName)
		require.ErrorIs(t, contractError, ErrSpotTradeValidation)
		assert.Contains(t, contractError.Error(), "只能指名 K 線（現貨）交易策略")
		require.ErrorIs(t, strangerError, tradingstrategy.ErrTradingStrategyNotFound)
	})

	t.Run("a strategy that cannot be read stops the recording", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.knowsSymbol("2330", "taiwanStock")
		unreadable := uint(14)
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(mock.Anything, journalOwnerID, []uint{unreadable}).
			Return(nil, errStorageDown).Once()

		_, err := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000"), TradingStrategyID: &unreadable})

		require.ErrorIs(t, err, errStorageDown)
	})

	t.Run("somebody else's setup tag is not found", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.tradeTagRepository.EXPECT().FindByIDs(mock.Anything, []uint{9}).
			Return([]TradeTag{{ID: 9, OwnerID: journalOwnerID + 1, Kind: "setup", Name: "突破"}}, nil).Once()

		_, err := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000"), SetupTagIDs: []uint{9}})

		require.ErrorIs(t, err, ErrTradeTagNotFound)
	})

	t.Run("storage failures come back as they are", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "0050").Return(tradingsymbol.TradingSymbol{}, false, errStorageDown).Once()
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.tradeTagRepository.EXPECT().FindByIDs(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
		fixture.spotTradeRecordRepository.EXPECT().FindOpenByOwnerSymbol(mock.Anything, journalOwnerID, "2330").
			Return(SpotTradeRecord{}, false, errStorageDown).Once()

		_, symbolError := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "0050", FirstBuyFill: aTaiwanBuy("1", "1")})
		_, openError := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000")})

		require.ErrorIs(t, symbolError, errStorageDown)
		require.ErrorIs(t, openError, errStorageDown)
	})
}

func TestSpotTradeJournalUseCaseChangesATrade(t *testing.T) {
	t.Run("selling everything closes the trade with its return", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		fixture.savesWhatItIsGiven()
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(aHeldTaiwanTrade(), nil).Once()
		soldAt := journalBuyAt.Add(26 * time.Hour)
		fee := decimal.NewNullDecimal(decimal.RequireFromString("2100"))

		trade, err := fixture.useCase.AddFill(context.Background(), journalOwnerID, 5, SpotTradeFillWriteDto{
			Kind: "sell", FilledAt: &soldAt, Price: decimal.RequireFromString("1120"),
			Quantity: decimal.RequireFromString("1000"), Fee: fee})

		require.NoError(t, err)
		assert.Equal(t, "closed", trade.Status)
		assert.Equal(t, "1120", trade.AverageSellPrice.Decimal.String())
		assert.Equal(t, "67900", trade.Outcome.NetProfit.String())
		assert.InDelta(t, 0.0647, *trade.Outcome.ReturnRate, 0.00005)
		assert.True(t, trade.Plan.Locked)
		assert.Equal(t, "notOpen", trade.Outcome.FloatingProfit.UnavailableReason)
	})

	t.Run("selling more than is held is refused", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(aHeldTaiwanTrade(), nil).Once()
		soldAt := journalBuyAt.Add(time.Hour)

		_, err := fixture.useCase.AddFill(context.Background(), journalOwnerID, 5, SpotTradeFillWriteDto{
			Kind: "sell", FilledAt: &soldAt, Price: decimal.RequireFromString("1120"), Quantity: decimal.RequireFromString("1200")})

		require.ErrorIs(t, err, ErrSpotTradeValidation)
		assert.Contains(t, err.Error(), "賣出數量超過目前持有 1000")
	})

	t.Run("a buy is corrected and a spare buy removed while held", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		fixture.savesWhatItIsGiven()
		held := aHeldTaiwanTrade()
		held.Fills = append(held.Fills, spotFillAt(2, SpotTradeFillKindBuy, journalBuyAt, "1060", "100"))
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(held, nil).Times(2)

		amended, amendError := fixture.useCase.AmendFill(context.Background(), journalOwnerID, 5, 1, SpotTradeFillWriteDto{
			Kind: "buy", FilledAt: &journalBuyAt, Price: decimal.RequireFromString("1040"), Quantity: decimal.RequireFromString("1000")})
		removed, removeError := fixture.useCase.RemoveFill(context.Background(), journalOwnerID, 5, 2)

		require.NoError(t, amendError)
		assert.Equal(t, "1100", amended.Holding.String())
		require.NoError(t, removeError)
		assert.Equal(t, "1000", removed.Holding.String())
	})

	t.Run("the plan, a note, the review and setup tags go through the trade", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		fixture.savesWhatItIsGiven()
		closed := aHeldTaiwanTrade()
		closedAt := journalBuyAt.Add(time.Hour)
		closed.Fills = append(closed.Fills, spotFillAt(2, SpotTradeFillKindSell, closedAt, "1100", "1000"))
		closed.Status = "closed"
		closed.ClosedAt = &closedAt
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(aHeldTaiwanTrade(), nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(closed, nil).Times(3)
		chasing := TradeTag{ID: 3, OwnerID: journalOwnerID, Kind: "mistake", Name: "追價進場"}
		breakout := TradeTag{ID: 4, OwnerID: journalOwnerID, Kind: "setup", Name: "突破"}
		fixture.tradeTagRepository.EXPECT().FindByIDs(mock.Anything, []uint{3}).Return([]TradeTag{chasing}, nil).Once()
		fixture.tradeTagRepository.EXPECT().FindByIDs(mock.Anything, []uint{4}).Return([]TradeTag{breakout}, nil).Once()

		planned, planError := fixture.useCase.AmendPlan(context.Background(), journalOwnerID, 5, TradePlanWriteDto{
			PlannedStopLossPrice: decimal.NewNullDecimal(decimal.RequireFromString("1000"))})
		noted, noteError := fixture.useCase.AddNote(context.Background(), journalOwnerID, 5, "盤後補記")
		reviewed, reviewError := fixture.useCase.WriteReview(context.Background(), journalOwnerID, 5, TradeReviewWriteDto{
			ExecutionScore: 4, MistakeTagIDs: []uint{3}})
		tagged, tagError := fixture.useCase.AssignSetupTags(context.Background(), journalOwnerID, 5, []uint{4})

		require.NoError(t, planError)
		assert.Equal(t, "1000", planned.Plan.PlannedStopLossPrice.Decimal.String())
		require.NoError(t, noteError)
		assert.Equal(t, "盤後補記", noted.Notes[0].Content)
		require.NoError(t, reviewError)
		assert.Equal(t, "reviewed", reviewed.Status)
		assert.Equal(t, "追價進場", reviewed.MistakeTags[0].Name)
		require.NoError(t, tagError)
		assert.Equal(t, "突破", tagged.SetupTags[0].Name)
	})

	t.Run("a closed trade's plan is locked and unreadable tags stop the change", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		closed := aHeldTaiwanTrade()
		closed.Status = "closed"
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(closed, nil).Once()
		fixture.tradeTagRepository.EXPECT().FindByIDs(mock.Anything, mock.MatchedBy(func(ids []uint) bool { return len(ids) == 1 })).Return(nil, errStorageDown).Times(2)

		_, planError := fixture.useCase.AmendPlan(context.Background(), journalOwnerID, 5, TradePlanWriteDto{})
		_, reviewError := fixture.useCase.WriteReview(context.Background(), journalOwnerID, 5, TradeReviewWriteDto{
			ExecutionScore: 4, MistakeTagIDs: []uint{3}})
		_, tagError := fixture.useCase.AssignSetupTags(context.Background(), journalOwnerID, 5, []uint{4})

		require.ErrorIs(t, planError, ErrSpotTradeLocked)
		require.ErrorIs(t, reviewError, errStorageDown)
		require.ErrorIs(t, tagError, errStorageDown)
	})

	t.Run("a deleted spot trade answers not found to every change and is never saved", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(20)).
			Return(SpotTradeRecord{}, SpotTradeNotFound(20)).Maybe()
		fixture.tradeTagRepository.EXPECT().FindByIDs(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
		ctx := context.Background()

		_, addError := fixture.useCase.AddFill(ctx, journalOwnerID, 20, SpotTradeFillWriteDto{})
		_, amendError := fixture.useCase.AmendFill(ctx, journalOwnerID, 20, 1, SpotTradeFillWriteDto{})
		_, removeError := fixture.useCase.RemoveFill(ctx, journalOwnerID, 20, 1)
		_, planError := fixture.useCase.AmendPlan(ctx, journalOwnerID, 20, TradePlanWriteDto{})
		_, noteError := fixture.useCase.AddNote(ctx, journalOwnerID, 20, "事後補記")
		_, reviewError := fixture.useCase.WriteReview(ctx, journalOwnerID, 20, TradeReviewWriteDto{})
		_, tagError := fixture.useCase.AssignSetupTags(ctx, journalOwnerID, 20, nil)
		_, getError := fixture.useCase.GetTrade(ctx, journalOwnerID, 20)
		deleteError := fixture.useCase.DeleteTrade(ctx, journalOwnerID, 20)

		for _, err := range []error{addError, amendError, removeError, planError, noteError, reviewError, tagError, getError, deleteError} {
			require.ErrorIs(t, err, ErrSpotTradeNotFound)
			assert.Contains(t, err.Error(), "找不到這筆交易")
		}
	})

	t.Run("somebody else's trade is not found for any change or delete", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		strangers := aHeldTaiwanTrade()
		strangers.OwnerID = journalOwnerID + 1
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(strangers, nil).Maybe()

		_, getError := fixture.useCase.GetTrade(context.Background(), journalOwnerID, 5)
		_, noteError := fixture.useCase.AddNote(context.Background(), journalOwnerID, 5, "偷看")
		deleteError := fixture.useCase.DeleteTrade(context.Background(), journalOwnerID, 5)

		for _, err := range []error{getError, noteError, deleteError} {
			require.ErrorIs(t, err, ErrSpotTradeNotFound)
			assert.Contains(t, err.Error(), "找不到這筆交易")
		}
	})

	t.Run("a spot trade deleted by a concurrent request is not found", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(aHeldTaiwanTrade(), nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().MarkDeleted(mock.Anything, uint(5), mock.Anything).
			Return(SpotTradeNotFound(5)).Once()

		err := fixture.useCase.DeleteTrade(context.Background(), journalOwnerID, 5)

		require.ErrorIs(t, err, ErrSpotTradeNotFound)
	})

	t.Run("the owner deletes a trade, and failed reads or saves come back", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(aHeldTaiwanTrade(), nil).Times(2)
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(6)).Return(SpotTradeRecord{}, errStorageDown).Times(2)
		fixture.spotTradeRecordRepository.EXPECT().MarkDeleted(mock.Anything, uint(5), journalMoment.UTC()).Return(nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().Save(mock.Anything, mock.Anything).Return(SpotTradeRecord{}, errStorageDown).Once()

		require.NoError(t, fixture.useCase.DeleteTrade(context.Background(), journalOwnerID, 5))
		_, saveError := fixture.useCase.AddNote(context.Background(), journalOwnerID, 5, "盤後補記")
		_, readError := fixture.useCase.AddNote(context.Background(), journalOwnerID, 6, "盤後補記")
		deleteReadError := fixture.useCase.DeleteTrade(context.Background(), journalOwnerID, 6)

		require.ErrorIs(t, saveError, errStorageDown)
		require.ErrorIs(t, readError, errStorageDown)
		require.ErrorIs(t, deleteReadError, errStorageDown)
	})
}

func TestSpotTradeJournalUseCaseReadsTrades(t *testing.T) {
	t.Run("the detail marks a held trade at the latest price and reads the swing while held", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		held := aHeldTaiwanTrade()
		held.PlannedStopLossPrice = decimal.NewNullDecimal(decimal.RequireFromString("1000"))
		followed := uint(11)
		held.TradingStrategyID = &followed
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(held, nil).Once()
		fixture.kCandleRepository.EXPECT().FindLatestBySymbols(gomock.Any(), []string{"2330"}).
			Return([]kcandle.KCandle{{Symbol: "2330", Close: decimal.RequireFromString("1080")}}, nil)
		fixture.kCandleRepository.EXPECT().FindPriceExtremesInRange(gomock.Any(), "2330", journalBuyAt, journalMoment).
			Return(kcandle.PriceExtremesVo{Has: true, LowestPrice: decimal.RequireFromString("1020"),
				HighestPrice: decimal.RequireFromString("1090")}, nil)
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(mock.Anything, journalOwnerID, []uint{followed}).
			Return([]tradingstrategy.TradingStrategy{}, nil).Once()

		trade, err := fixture.useCase.GetTrade(context.Background(), journalOwnerID, 5)

		require.NoError(t, err)
		assert.Equal(t, "30000", trade.Outcome.FloatingProfit.Amount.String())
		assert.Equal(t, "1020", trade.Outcome.Excursion.AdversePrice.String())
		assert.InDelta(t, -0.6, *trade.Outcome.Excursion.AdverseRMultiple, 0.0001)
		assert.True(t, trade.TradingStrategyDeleted)
	})

	t.Run("an unreadable market only leaves its own figures unavailable", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(aHeldTaiwanTrade(), nil).Once()
		fixture.kCandleRepository.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).Return(nil, errStorageDown)
		fixture.kCandleRepository.EXPECT().FindPriceExtremesInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(kcandle.PriceExtremesVo{}, errStorageDown)

		trade, err := fixture.useCase.GetTrade(context.Background(), journalOwnerID, 5)

		require.NoError(t, err)
		assert.Equal(t, "noLatestPrice", trade.Outcome.FloatingProfit.UnavailableReason)
		assert.Equal(t, "noMarketData", trade.Outcome.Excursion.UnavailableReason)
	})

	t.Run("the list narrows as asked and names the strategies it can read", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		followed, deleted := uint(11), uint(12)
		first := aHeldTaiwanTrade()
		first.TradingStrategyID = &followed
		second := aHeldTaiwanTrade()
		second.ID = 6
		second.TradingStrategyID = &deleted
		openedSince := journalMoment.AddDate(0, 0, -7)
		fixture.spotTradeRecordRepository.EXPECT().FindPageByOwner(mock.Anything, journalOwnerID, TradeListFilterVo{
			Status: "open", Symbol: "2330", Market: "taiwanStock", OpenedSince: &openedSince, Limit: 200,
		}).Return([]SpotTradeRecord{first, second}, int64(2), nil).Once()
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(mock.Anything, journalOwnerID, []uint{followed, deleted}).
			Return([]tradingstrategy.TradingStrategy{{ID: followed, Name: "台積電波段"}}, nil).Once()

		page, err := fixture.useCase.ListTrades(context.Background(), journalOwnerID, TradeListQueryDto{
			Status: "open", Symbol: "2330", Market: "taiwanStock", Period: "7d", Limit: 500})

		require.NoError(t, err)
		assert.Equal(t, int64(2), page.TotalCount)
		assert.Equal(t, "台積電波段", page.Trades[0].TradingStrategyName)
		assert.True(t, page.Trades[1].TradingStrategyDeleted)
		assert.Equal(t, "notComputed", page.Trades[0].Outcome.Excursion.UnavailableReason)
	})

	t.Run("a list without limits takes twenty and unreadable strategy names orphan nothing", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		followed := uint(11)
		trade := aHeldTaiwanTrade()
		trade.TradingStrategyID = &followed
		fixture.spotTradeRecordRepository.EXPECT().FindPageByOwner(mock.Anything, journalOwnerID, TradeListFilterVo{Limit: 20}).
			Return([]SpotTradeRecord{trade}, int64(1), nil).Once()
		fixture.tradingStrategyRepository.EXPECT().FindSummariesByOwnerAndIDs(mock.Anything, journalOwnerID, []uint{followed}).
			Return(nil, errStorageDown).Once()

		page, err := fixture.useCase.ListTrades(context.Background(), journalOwnerID, TradeListQueryDto{})

		require.NoError(t, err)
		assert.False(t, page.Trades[0].TradingStrategyDeleted)
	})

	t.Run("an unknown status, market, symbol or period is refused, and a failed read comes back", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.spotTradeRecordRepository.EXPECT().FindPageByOwner(mock.Anything, mock.Anything, mock.Anything).
			Return(nil, int64(0), errStorageDown).Once()

		_, statusError := fixture.useCase.ListTrades(context.Background(), journalOwnerID, TradeListQueryDto{Status: "planned"})
		_, marketError := fixture.useCase.ListTrades(context.Background(), journalOwnerID, TradeListQueryDto{Market: "futures"})
		_, symbolError := fixture.useCase.ListTrades(context.Background(), journalOwnerID, TradeListQueryDto{Symbol: "BTC\x00USDT"})
		_, periodError := fixture.useCase.ListTrades(context.Background(), journalOwnerID, TradeListQueryDto{Period: "1y"})
		_, readError := fixture.useCase.ListTrades(context.Background(), journalOwnerID, TradeListQueryDto{})

		require.ErrorIs(t, statusError, ErrSpotTradeValidation)
		assert.Contains(t, statusError.Error(), "狀態只有 open、closed 與 reviewed")
		require.ErrorIs(t, marketError, ErrSpotTradeValidation)
		assert.Contains(t, marketError.Error(), "市場只有 crypto 與 taiwanStock")
		require.ErrorIs(t, symbolError, ErrSpotTradeValidation)
		require.ErrorIs(t, periodError, ErrSpotTradeValidation)
		assert.Contains(t, periodError.Error(), "期間只有 7d、30d、90d 與 all")
		require.ErrorIs(t, readError, errStorageDown)
	})

	t.Run("statistics are grouped by market over the period asked", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		closed := aHeldTaiwanTrade()
		closedAt := journalBuyAt.Add(time.Hour)
		closed.Fills = append(closed.Fills, spotFillAt(2, SpotTradeFillKindSell, closedAt, "1100", "1000"))
		closed.Status = "closed"
		closed.ClosedAt = &closedAt
		since := journalMoment.AddDate(0, 0, -30)
		fixture.spotTradeRecordRepository.EXPECT().FindClosedByOwner(mock.Anything, journalOwnerID, &since).
			Return([]SpotTradeRecord{closed}, nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().FindClosedByOwner(mock.Anything, journalOwnerID, (*time.Time)(nil)).
			Return(nil, errStorageDown).Once()

		statistics, err := fixture.useCase.GetStatistics(context.Background(), journalOwnerID, "")
		_, readError := fixture.useCase.GetStatistics(context.Background(), journalOwnerID, "all")
		_, periodError := fixture.useCase.GetStatistics(context.Background(), journalOwnerID, "1y")

		require.NoError(t, err)
		assert.Equal(t, "30d", statistics.Period)
		assert.Equal(t, 1, statistics.Markets[0].ClosedTradeCount)
		assert.Equal(t, "50000", statistics.Markets[0].NetProfit.String())
		assert.Equal(t, 0, statistics.Markets[1].ClosedTradeCount)
		require.ErrorIs(t, readError, errStorageDown)
		require.ErrorIs(t, periodError, ErrSpotTradeValidation)
	})
}

func aSpotBot() strategybot.StrategyBot {
	return strategybot.StrategyBot{ID: 3, OwnerID: journalOwnerID, Name: "台積電波段", WatchedSymbols: []strategybot.StrategyBotWatchedSymbol{{Symbol: "2330"}},
		MarketDataKind: "kCandle", TradingStrategyID: 11}
}

func aSpotRound(result string) strategybot.StrategyBotRunRecord {
	return strategybot.StrategyBotRunRecord{
		StrategyBotID: 3, Symbol: "2330", RunNumber: 88, RanAt: journalBuyAt, Result: result,
		ReferencePrice: decimal.NewNullDecimal(decimal.RequireFromString("1045")),
		SuggestedStake: decimal.NewNullDecimal(decimal.RequireFromString("105000")),
	}
}

func TestSpotTradeJournalUseCaseJournalLinks(t *testing.T) {
	t.Run("a spot buy prefills a new trade and records nothing", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(mock.Anything, "abc").
			Return(aSpotRound("buy"), true, nil).Once()
		fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).Return(aSpotBot(), nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().FindOpenByOwnerSymbol(mock.Anything, journalOwnerID, "2330").
			Return(SpotTradeRecord{}, false, nil).Once()

		prefill, err := fixture.useCase.PrepareJournalLink(context.Background(), journalOwnerID, "abc")

		require.NoError(t, err)
		assert.Equal(t, "newTrade", prefill.Mode)
		assert.Equal(t, "1045", prefill.Price.Decimal.String())
		assert.Equal(t, "100", prefill.Quantity.Decimal.String())
		assert.Equal(t, "taiwanStock", prefill.Market)
	})

	t.Run("a spot exit while holding sells what is held", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(mock.Anything, "abc").
			Return(aSpotRound("sell"), true, nil).Once()
		fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).Return(aSpotBot(), nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().FindOpenByOwnerSymbol(mock.Anything, journalOwnerID, "2330").
			Return(aHeldTaiwanTrade(), true, nil).Once()

		prefill, err := fixture.useCase.PrepareJournalLink(context.Background(), journalOwnerID, "abc")

		require.NoError(t, err)
		assert.Equal(t, "addSellFill", prefill.Mode)
		assert.Equal(t, uint(5), *prefill.TargetTradeID)
		assert.Equal(t, "1000", prefill.Quantity.Decimal.String())
	})

	t.Run("a contract bot's link does not open in the spot journal", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		contractBot := aSpotBot()
		contractBot.MarketDataKind = "contractKCandle"
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(mock.Anything, "abc").
			Return(aSpotRound("buy"), true, nil).Once()
		fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).Return(contractBot, nil).Once()

		_, err := fixture.useCase.PrepareJournalLink(context.Background(), journalOwnerID, "abc")

		require.ErrorIs(t, err, ErrJournalLinkNotFound)
		assert.Contains(t, err.Error(), "這條連結屬於合約交易日誌")
	})

	t.Run("a forgotten round, an unreadable symbol and an unreadable holding come back", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(mock.Anything, "gone").
			Return(strategybot.StrategyBotRunRecord{}, false, nil).Once()
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(mock.Anything, "abc").
			Return(aSpotRound("buy"), true, nil).Times(2)
		fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).Return(aSpotBot(), nil).Times(2)
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "2330").Return(tradingsymbol.TradingSymbol{}, false, errStorageDown).Once()
		fixture.tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "2330").Return(tradingsymbol.TradingSymbol{Market: "taiwanStock"}, true, nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().FindOpenByOwnerSymbol(mock.Anything, journalOwnerID, "2330").
			Return(SpotTradeRecord{}, false, errStorageDown).Once()

		_, goneError := fixture.useCase.PrepareJournalLink(context.Background(), journalOwnerID, "gone")
		_, symbolError := fixture.useCase.PrepareJournalLink(context.Background(), journalOwnerID, "abc")
		_, holdingError := fixture.useCase.PrepareJournalLink(context.Background(), journalOwnerID, "abc")

		require.ErrorIs(t, goneError, ErrJournalLinkNotFound)
		assert.Contains(t, goneError.Error(), "這一輪的建議已不在紀錄中")
		require.ErrorIs(t, symbolError, errStorageDown)
		require.ErrorIs(t, holdingError, errStorageDown)
	})

	t.Run("saving from a spot link keeps the round's suggestion and measures the slippage", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.createsWhatItIsGiven()
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(mock.Anything, "abc").
			Return(aSpotRound("buy"), true, nil).Once()
		fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).Return(aSpotBot(), nil).Once()

		trade, err := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "100"), JournalLinkIdentifier: "abc"})

		require.NoError(t, err)
		require.NotNil(t, trade.Source)
		assert.Equal(t, 88, trade.Source.RunNumber)
		assert.Equal(t, "1045", trade.Source.ReferencePrice.Decimal.String())
		require.NotNil(t, trade.Outcome.EntrySlippagePercentage)
		assert.InDelta(t, 0.4785, *trade.Outcome.EntrySlippagePercentage, 0.0001)
	})

	t.Run("saving from a contract bot's link records the spot trade without a source", func(t *testing.T) {
		fixture := newSpotTradeJournalUseCaseUnderTest(t)
		fixture.quietMarket()
		fixture.knowsSymbol("2330", "taiwanStock")
		fixture.createsWhatItIsGiven()
		contractBot := aSpotBot()
		contractBot.MarketDataKind = "contractKCandle"
		fixture.strategyBotRunRecordRepository.EXPECT().FindByJournalLinkIdentifier(mock.Anything, "abc").
			Return(aSpotRound("buy"), true, nil).Once()
		fixture.strategyBotRepository.EXPECT().FindOne(mock.Anything, uint(3)).Return(contractBot, nil).Once()

		trade, err := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
			Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "100"), JournalLinkIdentifier: "abc"})

		require.NoError(t, err)
		assert.Nil(t, trade.Source)
	})
}

func aLinkedClosedSpotTrade(id uint, symbol string, buy string, sell string, closedDay int) SpotTradeRecord {
	tradingStrategyID := uint(41)
	openedAt := comparisonStart.AddDate(0, 0, closedDay-1)
	closedAt := comparisonStart.AddDate(0, 0, closedDay)

	return SpotTradeRecord{
		ID: id, OwnerID: comparisonViewerID, Symbol: symbol, Market: "taiwanStock", Status: "closed",
		OpenedAt: openedAt, ClosedAt: &closedAt, TradingStrategyID: &tradingStrategyID,
		Fills: []SpotTradeFill{
			spotFillAt(id*10+1, SpotTradeFillKindBuy, openedAt, buy, "1"),
			spotFillAt(id*10+2, SpotTradeFillKindSell, closedAt, sell, "1"),
		},
	}
}

func TestSpotTradeLiveComparisonUseCase(t *testing.T) {
	const spotTradingStrategyID = uint(41)
	const spotScriptID = uint(42)
	spotTradingStrategy := tradingstrategy.TradingStrategy{
		ID: spotTradingStrategyID, OwnerID: comparisonViewerID, Name: "台股均線", MarketDataKind: "kCandle",
		SignalSources: []tradingstrategy.TradingStrategySignalSource{{
			ID: 50, TradingStrategyID: spotTradingStrategyID, Label: "A", StrategyScriptID: spotScriptID, AggregationInterval: "1h",
		}},
		ConditionNodes: []tradingstrategy.TradingStrategyConditionNode{
			{ID: 51, TradingStrategyID: spotTradingStrategyID, Side: "buy", SourceLabel: "A", ExpectedSignal: "buy"},
			{ID: 52, TradingStrategyID: spotTradingStrategyID, Side: "sell", SourceLabel: "A", ExpectedSignal: "sell"},
		},
	}

	newComparison := func(t *testing.T, onDemandAllowance time.Duration) (*SpotTradeLiveComparisonUseCase, *MockSpotTradeRecordRepository,
		*tradingstrategy.MockTradingStrategyRepository, *strategyscript.MockStrategyScriptRepository, *kcandle.MockKCandleRepository,
		*indicator.MockIndicatorScriptProxy) {
		controller := gomock.NewController(t)
		now := func() time.Time { return comparisonStart.Add(30 * 24 * time.Hour) }
		spotTradeRecordRepository := NewMockSpotTradeRecordRepository(t)
		tradingStrategyRepository := tradingstrategy.NewMockTradingStrategyRepository(t)
		strategyScriptRepository := strategyscript.NewMockStrategyScriptRepository(t)
		kCandleRepository := kcandle.NewMockKCandleRepository(controller)
		indicatorScriptProxy := indicator.NewMockIndicatorScriptProxy(t)
		publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(t)
		publishedStrategyScriptRepository.EXPECT().FindOne(mock.Anything, mock.Anything).
			Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).Maybe()

		comparisonUseCase := NewSpotTradeLiveComparisonUseCase(
			spotTradeJournalOver(Deps{
				SpotTradeRecords:  spotTradeRecordRepository,
				TradeTags:         NewMockTradeTagRepository(t),
				TradingStrategies: tradingStrategyRepository,
				TradingSymbols:    tradingsymbol.NewMockTradingSymbolRepository(t),
				KCandles:          kCandleRepository,
				Now:               now,
			}),
			tradingstrategy.NewTradingStrategyUseCase(tradingStrategyRepository, nil, nil),
			backtest.NewBacktestSignalSourceUseCase(strategyscript.NewStrategyScriptAccessUseCase(strategyScriptRepository, publishedStrategyScriptRepository)),
			backtest.NewBacktestUseCase(kCandleRepository, indicatorScriptProxy, now, tradingsymboltest.Unregistered(t), testsupport.CryptoOnlyMarketCatalog(), journalQueryMaxResults, 0),
			onDemandAllowance)

		return comparisonUseCase, spotTradeRecordRepository, tradingStrategyRepository, strategyScriptRepository,
			kCandleRepository, indicatorScriptProxy
	}

	t.Run("each symbol is replayed without costs beside its live figures", func(t *testing.T) {
		comparisonUseCase, spotTradeRecordRepository, tradingStrategyRepository, strategyScriptRepository,
			kCandleRepository, indicatorScriptProxy := newComparison(t, time.Minute)
		spotTradeRecordRepository.EXPECT().FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, spotTradingStrategyID).
			Return([]SpotTradeRecord{
				aLinkedClosedSpotTrade(1, "2330", "100", "110", 2),
				aLinkedClosedSpotTrade(2, "2330", "100", "95", 3),
			}, nil).Once()
		tradingStrategyRepository.EXPECT().FindOne(mock.Anything, spotTradingStrategyID).Return(spotTradingStrategy, nil).Once()
		strategyScriptRepository.EXPECT().FindOne(mock.Anything, spotScriptID).Return(strategyscript.StrategyScript{
			ID: spotScriptID, OwnerID: comparisonViewerID, Script: "the script", MarketDataKind: "kCandle"}, nil).Maybe()
		kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return([]kcandle.KCandle{
			{Symbol: "2330", OpenTime: comparisonStart.AddDate(0, 0, 1), Open: decimal.NewFromInt(100), High: decimal.NewFromInt(100),
				Low: decimal.NewFromInt(100), Close: decimal.NewFromInt(100), Volume: decimal.NewFromInt(1)},
			{Symbol: "2330", OpenTime: comparisonStart.AddDate(0, 0, 1).Add(time.Hour), Open: decimal.NewFromInt(110), High: decimal.NewFromInt(110),
				Low: decimal.NewFromInt(110), Close: decimal.NewFromInt(110), Volume: decimal.NewFromInt(1)},
		}, nil).AnyTimes()
		indicatorScriptProxy.EXPECT().ExecuteForEachCandle(mock.Anything, "the script", mock.Anything, mock.Anything, mock.Anything, nil).
			Return(indicatortest.SignalsSaying(position.SignalBuy, position.SignalSell), nil).Maybe()

		comparison, err := comparisonUseCase.CompareWithBacktest(context.Background(), comparisonViewerID, spotTradingStrategyID)

		require.NoError(t, err)
		assert.Equal(t, "台股均線", comparison.TradingStrategyName)
		require.Len(t, comparison.Rows, 1)
		row := comparison.Rows[0]
		assert.Equal(t, "2330", row.Symbol)
		assert.Equal(t, "taiwanStock", row.Market)
		assert.Equal(t, 2, row.Live.ClosedTradeCount)
		assert.InDelta(t, 0.5, *row.Live.WinRate, 0.0001)
		require.NotNil(t, row.Backtest, row.BacktestUnavailableReason)
		assert.Equal(t, 1, row.Backtest.ClosedTradeCount)
		assert.InDelta(t, 1.0, *row.Backtest.WinRate, 0.0001)
	})

	t.Run("a replay outlasting the on-demand allowance is cut off by it", func(t *testing.T) {
		comparisonUseCase, spotTradeRecordRepository, tradingStrategyRepository, strategyScriptRepository,
			kCandleRepository, _ := newComparison(t, 20*time.Millisecond)
		spotTradeRecordRepository.EXPECT().FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, spotTradingStrategyID).
			Return([]SpotTradeRecord{aLinkedClosedSpotTrade(1, "2330", "100", "110", 2)}, nil).Once()
		tradingStrategyRepository.EXPECT().FindOne(mock.Anything, spotTradingStrategyID).Return(spotTradingStrategy, nil).Once()
		strategyScriptRepository.EXPECT().FindOne(mock.Anything, spotScriptID).Return(strategyscript.StrategyScript{
			ID: spotScriptID, OwnerID: comparisonViewerID, Script: "the script", MarketDataKind: "kCandle"}, nil).Maybe()
		kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).
			DoAndReturn(func(executionContext context.Context, _ kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
				<-executionContext.Done()
				return nil, executionContext.Err()
			})

		comparison, err := comparisonUseCase.CompareWithBacktest(context.Background(), comparisonViewerID, spotTradingStrategyID)

		require.NoError(t, err)
		require.Len(t, comparison.Rows, 1)
		assert.Nil(t, comparison.Rows[0].Backtest)
		assert.Contains(t, comparison.Rows[0].BacktestUnavailableReason, "重演在 0.02 秒內沒跑完")
	})

	t.Run("a deleted strategy keeps its live figures without replaying", func(t *testing.T) {
		comparisonUseCase, spotTradeRecordRepository, tradingStrategyRepository, _, _, _ := newComparison(t, time.Minute)
		spotTradeRecordRepository.EXPECT().FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, spotTradingStrategyID).
			Return([]SpotTradeRecord{aLinkedClosedSpotTrade(1, "2330", "100", "110", 2)}, nil).Once()
		tradingStrategyRepository.EXPECT().FindOne(mock.Anything, spotTradingStrategyID).
			Return(tradingstrategy.TradingStrategy{}, tradingstrategy.TradingStrategyNotFound(spotTradingStrategyID)).Once()

		comparison, err := comparisonUseCase.CompareWithBacktest(context.Background(), comparisonViewerID, spotTradingStrategyID)

		require.NoError(t, err)
		assert.True(t, comparison.TradingStrategyDeleted)
		assert.Equal(t, "交易策略已刪除，無法重演", comparison.Rows[0].BacktestUnavailableReason)
	})

	t.Run("sources that cannot be resolved leave the row without a replay", func(t *testing.T) {
		comparisonUseCase, spotTradeRecordRepository, tradingStrategyRepository, strategyScriptRepository, _, _ := newComparison(t, time.Minute)
		spotTradeRecordRepository.EXPECT().FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, spotTradingStrategyID).
			Return([]SpotTradeRecord{aLinkedClosedSpotTrade(1, "2330", "100", "110", 2)}, nil).Once()
		tradingStrategyRepository.EXPECT().FindOne(mock.Anything, spotTradingStrategyID).Return(spotTradingStrategy, nil).Once()
		strategyScriptRepository.EXPECT().FindOne(mock.Anything, spotScriptID).
			Return(strategyscript.StrategyScript{}, strategyscript.StrategyScriptNotFound(spotScriptID)).Once()

		comparison, err := comparisonUseCase.CompareWithBacktest(context.Background(), comparisonViewerID, spotTradingStrategyID)

		require.NoError(t, err)
		assert.Nil(t, comparison.Rows[0].Backtest)
		assert.NotEmpty(t, comparison.Rows[0].BacktestUnavailableReason)
	})

	t.Run("a replay that fails costs only its own row, and failed reads come back", func(t *testing.T) {
		comparisonUseCase, spotTradeRecordRepository, tradingStrategyRepository, strategyScriptRepository,
			kCandleRepository, _ := newComparison(t, time.Minute)
		spotTradeRecordRepository.EXPECT().FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, spotTradingStrategyID).
			Return([]SpotTradeRecord{aLinkedClosedSpotTrade(1, "2330", "100", "110", 2)}, nil).Once()
		spotTradeRecordRepository.EXPECT().FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, uint(99)).
			Return(nil, errStorageDown).Once()
		tradingStrategyRepository.EXPECT().FindOne(mock.Anything, spotTradingStrategyID).Return(spotTradingStrategy, nil).Once()
		strategyScriptRepository.EXPECT().FindOne(mock.Anything, spotScriptID).Return(strategyscript.StrategyScript{
			ID: spotScriptID, OwnerID: comparisonViewerID, Script: "the script", MarketDataKind: "kCandle"}, nil).Maybe()
		kCandleRepository.EXPECT().FindInRange(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errStorageDown).AnyTimes()

		comparison, err := comparisonUseCase.CompareWithBacktest(context.Background(), comparisonViewerID, spotTradingStrategyID)
		_, readError := comparisonUseCase.CompareWithBacktest(context.Background(), comparisonViewerID, 99)

		require.NoError(t, err)
		assert.Nil(t, comparison.Rows[0].Backtest)
		assert.NotEmpty(t, comparison.Rows[0].BacktestUnavailableReason)
		require.ErrorIs(t, readError, errStorageDown)
	})

	t.Run("a strategy that is not the person's and has no trades is not found", func(t *testing.T) {
		comparisonUseCase, spotTradeRecordRepository, tradingStrategyRepository, _, _, _ := newComparison(t, time.Minute)
		spotTradeRecordRepository.EXPECT().FindClosedByOwnerAndTradingStrategy(mock.Anything, comparisonViewerID, spotTradingStrategyID).
			Return(nil, nil).Once()
		tradingStrategyRepository.EXPECT().FindOne(mock.Anything, spotTradingStrategyID).
			Return(tradingstrategy.TradingStrategy{}, tradingstrategy.TradingStrategyNotFound(spotTradingStrategyID)).Once()

		_, err := comparisonUseCase.CompareWithBacktest(context.Background(), comparisonViewerID, spotTradingStrategyID)

		require.ErrorIs(t, err, tradingstrategy.ErrTradingStrategyNotFound)
	})
}

func TestSpotTradeJournalUseCaseReadsLatestPricesOncePerPage(t *testing.T) {
	soldAt := journalBuyAt.Add(26 * time.Hour)
	aSoldTrade := func(id uint, symbol string) SpotTradeRecord {
		record := aHeldTaiwanTrade()
		record.ID = id
		record.Symbol = symbol
		record.Status = string(TradeStatusClosed)
		record.ClosedAt = &soldAt
		record.Fills = append(record.Fills, spotFillAt(2, SpotTradeFillKindSell, soldAt, "1100", "1000"))

		return record
	}
	aHeldTradeOf := func(id uint, symbol string) SpotTradeRecord {
		record := aHeldTaiwanTrade()
		record.ID = id
		record.Symbol = symbol

		return record
	}
	testCases := []struct {
		name    string
		records []SpotTradeRecord
		arrange func(fixture spotTradeJournalUseCaseUnderTest)
		verify  func(t *testing.T, page SpotTradeRecordPageDto)
	}{
		{
			name:    "every held symbol is priced in one read",
			records: []SpotTradeRecord{aHeldTradeOf(5, "2330"), aHeldTradeOf(6, "0050"), aSoldTrade(7, "2317")},
			arrange: func(fixture spotTradeJournalUseCaseUnderTest) {
				fixture.kCandleRepository.EXPECT().FindLatestBySymbols(gomock.Any(), []string{"2330", "0050"}).
					Return([]kcandle.KCandle{{Symbol: "2330", Close: decimal.RequireFromString("1080")}}, nil).Times(1)
			},
			verify: func(t *testing.T, page SpotTradeRecordPageDto) {
				require.Len(t, page.Trades, 3)
				assert.Equal(t, "30000", page.Trades[0].Outcome.FloatingProfit.Amount.String())
				assert.Equal(t, "noLatestPrice", page.Trades[1].Outcome.FloatingProfit.UnavailableReason)
			},
		},
		{
			name:    "nothing held reads no price and no strategy names",
			records: []SpotTradeRecord{aSoldTrade(7, "2317")},
			arrange: func(fixture spotTradeJournalUseCaseUnderTest) {
				fixture.kCandleRepository.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).Times(0)
			},
			verify: func(t *testing.T, page SpotTradeRecordPageDto) {
				require.Len(t, page.Trades, 1)
				assert.False(t, page.Trades[0].TradingStrategyDeleted)
			},
		},
		{
			name:    "an unreadable price is reported missing, not zero",
			records: []SpotTradeRecord{aHeldTradeOf(5, "2330")},
			arrange: func(fixture spotTradeJournalUseCaseUnderTest) {
				fixture.kCandleRepository.EXPECT().FindLatestBySymbols(gomock.Any(), gomock.Any()).Return(nil, errStorageDown)
			},
			verify: func(t *testing.T, page SpotTradeRecordPageDto) {
				require.Len(t, page.Trades, 1)
				assert.Equal(t, "noLatestPrice", page.Trades[0].Outcome.FloatingProfit.UnavailableReason)
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSpotTradeJournalUseCaseUnderTest(t)
			testCase.arrange(fixture)
			fixture.spotTradeRecordRepository.EXPECT().FindPageByOwner(mock.Anything, journalOwnerID, mock.Anything).
				Return(testCase.records, int64(len(testCase.records)), nil).Once()

			page, err := fixture.useCase.ListTrades(context.Background(), journalOwnerID, TradeListQueryDto{})

			require.NoError(t, err)
			testCase.verify(t, page)
		})
	}
}

func TestSpotTradeJournalUseCaseRecordsAndAddsSeveralFillsAtOnce(t *testing.T) {
	fillAt := func(offset time.Duration) *time.Time {
		filledAt := journalBuyAt.Add(offset)
		return &filledAt
	}
	aFill := func(kind string, offset time.Duration, quantity string) SpotTradeFillWriteDto {
		return SpotTradeFillWriteDto{
			Kind: kind, FilledAt: fillAt(offset), Price: decimal.RequireFromString("1060"), Quantity: decimal.RequireFromString(quantity),
		}
	}

	t.Run("recording", func(t *testing.T) {
		testCases := []struct {
			name            string
			additionalFills []SpotTradeFillWriteDto
			expectedError   error
			expectedCreates int
			expectedHolding string
		}{
			{
				name:            "the first buy and the further fills are created as one trade",
				additionalFills: []SpotTradeFillWriteDto{aFill("buy", time.Minute, "400"), aFill("sell", time.Hour, "600")},
				expectedCreates: 1,
				expectedHolding: "800",
			},
			{
				name:            "a fractional Taiwan share stores nothing",
				additionalFills: []SpotTradeFillWriteDto{aFill("buy", time.Minute, "400"), aFill("buy", time.Hour, "0.5")},
				expectedError:   ErrSpotTradeValidation,
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newSpotTradeJournalUseCaseUnderTest(t)
				fixture.quietMarket()
				fixture.knowsSymbol("2330", "taiwanStock")
				if testCase.expectedCreates > 0 {
					fixture.spotTradeRecordRepository.EXPECT().FindOpenByOwnerSymbol(mock.Anything, mock.Anything, mock.Anything).
						Return(SpotTradeRecord{}, false, nil).Times(testCase.expectedCreates)
					fixture.spotTradeRecordRepository.EXPECT().Create(mock.Anything, mock.Anything).RunAndReturn(
						func(_ context.Context, record SpotTradeRecord) (SpotTradeRecord, error) {
							record.ID = 5
							return record, nil
						}).Times(testCase.expectedCreates)
				}

				trade, err := fixture.useCase.RecordTrade(context.Background(), journalOwnerID, SpotTradeRecordWriteDto{
					Symbol: "2330", FirstBuyFill: aTaiwanBuy("1050", "1000"), AdditionalFills: testCase.additionalFills})

				if testCase.expectedError != nil {
					require.ErrorIs(t, err, testCase.expectedError)
					return
				}
				require.NoError(t, err)
				assert.Len(t, trade.Fills, 3)
				assert.Equal(t, testCase.expectedHolding, trade.Holding.String())
			})
		}
	})

	t.Run("adding to a stored trade", func(t *testing.T) {
		testCases := []struct {
			name          string
			fills         []SpotTradeFillWriteDto
			expectedError error
			expectedSaves int
		}{
			{
				name:          "every fill lands in one save and the detail is worked out once",
				fills:         []SpotTradeFillWriteDto{aFill("buy", time.Minute, "400"), aFill("sell", time.Hour, "1400")},
				expectedSaves: 1,
			},
			{
				name:          "selling more than is held saves none of them",
				fills:         []SpotTradeFillWriteDto{aFill("buy", time.Minute, "400"), aFill("sell", time.Hour, "1401")},
				expectedError: ErrSpotTradeValidation,
			},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newSpotTradeJournalUseCaseUnderTest(t)
				fixture.spotTradeRecordRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(aHeldTaiwanTrade(), nil).Once()
				if testCase.expectedSaves > 0 {
					fixture.spotTradeRecordRepository.EXPECT().Save(mock.Anything, mock.Anything).RunAndReturn(
						func(_ context.Context, record SpotTradeRecord) (SpotTradeRecord, error) {
							return record, nil
						}).Times(testCase.expectedSaves)
				}
				// The swing is read only by the detail, so it counts how many times the detail was worked out.
				fixture.kCandleRepository.EXPECT().FindPriceExtremesInRange(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(kcandle.PriceExtremesVo{}, nil).Times(testCase.expectedSaves)
				fixture.quietMarket()

				trade, err := fixture.useCase.AddFills(context.Background(), journalOwnerID, 5, testCase.fills)

				if testCase.expectedError != nil {
					require.ErrorIs(t, err, testCase.expectedError)
					return
				}
				require.NoError(t, err)
				assert.Len(t, trade.Fills, 3)
				assert.Equal(t, "closed", trade.Status)
			})
		}
	})
}

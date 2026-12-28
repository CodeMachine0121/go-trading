package chartdrawing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const chartDrawingOwnerID = uint(7)

// chartDrawingAnchorHour is the 08:00 hourly candle of the day the clock stands on, so the hour is merged from minutes.
var chartDrawingAnchorHour = time.Date(2026, 10, 19, 8, 0, 0, 0, time.UTC)

var errChartDrawingStorageDown = errors.New("storage down")

type chartDrawingUseCaseUnderTest struct {
	useCase                     *ChartDrawingUseCase
	chartDrawingBoardRepository *MockChartDrawingBoardRepository
	kCandleRepository           *kcandle.MockKCandleRepository
	contractKCandleRepository   *contractkcandle.MockContractKCandleRepository
}

func newChartDrawingUseCaseUnderTest(t *testing.T) chartDrawingUseCaseUnderTest {
	now := func() time.Time { return time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC) }
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, mock.Anything).
		Return(tradingsymbol.TradingSymbol{Symbol: "BTCUSDT", Market: string(market.MarketCrypto)}, true, nil).Maybe()
	marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})
	fixture := chartDrawingUseCaseUnderTest{
		chartDrawingBoardRepository: NewMockChartDrawingBoardRepository(t),
		kCandleRepository:           kcandle.NewMockKCandleRepository(t),
		contractKCandleRepository:   contractkcandle.NewMockContractKCandleRepository(t),
	}
	fixture.useCase = NewChartDrawingUseCase(
		fixture.chartDrawingBoardRepository,
		kcandle.NewKCandleUseCase(fixture.kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(t),
			tradingSymbolRepository, tradingSymbolRepository, now, marketCatalog, 1000, nil),
		contractkcandle.NewContractKCandleUseCase(fixture.contractKCandleRepository,
			contractkcandle.NewMockContractKCandleSummaryDayRepository(t),
			tradingsymbol.NewMockContractTradingSymbolRepository(t), now, marketCatalog, 1000, nil),
		ChartDrawingLimitsVo{BoardCapacity: 200, BoardAnchorCapacity: 4000, AssistantBatchCapacity: 20},
	)

	return fixture
}

func spotPlace() ChartDrawingBoardPlaceDto {
	return ChartDrawingBoardPlaceDto{OwnerID: chartDrawingOwnerID, Market: "spot", Symbol: "btcusdt"}
}

func aBoardDrawing(id uint, source ChartDrawingSourceVo) ChartDrawingDto {
	return ChartDrawingDto{
		ID: id, Kind: "horizontalLine",
		Anchors: []ChartDrawingAnchorDto{{OpenTime: chartDrawingAnchorHour, Price: decimal.RequireFromString("100")}},
		Color:   "blue", LineWidth: 1, LineStyle: "solid", Visible: true, Source: string(source),
	}
}

func aStoredBoard(revision int64, drawings ...ChartDrawingDto) ChartDrawingBoard {
	lastDrawingID := uint(0)
	for _, drawing := range drawings {
		lastDrawingID = max(lastDrawingID, drawing.ID)
	}

	return ChartDrawingBoard{
		ID: 3, OwnerID: chartDrawingOwnerID, Market: "spot", Symbol: "BTCUSDT",
		Revision: revision, LastDrawingID: lastDrawingID, Drawings: drawings,
	}
}

func (fixture chartDrawingUseCaseUnderTest) boardIs(board ChartDrawingBoard, found bool) {
	fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, chartDrawingOwnerID, board.Market, "BTCUSDT").
		Return(board, found, nil).Once()
}

// savesEcho accepts every write and records it.
func (fixture chartDrawingUseCaseUnderTest) savesEcho(expectedRevision int64) *ChartDrawingBoard {
	saved := &ChartDrawingBoard{}
	fixture.chartDrawingBoardRepository.EXPECT().Save(mock.Anything, mock.Anything, expectedRevision).
		RunAndReturn(func(_ context.Context, board ChartDrawingBoard, _ int64) (ChartDrawingBoard, error) {
			*saved = board

			return board, nil
		}).Once()

	return saved
}

// minutesOfTheHour answers the hourly bucket at 08:00 with three minutes whose lowest low is 61200.
func (fixture chartDrawingUseCaseUnderTest) minutesOfTheHour() {
	fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, query kcandle.KCandleQueryDomain, _ int) ([]kcandle.KCandle, error) {
			if !query.StartTime().Equal(chartDrawingAnchorHour) {
				return []kcandle.KCandle{}, nil
			}

			minute := func(offset time.Duration, low string, closePrice string) kcandle.KCandle {
				return kcandle.KCandle{
					Symbol: "BTCUSDT", OpenTime: chartDrawingAnchorHour.Add(offset),
					Open: decimal.RequireFromString("61500"), High: decimal.RequireFromString("62400"),
					Low: decimal.RequireFromString(low), Close: decimal.RequireFromString(closePrice),
					Volume: decimal.RequireFromString("1"),
				}
			}

			return []kcandle.KCandle{
				minute(0, "61400", "61450"), minute(time.Minute, "61200", "61300"), minute(59*time.Minute, "61350", "61800"),
			}, nil
		}).Maybe()
}

func snapLowBatch(market string) AssistantChartDrawingBatchDto {
	return AssistantChartDrawingBatchDto{
		Place:    ChartDrawingBoardPlaceDto{OwnerID: chartDrawingOwnerID, Market: market, Symbol: "BTCUSDT"},
		Interval: "1h", ConversationID: 12, TurnID: 34,
		Drawings: []AssistantChartDrawingWriteDto{{
			Kind:    "horizontalLine",
			Anchors: []AssistantChartDrawingAnchorWriteDto{{OpenTime: chartDrawingAnchorHour, SnapTo: "low"}},
		}},
	}
}

func TestChartDrawingUseCaseGetBoard(t *testing.T) {
	t.Run("a board never drawn on is empty at revision zero", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, chartDrawingOwnerID, "contract", "BTCUSDT").
			Return(ChartDrawingBoard{}, false, nil).Once()

		boardDto, getError := fixture.useCase.GetBoard(context.Background(),
			ChartDrawingBoardPlaceDto{OwnerID: chartDrawingOwnerID, Market: "contract", Symbol: "BTCUSDT"})

		require.NoError(t, getError)
		assert.Equal(t, ChartDrawingBoardDto{
			Market: "contract", Symbol: "BTCUSDT", Revision: 0, Drawings: []ChartDrawingDto{},
		}, boardDto)
	})

	t.Run("the stored drawings come back in their order", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(aStoredBoard(2, aBoardDrawing(2, ChartDrawingSourceManual), aBoardDrawing(1, ChartDrawingSourceAssistant)), true)

		boardDto, getError := fixture.useCase.GetBoard(context.Background(), spotPlace())

		require.NoError(t, getError)
		assert.Equal(t, int64(2), boardDto.Revision)
		assert.Equal(t, []uint{2, 1}, []uint{boardDto.Drawings[0].ID, boardDto.Drawings[1].ID})
	})

	t.Run("a market other than spot or contract is refused", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)

		_, getError := fixture.useCase.GetBoard(context.Background(),
			ChartDrawingBoardPlaceDto{OwnerID: chartDrawingOwnerID, Market: "option", Symbol: "BTCUSDT"})

		assert.ErrorIs(t, getError, ErrChartDrawingValidation)
	})

	t.Run("a failed read passes through", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(ChartDrawingBoard{}, false, errChartDrawingStorageDown).Once()

		_, getError := fixture.useCase.GetBoard(context.Background(), spotPlace())

		assert.ErrorIs(t, getError, errChartDrawingStorageDown)
	})
}

func TestChartDrawingUseCaseReplaceBoard(t *testing.T) {
	newHorizontalLine := ChartDrawingWriteDto{
		Kind:    "horizontalLine",
		Anchors: []ChartDrawingAnchorDto{{OpenTime: chartDrawingAnchorHour.Add(48 * time.Hour), Price: decimal.RequireFromString("250")}},
	}

	t.Run("the saved board replaces the stored one over its revision", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(aStoredBoard(3, aBoardDrawing(1, ChartDrawingSourceManual), aBoardDrawing(2, ChartDrawingSourceAssistant)), true)
		saved := fixture.savesEcho(3)

		boardDto, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: spotPlace(), Revision: 3, Drawings: []ChartDrawingWriteDto{
				{ID: 1, Kind: "horizontalLine", Anchors: aBoardDrawing(1, ChartDrawingSourceManual).Anchors}, newHorizontalLine,
			},
		})

		require.NoError(t, replaceError)
		assert.Equal(t, int64(4), boardDto.Revision)
		assert.Equal(t, []uint{1, 3}, []uint{boardDto.Drawings[0].ID, boardDto.Drawings[1].ID})
		assert.Equal(t, "manual", boardDto.Drawings[1].Source)
		assert.Equal(t, int64(4), saved.Revision)
		assert.Equal(t, uint(3), saved.ID)
	})

	t.Run("the first save of a board inserts it", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(ChartDrawingBoard{Market: "spot"}, false)
		saved := fixture.savesEcho(0)

		boardDto, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: spotPlace(), Revision: 0, Drawings: []ChartDrawingWriteDto{newHorizontalLine},
		})

		require.NoError(t, replaceError)
		assert.Equal(t, int64(1), boardDto.Revision)
		assert.Equal(t, chartDrawingOwnerID, saved.OwnerID)
		assert.Equal(t, "BTCUSDT", saved.Symbol)
	})

	t.Run("a hand drawing in the future is saved without reading the market", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(ChartDrawingBoard{Market: "spot"}, false)
		fixture.savesEcho(0)

		boardDto, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: spotPlace(), Revision: 0, Drawings: []ChartDrawingWriteDto{newHorizontalLine},
		})

		require.NoError(t, replaceError)
		assert.True(t, boardDto.Drawings[0].Anchors[0].OpenTime.After(time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)))
	})

	brushStroke := func(anchorCount int) ChartDrawingWriteDto {
		anchors := make([]ChartDrawingAnchorDto, 0, anchorCount)
		for position := range anchorCount {
			anchors = append(anchors, ChartDrawingAnchorDto{
				OpenTime: chartDrawingAnchorHour.Add(time.Duration(position) * 1700 * time.Millisecond),
				Price:    decimal.NewFromInt(int64(61000 + position)),
			})
		}

		return ChartDrawingWriteDto{Kind: "brush", Anchors: anchors}
	}

	t.Run("a brush stroke is saved with its points between candles and the brush's look", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(ChartDrawingBoard{Market: "spot"}, false)
		saved := fixture.savesEcho(0)
		stroke := brushStroke(50)

		boardDto, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: spotPlace(), Revision: 0, Drawings: []ChartDrawingWriteDto{stroke},
		})

		require.NoError(t, replaceError)
		assert.Equal(t, stroke.Anchors, boardDto.Drawings[0].Anchors)
		assert.Equal(t, []string{"brush", "orange", "manual"},
			[]string{boardDto.Drawings[0].Kind, boardDto.Drawings[0].Color, boardDto.Drawings[0].Source})
		assert.Equal(t, 2, boardDto.Drawings[0].LineWidth)
		assert.Equal(t, stroke.Anchors, saved.Drawings[0].Anchors)
	})

	t.Run("a board over the anchor ceiling is refused, writing nothing", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(aStoredBoard(2, aBoardDrawing(1, ChartDrawingSourceManual)), true)
		strokes := make([]ChartDrawingWriteDto, 0, 21)
		for range 20 {
			strokes = append(strokes, brushStroke(200))
		}
		strokes = append(strokes, newHorizontalLine)

		_, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: spotPlace(), Revision: 2, Drawings: strokes,
		})

		assert.ErrorIs(t, replaceError, ErrChartDrawingValidation)
		assert.ErrorContains(t, replaceError, "一份繪圖板的繪圖最多共 4000 個錨點，收到 4001 個")
	})

	t.Run("a board changed since is refused with the board as it is, writing nothing", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(aStoredBoard(4, aBoardDrawing(1, ChartDrawingSourceAssistant)), true)

		_, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: spotPlace(), Revision: 3,
		})

		revisionConflictError, isRevisionConflict := errors.AsType[ChartDrawingBoardRevisionConflictError](replaceError)
		require.True(t, isRevisionConflict)
		assert.Equal(t, int64(4), revisionConflictError.CurrentBoard.Revision)
		assert.Len(t, revisionConflictError.CurrentBoard.Drawings, 1)
	})

	t.Run("a write that loses the race is refused with the board the other write left", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		mock.InOrder(
			fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(aStoredBoard(3), true, nil).Once(),
			fixture.chartDrawingBoardRepository.EXPECT().Save(mock.Anything, mock.Anything, int64(3)).
				Return(ChartDrawingBoard{}, ErrChartDrawingBoardRevisionConflict).Once(),
			fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(aStoredBoard(4, aBoardDrawing(1, ChartDrawingSourceAssistant)), true, nil).Once(),
		)

		_, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: spotPlace(), Revision: 3,
		})

		revisionConflictError, isRevisionConflict := errors.AsType[ChartDrawingBoardRevisionConflictError](replaceError)
		require.True(t, isRevisionConflict)
		assert.Equal(t, int64(4), revisionConflictError.CurrentBoard.Revision)
	})

	t.Run("a failed write passes through", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(aStoredBoard(1), true)
		fixture.chartDrawingBoardRepository.EXPECT().Save(mock.Anything, mock.Anything, int64(1)).
			Return(ChartDrawingBoard{}, errChartDrawingStorageDown).Once()

		_, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: spotPlace(), Revision: 1,
		})

		assert.ErrorIs(t, replaceError, errChartDrawingStorageDown)
	})

	t.Run("a bad place is refused before reading", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)

		_, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: ChartDrawingBoardPlaceDto{Market: "spot"},
		})

		assert.ErrorIs(t, replaceError, ErrChartDrawingValidation)
	})

	t.Run("a failed read passes through", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(ChartDrawingBoard{}, false, errChartDrawingStorageDown).Once()

		_, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{Place: spotPlace()})

		assert.ErrorIs(t, replaceError, errChartDrawingStorageDown)
	})

	t.Run("a conflict whose reread fails reports the failed read", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		mock.InOrder(
			fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(aStoredBoard(3), true, nil).Once(),
			fixture.chartDrawingBoardRepository.EXPECT().Save(mock.Anything, mock.Anything, int64(3)).
				Return(ChartDrawingBoard{}, ErrChartDrawingBoardRevisionConflict).Once(),
			fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(ChartDrawingBoard{}, false, errChartDrawingStorageDown).Once(),
		)

		_, replaceError := fixture.useCase.ReplaceBoard(context.Background(), ChartDrawingBoardReplaceDto{
			Place: spotPlace(), Revision: 3,
		})

		assert.ErrorIs(t, replaceError, errChartDrawingStorageDown)
	})
}

func TestChartDrawingUseCaseAddAssistantDrawings(t *testing.T) {
	t.Run("a snapped anchor takes the lowest low of the hour and the drawing records the answer", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.minutesOfTheHour()
		fixture.boardIs(aStoredBoard(2, aBoardDrawing(1, ChartDrawingSourceManual)), true)
		saved := fixture.savesEcho(2)

		additionDto, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("spot"))

		require.NoError(t, addError)
		assert.Equal(t, int64(3), additionDto.Revision)
		require.Len(t, additionDto.AddedDrawings, 1)
		addedDrawing := additionDto.AddedDrawings[0]
		assert.Equal(t, uint(2), addedDrawing.ID)
		assert.Equal(t, "61200", addedDrawing.Anchors[0].Price.String())
		assert.Equal(t, "assistant", addedDrawing.Source)
		assert.Equal(t, uint(34), *addedDrawing.AssistantTurnID)
		assert.Len(t, saved.Drawings, 2)
	})

	t.Run("a contract board pins anchors to contract candles", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.contractKCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return([]contractkcandle.ContractKCandle{{
				Symbol: "BTCUSDT", OpenTime: chartDrawingAnchorHour,
				Open: decimal.RequireFromString("61500"), High: decimal.RequireFromString("62400"),
				Low: decimal.RequireFromString("61150"), Close: decimal.RequireFromString("61850"),
			}}, nil).Once()
		fixture.boardIs(ChartDrawingBoard{Market: "contract"}, false)
		fixture.savesEcho(0)

		additionDto, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("contract"))

		require.NoError(t, addError)
		assert.Equal(t, "61150", additionDto.AddedDrawings[0].Anchors[0].Price.String())
		assert.Equal(t, int64(1), additionDto.Revision)
	})

	t.Run("an anchor with no candle refuses the batch and writes nothing", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return([]kcandle.KCandle{}, nil).Once()

		_, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("spot"))

		assert.ErrorIs(t, addError, ErrChartDrawingValidation)
		assert.ErrorContains(t, addError, "沒有 1h K 線")
	})

	t.Run("a closed day of a market that closes has no candle to pin to", func(t *testing.T) {
		now := func() time.Time { return time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC) }
		tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
		tradingSymbolRepository.EXPECT().FindBySymbol(mock.Anything, "2330").
			Return(tradingsymbol.TradingSymbol{Symbol: "2330", Market: string(market.MarketTaiwanStock)}, true, nil).Once()
		kCandleRepository := kcandle.NewMockKCandleRepository(t)
		kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).Return([]kcandle.KCandle{}, nil).Maybe()
		summaryDayRepository := kcandle.NewMockKCandleSummaryDayRepository(t)
		summaryDayRepository.EXPECT().ListDaysInRange(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(nil, nil).Maybe()
		marketCatalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}, market.MarketTaiwanStock: {}})
		taiwanUseCase := NewChartDrawingUseCase(
			NewMockChartDrawingBoardRepository(t),
			kcandle.NewKCandleUseCase(kCandleRepository, summaryDayRepository, tradingSymbolRepository, tradingSymbolRepository, now, marketCatalog, 1000, nil),
			contractkcandle.NewContractKCandleUseCase(contractkcandle.NewMockContractKCandleRepository(t),
				contractkcandle.NewMockContractKCandleSummaryDayRepository(t),
				tradingsymbol.NewMockContractTradingSymbolRepository(t), now, marketCatalog, 1000, nil),
			ChartDrawingLimitsVo{BoardCapacity: 200, BoardAnchorCapacity: 4000, AssistantBatchCapacity: 20})
		saturday := time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)

		_, addError := taiwanUseCase.AddAssistantDrawings(context.Background(), AssistantChartDrawingBatchDto{
			Place:    ChartDrawingBoardPlaceDto{OwnerID: chartDrawingOwnerID, Market: "spot", Symbol: "2330"},
			Interval: "1d",
			Drawings: []AssistantChartDrawingWriteDto{{
				Kind: "horizontalLine", Anchors: []AssistantChartDrawingAnchorWriteDto{{OpenTime: saturday, SnapTo: "close"}},
			}},
		})

		assert.ErrorIs(t, addError, ErrChartDrawingValidation)
		assert.ErrorContains(t, addError, "2026-10-17T00:00:00Z 沒有 1d K 線")
	})

	t.Run("one drawing breaking the rules refuses the batch, naming it, before anything is written", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		batch := snapLowBatch("spot")
		batch.Drawings = append(batch.Drawings,
			AssistantChartDrawingWriteDto{Kind: "trendLine", Anchors: batch.Drawings[0].Anchors},
			batch.Drawings[0])

		_, addError := fixture.useCase.AddAssistantDrawings(context.Background(), batch)

		assert.ErrorIs(t, addError, ErrChartDrawingValidation)
		assert.ErrorContains(t, addError, "第 2 個繪圖：趨勢線要 2 個錨點，收到 1 個")
	})

	t.Run("a batch that cannot be judged is refused without reading the market", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		batch := snapLowBatch("spot")
		batch.Interval = "2h"

		_, addError := fixture.useCase.AddAssistantDrawings(context.Background(), batch)

		assert.ErrorIs(t, addError, ErrChartDrawingValidation)
	})

	t.Run("a failed market read refuses the batch", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.kCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return(nil, errChartDrawingStorageDown).Once()

		_, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("spot"))

		assert.ErrorIs(t, addError, errChartDrawingStorageDown)
	})

	t.Run("a failed contract market read refuses the batch", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.contractKCandleRepository.EXPECT().ListInRange(mock.Anything, mock.Anything, mock.Anything).
			Return(nil, errChartDrawingStorageDown).Once()

		_, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("contract"))

		assert.ErrorIs(t, addError, errChartDrawingStorageDown)
	})

	t.Run("a board too full for the batch is refused", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.minutesOfTheHour()
		fullDrawings := make([]ChartDrawingDto, 0, 200)
		for position := range 200 {
			fullDrawings = append(fullDrawings, aBoardDrawing(uint(position+1), ChartDrawingSourceManual))
		}
		fixture.boardIs(aStoredBoard(9, fullDrawings...), true)

		_, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("spot"))

		assert.ErrorContains(t, addError, "這份只剩 0 個空位")
	})

	t.Run("a board written in between is reread and the batch appended to it", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.minutesOfTheHour()
		mock.InOrder(
			fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(aStoredBoard(2), true, nil).Once(),
			fixture.chartDrawingBoardRepository.EXPECT().Save(mock.Anything, mock.Anything, int64(2)).
				Return(ChartDrawingBoard{}, ErrChartDrawingBoardRevisionConflict).Once(),
			fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(aStoredBoard(3, aBoardDrawing(1, ChartDrawingSourceManual)), true, nil).Once(),
			fixture.chartDrawingBoardRepository.EXPECT().Save(mock.Anything, mock.Anything, int64(3)).
				Return(ChartDrawingBoard{}, nil).Once(),
		)

		additionDto, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("spot"))

		require.NoError(t, addError)
		assert.Equal(t, int64(4), additionDto.Revision)
		assert.Equal(t, uint(2), additionDto.AddedDrawings[0].ID)
	})

	t.Run("losing the race three times reports a revision conflict", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.minutesOfTheHour()
		fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(aStoredBoard(2), true, nil).Times(4)
		fixture.chartDrawingBoardRepository.EXPECT().Save(mock.Anything, mock.Anything, int64(2)).
			Return(ChartDrawingBoard{}, ErrChartDrawingBoardRevisionConflict).Times(3)

		_, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("spot"))

		_, isRevisionConflict := errors.AsType[ChartDrawingBoardRevisionConflictError](addError)
		assert.True(t, isRevisionConflict)
	})

	t.Run("a failed board read passes through", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.minutesOfTheHour()
		fixture.chartDrawingBoardRepository.EXPECT().FindByOwnerAndSymbol(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(ChartDrawingBoard{}, false, errChartDrawingStorageDown).Once()

		_, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("spot"))

		assert.ErrorIs(t, addError, errChartDrawingStorageDown)
	})

	t.Run("a failed write passes through", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.minutesOfTheHour()
		fixture.boardIs(aStoredBoard(2), true)
		fixture.chartDrawingBoardRepository.EXPECT().Save(mock.Anything, mock.Anything, int64(2)).
			Return(ChartDrawingBoard{}, errChartDrawingStorageDown).Once()

		_, addError := fixture.useCase.AddAssistantDrawings(context.Background(), snapLowBatch("spot"))

		assert.ErrorIs(t, addError, errChartDrawingStorageDown)
	})
}

func TestChartDrawingUseCaseRemoveAssistantDrawings(t *testing.T) {
	bothSources := func() ChartDrawingBoard {
		return aStoredBoard(5, aBoardDrawing(1, ChartDrawingSourceManual),
			aBoardDrawing(2, ChartDrawingSourceAssistant), aBoardDrawing(3, ChartDrawingSourceAssistant))
	}

	t.Run("every assistant drawing goes and the hand drawing stays", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(bothSources(), true)
		saved := fixture.savesEcho(5)

		resultDto, removeError := fixture.useCase.RemoveAssistantDrawings(context.Background(),
			AssistantChartDrawingRemovalDto{Place: spotPlace()})

		require.NoError(t, removeError)
		assert.Equal(t, AssistantChartDrawingRemovalResultDto{
			Revision: 6, RemovedCount: 2, RemovedDrawingIDs: []uint{2, 3},
		}, resultDto)
		require.Len(t, saved.Drawings, 1)
		assert.Equal(t, uint(1), saved.Drawings[0].ID)
	})

	t.Run("naming a hand drawing removes nothing", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(bothSources(), true)

		_, removeError := fixture.useCase.RemoveAssistantDrawings(context.Background(),
			AssistantChartDrawingRemovalDto{Place: spotPlace(), DrawingIDs: []uint{1, 2}})

		assert.ErrorIs(t, removeError, ErrChartDrawingHandDrawn)
	})

	t.Run("nothing of the assistant's writes nothing", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)
		fixture.boardIs(aStoredBoard(5, aBoardDrawing(1, ChartDrawingSourceManual)), true)

		resultDto, removeError := fixture.useCase.RemoveAssistantDrawings(context.Background(),
			AssistantChartDrawingRemovalDto{Place: spotPlace()})

		require.NoError(t, removeError)
		assert.Equal(t, AssistantChartDrawingRemovalResultDto{
			Revision: 5, RemovedCount: 0, RemovedDrawingIDs: []uint{},
		}, resultDto)
	})

	t.Run("a bad place is refused", func(t *testing.T) {
		fixture := newChartDrawingUseCaseUnderTest(t)

		_, removeError := fixture.useCase.RemoveAssistantDrawings(context.Background(),
			AssistantChartDrawingRemovalDto{Place: ChartDrawingBoardPlaceDto{Market: "option", Symbol: "BTCUSDT"}})

		assert.ErrorIs(t, removeError, ErrChartDrawingValidation)
	})
}

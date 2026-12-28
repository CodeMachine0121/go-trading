package tradejournal

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

var tradeOpenedAt = time.Date(2026, 9, 25, 14, 3, 0, 0, time.UTC)

func entryFill(id uint, filledAt time.Time, price string, quantity string) ContractTradeFill {
	return ContractTradeFill{
		ID: id, Kind: string(ContractTradeFillKindEntry), FilledAt: filledAt,
		Price: decimal.RequireFromString(price), Quantity: decimal.RequireFromString(quantity),
		Liquidity: string(TradeFillLiquidityTaker),
	}
}

func exitFill(id uint, filledAt time.Time, price string, quantity string) ContractTradeFill {
	fill := entryFill(id, filledAt, price, quantity)
	fill.Kind = string(ContractTradeFillKindExit)

	return fill
}

func price(value string) decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: decimal.RequireFromString(value), Valid: true}
}

func confidenceOf(value int) *int {
	return &value
}

func openingTrade(t *testing.T, direction string, firstEntryPrice string) ContractTradeRecordDomain {
	recordDomain, err := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
		OwnerID: 7, Symbol: "BTCUSDT",
		Trade: ContractTradeRecordWriteDto{Direction: direction, Leverage: decimal.NewFromInt(10)},
		Fills: []ContractTradeFill{entryFill(0, tradeOpenedAt, firstEntryPrice, "0.030")},
	}, ledgerNow)
	require.NoError(t, err)

	return recordDomain
}

func closedTrade(t *testing.T) ContractTradeRecordDomain {
	recordDomain := openingTrade(t, "long", "97905")
	require.NoError(t, recordDomain.AddFill(exitFill(0, tradeOpenedAt.Add(time.Hour), "99000", "0.030"), ledgerNow))

	return recordDomain
}

func TestNewOpeningContractTradeRecordDomain(t *testing.T) {
	t.Run("a long opens held by its owner", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")

		entity := recordDomain.ToEntity()
		assert.Equal(t, uint(7), entity.OwnerID)
		assert.Equal(t, string(TradeStatusOpen), entity.Status)
		assert.True(t, entity.OpenedAt.Equal(tradeOpenedAt))
		assert.Equal(t, "做多", recordDomain.DirectionInWords())
		assert.True(t, recordDomain.IsOpen())
	})

	t.Run("a blank leverage is one", func(t *testing.T) {
		recordDomain, err := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
			OwnerID: 7, Symbol: "BTCUSDT",
			Trade: ContractTradeRecordWriteDto{Direction: "short"},
			Fills: []ContractTradeFill{entryFill(0, tradeOpenedAt, "100", "1")},
		}, ledgerNow)

		require.NoError(t, err)
		assert.Equal(t, "1", recordDomain.ToEntity().Leverage.String())
		assert.Equal(t, "做空", recordDomain.DirectionInWords())
	})

	t.Run("a first fill that does not say its kind is the entry", func(t *testing.T) {
		unnamedFill := entryFill(0, tradeOpenedAt, "97905", "0.030")
		unnamedFill.Kind = ""

		recordDomain, err := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
			OwnerID: 7, Symbol: "BTCUSDT",
			Trade: ContractTradeRecordWriteDto{Direction: "long"},
			Fills: []ContractTradeFill{unnamedFill},
		}, ledgerNow)

		require.NoError(t, err)
		assert.Equal(t, "0.03", recordDomain.Ledger().Position().String())
		assert.Equal(t, "entry", recordDomain.ToEntity().Fills[0].Kind)
	})

	testCases := []struct {
		name            string
		writeDto        ContractTradeRecordWriteDto
		firstEntryFill  ContractTradeFill
		expectedMessage string
	}{
		{name: "a leverage below one",
			writeDto:        ContractTradeRecordWriteDto{Direction: "long", Leverage: decimal.RequireFromString("0.5")},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "100", "1"),
			expectedMessage: "槓桿倍數不得小於一"},
		{name: "a direction that is a close",
			writeDto:        ContractTradeRecordWriteDto{Direction: "平多"},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "100", "1"),
			expectedMessage: "方向只有做多（long）與做空（short）"},
		{name: "no entry fill",
			writeDto:        ContractTradeRecordWriteDto{Direction: "long"},
			firstEntryFill:  exitFill(0, tradeOpenedAt, "100", "1"),
			expectedMessage: "一筆交易的第一筆必須是開倉"},
		{name: "an entry fill that is not a fill",
			writeDto:        ContractTradeRecordWriteDto{Direction: "long"},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "0", "1"),
			expectedMessage: "開倉價、平倉價與數量必須大於零"},
		{name: "a long's stop above its entry",
			writeDto: ContractTradeRecordWriteDto{Direction: "long",
				Plan: TradePlanWriteDto{PlannedStopLossPrice: price("98000")}},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "97905", "1"),
			expectedMessage: "做多的止損必須低於開倉價"},
		{name: "a short's stop below its entry",
			writeDto: ContractTradeRecordWriteDto{Direction: "short",
				Plan: TradePlanWriteDto{PlannedStopLossPrice: price("3450")}},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "3500", "1"),
			expectedMessage: "做空的止損必須高於開倉價"},
		{name: "a long's target below its entry",
			writeDto: ContractTradeRecordWriteDto{Direction: "long",
				Plan: TradePlanWriteDto{PlannedTakeProfitPrice: price("97000")}},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "97905", "1"),
			expectedMessage: "做多的止盈必須高於開倉價"},
		{name: "a short's target above its entry",
			writeDto: ContractTradeRecordWriteDto{Direction: "short",
				Plan: TradePlanWriteDto{PlannedTakeProfitPrice: price("3600")}},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "3500", "1"),
			expectedMessage: "做空的止盈必須低於開倉價"},
		{name: "a negative stop",
			writeDto: ContractTradeRecordWriteDto{Direction: "long",
				Plan: TradePlanWriteDto{PlannedStopLossPrice: price("-1")}},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "3500", "1"),
			expectedMessage: "計畫止損不得為負"},
		{name: "a negative target",
			writeDto: ContractTradeRecordWriteDto{Direction: "short",
				Plan: TradePlanWriteDto{PlannedTakeProfitPrice: price("-1")}},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "3500", "1"),
			expectedMessage: "計畫止盈不得為負"},
		{name: "a confidence of six",
			writeDto: ContractTradeRecordWriteDto{Direction: "long",
				Plan: TradePlanWriteDto{Confidence: confidenceOf(6)}},
			firstEntryFill:  entryFill(0, tradeOpenedAt, "3500", "1"),
			expectedMessage: "信心只能是 1 到 5"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
				OwnerID: 7, Symbol: "BTCUSDT",
				Trade: testCase.writeDto,
				Fills: []ContractTradeFill{testCase.firstEntryFill},
			}, ledgerNow)

			require.ErrorIs(t, err, ErrContractTradeValidation)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}

	t.Run("a mistake tag cannot be a setup tag", func(t *testing.T) {
		_, err := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
			OwnerID: 7, Symbol: "BTCUSDT",
			Trade: ContractTradeRecordWriteDto{Direction: "long"},
			Fills: []ContractTradeFill{entryFill(0, tradeOpenedAt, "100", "1")}, SetupTags: []TradeTag{{ID: 3, Kind: string(TradeTagKindMistake), Name: "追價進場"}},
		}, ledgerNow)

		require.ErrorIs(t, err, ErrContractTradeValidation)
		assert.Contains(t, err.Error(), "標籤「追價進場」不能用在這裡")
	})
}

func TestContractTradeRecordDomainClosesWhenFlat(t *testing.T) {
	recordDomain := closedTrade(t)

	entity := recordDomain.ToEntity()
	assert.Equal(t, string(TradeStatusClosed), entity.Status)
	require.NotNil(t, entity.ClosedAt)
	assert.True(t, entity.ClosedAt.Equal(tradeOpenedAt.Add(time.Hour)))
	assert.False(t, recordDomain.IsOpen())
}

func TestContractTradeRecordDomainLocksAClosedTrade(t *testing.T) {
	testCases := []struct {
		name            string
		change          func(recordDomain *ContractTradeRecordDomain) error
		expectedMessage string
	}{
		{name: "adding a fill", expectedMessage: "這筆交易已經平倉，不能再加倉或減倉",
			change: func(recordDomain *ContractTradeRecordDomain) error {
				return recordDomain.AddFill(entryFill(0, tradeOpenedAt.Add(2*time.Hour), "99000", "0.01"), ledgerNow)
			}},
		{name: "amending a fill", expectedMessage: "平倉後開平倉紀錄已鎖定，可以加附註或刪除整筆重記",
			change: func(recordDomain *ContractTradeRecordDomain) error {
				return recordDomain.AmendFill(1, entryFill(0, tradeOpenedAt, "99000", "0.01"), ledgerNow)
			}},
		{name: "removing a fill", expectedMessage: "平倉後開平倉紀錄已鎖定，可以加附註或刪除整筆重記",
			change: func(recordDomain *ContractTradeRecordDomain) error {
				return recordDomain.RemoveFill(1, ledgerNow)
			}},
		{name: "changing the plan", expectedMessage: "平倉後計畫已鎖定，可以加附註",
			change: func(recordDomain *ContractTradeRecordDomain) error {
				return recordDomain.AmendPlan(TradePlanWriteDto{PlannedStopLossPrice: price("96380")})
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recordDomain := closedTrade(t)

			err := testCase.change(&recordDomain)

			require.ErrorIs(t, err, ErrContractTradeLocked)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestContractTradeRecordDomainChangesAnOpenTrade(t *testing.T) {
	t.Run("the plan changes while the trade is held", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")

		err := recordDomain.AmendPlan(TradePlanWriteDto{
			PlannedStopLossPrice: price("96380"), PlannedTakeProfitPrice: price("100785"),
			EntryReason: "  突破前高  ", Confidence: confidenceOf(3),
		})

		require.NoError(t, err)
		entity := recordDomain.ToEntity()
		assert.Equal(t, "96380", entity.PlannedStopLossPrice.Decimal.String())
		assert.Equal(t, "100785", entity.PlannedTakeProfitPrice.Decimal.String())
		assert.Equal(t, "突破前高", entity.EntryReason)
		assert.Equal(t, 3, *entity.Confidence)
	})

	t.Run("amending the first entry past the stop is refused", func(t *testing.T) {
		recordDomain, err := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
			OwnerID: 7, Symbol: "BTCUSDT",
			Trade: ContractTradeRecordWriteDto{Direction: "long",
				Plan: TradePlanWriteDto{PlannedStopLossPrice: price("96380")}},
			Fills: []ContractTradeFill{entryFill(1, tradeOpenedAt, "97905", "0.030")},
		}, ledgerNow)
		require.NoError(t, err)

		amendError := recordDomain.AmendFill(1, entryFill(0, tradeOpenedAt, "96000", "0.030"), ledgerNow)

		require.ErrorIs(t, amendError, ErrContractTradeValidation)
		assert.Contains(t, amendError.Error(), "做多的止損必須低於開倉價")
	})

	t.Run("a refused fill leaves the trade as it was", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")

		err := recordDomain.AddFill(exitFill(0, tradeOpenedAt.Add(time.Hour), "99000", "1"), ledgerNow)

		require.ErrorIs(t, err, ErrContractTradeValidation)
		assert.Equal(t, "0.03", recordDomain.Ledger().Position().String())
	})

	t.Run("refused amendments and removals pass the ledger's reason through", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")

		amendError := recordDomain.AmendFill(99, entryFill(0, tradeOpenedAt, "1", "1"), ledgerNow)
		removeError := recordDomain.RemoveFill(99, ledgerNow)

		require.ErrorIs(t, amendError, ErrContractTradeValidation)
		require.ErrorIs(t, removeError, ErrContractTradeValidation)
	})

	t.Run("a removed exit keeps the trade open", func(t *testing.T) {
		recordDomain, err := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
			OwnerID: 7, Symbol: "BTCUSDT",
			Trade: ContractTradeRecordWriteDto{Direction: "long"},
			Fills: []ContractTradeFill{entryFill(1, tradeOpenedAt, "97905", "0.050")},
		}, ledgerNow)
		require.NoError(t, err)
		entity := recordDomain.ToEntity()
		entity.Fills = append(entity.Fills, exitFill(2, tradeOpenedAt.Add(time.Hour), "99000", "0.020"))
		reopened := entity.ToDomain()

		require.NoError(t, reopened.RemoveFill(2, ledgerNow))
		assert.Equal(t, "0.05", reopened.Ledger().Position().String())
	})
}

func TestContractTradeRecordDomainNotes(t *testing.T) {
	t.Run("a note never touches the locked plan", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")
		require.NoError(t, recordDomain.AmendPlan(TradePlanWriteDto{PlannedStopLossPrice: price("96380")}))
		require.NoError(t, recordDomain.AddFill(exitFill(0, tradeOpenedAt.Add(time.Hour), "99000", "0.030"), ledgerNow))

		err := recordDomain.AddNote("止損其實是 96,300，當時打錯", ledgerNow)

		require.NoError(t, err)
		entity := recordDomain.ToEntity()
		assert.Equal(t, "96380", entity.PlannedStopLossPrice.Decimal.String())
		require.Len(t, entity.Notes, 1)
		assert.Equal(t, "止損其實是 96,300，當時打錯", entity.Notes[0].Content)
	})

	t.Run("a blank note is refused", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")

		err := recordDomain.AddNote("   ", ledgerNow)

		require.ErrorIs(t, err, ErrContractTradeValidation)
		assert.Contains(t, err.Error(), "附註不得為空白")
	})
}

func TestContractTradeRecordDomainReviews(t *testing.T) {
	mistakeTag := TradeTag{ID: 4, Kind: string(TradeTagKindMistake), Name: "提早出場"}
	setupTag := TradeTag{ID: 5, Kind: string(TradeTagKindSetup), Name: "突破"}

	t.Run("a closed trade is reviewed", func(t *testing.T) {
		recordDomain := closedTrade(t)
		require.NoError(t, recordDomain.AssignSetupTags([]TradeTag{setupTag}))

		err := recordDomain.WriteReview(TradeReviewWriteDto{
			WentWell: "照計畫進場", WentWrong: "提早出場", NextTime: "讓止盈單成交", ExecutionScore: 4,
		}, []TradeTag{mistakeTag}, ledgerNow)

		require.NoError(t, err)
		entity := recordDomain.ToEntity()
		assert.Equal(t, string(TradeStatusReviewed), entity.Status)
		assert.Equal(t, 4, *entity.ExecutionScore)
		assert.ElementsMatch(t, []TradeTag{setupTag, mistakeTag}, entity.Tags)
	})

	t.Run("a reviewed trade can be reviewed again and stays reviewed", func(t *testing.T) {
		recordDomain := closedTrade(t)
		require.NoError(t, recordDomain.WriteReview(
			TradeReviewWriteDto{ExecutionScore: 4}, nil, ledgerNow))

		err := recordDomain.WriteReview(TradeReviewWriteDto{ExecutionScore: 3}, nil, ledgerNow)

		require.NoError(t, err)
		assert.Equal(t, string(TradeStatusReviewed), recordDomain.ToEntity().Status)
		assert.Equal(t, 3, *recordDomain.ToEntity().ExecutionScore)
	})

	t.Run("an open trade cannot be reviewed", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")

		err := recordDomain.WriteReview(TradeReviewWriteDto{ExecutionScore: 4}, nil, ledgerNow)

		require.ErrorIs(t, err, ErrContractTradeValidation)
		assert.Contains(t, err.Error(), "平倉後才能檢討")
	})

	t.Run("a score of six is refused", func(t *testing.T) {
		recordDomain := closedTrade(t)

		err := recordDomain.WriteReview(TradeReviewWriteDto{ExecutionScore: 6}, nil, ledgerNow)

		require.ErrorIs(t, err, ErrContractTradeValidation)
		assert.Contains(t, err.Error(), "執行評分只能是 1 到 5")
	})

	t.Run("a setup tag cannot be a mistake", func(t *testing.T) {
		recordDomain := closedTrade(t)

		err := recordDomain.WriteReview(
			TradeReviewWriteDto{ExecutionScore: 4}, []TradeTag{setupTag}, ledgerNow)

		require.ErrorIs(t, err, ErrContractTradeValidation)
	})
}

func TestContractTradeRecordDomainNamesPositionsAsTheVenueDoes(t *testing.T) {
	t.Run("closing more than is held is refused in the venue's words", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")

		err := recordDomain.AddFill(exitFill(0, tradeOpenedAt.Add(time.Hour), "99000", "5"), ledgerNow)

		require.ErrorIs(t, err, ErrContractTradeValidation)
		assert.Contains(t, err.Error(), "平倉數量超過目前持倉")
		assert.Contains(t, err.Error(), "要反手請先平倉再新增一筆反方向的交易")
		assert.NotContains(t, err.Error(), "成交")
	})

	t.Run("a liquidity that is neither maker nor taker is refused", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")
		iceberg := entryFill(0, tradeOpenedAt.Add(time.Minute), "97950", "0.01")
		iceberg.Liquidity = "iceberg"

		err := recordDomain.AddFill(iceberg, ledgerNow)

		require.ErrorIs(t, err, ErrContractTradeValidation)
		assert.Contains(t, err.Error(), "掛單或吃單只有 maker 與 taker")
	})

	t.Run("a position the trade does not have cannot be amended or removed", func(t *testing.T) {
		recordDomain := openingTrade(t, "long", "97905")

		amendError := recordDomain.AmendFill(9, entryFill(0, tradeOpenedAt, "1", "1"), ledgerNow)
		removeError := recordDomain.RemoveFill(9, ledgerNow)

		require.ErrorIs(t, amendError, ErrContractTradeValidation)
		require.ErrorIs(t, removeError, ErrContractTradeValidation)
		assert.Contains(t, amendError.Error(), "這筆交易沒有識別碼為 9 的開平倉紀錄")
	})

	t.Run("a fee zero only for want of a rate is remembered", func(t *testing.T) {
		unpriced := entryFill(1, tradeOpenedAt, "97905", "0.030")
		unpriced.FeeRateMissing = true
		recordDomain := ContractTradeRecord{
			Status: "open", Fills: []ContractTradeFill{unpriced}}.ToDomain()

		assert.True(t, recordDomain.IsFeeRateMissing())
		assert.False(t, openingTrade(t, "long", "97905").IsFeeRateMissing())
	})
}

func TestContractTradeRecordDomainNeverSpeaksOfFills(t *testing.T) {
	zeroPrice := entryFill(0, tradeOpenedAt.Add(time.Minute), "0", "0.01")
	future := entryFill(0, ledgerNow.Add(time.Hour), "97950", "0.01")
	earlyClose := exitFill(0, tradeOpenedAt.Add(-time.Hour), "97950", "0.01")
	closingFirst := exitFill(0, tradeOpenedAt, "97905", "0.03")
	_, firstIsCloseError := NewOpeningContractTradeRecordDomain(ContractTradeOpeningDto{
		OwnerID: 7, Symbol: "BTCUSDT",
		Trade: ContractTradeRecordWriteDto{Direction: "long"},
		Fills: []ContractTradeFill{closingFirst},
	}, ledgerNow)

	held := openingTrade(t, "long", "97905")
	closed := closedTrade(t)
	refusals := []error{
		firstIsCloseError,
		held.AddFill(zeroPrice, ledgerNow),
		held.AddFill(future, ledgerNow),
		held.AddFill(earlyClose, ledgerNow),
		held.AddFill(exitFill(0, tradeOpenedAt.Add(time.Hour), "99000", "5"), ledgerNow),
		held.AmendFill(9, entryFill(0, tradeOpenedAt, "1", "1"), ledgerNow),
		held.AmendPlan(TradePlanWriteDto{PlannedStopLossPrice: price("99000")}),
		closed.AddFill(entryFill(0, tradeOpenedAt.Add(2*time.Hour), "97950", "0.01"), ledgerNow),
		closed.RemoveFill(1, ledgerNow),
	}

	for _, refusal := range refusals {
		require.Error(t, refusal)
		assert.NotContains(t, refusal.Error(), "成交")
		assert.True(t, strings.Contains(refusal.Error(), "開倉") || strings.Contains(refusal.Error(), "平倉") ||
			strings.Contains(refusal.Error(), "時間") || strings.Contains(refusal.Error(), "持倉"), refusal.Error())
	}
}

func TestContractTradeRecordDomainKeepsOnlyAMatchingSource(t *testing.T) {
	testCases := []struct {
		name           string
		roundSymbol    string
		roundDirection string
		expectsSource  bool
	}{
		{name: "the round that suggested this long is kept", roundSymbol: "BTCUSDT", roundDirection: "long", expectsSource: true},
		{name: "a round about another symbol is dropped", roundSymbol: "ETHUSDT", roundDirection: "long", expectsSource: false},
		{name: "a round suggesting the other direction is dropped", roundSymbol: "BTCUSDT", roundDirection: "short", expectsSource: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recordDomain := openingTrade(t, "long", "97905")

			recordDomain.WithSource(JournalLinkRoundDto{
				StrategyBotID: 5, RunNumber: 412, Symbol: testCase.roundSymbol,
				SuggestedDirection: testCase.roundDirection, ReferencePrice: price("97850"),
			})

			entity := recordDomain.ToEntity()
			assert.Equal(t, testCase.expectsSource, entity.SourceStrategyBotID != nil)
			assert.Equal(t, testCase.expectsSource, entity.SourceReferencePrice.Valid)
		})
	}
}

func TestContractTradeRecordDomainAddsSeveralFillsTogether(t *testing.T) {
	manyFills := func(count int) []ContractTradeFill {
		fills := make([]ContractTradeFill, 0, count)
		for index := range count {
			fills = append(fills, entryFill(0, tradeOpenedAt.Add(time.Duration(index+1)*time.Minute), "97905", "0.001"))
		}
		return fills
	}
	testCases := []struct {
		name           string
		fills          []ContractTradeFill
		expectedError  error
		expectedFills  int
		expectedStatus TradeStatusVo
	}{
		{
			name:          "no fills are refused",
			fills:         []ContractTradeFill{},
			expectedError: ErrContractTradeValidation,
			expectedFills: 1, expectedStatus: TradeStatusOpen,
		},
		{
			name:          "more than a hundred fills are refused",
			fills:         manyFills(101),
			expectedError: ErrContractTradeValidation,
			expectedFills: 1, expectedStatus: TradeStatusOpen,
		},
		{
			name: "an entry then an exit to zero closes the trade",
			fills: []ContractTradeFill{
				entryFill(0, tradeOpenedAt.Add(time.Minute), "98000", "0.010"),
				exitFill(0, tradeOpenedAt.Add(time.Hour), "99000", "0.040"),
			},
			expectedFills: 3, expectedStatus: TradeStatusClosed,
		},
		{
			name: "an exit beyond the position refuses the whole batch and changes nothing",
			fills: []ContractTradeFill{
				entryFill(0, tradeOpenedAt.Add(time.Minute), "98000", "0.010"),
				exitFill(0, tradeOpenedAt.Add(time.Hour), "99000", "0.050"),
			},
			expectedError: ErrContractTradeValidation,
			expectedFills: 1, expectedStatus: TradeStatusOpen,
		},
		{
			name:          "a hundred fills are accepted",
			fills:         manyFills(100),
			expectedFills: 101, expectedStatus: TradeStatusOpen,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recordDomain := openingTrade(t, "long", "97905")

			err := recordDomain.AddFills(testCase.fills, ledgerNow)

			if testCase.expectedError != nil {
				require.ErrorIs(t, err, testCase.expectedError)
			} else {
				require.NoError(t, err)
			}
			entity := recordDomain.ToEntity()
			assert.Len(t, entity.Fills, testCase.expectedFills)
			assert.Equal(t, string(testCase.expectedStatus), entity.Status)
		})
	}

	t.Run("a closed trade takes no more fills", func(t *testing.T) {
		recordDomain := closedTrade(t)

		err := recordDomain.AddFills([]ContractTradeFill{entryFill(0, tradeOpenedAt.Add(2*time.Hour), "98000", "0.010")}, ledgerNow)

		require.ErrorIs(t, err, ErrContractTradeLocked)
	})
}

// theBitcoinLong is the worked example: two entries averaging 97,927.6, one exit at 100,420, stop at 96,380.
func theBitcoinLong() ContractTradeRecord {
	closedAt := tradeOpenedAt.Add(26*time.Hour + 37*time.Minute)
	firstFill := entryFill(1, tradeOpenedAt, "97905", "0.030")
	firstFill.Fee = decimal.RequireFromString("1.47")
	secondFill := entryFill(2, tradeOpenedAt.Add(8*time.Minute), "97960", "0.021")
	secondFill.Fee = decimal.RequireFromString("1.03")
	closingFill := exitFill(3, closedAt, "100420", "0.051")
	closingFill.Fee = decimal.RequireFromString("2.56")

	return ContractTradeRecord{
		ID: 27, Direction: "long", Leverage: decimal.NewFromInt(10), Status: string(TradeStatusClosed),
		PlannedStopLossPrice: price("96380"), OpenedAt: tradeOpenedAt, ClosedAt: &closedAt,
		Fills: []ContractTradeFill{firstFill, secondFill, closingFill},
	}
}

func threeSettlements(fundingRate string, markPrice string) []FundingSettlementVo {
	settlements := []FundingSettlementVo{}
	for hour := 16; hour <= 32; hour += 8 {
		settlements = append(settlements, FundingSettlementVo{
			SettlementTime: time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC).Add(time.Duration(hour) * time.Hour),
			FundingRate:    decimal.RequireFromString(fundingRate),
			MarkPrice:      price(markPrice),
		})
	}

	return settlements
}

func journalOutcomeOf(record ContractTradeRecord, facts ContractTradeMarketFactsVo) ContractTradeOutcomeDomain {
	return NewContractTradeOutcomeDomain(record.ToDomain(), facts)
}

func TestContractTradeOutcomeDomainMoney(t *testing.T) {
	t.Run("the closed long's profit, risk and R", func(t *testing.T) {
		outcome := journalOutcomeOf(theBitcoinLong(), ContractTradeMarketFactsVo{
			FundingSettlements: threeSettlements("0.0001", "99020"), FundingSettlementDue: true,
		}).Outcome()

		assert.Equal(t, "127.11", outcome.GrossProfit.StringFixed(2))
		assert.Equal(t, "5.06", outcome.TotalFee.StringFixed(2))
		assert.Equal(t, "-1.52", outcome.Funding.Amount.StringFixed(2))
		assert.Equal(t, 3, outcome.Funding.SettlementCount)
		assert.Equal(t, "120.53", outcome.NetProfit.StringFixed(2))
		assert.Equal(t, "78.93", outcome.PlannedRisk.Decimal.StringFixed(2))
		require.NotNil(t, outcome.RMultiple)
		assert.InDelta(t, 1.53, *outcome.RMultiple, 0.005)
		assert.False(t, outcome.NetProfitExcludesFunding)
	})

	t.Run("a short receives funding when the rate is positive", func(t *testing.T) {
		record := theBitcoinLong()
		record.Direction = "short"
		record.PlannedStopLossPrice = decimal.NullDecimal{}

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{
			FundingSettlements: threeSettlements("0.0001", "99020"), FundingSettlementDue: true,
		}).Outcome()

		assert.Equal(t, "1.52", outcome.Funding.Amount.StringFixed(2))
	})

	t.Run("a short's risk runs up to its stop", func(t *testing.T) {
		closedAt := tradeOpenedAt.Add(time.Hour)
		record := ContractTradeRecord{
			Direction: "short", Leverage: decimal.NewFromInt(5), Status: string(TradeStatusClosed),
			PlannedStopLossPrice: price("3550"), ClosedAt: &closedAt,
			Fills: []ContractTradeFill{
				entryFill(1, tradeOpenedAt, "3500", "1"), exitFill(2, closedAt, "3450", "1"),
			},
		}

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, "50", outcome.PlannedRisk.Decimal.String())
		assert.InDelta(t, 1.0, *outcome.RMultiple, 0.0001)
	})

	t.Run("no stop means no R, with the reason", func(t *testing.T) {
		record := theBitcoinLong()
		record.PlannedStopLossPrice = decimal.NullDecimal{}

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

		assert.Nil(t, outcome.RMultiple)
		assert.False(t, outcome.PlannedRisk.Valid)
		assert.Equal(t, "noStopLoss", outcome.RMultipleUnavailableReason)
		assert.Equal(t, "127.11", outcome.GrossProfit.StringFixed(2))
	})

	t.Run("no settlement time inside the holding means no funding", func(t *testing.T) {
		outcome := journalOutcomeOf(theBitcoinLong(), ContractTradeMarketFactsVo{FundingSettlementDue: false}).Outcome()

		assert.True(t, outcome.Funding.Available)
		assert.True(t, outcome.Funding.Amount.IsZero())
	})

	t.Run("missing settlement data is said, never zero", func(t *testing.T) {
		outcome := journalOutcomeOf(theBitcoinLong(), ContractTradeMarketFactsVo{FundingSettlementDue: true}).Outcome()

		assert.False(t, outcome.Funding.Available)
		assert.Equal(t, "noSettlementData", outcome.Funding.UnavailableReason)
		assert.True(t, outcome.NetProfitExcludesFunding)
		assert.Equal(t, "122.05", outcome.NetProfit.StringFixed(2))
	})

	t.Run("a settlement before any entry charges nothing and a missing mark uses the entry average", func(t *testing.T) {
		settlements := []FundingSettlementVo{
			{SettlementTime: tradeOpenedAt.Add(-time.Hour), FundingRate: decimal.RequireFromString("0.01")},
			{SettlementTime: tradeOpenedAt.Add(time.Hour), FundingRate: decimal.RequireFromString("0.0001")},
		}

		outcome := journalOutcomeOf(theBitcoinLong(), ContractTradeMarketFactsVo{
			FundingSettlements: settlements, FundingSettlementDue: true}).Outcome()

		assert.Equal(t, 1, outcome.Funding.SettlementCount)
		assert.Equal(t, "-0.50", outcome.Funding.Amount.StringFixed(2))
	})

	t.Run("a zero fee from a missing rate is flagged", func(t *testing.T) {
		record := theBitcoinLong()
		record.Fills[0].FeeRateMissing = true

		assert.True(t, journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome().FeeRateMissing)
	})
}

func TestContractTradeOutcomeDomainExcursions(t *testing.T) {
	t.Run("adverse and favourable runs in R and the share captured", func(t *testing.T) {
		outcome := journalOutcomeOf(theBitcoinLong(), ContractTradeMarketFactsVo{
			ExtremesRequested: true,
			PriceExtremes: kcandle.PriceExtremesVo{
				LowestPrice: decimal.RequireFromString("97110"), HighestPrice: decimal.RequireFromString("100960"), HasPrices: true,
			},
		}).Outcome()

		require.True(t, outcome.Excursion.Available)
		assert.InDelta(t, -0.53, *outcome.Excursion.AdverseRMultiple, 0.005)
		assert.InDelta(t, 1.96, *outcome.Excursion.FavorableRMultiple, 0.005)
		require.NotNil(t, outcome.ProfitCaptureRate)
		assert.InDelta(t, 0.82, *outcome.ProfitCaptureRate, 0.005)
	})

	t.Run("a short's adverse run is the high", func(t *testing.T) {
		record := theBitcoinLong()
		record.Direction = "short"

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{
			ExtremesRequested: true,
			PriceExtremes: kcandle.PriceExtremesVo{
				LowestPrice: decimal.RequireFromString("97110"), HighestPrice: decimal.RequireFromString("100960"), HasPrices: true,
			},
		}).Outcome()

		assert.Equal(t, "100960", outcome.Excursion.AdversePrice.String())
		require.NotNil(t, outcome.ProfitCaptureRate)
		assert.InDelta(t, -3.05, *outcome.ProfitCaptureRate, 0.005)
	})

	t.Run("no candles while held is said", func(t *testing.T) {
		outcome := journalOutcomeOf(theBitcoinLong(), ContractTradeMarketFactsVo{ExtremesRequested: true}).Outcome()

		assert.False(t, outcome.Excursion.Available)
		assert.Equal(t, "noMarketData", outcome.Excursion.UnavailableReason)
		assert.Nil(t, outcome.ProfitCaptureRate)
	})

	t.Run("a trade still held has no share captured yet", func(t *testing.T) {
		outcome := journalOutcomeOf(openBitcoinLong(), ContractTradeMarketFactsVo{
			ExtremesRequested: true,
			PriceExtremes: kcandle.PriceExtremesVo{
				LowestPrice: decimal.RequireFromString("97110"), HighestPrice: decimal.RequireFromString("100960"), HasPrices: true,
			},
		}).Outcome()

		require.True(t, outcome.Excursion.Available)
		assert.Nil(t, outcome.ProfitCaptureRate)
	})

	t.Run("a summary does not work excursions out", func(t *testing.T) {
		outcome := journalOutcomeOf(theBitcoinLong(), ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, "notComputed", outcome.Excursion.UnavailableReason)
	})
}

func openBitcoinLong() ContractTradeRecord {
	return ContractTradeRecord{
		ID: 31, Direction: "long", Leverage: decimal.NewFromInt(10), Status: string(TradeStatusOpen),
		OpenedAt: tradeOpenedAt,
		Fills: []ContractTradeFill{
			entryFill(1, tradeOpenedAt, "97905", "0.030"),
			entryFill(2, tradeOpenedAt.Add(8*time.Minute), "97960", "0.021"),
		},
	}
}

func bitcoinTradingRules(t *testing.T) position.ContractTradingRulesDomain {
	specifiedAt := ledgerNow
	tradingRules, err := position.NewContractTradingRulesDomain(tradingsymbol.ContractTradingSymbol{
		Symbol: "BTCUSDT", TickSize: price("0.1"), MaintenanceMarginRate: price("0.005"),
		SpecificationUpdatedAt: &specifiedAt,
	}, true, nil)
	require.NoError(t, err)

	return tradingRules
}

func TestContractTradeOutcomeDomainOpenPosition(t *testing.T) {
	t.Run("the floating profit at the latest price", func(t *testing.T) {
		outcome := journalOutcomeOf(openBitcoinLong(), ContractTradeMarketFactsVo{
			LatestPrice: decimal.RequireFromString("98500"), HasLatestPrice: true,
		}).Outcome()

		require.True(t, outcome.FloatingProfit.Available)
		assert.Equal(t, "29.19", outcome.FloatingProfit.Amount.StringFixed(2))
		assert.Equal(t, "98500", outcome.FloatingProfit.Price.String())
	})

	t.Run("no latest price means no floating profit", func(t *testing.T) {
		outcome := journalOutcomeOf(openBitcoinLong(), ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, "noLatestPrice", outcome.FloatingProfit.UnavailableReason)
	})

	t.Run("a closed trade has no floating profit or liquidation price", func(t *testing.T) {
		outcome := journalOutcomeOf(theBitcoinLong(), ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, "notOpen", outcome.FloatingProfit.UnavailableReason)
		assert.Equal(t, "notOpen", outcome.LiquidationPrice.UnavailableReason)
	})

	t.Run("the liquidation estimate follows the replay's isolated-margin formula", func(t *testing.T) {
		outcome := journalOutcomeOf(openBitcoinLong(), ContractTradeMarketFactsVo{}).
			WithTradingRules(bitcoinTradingRules(t), true).Outcome()

		require.True(t, outcome.LiquidationPrice.Available)
		assert.Equal(t, "88577.8", outcome.LiquidationPrice.Price.String())
	})

	t.Run("a one-times long cannot be liquidated", func(t *testing.T) {
		record := openBitcoinLong()
		record.Leverage = decimal.NewFromInt(1)

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).
			WithTradingRules(bitcoinTradingRules(t), true).Outcome()

		assert.True(t, outcome.LiquidationPrice.CannotBeLiquidated)
	})

	t.Run("a short's liquidation lies above its entry", func(t *testing.T) {
		record := openBitcoinLong()
		record.Direction = "short"

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).
			WithTradingRules(bitcoinTradingRules(t), true).Outcome()

		assert.True(t, outcome.LiquidationPrice.Price.GreaterThan(decimal.RequireFromString("97927.6")))
	})

	t.Run("no specification means no estimate", func(t *testing.T) {
		outcome := journalOutcomeOf(openBitcoinLong(), ContractTradeMarketFactsVo{}).
			WithTradingRules(position.ContractTradingRulesDomain{}, false).Outcome()

		assert.Equal(t, "noTradingSpecification", outcome.LiquidationPrice.UnavailableReason)
	})

	t.Run("a summary does not estimate liquidation", func(t *testing.T) {
		outcome := journalOutcomeOf(openBitcoinLong(), ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, "notComputed", outcome.LiquidationPrice.UnavailableReason)
	})
}

func TestContractTradeOutcomeDomainEntrySlippage(t *testing.T) {
	t.Run("a long filled above the reference slipped", func(t *testing.T) {
		record := openBitcoinLong()
		record.Fills = record.Fills[:1]
		record.SourceReferencePrice = price("97850")

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

		require.NotNil(t, outcome.EntrySlippagePercentage)
		assert.InDelta(t, 0.06, *outcome.EntrySlippagePercentage, 0.005)
	})

	t.Run("a short filled below the reference slipped", func(t *testing.T) {
		record := ContractTradeRecord{
			Direction: "short", Leverage: decimal.NewFromInt(5), Status: string(TradeStatusOpen),
			SourceReferencePrice: price("3500"),
			Fills:                []ContractTradeFill{entryFill(1, tradeOpenedAt, "3493", "1")},
		}

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

		require.NotNil(t, outcome.EntrySlippagePercentage)
		assert.InDelta(t, 0.20, *outcome.EntrySlippagePercentage, 0.0001)
	})

	t.Run("a trade not started from a bot round has no slippage", func(t *testing.T) {
		assert.Nil(t, journalOutcomeOf(openBitcoinLong(), ContractTradeMarketFactsVo{}).Outcome().EntrySlippagePercentage)
	})
}

func TestContractTradeOutcomeDomainPositionSize(t *testing.T) {
	t.Run("a closed trade says its notional, margin and return on margin", func(t *testing.T) {
		outcome := journalOutcomeOf(theBitcoinLong(), ContractTradeMarketFactsVo{
			FundingSettlements: threeSettlements("0.0001", "99020"), FundingSettlementDue: true,
		}).Outcome()

		assert.Equal(t, "4994.31", outcome.EntryNotional.StringFixed(2))
		assert.Equal(t, "499.43", outcome.EntryMargin.StringFixed(2))
		require.NotNil(t, outcome.ReturnOnMarginPercentage)
		assert.InDelta(t, 24.13, *outcome.ReturnOnMarginPercentage, 0.005)
		assert.Empty(t, outcome.ReturnOnMarginUnavailableReason)
	})

	t.Run("at one times leverage the margin is the notional", func(t *testing.T) {
		closedAt := tradeOpenedAt.Add(time.Hour)
		record := ContractTradeRecord{
			Direction: "long", Leverage: decimal.NewFromInt(1), Status: string(TradeStatusClosed),
			ClosedAt: &closedAt,
			Fills: []ContractTradeFill{
				entryFill(1, tradeOpenedAt, "84780.9", "0.0013"), exitFill(2, closedAt, "84510.4", "0.0013"),
			},
		}

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, "110.22", outcome.EntryNotional.StringFixed(2))
		assert.Equal(t, "110.22", outcome.EntryMargin.StringFixed(2))
		require.NotNil(t, outcome.ReturnOnMarginPercentage)
		assert.InDelta(t, -0.32, *outcome.ReturnOnMarginPercentage, 0.005)
	})

	t.Run("a held trade has a size but no return on margin yet", func(t *testing.T) {
		record := ContractTradeRecord{
			Direction: "long", Leverage: decimal.NewFromInt(5), Status: string(TradeStatusOpen),
			Fills: []ContractTradeFill{entryFill(1, tradeOpenedAt, "100", "2")},
		}

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, "200", outcome.EntryNotional.String())
		assert.Equal(t, "40", outcome.EntryMargin.String())
		assert.Nil(t, outcome.ReturnOnMarginPercentage)
		assert.Equal(t, "notClosed", outcome.ReturnOnMarginUnavailableReason)
	})

	t.Run("a reviewed trade has a return on margin like any finished one", func(t *testing.T) {
		record := theBitcoinLong()
		record.Status = string(TradeStatusReviewed)

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{
			FundingSettlements: threeSettlements("0.0001", "99020"), FundingSettlementDue: true,
		}).Outcome()

		require.NotNil(t, outcome.ReturnOnMarginPercentage)
		assert.InDelta(t, 24.13, *outcome.ReturnOnMarginPercentage, 0.005)
	})

	t.Run("a leverage that is not positive reads as one times instead of failing the read", func(t *testing.T) {
		record := theBitcoinLong()
		record.Leverage = decimal.Zero

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, "4994.31", outcome.EntryMargin.StringFixed(2))
	})

	t.Run("a margin that does not divide evenly is rounded like the averages", func(t *testing.T) {
		record := ContractTradeRecord{
			Direction: "long", Leverage: decimal.NewFromInt(3), Status: string(TradeStatusOpen),
			Fills: []ContractTradeFill{entryFill(1, tradeOpenedAt, "1000", "1")},
		}

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, "333.333333333333", outcome.EntryMargin.String())
	})
}

func TestContractTradeOutcomeDomainImplausibleFees(t *testing.T) {
	testCases := []struct {
		name            string
		price           string
		quantity        string
		fee             string
		wantImplausible bool
	}{
		{name: "a fee far too small for one whole bitcoin", price: "84780.9", quantity: "1", fee: "0.05", wantImplausible: true},
		{name: "a taker fee at a usual rate", price: "97905", quantity: "0.030", fee: "1.47", wantImplausible: false},
		{name: "a zero fee is never implausible", price: "100", quantity: "1", fee: "0", wantImplausible: false},
		{name: "just under the lowest believable rate", price: "100", quantity: "1", fee: "0.00099", wantImplausible: true},
		{name: "exactly the lowest believable rate", price: "100", quantity: "1", fee: "0.001", wantImplausible: false},
		{name: "exactly the highest believable rate", price: "100", quantity: "1", fee: "0.5", wantImplausible: false},
		{name: "over the highest believable rate", price: "100", quantity: "1", fee: "0.6", wantImplausible: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fill := entryFill(7, tradeOpenedAt, testCase.price, testCase.quantity)
			fill.Fee = decimal.RequireFromString(testCase.fee)
			record := ContractTradeRecord{
				Direction: "long", Leverage: decimal.NewFromInt(2), Status: string(TradeStatusOpen),
				Fills: []ContractTradeFill{fill},
			}

			outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

			if testCase.wantImplausible {
				assert.Equal(t, []uint{7}, outcome.ImplausibleFeeFillIDs)
				return
			}
			assert.Empty(t, outcome.ImplausibleFeeFillIDs)
		})
	}

	t.Run("only the fills that do not add up are named, in the order they happened", func(t *testing.T) {
		closedAt := tradeOpenedAt.Add(time.Hour)
		opening := entryFill(1, tradeOpenedAt, "84780.9", "1")
		opening.Fee = decimal.RequireFromString("0.05")
		addition := entryFill(2, tradeOpenedAt.Add(time.Minute), "84800", "1")
		addition.Fee = decimal.RequireFromString("42.4")
		closing := exitFill(3, closedAt, "84510.4", "2")
		closing.Fee = decimal.RequireFromString("0.05")
		record := ContractTradeRecord{
			Direction: "long", Leverage: decimal.NewFromInt(2), Status: string(TradeStatusClosed),
			ClosedAt: &closedAt, Fills: []ContractTradeFill{closing, addition, opening},
		}

		outcome := journalOutcomeOf(record, ContractTradeMarketFactsVo{}).Outcome()

		assert.Equal(t, []uint{1, 3}, outcome.ImplausibleFeeFillIDs)
	})
}

type closedTradeShape struct {
	netProfit         string
	grossProfit       string
	totalFee          string
	fundingAmount     string
	rMultiple         *float64
	tradingStrategyID *uint
	mistakeTags       []TradeTagDto
	slippage          *float64
}

func rOf(value float64) *float64 {
	return &value
}

func closedTradesOf(shapes ...closedTradeShape) []ContractTradeRecordDto {
	trades := []ContractTradeRecordDto{}
	for index, shape := range shapes {
		closedAt := tradeOpenedAt.Add(time.Duration(index) * time.Hour)
		grossProfit := shape.grossProfit
		if grossProfit == "" {
			grossProfit = shape.netProfit
		}
		totalFee := shape.totalFee
		if totalFee == "" {
			totalFee = "0"
		}
		fundingAmount := shape.fundingAmount
		if fundingAmount == "" {
			fundingAmount = "0"
		}

		trades = append(trades, ContractTradeRecordDto{
			ID: uint(index + 1), ClosedAt: &closedAt, TradingStrategyID: shape.tradingStrategyID,
			MistakeTags: shape.mistakeTags,
			Outcome: ContractTradeOutcomeDto{
				NetProfit:   decimal.RequireFromString(shape.netProfit),
				GrossProfit: decimal.RequireFromString(grossProfit),
				TotalFee:    decimal.RequireFromString(totalFee),
				Funding: ContractTradeFundingDto{
					Available: true, Amount: decimal.RequireFromString(fundingAmount),
				},
				RMultiple:               shape.rMultiple,
				EntrySlippagePercentage: shape.slippage,
			},
		})
	}

	return trades
}

func TestContractTradeStatisticsDomainWinRateAndR(t *testing.T) {
	t.Run("thirty trades of which fourteen won", func(t *testing.T) {
		shapes := []closedTradeShape{}
		for index := 0; index < 30; index++ {
			if index < 14 {
				shapes = append(shapes, closedTradeShape{netProfit: "10", rMultiple: rOf(1)})
				continue
			}
			shapes = append(shapes, closedTradeShape{netProfit: "-5", rMultiple: rOf(-0.5)})
		}

		statistics := NewContractTradeStatisticsDomain("30d", closedTradesOf(shapes...)).Statistics()

		assert.Equal(t, 30, statistics.ClosedTradeCount)
		require.NotNil(t, statistics.WinRate)
		assert.InDelta(t, 0.47, *statistics.WinRate, 0.005)
		assert.InDelta(t, (14.0-8.0)/30.0, *statistics.AverageRMultiple, 0.0001)
		assert.InDelta(t, 140.0/80.0, *statistics.ProfitFactor, 0.0001)
		require.Len(t, statistics.CumulativeR, 30)
		assert.InDelta(t, 6.0, statistics.CumulativeR[29].CumulativeRMultiple, 0.0001)
		assert.Equal(t, "30d", statistics.Period)
	})

	t.Run("breaking even does not count as a win", func(t *testing.T) {
		statistics := NewContractTradeStatisticsDomain("30d", closedTradesOf(
			closedTradeShape{netProfit: "10"}, closedTradeShape{netProfit: "0"})).Statistics()

		assert.InDelta(t, 0.5, *statistics.WinRate, 0.0001)
	})

	t.Run("trades without a stop count for money but not for R", func(t *testing.T) {
		statistics := NewContractTradeStatisticsDomain("30d", closedTradesOf(
			closedTradeShape{netProfit: "10", rMultiple: rOf(2)},
			closedTradeShape{netProfit: "-5"},
			closedTradeShape{netProfit: "3"},
		)).Statistics()

		assert.Equal(t, 3, statistics.ClosedTradeCount)
		assert.InDelta(t, 2.0/3.0, *statistics.WinRate, 0.0001)
		assert.InDelta(t, 2.0, *statistics.AverageRMultiple, 0.0001)
		assert.Equal(t, 2, statistics.RExcludedCount)
		assert.Len(t, statistics.CumulativeR, 1)
	})

	t.Run("nothing closed is not a zero percent win rate", func(t *testing.T) {
		statistics := NewContractTradeStatisticsDomain("7d", nil).Statistics()

		assert.Equal(t, 0, statistics.ClosedTradeCount)
		assert.Nil(t, statistics.WinRate)
		assert.Nil(t, statistics.AverageRMultiple)
		assert.Nil(t, statistics.ProfitFactor)
		assert.Nil(t, statistics.FeeToGrossProfitRatio)
		assert.Nil(t, statistics.AverageEntrySlippagePercentage)
		assert.Empty(t, statistics.CumulativeR)
		assert.Len(t, statistics.RDistribution, 6)
	})
}

func TestContractTradeStatisticsDomainBreakdowns(t *testing.T) {
	strategyID := uint(12)
	movedStop := TradeTagDto{ID: 2, Kind: "mistake", Name: "移動止損"}
	chased := TradeTagDto{ID: 1, Kind: "mistake", Name: "追價進場"}

	t.Run("each mistake adds up the R it cost", func(t *testing.T) {
		statistics := NewContractTradeStatisticsDomain("30d", closedTradesOf(
			closedTradeShape{netProfit: "-10", rMultiple: rOf(-1), mistakeTags: []TradeTagDto{movedStop}},
			closedTradeShape{netProfit: "-10", rMultiple: rOf(-0.8), mistakeTags: []TradeTagDto{movedStop}},
			closedTradeShape{netProfit: "-10", rMultiple: rOf(-0.7), mistakeTags: []TradeTagDto{movedStop, chased}},
			closedTradeShape{netProfit: "-10", rMultiple: rOf(-0.7), mistakeTags: []TradeTagDto{movedStop}},
			closedTradeShape{netProfit: "-10", mistakeTags: []TradeTagDto{chased}},
		)).Statistics()

		require.Len(t, statistics.MistakeCosts, 2)
		assert.Equal(t, "移動止損", statistics.MistakeCosts[0].Name)
		assert.Equal(t, uint(2), statistics.MistakeCosts[0].TagID)
		assert.Equal(t, 4, statistics.MistakeCosts[0].TradeCount)
		assert.InDelta(t, -3.2, statistics.MistakeCosts[0].TotalRMultiple, 0.0001)
		assert.Equal(t, "追價進場", statistics.MistakeCosts[1].Name)
		assert.Equal(t, 1, statistics.MistakeCosts[1].TradeCount)
	})

	t.Run("mistakes that cost the same keep the order they first appeared in", func(t *testing.T) {
		statistics := NewContractTradeStatisticsDomain("30d", closedTradesOf(
			closedTradeShape{netProfit: "-10", rMultiple: rOf(-1), mistakeTags: []TradeTagDto{chased}},
			closedTradeShape{netProfit: "-10", rMultiple: rOf(-1), mistakeTags: []TradeTagDto{movedStop}},
			closedTradeShape{netProfit: "10", rMultiple: rOf(0.5), mistakeTags: []TradeTagDto{{ID: 3, Name: "提早出場"}}},
		)).Statistics()

		require.Len(t, statistics.MistakeCosts, 3)
		assert.Equal(t, []string{"追價進場", "移動止損", "提早出場"}, []string{
			statistics.MistakeCosts[0].Name, statistics.MistakeCosts[1].Name, statistics.MistakeCosts[2].Name})
	})

	t.Run("trades following a strategy are told apart from self-judged ones", func(t *testing.T) {
		statistics := NewContractTradeStatisticsDomain("30d", closedTradesOf(
			closedTradeShape{netProfit: "10", rMultiple: rOf(1), tradingStrategyID: &strategyID},
			closedTradeShape{netProfit: "-5", rMultiple: rOf(-1), tradingStrategyID: &strategyID},
			closedTradeShape{netProfit: "-5", rMultiple: rOf(-1)},
		)).Statistics()

		assert.Equal(t, 2, statistics.WithTradingStrategy.TradeCount)
		assert.InDelta(t, 0.5, *statistics.WithTradingStrategy.WinRate, 0.0001)
		assert.InDelta(t, 0.0, *statistics.WithTradingStrategy.AverageRMultiple, 0.0001)
		assert.Equal(t, 1, statistics.SelfJudged.TradeCount)
		assert.InDelta(t, 0.0, *statistics.SelfJudged.WinRate, 0.0001)
	})

	t.Run("the average slippage counts only trades started from a bot round", func(t *testing.T) {
		statistics := NewContractTradeStatisticsDomain("30d", closedTradesOf(
			closedTradeShape{netProfit: "10", slippage: rOf(0.08)},
			closedTradeShape{netProfit: "10", slippage: rOf(0.06)},
			closedTradeShape{netProfit: "10"},
		)).Statistics()

		assert.Equal(t, 2, statistics.EntrySlippageTradeCount)
		assert.InDelta(t, 0.07, *statistics.AverageEntrySlippagePercentage, 0.0001)
	})

	t.Run("fees and paid funding against the winners' gross profit", func(t *testing.T) {
		statistics := NewContractTradeStatisticsDomain("30d", closedTradesOf(
			closedTradeShape{netProfit: "880", grossProfit: "1000", totalFee: "100", fundingAmount: "-20"},
			closedTradeShape{netProfit: "-70", grossProfit: "-10", totalFee: "50", fundingAmount: "-10"},
			closedTradeShape{netProfit: "5", grossProfit: "0", totalFee: "0", fundingAmount: "5"},
		)).Statistics()

		require.NotNil(t, statistics.FeeToGrossProfitRatio)
		assert.InDelta(t, 0.18, *statistics.FeeToGrossProfitRatio, 0.0001)
		assert.Equal(t, "815", statistics.NetProfit.String())
	})

	t.Run("each R lands in its bar", func(t *testing.T) {
		statistics := NewContractTradeStatisticsDomain("all", closedTradesOf(
			closedTradeShape{netProfit: "-1", rMultiple: rOf(-1.5)},
			closedTradeShape{netProfit: "-1", rMultiple: rOf(-1)},
			closedTradeShape{netProfit: "-1", rMultiple: rOf(-0.2)},
			closedTradeShape{netProfit: "1", rMultiple: rOf(0.5)},
			closedTradeShape{netProfit: "1", rMultiple: rOf(1.53)},
			closedTradeShape{netProfit: "1", rMultiple: rOf(2.4)},
			closedTradeShape{netProfit: "1", rMultiple: rOf(4)},
		)).Statistics()

		counts := map[string]int{}
		for _, bucket := range statistics.RDistribution {
			counts[bucket.Label] = bucket.Count
		}
		assert.Equal(t, map[string]int{"≤-1": 2, "-1~0": 1, "0~1": 1, "1~2": 1, "2~3": 1, ">3": 1}, counts)
	})
}

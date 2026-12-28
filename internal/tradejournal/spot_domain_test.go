package tradejournal

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

var spotBoughtAt = time.Date(2026, 9, 24, 1, 5, 0, 0, time.UTC)

func spotBuy(id uint, filledAt time.Time, price string, quantity string) SpotTradeFill {
	return SpotTradeFill{
		ID: id, Kind: string(SpotTradeFillKindBuy), FilledAt: filledAt,
		Price: decimal.RequireFromString(price), Quantity: decimal.RequireFromString(quantity),
	}
}

func spotSell(id uint, filledAt time.Time, price string, quantity string) SpotTradeFill {
	fill := spotBuy(id, filledAt, price, quantity)
	fill.Kind = string(SpotTradeFillKindSell)

	return fill
}

func openingSpotTrade(t *testing.T, market string, symbol string, firstBuy SpotTradeFill) SpotTradeRecordDomain {
	recordDomain, err := NewOpeningSpotTradeRecordDomain(SpotTradeOpeningDto{
		OwnerID: 7, Symbol: symbol, Market: market,
		Trade: SpotTradeRecordWriteDto{},
		Fills: []SpotTradeFill{firstBuy},
	}, ledgerNow)
	require.NoError(t, err)

	return recordDomain
}

func TestNewOpeningSpotTradeRecordDomain(t *testing.T) {
	t.Run("a Taiwan stock buy opens a holding counted in New Taiwan dollars", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(0, spotBoughtAt, "1050", "1000"))

		entity := recordDomain.ToEntity()
		assert.Equal(t, "open", entity.Status)
		assert.Equal(t, "taiwanStock", entity.Market)
		assert.Equal(t, uint(7), entity.OwnerID)
		assert.Equal(t, "TWD", recordDomain.MarketDomain().Currency())
		assert.True(t, entity.OpenedAt.Equal(spotBoughtAt))
	})

	t.Run("a crypto buy counts in USDT and an unknown market reads as crypto", func(t *testing.T) {
		cryptoTrade := openingSpotTrade(t, "crypto", "BTCUSDT", spotBuy(0, spotBoughtAt, "97900", "0.05"))
		legacyTrade := openingSpotTrade(t, "", "BTCUSDT", spotBuy(0, spotBoughtAt, "97900", "0.05"))

		assert.Equal(t, "USDT", cryptoTrade.MarketDomain().Currency())
		assert.Equal(t, "crypto", legacyTrade.ToEntity().Market)
	})

	t.Run("a first fill without a kind is the buy it can only be", func(t *testing.T) {
		unlabelled := spotBuy(0, spotBoughtAt, "1050", "1000")
		unlabelled.Kind = ""

		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", unlabelled)

		assert.Equal(t, "buy", recordDomain.ToEntity().Fills[0].Kind)
	})

	testCases := []struct {
		name            string
		writeDto        SpotTradeRecordWriteDto
		market          string
		firstFill       SpotTradeFill
		expectedMessage string
	}{
		{name: "a leverage", writeDto: SpotTradeRecordWriteDto{Leverage: price("3")}, market: "crypto",
			firstFill: spotBuy(0, spotBoughtAt, "97900", "0.05"), expectedMessage: "現貨只有先買後賣，沒有槓桿"},
		{name: "a direction", writeDto: SpotTradeRecordWriteDto{Direction: "short"}, market: "crypto",
			firstFill: spotBuy(0, spotBoughtAt, "97900", "0.05"), expectedMessage: "現貨只有先買後賣，沒有槓桿"},
		{name: "selling first", market: "crypto", firstFill: spotSell(0, spotBoughtAt, "97900", "0.05"),
			expectedMessage: "現貨只有先買後賣，第一筆必須是買進"},
		{name: "part of a Taiwan share", market: "taiwanStock", firstFill: spotBuy(0, spotBoughtAt, "1050", "1000.5"),
			expectedMessage: "台股數量以股計，必須是整數"},
		{name: "a zero price", market: "crypto", firstFill: spotBuy(0, spotBoughtAt, "0", "1"),
			expectedMessage: "價格與數量必須大於零"},
		{name: "a stop above the buy", writeDto: SpotTradeRecordWriteDto{
			Plan: TradePlanWriteDto{PlannedStopLossPrice: price("1080")}}, market: "taiwanStock",
			firstFill: spotBuy(0, spotBoughtAt, "1050", "1000"), expectedMessage: "止損必須低於買進價"},
		{name: "a target below the buy", writeDto: SpotTradeRecordWriteDto{
			Plan: TradePlanWriteDto{PlannedTakeProfitPrice: price("1000")}}, market: "taiwanStock",
			firstFill: spotBuy(0, spotBoughtAt, "1050", "1000"), expectedMessage: "止盈必須高於買進價"},
		{name: "a negative stop", writeDto: SpotTradeRecordWriteDto{
			Plan: TradePlanWriteDto{PlannedStopLossPrice: price("-1")}}, market: "taiwanStock",
			firstFill: spotBuy(0, spotBoughtAt, "1050", "1000"), expectedMessage: "計畫止損不得為負"},
		{name: "a confidence of six", writeDto: SpotTradeRecordWriteDto{
			Plan: TradePlanWriteDto{Confidence: confidenceOf(6)}}, market: "taiwanStock",
			firstFill: spotBuy(0, spotBoughtAt, "1050", "1000"), expectedMessage: "信心只能是 1 到 5"},
		{name: "a mistake tag as a setup tag", market: "crypto",
			firstFill: spotBuy(0, spotBoughtAt, "97900", "0.05"), expectedMessage: "不能用在這裡"},
	}

	for _, testCase := range testCases {
		t.Run("refuses "+testCase.name, func(t *testing.T) {
			setupTags := []TradeTag{}
			if testCase.name == "a mistake tag as a setup tag" {
				setupTags = []TradeTag{{ID: 1, Kind: "mistake", Name: "追價進場"}}
			}

			_, err := NewOpeningSpotTradeRecordDomain(SpotTradeOpeningDto{
				OwnerID: 7, Symbol: "SYMBOL", Market: testCase.market,
				Trade: testCase.writeDto,
				Fills: []SpotTradeFill{testCase.firstFill}, SetupTags: setupTags,
			}, ledgerNow)

			require.ErrorIs(t, err, ErrSpotTradeValidation)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestSpotTradeRecordDomain_BuysAndSells(t *testing.T) {
	t.Run("selling part keeps the trade held", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(0, spotBoughtAt, "1050", "1000"))

		require.NoError(t, recordDomain.AddFill(spotSell(0, spotBoughtAt.Add(time.Hour), "1100", "400"), ledgerNow))

		assert.Equal(t, "600", recordDomain.Ledger().Position().String())
		assert.True(t, recordDomain.IsOpen())
	})

	t.Run("selling everything closes it, dated by the sale", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(0, spotBoughtAt, "1050", "600"))
		soldAt := spotBoughtAt.Add(26 * time.Hour)

		require.NoError(t, recordDomain.AddFill(spotSell(0, soldAt, "1120", "600"), ledgerNow))

		entity := recordDomain.ToEntity()
		assert.Equal(t, "closed", entity.Status)
		assert.True(t, entity.ClosedAt.Equal(soldAt))
	})

	t.Run("selling more than is held is refused", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(0, spotBoughtAt, "1050", "600"))

		err := recordDomain.AddFill(spotSell(0, spotBoughtAt.Add(time.Hour), "1120", "800"), ledgerNow)

		require.ErrorIs(t, err, ErrSpotTradeValidation)
		assert.Contains(t, err.Error(), "賣出數量超過目前持有 600")
		assert.Equal(t, "600", recordDomain.Ledger().Position().String())
	})

	t.Run("a contract kind is not a spot buy or sell", func(t *testing.T) {
		for _, contractKind := range []string{"entry", "exit"} {
			recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(0, spotBoughtAt, "1050", "600"))
			fill := spotBuy(0, spotBoughtAt.Add(time.Hour), "1120", "100")
			fill.Kind = contractKind

			err := recordDomain.AddFill(fill, ledgerNow)

			require.ErrorIs(t, err, ErrSpotTradeValidation, contractKind)
			assert.Contains(t, err.Error(), "只有買進與賣出")
			assert.Equal(t, "600", recordDomain.Ledger().Position().String())
		}
	})

	t.Run("a sale of part of a Taiwan share is refused", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(0, spotBoughtAt, "1050", "600"))

		err := recordDomain.AddFill(spotSell(0, spotBoughtAt.Add(time.Hour), "1120", "0.5"), ledgerNow)

		require.ErrorIs(t, err, ErrSpotTradeValidation)
		assert.Contains(t, err.Error(), "台股數量以股計，必須是整數")
	})

	t.Run("a mistyped buy is corrected while held and a spare one removed", func(t *testing.T) {
		recordDomain := SpotTradeRecord{
			ID: 5, Market: "taiwanStock", Status: "open",
			Fills: []SpotTradeFill{spotBuy(1, spotBoughtAt, "1005", "1000"), spotBuy(2, spotBoughtAt, "1060", "100")},
		}.ToDomain()

		require.NoError(t, recordDomain.AmendFill(1, spotBuy(0, spotBoughtAt, "1050", "1000"), ledgerNow))
		require.NoError(t, recordDomain.RemoveFill(2, ledgerNow))

		entity := recordDomain.ToEntity()
		assert.Equal(t, uint(1), entity.Fills[0].ID)
		assert.Equal(t, uint(5), entity.Fills[0].SpotTradeRecordID)
		assert.Equal(t, "1050", recordDomain.Ledger().AverageEntryPrice().String())
	})

	t.Run("a buy or sell the trade does not have cannot be changed", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(1, spotBoughtAt, "1050", "600"))

		amendError := recordDomain.AmendFill(9, spotBuy(0, spotBoughtAt, "1", "1"), ledgerNow)
		removeError := recordDomain.RemoveFill(9, ledgerNow)

		require.ErrorIs(t, amendError, ErrSpotTradeValidation)
		require.ErrorIs(t, removeError, ErrSpotTradeValidation)
		assert.Contains(t, amendError.Error(), "這筆交易沒有識別碼為 9 的買賣")
	})

	t.Run("the only buy cannot be removed", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(1, spotBoughtAt, "1050", "600"))

		err := recordDomain.RemoveFill(1, ledgerNow)

		require.ErrorIs(t, err, ErrSpotTradeValidation)
		assert.Contains(t, err.Error(), "一筆交易至少要有一筆買進")
	})
}

func closedSpotTrade(t *testing.T) SpotTradeRecordDomain {
	recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(1, spotBoughtAt, "1050", "600"))
	require.NoError(t, recordDomain.AddFill(spotSell(0, spotBoughtAt.Add(time.Hour), "1120", "600"), ledgerNow))

	return recordDomain
}

func TestSpotTradeRecordDomain_LocksAClosedTrade(t *testing.T) {
	testCases := []struct {
		name            string
		change          func(recordDomain *SpotTradeRecordDomain) error
		expectedMessage string
	}{
		{name: "adding a buy", expectedMessage: "這筆交易已經平倉，不能再加買進或賣出",
			change: func(recordDomain *SpotTradeRecordDomain) error {
				return recordDomain.AddFill(spotBuy(0, spotBoughtAt.Add(2*time.Hour), "1100", "1"), ledgerNow)
			}},
		{name: "amending a buy", expectedMessage: "平倉後買賣已鎖定，可以加附註或刪除整筆重記",
			change: func(recordDomain *SpotTradeRecordDomain) error {
				return recordDomain.AmendFill(1, spotBuy(0, spotBoughtAt, "1000", "600"), ledgerNow)
			}},
		{name: "removing a buy", expectedMessage: "平倉後買賣已鎖定，可以加附註或刪除整筆重記",
			change: func(recordDomain *SpotTradeRecordDomain) error {
				return recordDomain.RemoveFill(1, ledgerNow)
			}},
		{name: "changing the plan", expectedMessage: "平倉後計畫已鎖定，可以加附註",
			change: func(recordDomain *SpotTradeRecordDomain) error {
				return recordDomain.AmendPlan(TradePlanWriteDto{PlannedStopLossPrice: price("1000")})
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recordDomain := closedSpotTrade(t)

			err := testCase.change(&recordDomain)

			require.ErrorIs(t, err, ErrSpotTradeLocked)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}

	t.Run("a note leaves the plan as it was", func(t *testing.T) {
		recordDomain := closedSpotTrade(t)

		require.NoError(t, recordDomain.AddNote("  止損其實是 1,000  ", ledgerNow))
		err := recordDomain.AddNote("   ", ledgerNow)

		entity := recordDomain.ToEntity()
		assert.Equal(t, "止損其實是 1,000", entity.Notes[0].Content)
		require.ErrorIs(t, err, ErrSpotTradeValidation)
		assert.Contains(t, err.Error(), "附註不得為空白")
	})
}

func TestSpotTradeRecordDomain_PlansReviewsAndTags(t *testing.T) {
	t.Run("the plan changes while held", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(1, spotBoughtAt, "1050", "600"))

		require.NoError(t, recordDomain.AmendPlan(TradePlanWriteDto{
			PlannedStopLossPrice: price("1000"), PlannedTakeProfitPrice: price("1150"),
			EntryReason: "  站上季線  ", Confidence: confidenceOf(4),
		}))

		entity := recordDomain.ToEntity()
		assert.Equal(t, "1000", entity.PlannedStopLossPrice.Decimal.String())
		assert.Equal(t, "站上季線", entity.EntryReason)
		assert.Equal(t, 4, *entity.Confidence)
	})

	t.Run("a held trade cannot be reviewed", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(1, spotBoughtAt, "1050", "600"))

		err := recordDomain.WriteReview(TradeReviewWriteDto{ExecutionScore: 4}, nil, ledgerNow)

		require.ErrorIs(t, err, ErrSpotTradeValidation)
		assert.Contains(t, err.Error(), "平倉後才能檢討")
	})

	t.Run("a closed trade is reviewed with shared mistake tags", func(t *testing.T) {
		recordDomain := closedSpotTrade(t)
		chasing := TradeTag{ID: 3, Kind: "mistake", Name: "追價進場"}

		require.NoError(t, recordDomain.WriteReview(TradeReviewWriteDto{
			WentWell: " 停損有守 ", ExecutionScore: 4}, []TradeTag{chasing}, ledgerNow))

		entity := recordDomain.ToEntity()
		assert.Equal(t, "reviewed", entity.Status)
		assert.Equal(t, "停損有守", entity.ReviewWentWell)
		assert.Equal(t, []TradeTag{chasing}, entity.Tags)
	})

	t.Run("a setup tag given as a mistake is refused", func(t *testing.T) {
		recordDomain := closedSpotTrade(t)

		err := recordDomain.WriteReview(TradeReviewWriteDto{ExecutionScore: 4},
			[]TradeTag{{ID: 4, Kind: "setup", Name: "突破"}}, ledgerNow)

		require.ErrorIs(t, err, ErrSpotTradeValidation)
		assert.Contains(t, err.Error(), "標籤「突破」不能用在這裡")
	})

	t.Run("amending the first buy under the planned stop is refused", func(t *testing.T) {
		recordDomain, err := NewOpeningSpotTradeRecordDomain(SpotTradeOpeningDto{
			OwnerID: 7, Symbol: "2330", Market: "taiwanStock",
			Trade: SpotTradeRecordWriteDto{
				Plan: TradePlanWriteDto{PlannedStopLossPrice: price("1000")}},
			Fills: []SpotTradeFill{spotBuy(1, spotBoughtAt, "1050", "600")},
		}, ledgerNow)
		require.NoError(t, err)

		err = recordDomain.AmendFill(1, spotBuy(0, spotBoughtAt, "990", "600"), ledgerNow)

		require.ErrorIs(t, err, ErrSpotTradeValidation)
		assert.Contains(t, err.Error(), "止損必須低於買進價")
	})

	t.Run("an execution score of six is refused", func(t *testing.T) {
		recordDomain := closedSpotTrade(t)

		err := recordDomain.WriteReview(TradeReviewWriteDto{ExecutionScore: 6}, nil, ledgerNow)

		require.ErrorIs(t, err, ErrSpotTradeValidation)
		assert.Contains(t, err.Error(), "執行評分只能是 1 到 5")
	})

	t.Run("setup tags replace setup tags only", func(t *testing.T) {
		recordDomain := closedSpotTrade(t)
		mistake := TradeTag{ID: 3, Kind: "mistake", Name: "追價進場"}
		breakout := TradeTag{ID: 4, Kind: "setup", Name: "突破"}
		require.NoError(t, recordDomain.WriteReview(TradeReviewWriteDto{ExecutionScore: 3},
			[]TradeTag{mistake}, ledgerNow))

		require.NoError(t, recordDomain.AssignSetupTags([]TradeTag{breakout}))

		assert.ElementsMatch(t, []TradeTag{mistake, breakout}, recordDomain.ToEntity().Tags)
	})

	t.Run("a bot round's suggestion is copied onto the trade", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(1, spotBoughtAt, "1050", "600"))

		recordDomain.WithSource(JournalLinkRoundDto{
			StrategyBotID: 3, StrategyBotName: "台積電波段", RunNumber: 88, Symbol: "2330",
			ReferencePrice: price("1045"), SuggestedStopLossPrice: price("1000"), SuggestedTakeProfitPrice: price("1150"),
		})

		entity := recordDomain.ToEntity()
		assert.Equal(t, uint(3), *entity.SourceStrategyBotID)
		assert.Equal(t, 88, *entity.SourceRunNumber)
		assert.Equal(t, "1045", entity.SourceReferencePrice.Decimal.String())
		assert.Equal(t, "台積電波段", entity.SourceStrategyBotName)
	})

	t.Run("a round about another symbol leaves no source", func(t *testing.T) {
		recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(1, spotBoughtAt, "1050", "600"))

		recordDomain.WithSource(JournalLinkRoundDto{
			StrategyBotID: 3, RunNumber: 88, Symbol: "2317", ReferencePrice: price("150"),
		})

		entity := recordDomain.ToEntity()
		assert.Nil(t, entity.SourceStrategyBotID)
		assert.False(t, entity.SourceReferencePrice.Valid)
	})
}

func TestSpotTradeMarketDomain_CheckQuantity(t *testing.T) {
	testCases := []struct {
		name             string
		market           string
		stake            string
		price            string
		expectedQuantity string
	}{
		{name: "Taiwan stock is floored to whole shares", market: "taiwanStock", stake: "105000", price: "1050", expectedQuantity: "100"},
		{name: "a Taiwan stake short of the next share", market: "taiwanStock", stake: "105999", price: "1050", expectedQuantity: "100"},
		{name: "crypto is floored to eight decimals", market: "crypto", stake: "1000", price: "97900", expectedQuantity: "0.01021450"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			quantity := NewSpotTradeMarketDomain(testCase.market).PrefillQuantityOf(
				decimal.RequireFromString(testCase.stake), decimal.RequireFromString(testCase.price))

			assert.True(t, quantity.Equal(decimal.RequireFromString(testCase.expectedQuantity)), quantity.String())
		})
	}

	t.Run("whole shares pass and crypto fractions pass", func(t *testing.T) {
		assert.NoError(t, NewSpotTradeMarketDomain("taiwanStock").CheckQuantity(decimal.RequireFromString("1000")))
		assert.NoError(t, NewSpotTradeMarketDomain("crypto").CheckQuantity(decimal.RequireFromString("0.05")))
	})
}

func TestSpotTradeRecordDomain_AddsSeveralFillsTogether(t *testing.T) {
	manyBuys := func(count int) []SpotTradeFill {
		fills := make([]SpotTradeFill, 0, count)
		for index := range count {
			fills = append(fills, spotBuy(0, spotBoughtAt.Add(time.Duration(index+1)*time.Minute), "1050", "1"))
		}
		return fills
	}
	testCases := []struct {
		name           string
		fills          []SpotTradeFill
		expectedError  error
		expectedFills  int
		expectedStatus TradeStatusVo
	}{
		{
			name: "no fills are refused", fills: []SpotTradeFill{},
			expectedError: ErrSpotTradeValidation, expectedFills: 1, expectedStatus: TradeStatusOpen,
		},
		{
			name: "more than a hundred fills are refused", fills: manyBuys(101),
			expectedError: ErrSpotTradeValidation, expectedFills: 1, expectedStatus: TradeStatusOpen,
		},
		{
			name: "a buy then a sell of everything closes the trade",
			fills: []SpotTradeFill{
				spotBuy(0, spotBoughtAt.Add(time.Minute), "1060", "400"),
				spotSell(0, spotBoughtAt.Add(time.Hour), "1120", "1000"),
			},
			expectedFills: 3, expectedStatus: TradeStatusClosed,
		},
		{
			name: "a sell beyond the holding refuses the whole batch and changes nothing",
			fills: []SpotTradeFill{
				spotBuy(0, spotBoughtAt.Add(time.Minute), "1060", "400"),
				spotSell(0, spotBoughtAt.Add(time.Hour), "1120", "1001"),
			},
			expectedError: ErrSpotTradeValidation, expectedFills: 1, expectedStatus: TradeStatusOpen,
		},
		{
			name: "a fractional Taiwan share anywhere in the batch refuses it", fills: []SpotTradeFill{
				spotBuy(0, spotBoughtAt.Add(time.Minute), "1060", "400"),
				spotBuy(0, spotBoughtAt.Add(2*time.Minute), "1060", "0.5"),
			},
			expectedError: ErrSpotTradeValidation, expectedFills: 1, expectedStatus: TradeStatusOpen,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recordDomain := openingSpotTrade(t, "taiwanStock", "2330", spotBuy(1, spotBoughtAt, "1050", "600"))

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
		recordDomain := closedSpotTrade(t)

		err := recordDomain.AddFills([]SpotTradeFill{spotBuy(0, spotBoughtAt.Add(2*time.Hour), "1060", "1")}, ledgerNow)

		require.ErrorIs(t, err, ErrSpotTradeLocked)
	})
}

func spotRecordOf(status string, plannedStopLossPrice decimal.NullDecimal, fills ...SpotTradeFill) SpotTradeRecordDomain {
	return SpotTradeRecord{
		Market: "taiwanStock", Status: status, PlannedStopLossPrice: plannedStopLossPrice, Fills: fills,
	}.ToDomain()
}

func TestSpotTradeOutcomeDomain_Outcome(t *testing.T) {
	soldAt := spotBoughtAt.Add(26 * time.Hour)
	withFee := func(fill SpotTradeFill, fee string) SpotTradeFill {
		fill.Fee = decimal.RequireFromString(fee)
		return fill
	}

	t.Run("a closed trade's profit, return and R", func(t *testing.T) {
		recordDomain := spotRecordOf("closed", price("1000"),
			withFee(spotBuy(1, spotBoughtAt, "1050", "1000"), "1496"),
			withFee(spotSell(2, soldAt, "1120", "1000"), "604"))

		outcome := NewSpotTradeOutcomeDomain(recordDomain, TradePriceFactsVo{}).Outcome()

		assert.Equal(t, "70000", outcome.GrossProfit.String())
		assert.Equal(t, "2100", outcome.TotalFee.String())
		assert.Equal(t, "67900", outcome.NetProfit.String())
		assert.Equal(t, "1050000", outcome.BuyCost.String())
		require.NotNil(t, outcome.ReturnRate)
		assert.InDelta(t, 0.0647, *outcome.ReturnRate, 0.00005)
		require.NotNil(t, outcome.RMultiple)
		assert.InDelta(t, 1.36, *outcome.RMultiple, 0.005)
		assert.Empty(t, outcome.RMultipleUnavailableReason)
	})

	t.Run("without a planned stop the return stands and R cannot be worked out", func(t *testing.T) {
		recordDomain := spotRecordOf("closed", decimal.NullDecimal{},
			spotBuy(1, spotBoughtAt, "1050", "1000"), spotSell(2, soldAt, "1120", "1000"))

		outcome := NewSpotTradeOutcomeDomain(recordDomain, TradePriceFactsVo{}).Outcome()

		assert.NotNil(t, outcome.ReturnRate)
		assert.Nil(t, outcome.RMultiple)
		assert.Equal(t, "noStopLoss", outcome.RMultipleUnavailableReason)
	})

	t.Run("the worst and best prices while held and the share captured", func(t *testing.T) {
		recordDomain := spotRecordOf("closed", price("1000"),
			spotBuy(1, spotBoughtAt, "1050", "1000"), spotSell(2, soldAt, "1120", "1000"))

		outcome := NewSpotTradeOutcomeDomain(recordDomain, TradePriceFactsVo{
			ExtremesRequested: true,
			PriceExtremes: kcandle.PriceExtremesVo{
				HasPrices: true, LowestPrice: decimal.RequireFromString("1020"), HighestPrice: decimal.RequireFromString("1150"),
			},
		}).Outcome()

		assert.True(t, outcome.Excursion.Available)
		assert.Equal(t, "1020", outcome.Excursion.AdversePrice.String())
		assert.Equal(t, "1150", outcome.Excursion.FavorablePrice.String())
		assert.Equal(t, "-30000", outcome.Excursion.AdverseProfit.String())
		assert.Equal(t, "100000", outcome.Excursion.FavorableProfit.String())
		require.NotNil(t, outcome.ProfitCaptureRate)
		assert.InDelta(t, 0.7, *outcome.ProfitCaptureRate, 0.0001)
	})

	t.Run("no candles while held leaves the excursions unavailable", func(t *testing.T) {
		recordDomain := spotRecordOf("closed", price("1000"),
			spotBuy(1, spotBoughtAt, "1050", "1000"), spotSell(2, soldAt, "1120", "1000"))

		outcome := NewSpotTradeOutcomeDomain(recordDomain, TradePriceFactsVo{ExtremesRequested: true}).Outcome()

		assert.False(t, outcome.Excursion.Available)
		assert.Equal(t, "noMarketData", outcome.Excursion.UnavailableReason)
		assert.Nil(t, outcome.ProfitCaptureRate)
	})

	t.Run("a summary does not work out excursions", func(t *testing.T) {
		recordDomain := spotRecordOf("closed", price("1000"), spotBuy(1, spotBoughtAt, "1050", "1000"))

		outcome := NewSpotTradeOutcomeDomain(recordDomain, TradePriceFactsVo{}).Outcome()

		assert.Equal(t, "notComputed", outcome.Excursion.UnavailableReason)
	})

	t.Run("a held trade is marked at the latest price and has no share captured yet", func(t *testing.T) {
		recordDomain := spotRecordOf("open", decimal.NullDecimal{}, spotBuy(1, spotBoughtAt, "1050", "1000"))

		outcome := NewSpotTradeOutcomeDomain(recordDomain, TradePriceFactsVo{
			LatestPrice: decimal.RequireFromString("1080"), HasLatestPrice: true, ExtremesRequested: true,
			PriceExtremes: kcandle.PriceExtremesVo{
				HasPrices: true, LowestPrice: decimal.RequireFromString("1040"), HighestPrice: decimal.RequireFromString("1090"),
			},
		}).Outcome()

		assert.True(t, outcome.FloatingProfit.Available)
		assert.Equal(t, "30000", outcome.FloatingProfit.Amount.String())
		assert.Equal(t, "1080", outcome.FloatingProfit.Price.String())
		assert.Nil(t, outcome.ProfitCaptureRate)
	})

	t.Run("a held trade without a latest price is not marked", func(t *testing.T) {
		recordDomain := spotRecordOf("open", decimal.NullDecimal{}, spotBuy(1, spotBoughtAt, "1050", "1000"))

		outcome := NewSpotTradeOutcomeDomain(recordDomain, TradePriceFactsVo{}).Outcome()

		assert.False(t, outcome.FloatingProfit.Available)
		assert.Equal(t, "noLatestPrice", outcome.FloatingProfit.UnavailableReason)
	})

	t.Run("a closed trade is not marked", func(t *testing.T) {
		recordDomain := spotRecordOf("closed", decimal.NullDecimal{},
			spotBuy(1, spotBoughtAt, "1050", "1000"), spotSell(2, soldAt, "1120", "1000"))

		outcome := NewSpotTradeOutcomeDomain(recordDomain, TradePriceFactsVo{HasLatestPrice: true}).Outcome()

		assert.Equal(t, "notOpen", outcome.FloatingProfit.UnavailableReason)
	})

	t.Run("a buy dearer than the bot's reference slips against the trade", func(t *testing.T) {
		record := SpotTradeRecord{
			Market: "taiwanStock", Status: "open", SourceReferencePrice: price("1000"),
			Fills: []SpotTradeFill{spotBuy(1, spotBoughtAt, "1005", "1000")},
		}

		outcome := NewSpotTradeOutcomeDomain(record.ToDomain(), TradePriceFactsVo{}).Outcome()

		require.NotNil(t, outcome.EntrySlippagePercentage)
		assert.InDelta(t, 0.5, *outcome.EntrySlippagePercentage, 0.0001)
	})

	t.Run("a trade without a bot round has no slippage", func(t *testing.T) {
		recordDomain := spotRecordOf("open", decimal.NullDecimal{}, spotBuy(1, spotBoughtAt, "1050", "1000"))

		assert.Nil(t, NewSpotTradeOutcomeDomain(recordDomain, TradePriceFactsVo{}).Outcome().EntrySlippagePercentage)
	})
}

func spotBuyRound() JournalLinkRoundDto {
	return JournalLinkRoundDto{
		StrategyBotID: 3, StrategyBotName: "台積電波段", Symbol: "2330", MarketDataKind: "kCandle",
		TradingStrategyID: 11, RunNumber: 88, RanAt: time.Date(2026, 9, 24, 1, 0, 0, 0, time.UTC), Result: "buy",
		ReferencePrice: price("1050"), SuggestedStake: price("105000"),
		SuggestedStopLossPrice: price("1000"), SuggestedTakeProfitPrice: price("1150"),
	}
}

func TestSpotTradePrefillDomain_Prefill(t *testing.T) {
	heldTrade := SpotTradeRecord{
		ID: 5, Market: "taiwanStock", Status: "open",
		Fills: []SpotTradeFill{spotBuy(1, spotBoughtAt, "1050", "1000"), spotSell(2, spotBoughtAt.Add(time.Hour), "1100", "400")},
	}

	t.Run("a buy prefills a new trade with the round's suggestion", func(t *testing.T) {
		prefill := NewSpotTradePrefillDomain(spotBuyRound(), "taiwanStock").Prefill(SpotTradeRecord{}, false)

		assert.Equal(t, "newTrade", prefill.Mode)
		assert.Nil(t, prefill.TargetTradeID)
		assert.Equal(t, "buy", prefill.Signal)
		assert.Equal(t, "2330", prefill.Symbol)
		assert.Equal(t, "taiwanStock", prefill.Market)
		assert.Equal(t, "1050", prefill.Price.Decimal.String())
		assert.Equal(t, "100", prefill.Quantity.Decimal.String())
		assert.Equal(t, "1000", prefill.PlannedStopLossPrice.Decimal.String())
		assert.Equal(t, "1150", prefill.PlannedTakeProfitPrice.Decimal.String())
		assert.Equal(t, uint(11), *prefill.TradingStrategyID)
		assert.True(t, prefill.PriceNeedsConfirmation)
		assert.Equal(t, 88, prefill.RunNumber)
		assert.Empty(t, prefill.MissingReferenceReason)
	})

	t.Run("a buy without a suggestion prefills the symbol and price but no quantity", func(t *testing.T) {
		round := spotBuyRound()
		round.SuggestedStake = decimal.NullDecimal{}
		round.SuggestedStopLossPrice = decimal.NullDecimal{}
		round.SuggestedTakeProfitPrice = decimal.NullDecimal{}

		prefill := NewSpotTradePrefillDomain(round, "taiwanStock").Prefill(SpotTradeRecord{}, false)

		assert.Equal(t, "1050", prefill.Price.Decimal.String())
		assert.False(t, prefill.Quantity.Valid)
		assert.False(t, prefill.PlannedStopLossPrice.Valid)
	})

	t.Run("a buy while already holding adds to that trade", func(t *testing.T) {
		prefill := NewSpotTradePrefillDomain(spotBuyRound(), "taiwanStock").Prefill(heldTrade, true)

		assert.Equal(t, "addBuyFill", prefill.Mode)
		require.NotNil(t, prefill.TargetTradeID)
		assert.Equal(t, uint(5), *prefill.TargetTradeID)
	})

	t.Run("an exit while holding sells everything still held", func(t *testing.T) {
		round := spotBuyRound()
		round.Result = "sell"

		prefill := NewSpotTradePrefillDomain(round, "taiwanStock").Prefill(heldTrade, true)

		assert.Equal(t, "addSellFill", prefill.Mode)
		assert.Equal(t, "sell", prefill.Signal)
		assert.Equal(t, uint(5), *prefill.TargetTradeID)
		assert.Equal(t, "600", prefill.Quantity.Decimal.String())
		assert.Equal(t, "1050", prefill.Price.Decimal.String())
		assert.False(t, prefill.PlannedStopLossPrice.Valid)
	})

	t.Run("an exit with nothing held says so", func(t *testing.T) {
		round := spotBuyRound()
		round.Result = "sell"

		prefill := NewSpotTradePrefillDomain(round, "taiwanStock").Prefill(SpotTradeRecord{}, false)

		assert.Equal(t, "noOpenHolding", prefill.Mode)
		assert.Nil(t, prefill.TargetTradeID)
		assert.False(t, prefill.Quantity.Valid)
	})

	t.Run("a round from before reference prices were kept says so and prefills no quantity", func(t *testing.T) {
		round := spotBuyRound()
		round.ReferencePrice = decimal.NullDecimal{}

		prefill := NewSpotTradePrefillDomain(round, "crypto").Prefill(SpotTradeRecord{}, false)

		assert.Equal(t, "roundPredatesReferencePrices", prefill.MissingReferenceReason)
		assert.False(t, prefill.Quantity.Valid)
		assert.Equal(t, "crypto", prefill.Market)
	})
}

func TestSpotTradeLiveComparisonDomain_Compose(t *testing.T) {
	strategyID := uint(11)
	firstClose := time.Date(2026, 9, 10, 5, 0, 0, 0, time.UTC)
	trade := func(id uint, symbol string, openedAt time.Time, closedAt time.Time, netProfit string, slippage *float64) SpotTradeRecordDto {
		closedAtCopy := closedAt
		return SpotTradeRecordDto{
			ID: id, Symbol: symbol, Market: "taiwanStock", TradingStrategyID: &strategyID, OpenedAt: openedAt, ClosedAt: &closedAtCopy,
			Outcome: SpotTradeOutcomeDto{NetProfit: decimal.RequireFromString(netProfit), EntrySlippagePercentage: slippage},
		}
	}

	trades := []SpotTradeRecordDto{
		trade(1, "2330", firstClose.Add(-24*time.Hour), firstClose, "100", rOf(0.5)),
		trade(2, "2330", firstClose.Add(-48*time.Hour), firstClose.Add(-time.Hour), "-50", nil),
		trade(4, "2330", firstClose.Add(24*time.Hour), firstClose.Add(72*time.Hour), "30", nil),
		trade(3, "0050", firstClose, firstClose.Add(time.Hour), "10", rOf(0.1)),
	}

	t.Run("each symbol is replayed over its own stretch without costs", func(t *testing.T) {
		plan := NewSpotTradeLiveComparisonDomain(trades).Plan()

		require.Len(t, plan.Groups, 2)
		group := plan.Groups[1]
		assert.Equal(t, "2330", group.Symbol)
		assert.Equal(t, "taiwanStock", group.Market)
		assert.True(t, group.BacktestRequest.StartTime.Equal(firstClose.Add(-48*time.Hour)))
		assert.True(t, group.BacktestRequest.EndTime.Equal(firstClose.Add(72*time.Hour)))
		assert.Equal(t, "10000", group.BacktestRequest.InitialCapital.String())
		assert.Equal(t, "allIn", group.BacktestRequest.PositionSizingMode)
		assert.True(t, group.BacktestRequest.EntryCostPercentage.IsZero())
		assert.True(t, group.BacktestRequest.ExitCostPercentage.IsZero())
		assert.Equal(t, 3, group.Live.ClosedTradeCount)
		assert.InDelta(t, 2.0/3.0, *group.Live.WinRate, 0.0001)
		assert.InDelta(t, 0.5, *group.Live.AverageEntrySlippagePercentage, 0.0001)
		assert.InDelta(t, 0.3, *plan.AverageEntrySlippagePercentage, 0.0001)
		assert.Equal(t, 2, plan.EntrySlippageTradeCount)
	})

	t.Run("replays stand beside live figures and a failed one says why", func(t *testing.T) {
		plan := NewSpotTradeLiveComparisonDomain(trades).Plan()
		winRate := 0.6

		rows := NewSpotTradeLiveComparisonDomain(nil).Compose(plan.Groups, []SpotTradeBacktestAttemptDto{
			{FailureReason: "K 線不夠"},
			{Result: backtest.BacktestResultDto{Summary: backtest.BacktestSummaryDto{WinRate: &winRate},
				ClosedTrades: []position.ClosedTradeDto{{}, {}, {}}}},
		})

		require.Len(t, rows, 2)
		assert.Nil(t, rows[0].Backtest)
		assert.Equal(t, "K 線不夠", rows[0].BacktestUnavailableReason)
		require.NotNil(t, rows[1].Backtest)
		assert.Equal(t, 3, rows[1].Backtest.ClosedTradeCount)
		assert.InDelta(t, 0.6, *rows[1].Backtest.WinRate, 0.0001)
		assert.Equal(t, 3, rows[1].Live.ClosedTradeCount)
	})

	t.Run("a deleted strategy keeps its live figures", func(t *testing.T) {
		rows := NewSpotTradeLiveComparisonDomain(nil).ComposeForDeletedTradingStrategy(
			NewSpotTradeLiveComparisonDomain(trades).Plan().Groups)

		for _, row := range rows {
			assert.Equal(t, "交易策略已刪除，無法重演", row.BacktestUnavailableReason)
			assert.Nil(t, row.Backtest)
		}
	})
}

func closedSpotSummary(
	id uint, market string, closedAt time.Time, netProfit string, returnRate float64, rMultiple *float64,
) SpotTradeRecordDto {
	closedAtCopy := closedAt

	return SpotTradeRecordDto{
		ID: id, Market: market, ClosedAt: &closedAtCopy,
		Outcome: SpotTradeOutcomeDto{
			NetProfit: decimal.RequireFromString(netProfit), ReturnRate: &returnRate, RMultiple: rMultiple,
		},
	}
}

func TestSpotTradeStatisticsDomain_Statistics(t *testing.T) {
	closedAt := time.Date(2026, 9, 20, 5, 0, 0, 0, time.UTC)

	t.Run("each market is summed on its own and never added across currencies", func(t *testing.T) {
		trades := []SpotTradeRecordDto{
			closedSpotSummary(1, "taiwanStock", closedAt.Add(2*time.Hour), "67900", 0.0647, rOf(1.36)),
			closedSpotSummary(2, "taiwanStock", closedAt, "-20000", -0.02, nil),
			closedSpotSummary(3, "crypto", closedAt, "150", 0.03, nil),
		}

		statistics := NewSpotTradeStatisticsDomain("30d", trades).Statistics()

		require.Len(t, statistics.Markets, 2)
		taiwanStock, crypto := statistics.Markets[0], statistics.Markets[1]
		assert.Equal(t, "30d", statistics.Period)
		assert.Equal(t, "taiwanStock", taiwanStock.Market)
		assert.Equal(t, "TWD", taiwanStock.Currency)
		assert.Equal(t, 2, taiwanStock.ClosedTradeCount)
		assert.Equal(t, "47900", taiwanStock.NetProfit.String())
		assert.InDelta(t, 0.5, *taiwanStock.WinRate, 0.0001)
		assert.InDelta(t, 0.02235, *taiwanStock.AverageReturnRate, 0.00001)
		assert.InDelta(t, 3.395, *taiwanStock.ProfitFactor, 0.001)
		assert.Equal(t, "crypto", crypto.Market)
		assert.Equal(t, "USDT", crypto.Currency)
		assert.Equal(t, "150", crypto.NetProfit.String())
		assert.Nil(t, crypto.ProfitFactor)
	})

	t.Run("the cumulative profit follows the order trades closed", func(t *testing.T) {
		trades := []SpotTradeRecordDto{
			closedSpotSummary(1, "taiwanStock", closedAt.Add(2*time.Hour), "67900", 0.0647, nil),
			closedSpotSummary(2, "taiwanStock", closedAt, "-20000", -0.02, nil),
		}

		cumulativeProfit := NewSpotTradeStatisticsDomain("30d", trades).Statistics().Markets[0].CumulativeProfit

		require.Len(t, cumulativeProfit, 2)
		assert.Equal(t, uint(2), cumulativeProfit[0].TradeID)
		assert.Equal(t, "-20000", cumulativeProfit[0].CumulativeNetProfit.String())
		assert.Equal(t, "47900", cumulativeProfit[1].CumulativeNetProfit.String())
	})

	t.Run("the average R stands only on trades with a planned stop and says how many", func(t *testing.T) {
		trades := []SpotTradeRecordDto{
			closedSpotSummary(1, "taiwanStock", closedAt, "100", 0.01, rOf(2)),
			closedSpotSummary(2, "taiwanStock", closedAt, "100", 0.01, rOf(1)),
			closedSpotSummary(3, "taiwanStock", closedAt, "100", 0.01, rOf(0)),
			closedSpotSummary(4, "taiwanStock", closedAt, "100", 0.01, nil),
		}

		taiwanStock := NewSpotTradeStatisticsDomain("30d", trades).Statistics().Markets[0]

		assert.Equal(t, 3, taiwanStock.RTradeCount)
		assert.InDelta(t, 1, *taiwanStock.AverageRMultiple, 0.0001)
	})

	t.Run("mistakes are costed in money and return within the spot journal", func(t *testing.T) {
		chasing := TradeTagDto{ID: 3, Kind: "mistake", Name: "追價進場"}
		movingStop := TradeTagDto{ID: 4, Kind: "mistake", Name: "移動止損"}
		first := closedSpotSummary(1, "taiwanStock", closedAt, "-20000", -0.02, nil)
		first.MistakeTags = []TradeTagDto{movingStop, chasing}
		second := closedSpotSummary(2, "taiwanStock", closedAt, "-10000", -0.04, nil)
		second.MistakeTags = []TradeTagDto{chasing}

		mistakeCosts := NewSpotTradeStatisticsDomain("30d", []SpotTradeRecordDto{first, second}).
			Statistics().Markets[0].MistakeCosts

		require.Len(t, mistakeCosts, 2)
		assert.Equal(t, "移動止損", mistakeCosts[1].Name)
		assert.Equal(t, "-20000", mistakeCosts[1].TotalNetProfit.String())
		assert.Equal(t, "追價進場", mistakeCosts[0].Name)
		assert.Equal(t, 2, mistakeCosts[0].TradeCount)
		assert.Equal(t, "-30000", mistakeCosts[0].TotalNetProfit.String())
		assert.InDelta(t, -0.03, *mistakeCosts[0].AverageReturnRate, 0.0001)
	})

	t.Run("returns fall into their bars", func(t *testing.T) {
		trades := []SpotTradeRecordDto{
			closedSpotSummary(1, "crypto", closedAt, "-1", -0.2, nil),
			closedSpotSummary(2, "crypto", closedAt, "-1", -0.05, nil),
			closedSpotSummary(3, "crypto", closedAt, "1", 0.0647, nil),
			closedSpotSummary(4, "crypto", closedAt, "1", 0.3, nil),
			{ID: 5, Market: "crypto", ClosedAt: &closedAt, Outcome: SpotTradeOutcomeDto{NetProfit: decimal.Zero}},
		}

		distribution := NewSpotTradeStatisticsDomain("30d", trades).Statistics().Markets[1].ReturnDistribution

		counts := map[string]int{}
		for _, bucket := range distribution {
			counts[bucket.Label] = bucket.Count
		}
		assert.Equal(t, map[string]int{"≤-10%": 1, "-10%~-5%": 1, "-5%~0%": 0, "0%~5%": 0, "5%~10%": 1, ">10%": 1}, counts)
	})

	t.Run("strategy-led and self-judged trades are compared by return", func(t *testing.T) {
		strategyID := uint(11)
		followed := closedSpotSummary(1, "taiwanStock", closedAt, "100", 0.04, nil)
		followed.TradingStrategyID = &strategyID
		selfJudged := closedSpotSummary(2, "taiwanStock", closedAt, "-50", -0.02, nil)

		taiwanStock := NewSpotTradeStatisticsDomain("30d", []SpotTradeRecordDto{followed, selfJudged}).
			Statistics().Markets[0]

		assert.Equal(t, 1, taiwanStock.WithTradingStrategy.TradeCount)
		assert.InDelta(t, 0.04, *taiwanStock.WithTradingStrategy.AverageReturnRate, 0.0001)
		assert.InDelta(t, 0, *taiwanStock.SelfJudged.WinRate, 0.0001)
	})

	t.Run("a market with nothing closed says so rather than showing zero", func(t *testing.T) {
		statistics := NewSpotTradeStatisticsDomain("7d", nil).Statistics()

		for _, market := range statistics.Markets {
			assert.Equal(t, 0, market.ClosedTradeCount)
			assert.Nil(t, market.WinRate)
			assert.Nil(t, market.AverageReturnRate)
			assert.Empty(t, market.CumulativeProfit)
		}
	})
}

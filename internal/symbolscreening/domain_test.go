package symbolscreening

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

func TestSymbolScreeningProfileDomain_RefusesTheRestOfWhatItCannotUse(t *testing.T) {
	halfLeverage := decimal.RequireFromString("0.5")
	tooCostly := decimal.NewFromInt(101)
	testCases := []struct {
		name            string
		change          func(writeDto *SymbolScreeningProfileWriteDto)
		expectedMessage string
	}{
		{name: "no script", change: func(writeDto *SymbolScreeningProfileWriteDto) {
			writeDto.StrategyScriptID = 0
		}, expectedMessage: "請指定策略腳本"},
		{name: "an unknown trading mode", change: func(writeDto *SymbolScreeningProfileWriteDto) {
			writeDto.TradingMode = "sideways"
		}, expectedMessage: "合約的交易模式只能是"},
		{name: "leverage under one", change: func(writeDto *SymbolScreeningProfileWriteDto) {
			writeDto.Leverage = &halfLeverage
		}, expectedMessage: "槓桿倍數超出可接受的範圍"},
		{name: "a fee above a hundred percent", change: func(writeDto *SymbolScreeningProfileWriteDto) {
			writeDto.EntryCostPercentage = &tooCostly
		}, expectedMessage: "手續費百分比超出可接受的範圍"},
		{name: "an unreadable baseline symbol", change: func(writeDto *SymbolScreeningProfileWriteDto) {
			writeDto.BaselineSymbols = []string{"BTC-USDT"}
		}, expectedMessage: "BTC-USDT 只能有英文字母與數字"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aScreeningProfileWrite()
			testCase.change(&writeDto)

			_, err := NewSymbolScreeningProfileDomain(7, writeDto)

			require.Error(t, err)
			assert.Contains(t, err.Error(), testCase.expectedMessage)
		})
	}
}

func TestSymbolScreeningProfileDomain_RefusesKnobsTheScriptDoesNotHave(t *testing.T) {
	writeDto := aScreeningProfileWrite()
	writeDto.ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "沒有這個旋鈕", Value: 3}}
	profile, err := NewSymbolScreeningProfileDomain(7, writeDto)
	require.NoError(t, err)
	badlyDeclared := aContractSignalScript()
	badlyDeclared.Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "x", Kind: "nonsense", DefaultValue: 1}}

	assert.ErrorIs(t, profile.AcceptScript(aContractSignalScript()), ErrSymbolScreeningValidation)
	assert.ErrorIs(t, profile.AcceptScript(badlyDeclared), ErrSymbolScreeningValidation)
}

func TestSymbolScreeningRunDomain_ReadsAndWordsEveryState(t *testing.T) {
	assert.Equal(t, "failed", NewSymbolScreeningRunDomain(SymbolScreeningRun{Status: "exploded"}).ToDto().Status)
	assert.Equal(t, 0, NewSymbolScreeningRunDomain(SymbolScreeningRun{Status: "running"}).ProgressPercent())
	assert.Equal(t, "第 3 行除以零",
		aScreeningRunIn("running").FailedFor(errors.New("第 3 行除以零"), false, screeningNow).ToDto().FailureReason)
	assert.Equal(t, "篩選服務壞掉了，這筆沒有跑完",
		aScreeningRunIn("running").FailedFor(ErrSymbolScreeningBrokeDown, false, screeningNow).ToDto().FailureReason)

	finished := aScreeningRunIn("queued").Claimed("replica-a", screeningNow).Succeeded("", screeningNow.Add(time.Hour)).ToDto()
	require.NotNil(t, finished.StartedAt)
	require.NotNil(t, finished.FinishedAt)
	assert.Equal(t, screeningNow, *finished.StartedAt)
	assert.Equal(t, screeningNow.Add(time.Hour), *finished.FinishedAt)
}

func TestSymbolScreeningRunDomain_CandidatesShowInPastedOrderUntilRanked(t *testing.T) {
	candidates := []SymbolScreeningCandidate{
		{Position: 2, Symbol: "B", Status: "waiting"}, {Position: 1, Symbol: "A", Status: "passed"},
	}

	detail := aScreeningRunIn("running").ToDetailDto(candidates)

	assert.Equal(t, "A", detail.Candidates[0].Symbol)
	assert.Equal(t, "B", detail.Candidates[1].Symbol)
}

func TestSymbolScreeningRecommendationDomain_PutsAPassedCandidateFirstWhicheverSideItIsOn(t *testing.T) {
	assert.Equal(t, []string{"B", "A"}, rankedSymbols([]SymbolScreeningCandidate{
		aRankedCandidate(1, "unfinished", nil, 0), aRankedCandidate(2, "passed", nil, 0.1),
	}))
	assert.Equal(t, []string{"A", "B"}, rankedSymbols([]SymbolScreeningCandidate{
		aRankedCandidate(1, "passed", nil, 0.1), aRankedCandidate(2, "rejected", nil, 0),
	}))
}

func TestSymbolScreeningPortabilityDomain_FindsTheBestSegmentWhereverItIs(t *testing.T) {
	_, _, findings := NewSymbolScreeningPortabilityDomain(
		aScreeningPeriod(730, 3).Segments(), segmentResults([]float64{0.01, 3.00, -0.08}, []int{3, 3, 3}), 6,
	).Judge(SymbolScreeningFindingsDto{})

	require.NotNil(t, findings.ReturnWithoutBestSegment)
	assert.InDelta(t, -0.0708, *findings.ReturnWithoutBestSegment, 0.00001)
}

func TestSymbolScreeningHoldingTimelineDomain_SymbolScreeningTimelineKeepsOnlyHoldingsInsideThePeriod(t *testing.T) {
	periodStart := lastFinishedDayEnd.Add(-100 * 24 * time.Hour)
	// Held from before the period to day 90, and from day 5 to after the period; one trade lies wholly before it.
	candidate := NewSymbolScreeningHoldingTimelineDomain(append(holdingsFrom([2]int{120, 90}, [2]int{300, 200}),
		position.ContractClosedTradeDto{
			EntryTime: lastFinishedDayEnd.Add(-5 * 24 * time.Hour), ExitTime: lastFinishedDayEnd.Add(24 * time.Hour),
		}), periodStart, lastFinishedDayEnd)
	baseline := NewSymbolScreeningHoldingTimelineDomain(holdingsFrom([2]int{100, 95}), periodStart, lastFinishedDayEnd)

	contribution := candidate.ContributionAgainst(baseline)

	assert.InDelta(t, 15.0/100.0, contribution.InMarketShare, 0.0001)
	assert.InDelta(t, 5.0/15.0, contribution.OverlapShare, 0.0001)
	assert.Equal(t, 85, contribution.CombinedLongestGapDays)
}

func TestSymbolScreeningPeriodDomain_FallsBackWhenTheSnapshotCannotSay(t *testing.T) {
	snapshot := aScreeningSnapshot(180, 2)
	snapshot.AggregationInterval = "15m"
	snapshot.Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "x", Kind: "nonsense", DefaultValue: 1}}

	period := NewSymbolScreeningPeriodDomain(snapshot, screeningNow, 30)

	assert.Equal(t, period.StartTime().Add(-30*24*time.Hour), period.FetchStartTime())
	assert.Equal(t, "15m", period.FetchWindow("LINKUSDT").Interval)
}

func TestSymbolScreeningPeriodDomain_WarmsUpByTheScriptsOwnLookBack(t *testing.T) {
	snapshot := aScreeningSnapshot(180, 2)
	snapshot.Parameters = []strategyscript.StrategyScriptParameterWriteDto{{Name: "讀取根數", Kind: "lookbackCount", DefaultValue: 50}}
	snapshot.ParameterValues = []strategyscript.StrategyScriptParameterValueDto{{Name: "讀取根數", Value: 60}}

	period := NewSymbolScreeningPeriodDomain(snapshot, screeningNow, 200)

	assert.Equal(t, period.StartTime().Add(-60*24*time.Hour), period.FetchStartTime())
}

func TestContractReplayInputDomain_FiltersWhatAReplayReads(t *testing.T) {
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	kCandles := []contractkcandle.ContractKCandle{{OpenTime: start}, {OpenTime: start.Add(4 * time.Hour)}, {OpenTime: start.Add(8 * time.Hour)}}
	settlements := []contractmarketdata.ContractFundingRateSettlement{
		{SettlementTime: start.Add(-8 * time.Hour)}, {SettlementTime: start}, {SettlementTime: start.Add(8 * time.Hour)},
	}
	replayInput := backtest.NewContractReplayInputDomain(
		"LINKUSDT", screeningSpecificationFor("LINKUSDT"), nil, kCandles, settlements, screeningNow)
	query, err := kcandle.NewKCandleQueryDomain(kcandle.KCandleQueryDto{
		Symbol: "LINKUSDT", StartTime: start.Add(time.Hour), EndTime: start.Add(8 * time.Hour),
	})
	require.NoError(t, err)

	assert.Len(t, replayInput.CandlesIn(query), 2)
	assert.Len(t, replayInput.SettlementsIn(query), 1)
	latest, found := replayInput.LatestSettlementBefore(start.Add(time.Hour))
	require.True(t, found)
	assert.Equal(t, start, latest.SettlementTime)
	_, foundNone := replayInput.LatestSettlementBefore(start.Add(-9 * time.Hour))
	assert.False(t, foundNone)
}

func screeningSpecificationFor(symbol string) tradingsymbol.ContractTradingSpecificationVo {
	return tradingsymbol.ContractTradingSpecificationVo{
		Symbol: symbol, TickSize: decimal.RequireFromString("0.001"), QuantityStep: decimal.RequireFromString("0.01"),
		MinimumQuantity: decimal.RequireFromString("0.01"), MinimumNotional: decimal.NewFromInt(5),
		MaintenanceMarginRate: decimal.RequireFromString("0.01"), LiquidationFeeRate: decimal.RequireFromString("0.005"),
	}
}

func TestContractReplayInputDomain_TradingRules(t *testing.T) {
	brokenSpecification := screeningSpecificationFor("LINKUSDT")
	brokenSpecification.TickSize = decimal.Zero
	_, brokenError := backtest.NewContractReplayInputDomain(
		"LINKUSDT", brokenSpecification, nil, nil, nil, screeningNow).TradingRules()

	ladderRules, ladderError := backtest.NewContractReplayInputDomain("LINKUSDT", screeningSpecificationFor("LINKUSDT"),
		[]contractmarketdata.ContractMaintenanceMarginTierVo{{Tier: 1, NotionalCap: decimal.NewFromInt(50_000),
			MaintenanceMarginRate: decimal.RequireFromString("0.01"), MaximumLeverage: 20}},
		nil, nil, screeningNow).TradingRules()
	unreadableLadderRules, err := backtest.NewContractReplayInputDomain("LINKUSDT",
		screeningSpecificationFor("LINKUSDT"), []contractmarketdata.ContractMaintenanceMarginTierVo{{Tier: 0}}, nil, nil, screeningNow).
		TradingRules()

	assert.ErrorIs(t, brokenError, tradingsymbol.ErrContractTradingSpecificationValidation)
	require.NoError(t, ladderError)
	maximumLeverage, isLimited := ladderRules.MaximumLeverage()
	assert.True(t, isLimited)
	assert.Equal(t, 20, maximumLeverage)
	require.NoError(t, err)
	_, unreadableIsLimited := unreadableLadderRules.MaximumLeverage()
	assert.False(t, unreadableIsLimited)
	assert.Equal(t, "smallestTier", unreadableLadderRules.MaintenanceMarginBasisDto().Kind)
	assert.Equal(t, "tiers", ladderRules.MaintenanceMarginBasisDto().Kind)
}

func TestSymbolScreeningProfileDomain_AcceptsExactlyTheEdgesOfEachRange(t *testing.T) {
	figure := func(value int) *int { return &value }
	testCases := []struct {
		name           string
		change         func(writeDto *SymbolScreeningProfileWriteDto)
		expectAccepted bool
	}{
		{name: "history 180 days", change: func(w *SymbolScreeningProfileWriteDto) { w.HistoryDays = figure(180) }, expectAccepted: true},
		{name: "history 179 days", change: func(w *SymbolScreeningProfileWriteDto) { w.HistoryDays = figure(179) }},
		{name: "history 1825 days", change: func(w *SymbolScreeningProfileWriteDto) { w.HistoryDays = figure(1825) }, expectAccepted: true},
		{name: "history 1826 days", change: func(w *SymbolScreeningProfileWriteDto) { w.HistoryDays = figure(1826) }},
		{name: "six segments", change: func(w *SymbolScreeningProfileWriteDto) { w.SegmentCount = figure(6) }, expectAccepted: true},
		{name: "seven segments", change: func(w *SymbolScreeningProfileWriteDto) { w.SegmentCount = figure(7) }},
		{name: "one trade", change: func(w *SymbolScreeningProfileWriteDto) { w.MinimumTradeCount = figure(1) }, expectAccepted: true},
		{name: "no trades", change: func(w *SymbolScreeningProfileWriteDto) { w.MinimumTradeCount = figure(0) }},
		{name: "two hundred trades", change: func(w *SymbolScreeningProfileWriteDto) { w.MinimumTradeCount = figure(200) }, expectAccepted: true},
		{name: "two hundred and one trades", change: func(w *SymbolScreeningProfileWriteDto) { w.MinimumTradeCount = figure(201) }},
		{name: "ten baseline symbols", change: func(w *SymbolScreeningProfileWriteDto) {
			w.BaselineSymbols = strings.Split(distinctSymbols(10), ",")
		}, expectAccepted: true},
		{name: "eleven baseline symbols", change: func(w *SymbolScreeningProfileWriteDto) {
			w.BaselineSymbols = strings.Split(distinctSymbols(11), ",")
		}},
		{name: "a hundred and twenty-eight character name", change: func(w *SymbolScreeningProfileWriteDto) {
			w.Name = strings.Repeat("篩", 128)
		}, expectAccepted: true},
		{name: "a hundred and twenty-nine character name", change: func(w *SymbolScreeningProfileWriteDto) {
			w.Name = strings.Repeat("篩", 129)
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			writeDto := aScreeningProfileWrite()
			testCase.change(&writeDto)

			_, err := NewSymbolScreeningProfileDomain(7, writeDto)

			if testCase.expectAccepted {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, ErrSymbolScreeningValidation)
			}
		})
	}
}

func TestSymbolScreeningPeriodDomain_APositionStillHeldAtASegmentEndCountsAsHeldUntilThatEnd(t *testing.T) {
	period := NewSymbolScreeningPeriodDomain(aScreeningSnapshot(100, 2), lastFinishedDayEnd.Add(time.Hour), 0)
	firstSegmentEnd := period.Segments()[0].EndTime
	openedInFirst := firstSegmentEnd.Add(-48 * time.Hour)
	openedInSecond := lastFinishedDayEnd.Add(-24 * time.Hour)

	trades := period.ClosedTradesOf([]backtest.ContractBacktestResultDto{
		{ClosedTrades: holdingsFrom([2]int{90, 80}), OpenPositionEntryTime: &openedInFirst},
		{OpenPositionEntryTime: &openedInSecond},
	})

	require.Len(t, trades, 3)
	assert.Equal(t, position.ContractClosedTradeDto{EntryTime: openedInFirst, ExitTime: firstSegmentEnd}, trades[1])
	assert.Equal(t, position.ContractClosedTradeDto{EntryTime: openedInSecond, ExitTime: lastFinishedDayEnd}, trades[2])
	assert.Len(t, period.ClosedTradesOf([]backtest.ContractBacktestResultDto{{ClosedTrades: holdingsFrom([2]int{10, 8})}}), 1)
}

func TestSymbolScreeningBaselineDomain_SymbolScreeningContributionCountsAPositionHeldAtTheEndOfASegment(t *testing.T) {
	period := NewSymbolScreeningPeriodDomain(aScreeningSnapshot(100, 1), lastFinishedDayEnd.Add(time.Hour), 0)
	openedAt := lastFinishedDayEnd.Add(-40 * 24 * time.Hour)
	baseline := NewSymbolScreeningBaselineDomain(period).
		Including([]backtest.ContractBacktestResultDto{{ClosedTrades: holdingsFrom([2]int{100, 60})}})

	compared := baseline.Compared(
		[]SymbolScreeningCandidate{{Symbol: "LINKUSDT", Status: "passed"}},
		map[string][]position.ContractClosedTradeDto{
			"LINKUSDT": period.ClosedTradesOf([]backtest.ContractBacktestResultDto{{OpenPositionEntryTime: &openedAt}}),
		})

	require.NotNil(t, compared[0].Findings.Contribution)
	assert.Equal(t, 60, compared[0].Findings.Contribution.BaselineLongestGapDays)
	assert.Equal(t, 20, compared[0].Findings.Contribution.CombinedLongestGapDays)
}

func TestSymbolScreeningBaselineDomain_ThatCannotBeReplayedComparesNothing(t *testing.T) {
	period := NewSymbolScreeningPeriodDomain(aScreeningSnapshot(100, 1), lastFinishedDayEnd.Add(time.Hour), 0)
	candidates := []SymbolScreeningCandidate{
		{Symbol: "LINKUSDT", Status: "passed"}, {Symbol: "FOOUSDT", Status: "rejected"},
	}
	available := NewSymbolScreeningBaselineDomain(period).
		Including([]backtest.ContractBacktestResultDto{{ClosedTrades: holdingsFrom([2]int{100, 60})}})
	unavailable := available.Unavailable("BTCUSDT", ErrSymbolScreeningSymbolNotTrading)

	comparedWhileAvailable := available.Compared(candidates, map[string][]position.ContractClosedTradeDto{})
	comparedWhileUnavailable := unavailable.Compared(candidates, map[string][]position.ContractClosedTradeDto{})

	assert.Empty(t, available.UnavailableReason())
	assert.NotNil(t, comparedWhileAvailable[0].Findings.Contribution)
	assert.Nil(t, comparedWhileAvailable[1].Findings.Contribution)
	assert.Nil(t, candidates[0].Findings.Contribution, "the candidates handed in are left as they were")
	assert.Equal(t, "現有組合標的 BTCUSDT 無法比較：目前沒有在交易", unavailable.UnavailableReason())
	assert.Nil(t, comparedWhileUnavailable[0].Findings.Contribution)
}

var screeningNow = time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC)

var lastFinishedDayEnd = time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)

func aScreeningSnapshot(historyDays int, segmentCount int) SymbolScreeningSnapshotDto {
	return SymbolScreeningSnapshotDto{
		AggregationInterval: "1d", HistoryDays: historyDays, SegmentCount: segmentCount, MinimumTradeCount: 6,
		MinimumAverageDailyQuoteVolume: decimal.NewFromInt(20_000_000),
	}
}

func aScreeningPeriod(historyDays int, segmentCount int) SymbolScreeningPeriodDomain {
	return NewSymbolScreeningPeriodDomain(aScreeningSnapshot(historyDays, segmentCount), screeningNow, 0)
}

func dailyCandlesSince(firstOpen time.Time, quoteVolume decimal.Decimal) []contractkcandle.ContractKCandle {
	kCandles := []contractkcandle.ContractKCandle{}
	for openTime := firstOpen; openTime.Before(lastFinishedDayEnd); openTime = openTime.Add(24 * time.Hour) {
		kCandles = append(kCandles, contractkcandle.ContractKCandle{OpenTime: openTime, QuoteVolume: quoteVolume})
	}

	return kCandles
}

var tradingListing = tradingsymbol.ContractSymbolListingVo{IsListed: true, IsKnownToVenue: true}

func TestSymbolScreeningBasicConditionDomain_InOrder(t *testing.T) {
	fourYearsAgo := lastFinishedDayEnd.AddDate(-4, 0, 0)
	plentiful := decimal.NewFromInt(300_000_000)
	testCases := []struct {
		name            string
		symbol          string
		listing         tradingsymbol.ContractSymbolListingVo
		kCandles        []contractkcandle.ContractKCandle
		expectedPassed  bool
		expectedMessage string
	}{
		{name: "everything holds", symbol: "LINKUSDT", listing: tradingListing,
			kCandles: dailyCandlesSince(fourYearsAgo, plentiful), expectedPassed: true},
		{name: "not on the venue", symbol: "FOOUSDT", listing: tradingsymbol.ContractSymbolListingVo{},
			expectedMessage: "幣安沒有這個 USDT 永續合約"},
		{name: "no longer trading", symbol: "LINKUSDT", listing: tradingsymbol.ContractSymbolListingVo{IsKnownToVenue: true},
			expectedMessage: "目前沒有在交易"},
		{name: "one day short of history", symbol: "LINKUSDT", listing: tradingListing,
			kCandles:        dailyCandlesSince(lastFinishedDayEnd.Add(-729*24*time.Hour), plentiful),
			expectedMessage: "歷史只有 729 天，需要 730 天"},
		{name: "history exactly long enough", symbol: "LINKUSDT", listing: tradingListing,
			kCandles:       dailyCandlesSince(lastFinishedDayEnd.Add(-730*24*time.Hour), plentiful),
			expectedPassed: true},
		{name: "turnover just short", symbol: "LINKUSDT", listing: tradingListing,
			kCandles:        dailyCandlesSince(fourYearsAgo, decimal.NewFromInt(19_990_000)),
			expectedMessage: "低於門檻"},
		{name: "turnover exactly at the threshold", symbol: "LINKUSDT", listing: tradingListing,
			kCandles:       dailyCandlesSince(fourYearsAgo, decimal.NewFromInt(20_000_000)),
			expectedPassed: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			passed, reason, _ := NewSymbolScreeningBasicConditionDomain(
				NewSymbolScreeningMarketDataDomain(
					testCase.symbol, testCase.listing, testCase.kCandles, backtest.ContractReplayInputDomain{}),
				aScreeningPeriod(730, 3),
				decimal.NewFromInt(20_000_000)).Judge()

			assert.Equal(t, testCase.expectedPassed, passed)
			if !testCase.expectedPassed {
				assert.Contains(t, reason, testCase.expectedMessage)
			}
		})
	}
}

func segmentResults(returnRates []float64, tradesPerSegment []int) []backtest.ContractBacktestResultDto {
	results := []backtest.ContractBacktestResultDto{}
	for index, returnRate := range returnRates {
		closedTrades := make([]position.ContractClosedTradeDto, tradesPerSegment[index])
		results = append(results, backtest.ContractBacktestResultDto{
			Summary: backtest.ContractBacktestSummaryDto{TotalReturnRate: returnRate}, ClosedTrades: closedTrades,
		})
	}

	return results
}

func TestSymbolScreeningPortabilityDomain_JudgesEverySegment(t *testing.T) {
	testCases := []struct {
		name                    string
		returnRates             []float64
		tradesPerSegment        []int
		expectedPassed          bool
		expectedMessage         string
		expectedWithoutBest     float64
		checksReturnWithoutBest bool
	}{
		{name: "most win and still win without the best", returnRates: []float64{0.20, 0.05, 0.12},
			tradesPerSegment: []int{3, 3, 3}, expectedPassed: true, expectedWithoutBest: 0.176, checksReturnWithoutBest: true},
		{name: "most lose", returnRates: []float64{0.40, -0.10, -0.05}, tradesPerSegment: []int{3, 3, 3},
			expectedMessage: "多數區段虧損"},
		{name: "only one big win", returnRates: []float64{3.00, 0.01, -0.08}, tradesPerSegment: []int{3, 3, 3},
			expectedMessage: "去掉最好的一段就虧損", expectedWithoutBest: -0.0708, checksReturnWithoutBest: true},
		{name: "too few trades", returnRates: []float64{0.10, 0.10, 0.10}, tradesPerSegment: []int{2, 2, 1},
			expectedMessage: "交易太少，無法判斷"},
		{name: "trades exactly enough", returnRates: []float64{0.10, 0.10, 0.10}, tradesPerSegment: []int{2, 2, 2},
			expectedPassed: true},
		{name: "half winning is not most", returnRates: []float64{0.10, 0.10, -0.05, -0.05},
			tradesPerSegment: []int{3, 3, 3, 3}, expectedMessage: "多數區段虧損"},
		{name: "a flat segment is not a win", returnRates: []float64{0.10, 0, 0.05}, tradesPerSegment: []int{3, 3, 3},
			expectedPassed: true},
		{name: "a flat segment beside a losing one leaves most losing", returnRates: []float64{0.10, 0, -0.05},
			tradesPerSegment: []int{3, 3, 3}, expectedMessage: "多數區段虧損"},
		{name: "slightly losing without the best", returnRates: []float64{0.50, 0.02, -0.02},
			tradesPerSegment: []int{3, 3, 3}, expectedMessage: "去掉最好的一段就虧損",
			expectedWithoutBest: -0.0004, checksReturnWithoutBest: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			period := aScreeningPeriod(730, len(testCase.returnRates))

			passed, reason, findings := NewSymbolScreeningPortabilityDomain(
				period.Segments(), segmentResults(testCase.returnRates, testCase.tradesPerSegment), 6,
			).Judge(SymbolScreeningFindingsDto{})

			assert.Equal(t, testCase.expectedPassed, passed)
			if !testCase.expectedPassed {
				assert.Contains(t, reason, testCase.expectedMessage)
			}
			if testCase.checksReturnWithoutBest {
				require.NotNil(t, findings.ReturnWithoutBestSegment)
				assert.InDelta(t, testCase.expectedWithoutBest, *findings.ReturnWithoutBestSegment, 0.00001)
			}
			assert.Len(t, findings.Segments, len(testCase.returnRates))
		})
	}
}

func TestSymbolScreeningPeriodDomain_EndsAtTheLastFinishedDayAndCutsEqualSegments(t *testing.T) {
	period := aScreeningPeriod(730, 3)

	segments := period.Segments()

	assert.Equal(t, time.Date(2024, 10, 19, 0, 0, 0, 0, time.UTC), period.StartTime())
	assert.Equal(t, lastFinishedDayEnd, period.EndTime())
	require.Len(t, segments, 3)
	assert.Equal(t, period.StartTime(), segments[0].StartTime)
	assert.Equal(t, segments[0].EndTime, segments[1].StartTime)
	assert.Equal(t, segments[1].EndTime, segments[2].StartTime)
	assert.Equal(t, lastFinishedDayEnd, segments[2].EndTime)
	for _, request := range period.ReplayRequests("LINKUSDT") {
		assert.True(t, SymbolScreeningInitialCapital.Equal(request.InitialCapital))
		assert.Equal(t, "nextOpen", request.FillTiming)
		assert.Equal(t, "allIn", request.PositionSizingMode)
	}
}

func holdingsFrom(spans ...[2]int) []position.ContractClosedTradeDto {
	trades := []position.ContractClosedTradeDto{}
	for _, span := range spans {
		trades = append(trades, position.ContractClosedTradeDto{
			EntryTime: lastFinishedDayEnd.Add(-time.Duration(span[0]) * 24 * time.Hour),
			ExitTime:  lastFinishedDayEnd.Add(-time.Duration(span[1]) * 24 * time.Hour),
		})
	}

	return trades
}

func TestSymbolScreeningHoldingTimelineDomain_SymbolScreeningContributionMeasuresTheShortenedGap(t *testing.T) {
	periodStart := lastFinishedDayEnd.Add(-200 * 24 * time.Hour)
	// The baseline holds from day 200 to day 105 and from day 10 on, so it sits out 95 days.
	baseline := NewSymbolScreeningHoldingTimelineDomain(
		holdingsFrom([2]int{200, 105}, [2]int{10, 0}), periodStart, lastFinishedDayEnd)
	// The candidate holds from day 105 to day 70, leaving the longest flat stretch at 60 days.
	candidate := NewSymbolScreeningHoldingTimelineDomain(
		holdingsFrom([2]int{105, 70}), periodStart, lastFinishedDayEnd)

	contribution := candidate.ContributionAgainst(baseline)

	assert.Equal(t, 95, contribution.BaselineLongestGapDays)
	assert.Equal(t, 60, contribution.CombinedLongestGapDays)
	assert.Equal(t, 35, contribution.GapReductionDays)
	assert.InDelta(t, 35.0/200.0, contribution.InMarketShare, 0.0001)
	assert.InDelta(t, 0.0, contribution.OverlapShare, 0.0001)
}

func aRankedCandidate(position int, status string, gapReduction *int, returnWithoutBest float64) SymbolScreeningCandidate {
	findings := SymbolScreeningFindingsDto{ReturnWithoutBestSegment: &returnWithoutBest}
	if gapReduction != nil {
		findings.Contribution = &SymbolScreeningContributionDto{GapReductionDays: *gapReduction}
	}

	return SymbolScreeningCandidate{
		Position: position, Symbol: string(rune('A' + position - 1)), Status: status, Findings: findings,
	}
}

func rankedSymbols(candidates []SymbolScreeningCandidate) []string {
	ranked := NewSymbolScreeningRecommendationDomain(candidates).Ranked()
	symbols := []string{}
	for _, candidate := range ranked {
		symbols = append(symbols, candidate.Symbol)
	}

	return symbols
}

func TestSymbolScreeningRecommendationDomain_Order(t *testing.T) {
	thirtyFive, ten, twenty := 35, 10, 20
	testCases := []struct {
		name            string
		candidates      []SymbolScreeningCandidate
		expectedSymbols []string
	}{
		{name: "the larger gap reduction first", candidates: []SymbolScreeningCandidate{
			aRankedCandidate(1, "passed", &ten, 0.5), aRankedCandidate(2, "passed", &thirtyFive, 0.1),
		}, expectedSymbols: []string{"B", "A"}},
		{name: "equal reductions by return without the best segment", candidates: []SymbolScreeningCandidate{
			aRankedCandidate(1, "passed", &twenty, 0.05), aRankedCandidate(2, "passed", &twenty, 0.12),
		}, expectedSymbols: []string{"B", "A"}},
		{name: "no baseline ranks by return without the best segment", candidates: []SymbolScreeningCandidate{
			aRankedCandidate(1, "passed", nil, 0.05), aRankedCandidate(2, "passed", nil, 0.12),
		}, expectedSymbols: []string{"B", "A"}},
		{name: "passed first, the rest in pasted order", candidates: []SymbolScreeningCandidate{
			aRankedCandidate(1, "rejected", nil, 0), aRankedCandidate(2, "passed", nil, 0.1),
			aRankedCandidate(3, "rejected", nil, 0),
		}, expectedSymbols: []string{"B", "A", "C"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.expectedSymbols, rankedSymbols(testCase.candidates))
		})
	}
}

func aScreeningRunIn(status string) SymbolScreeningRunDomain {
	return NewSymbolScreeningRunDomain(SymbolScreeningRun{ID: 3, Status: status, CandidateCount: 4})
}

func TestSymbolScreeningRunDomain_CountsProgressInCandidates(t *testing.T) {
	assert.Equal(t, 50, aScreeningRunIn("running").Advanced(2).ToDto().ProgressPercent)
	assert.Equal(t, 100, aScreeningRunIn("running").Succeeded("", screeningNow).ToDto().ProgressPercent)
}

func TestSymbolScreeningRunDomain_CancelsOnlyWhileActive(t *testing.T) {
	_, runningError := aScreeningRunIn("running").Cancelled(screeningNow)
	_, endedError := aScreeningRunIn("succeeded").Cancelled(screeningNow)

	assert.NoError(t, runningError)
	assert.ErrorIs(t, endedError, ErrSymbolScreeningRunAlreadyEnded)
}

func TestSymbolScreeningRunDomain_WordsWhyItFailed(t *testing.T) {
	testCases := []struct {
		name           string
		failure        error
		interrupted    bool
		expectedReason string
	}{
		{name: "time allowance spent", failure: backtest.ErrBacktestTimeAllowanceSpent, expectedReason: "超過時間上限"},
		{name: "restart", interrupted: true, expectedReason: "被重新啟動打斷"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			failed := aScreeningRunIn("running").FailedFor(testCase.failure, testCase.interrupted, screeningNow)

			assert.Equal(t, "failed", failed.ToDto().Status)
			assert.Equal(t, testCase.expectedReason, failed.ToDto().FailureReason)
		})
	}
}

func TestSymbolScreeningAdmissionDomain_AllowsOneActiveRunPerAdministrator(t *testing.T) {
	assert.NoError(t, NewSymbolScreeningAdmissionDomain().CheckActiveCount(0))
	assert.ErrorIs(t, NewSymbolScreeningAdmissionDomain().CheckActiveCount(1), ErrSymbolScreeningRunAlreadyActive)
}

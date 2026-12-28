package symbolscreening

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// writesDownEveryStep notes every write of the run in the order it lands, and hands the ending on.
func (s symbolScreeningUnderTest) writesDownEveryStep(run SymbolScreeningRun, symbols ...string) *[]string {
	steps := &[]string{}
	s.runRepository.EXPECT().LockOldestQueued(mock.Anything).Return(run, true, nil).Once()
	s.runRepository.EXPECT().SaveClaim(mock.Anything, mock.Anything).Return(nil).Once()
	s.marginTierProxy.EXPECT().FetchMaintenanceMarginLadders(mock.Anything).
		RunAndReturn(func(context.Context) ([]contractmarketdata.ContractMaintenanceMarginLadderVo, error) {
			*steps = append(*steps, "read the margin ladders")
			return nil, nil
		}).Once()
	s.candidateRepository.EXPECT().ListByRun(mock.Anything, screeningRunID).
		RunAndReturn(func(context.Context, uint) ([]SymbolScreeningCandidate, error) {
			*steps = append(*steps, "read the candidates")
			return screeningCandidates(symbols...), nil
		}).Once()
	s.candidateRepository.EXPECT().Save(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, candidate SymbolScreeningCandidate) error {
			*steps = append(*steps, fmt.Sprintf("%s %s", candidate.Symbol, candidate.Status))
			return nil
		}).Maybe()
	s.runRepository.EXPECT().UpdateIfRunning(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, written SymbolScreeningRun) (bool, error) {
			*steps = append(*steps, fmt.Sprintf("run %s %d", written.Status, written.ProcessedCandidateCount))
			if written.Status != "running" {
				s.runEnded <- written
			}
			return true, nil
		}).Maybe()

	return steps
}

func TestSymbolScreeningRunUseCase_WritesEveryStepInOrder(t *testing.T) {
	underTest := newSymbolScreeningUnderTest(t, 0)
	steps := underTest.writesDownEveryStep(aQueuedRun(), "FOOUSDT", "LINKUSDT")
	underTest.isNotOnTheVenue("FOOUSDT")
	underTest.isTrading("LINKUSDT", 0.01)
	underTest.scriptTradesEveryTenBars()

	underTest.startsScreening(t)
	underTest.endingOf(t)

	assert.Equal(t, []string{
		"read the margin ladders",
		"read the candidates",
		"FOOUSDT processing", "run running 0",
		"FOOUSDT rejected", "run running 1",
		"LINKUSDT processing", "run running 1",
		"LINKUSDT passed", "run running 2",
		"LINKUSDT passed", "FOOUSDT rejected", "run succeeded 2",
	}, *steps)
}

func TestSymbolScreeningRunUseCase_ReplaysWithoutTheMarginLaddersItCannotRead(t *testing.T) {
	logged := &bytes.Buffer{}
	previousOutput := log.Writer()
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(previousOutput) })
	underTest := newSymbolScreeningUnderTest(t, 0)
	run := aQueuedRun()
	run.CandidateCount = 1
	underTest.marginTierProxy.EXPECT().FetchMaintenanceMarginLadders(mock.Anything).Return(nil, errors.New("account locked")).Once()
	underTest.claimsTheRun(run, "LINKUSDT")
	underTest.runWritesSucceed()
	underTest.isTrading("LINKUSDT", 0.01)
	underTest.scriptTradesEveryTenBars()

	underTest.startsScreening(t)
	ending := underTest.endingOf(t)

	assert.Equal(t, "succeeded", ending.Status)
	assert.Equal(t, "passed", underTest.candidateSaved("LINKUSDT").Status)
	assert.Contains(t, logged.String(), "symbol screening run 9 replays without margin ladders: account locked")
}

// A symbol nothing is expected of fails the test as soon as the venue is asked about it.
func TestSymbolScreeningRunUseCase_AsksOnlyForTheBaselineItNeeds(t *testing.T) {
	t.Run("the first baseline symbol that cannot be had ends the comparison", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		run := aQueuedRun("BTCUSDT", "ETHUSDT")
		run.CandidateCount = 1
		underTest.claimsTheRun(run, "LINKUSDT")
		underTest.runWritesSucceed()
		underTest.isTrading("LINKUSDT", 0.01)
		underTest.isNotOnTheVenue("BTCUSDT")
		underTest.scriptTradesEveryTenBars()

		underTest.startsScreening(t)
		ending := underTest.endingOf(t)

		assert.Equal(t, "succeeded", ending.Status)
		assert.Equal(t, "現有組合標的 BTCUSDT 無法比較："+ErrSymbolScreeningSymbolNotTrading.Error(),
			ending.ContributionFailureReason)
	})

	t.Run("nothing is compared when no candidate passed", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		run := aQueuedRun("BTCUSDT")
		run.CandidateCount = 1
		underTest.claimsTheRun(run, "ADAUSDT")
		underTest.runWritesSucceed()
		underTest.isTrading("ADAUSDT", -0.01)
		underTest.scriptTradesEveryTenBars()

		underTest.startsScreening(t)
		ending := underTest.endingOf(t)

		assert.Equal(t, "succeeded", ending.Status)
		assert.Empty(t, ending.ContributionFailureReason)
		assert.Equal(t, "rejected", underTest.candidateSaved("ADAUSDT").Status)
	})
}

func TestSymbolScreeningRunUseCase_FetchesOnlyTheCandlesItIsMissing(t *testing.T) {
	fetchStart := screeningPeriodEnd.Add(-180 * screeningDay)
	allBars := dailyBars("LINKUSDT", fetchStart.Add(400*screeningDay), 0.01)
	keptBars := func(first int, last int) []SymbolScreeningKCandle {
		kept := []SymbolScreeningKCandle{}
		for _, bar := range allBars[first:last] {
			kept = append(kept, SymbolScreeningKCandle{
				Symbol: "LINKUSDT", Interval: "1d", OpenTime: bar.OpenTime, Open: bar.Open, High: bar.High, Low: bar.Low,
				Close: bar.Close, QuoteVolume: bar.QuoteVolume, MarkOpen: bar.MarkOpen.Decimal, MarkHigh: bar.MarkHigh.Decimal,
				MarkLow: bar.MarkLow.Decimal, MarkClose: bar.MarkClose.Decimal,
			})
		}
		return kept
	}
	testCases := []struct {
		name              string
		kept              []SymbolScreeningKCandle
		expectedFetchFrom int
	}{
		{name: "nothing kept asks for the whole stretch", kept: nil, expectedFetchFrom: 0},
		{name: "a kept beginning asks for what follows it", kept: keptBars(0, 90), expectedFetchFrom: 90},
		{name: "one kept candle is a beginning too", kept: keptBars(0, 1), expectedFetchFrom: 1},
		{name: "kept candles with a hole are all asked for again", kept: append(keptBars(0, 50), keptBars(51, 90)...)},
		{name: "kept candles that start late are all asked for again", kept: keptBars(1, 90)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newSymbolScreeningUnderTest(t, 0)
			run := aQueuedRun()
			run.CandidateCount = 1
			underTest.claimsTheRun(run, "LINKUSDT")
			underTest.runWritesSucceed()
			underTest.scriptTradesEveryTenBars()
			underTest.symbolLookupProxy.EXPECT().LookUpSymbol(mock.Anything, "LINKUSDT").Return(screeningListing("LINKUSDT"), nil).Once()
			underTest.kCandleRepository.EXPECT().ListInRange(mock.Anything, "LINKUSDT", "1d", fetchStart, screeningPeriodEnd).
				Return(testCase.kept, nil).Once()
			underTest.marketDataProxy.EXPECT().FetchAggregatedKCandles(mock.Anything, kcandle.AggregatedKCandleFetchWindowVo{
				Symbol: "LINKUSDT", Interval: "1d", Step: screeningDay,
				StartTime: allBars[testCase.expectedFetchFrom].OpenTime, EndTime: screeningPeriodEnd.Add(-time.Millisecond),
			}).Return(allBars[testCase.expectedFetchFrom:], nil).Once()
			underTest.kCandleRepository.EXPECT().SaveAll(mock.Anything, mock.MatchedBy(func(items []SymbolScreeningKCandle) bool {
				return len(items) == len(allBars)-testCase.expectedFetchFrom
			})).Return(nil).Once()
			underTest.settlementRepository.EXPECT().ListInRange(mock.Anything, "LINKUSDT", mock.Anything, mock.Anything).Return(nil, nil).Once()
			underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, "LINKUSDT", mock.Anything).Return(nil, nil).Once()
			underTest.settlementRepository.EXPECT().SaveAll(mock.Anything, mock.MatchedBy(func(items []SymbolScreeningFundingRateSettlement) bool { return len(items) == 0 })).Return(nil).Once()

			underTest.startsScreening(t)
			underTest.endingOf(t)

			candidate := underTest.candidateSaved("LINKUSDT")
			assert.Equal(t, "passed", candidate.Status)
			assert.Equal(t, 180, *candidate.Findings.HistoryDays)
		})
	}
}

func TestSymbolScreeningRunUseCase_KeepsWhatItFetchedWithTheMomentItWasFetched(t *testing.T) {
	fetchStart := screeningPeriodEnd.Add(-180 * screeningDay)
	bars := dailyBars("LINKUSDT", fetchStart.Add(400*screeningDay), 0.01)
	bars[0].MarkClose = decimal.NullDecimal{}
	settledEarly, settledLast := fetchStart.Add(-20*time.Hour), screeningPeriodEnd.Add(-time.Second)
	underTest := newSymbolScreeningUnderTest(t, 0)
	run := aQueuedRun()
	run.CandidateCount = 1
	underTest.claimsTheRun(run, "LINKUSDT")
	underTest.runWritesSucceed()
	underTest.scriptTradesEveryTenBars()
	underTest.symbolLookupProxy.EXPECT().LookUpSymbol(mock.Anything, "LINKUSDT").Return(tradingsymbol.ContractSymbolListingVo{
		IsListed: true, IsKnownToVenue: true, Specification: screeningSpecification}, nil).Once()
	underTest.kCandleRepository.EXPECT().ListInRange(mock.Anything, "LINKUSDT", "1d", mock.Anything, mock.Anything).Return(nil, nil).Once()
	underTest.marketDataProxy.EXPECT().FetchAggregatedKCandles(mock.Anything, mock.Anything).Return(bars, nil).Once()
	keptKCandles := []SymbolScreeningKCandle{}
	underTest.kCandleRepository.EXPECT().SaveAll(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, kCandles []SymbolScreeningKCandle) error {
			keptKCandles = kCandles
			return nil
		}).Once()
	underTest.settlementRepository.EXPECT().ListInRange(mock.Anything, "LINKUSDT", mock.Anything, mock.Anything).Return(nil, nil).Once()
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(mock.Anything, "LINKUSDT", mock.Anything).
		Return([]contractmarketdata.ContractFundingRateSettlementVo{
			{Symbol: "LINKUSDT", SettlementTime: settledEarly, FundingRate: decimal.RequireFromString("0.0001")},
			{Symbol: "LINKUSDT", SettlementTime: settledLast, FundingRate: decimal.Zero},
			{Symbol: "LINKUSDT", SettlementTime: screeningPeriodEnd, FundingRate: decimal.Zero},
		}, nil).Once()
	underTest.settlementRepository.EXPECT().SaveAll(mock.Anything, []SymbolScreeningFundingRateSettlement{
		{Symbol: "LINKUSDT", SettlementTime: settledEarly, FundingRate: decimal.RequireFromString("0.0001"), FetchedAt: screeningMoment},
		{Symbol: "LINKUSDT", SettlementTime: settledLast, FundingRate: decimal.Zero, FetchedAt: screeningMoment},
	}).Return(nil).Once()

	underTest.startsScreening(t)
	underTest.endingOf(t)

	assert.Len(t, keptKCandles, len(bars))
	assert.Equal(t, keptAt(bars[0], bars[0].Open, bars[0].High, bars[0].Low, bars[0].Close), keptKCandles[0],
		"a bar without a mark price is marked at its traded prices")
	assert.Equal(t, keptAt(bars[1], bars[1].MarkOpen.Decimal, bars[1].MarkHigh.Decimal, bars[1].MarkLow.Decimal,
		bars[1].MarkClose.Decimal), keptKCandles[1])
}

func keptAt(
	bar contractkcandle.ContractMarketKCandleVo,
	markOpen decimal.Decimal, markHigh decimal.Decimal, markLow decimal.Decimal, markClose decimal.Decimal,
) SymbolScreeningKCandle {
	return SymbolScreeningKCandle{
		Symbol: "LINKUSDT", Interval: "1d", OpenTime: bar.OpenTime, Open: bar.Open, High: bar.High, Low: bar.Low,
		Close: bar.Close, Volume: bar.Volume, QuoteVolume: bar.QuoteVolume,
		MarkOpen: markOpen, MarkHigh: markHigh, MarkLow: markLow, MarkClose: markClose, FetchedAt: screeningMoment,
	}
}

// What is asked for again depends on how far the kept settlements reach, to the hour.
func TestSymbolScreeningRunUseCase_FetchesOnlyTheSettlementsItIsMissing(t *testing.T) {
	fetchStart := screeningPeriodEnd.Add(-180 * screeningDay)
	settlementStart := fetchStart.Add(-24 * time.Hour)
	keptUntil := func(first time.Time, last time.Time) []SymbolScreeningFundingRateSettlement {
		return []SymbolScreeningFundingRateSettlement{
			{Symbol: "LINKUSDT", SettlementTime: first}, {Symbol: "LINKUSDT", SettlementTime: last},
		}
	}
	freshEnough := screeningPeriodEnd.Add(-8 * time.Hour)
	testCases := []struct {
		name              string
		kept              []SymbolScreeningFundingRateSettlement
		isAskedFor        bool
		expectedAskedFrom time.Time
	}{
		{name: "nothing kept asks from the lead-in on", isAskedFor: true, expectedAskedFrom: settlementStart},
		{name: "kept from eight hours into the lead-in until eight hours before the end asks nothing",
			kept: keptUntil(settlementStart.Add(8*time.Hour), freshEnough)},
		{name: "kept until earlier than that asks for what follows the last one",
			kept: keptUntil(settlementStart, freshEnough.Add(-time.Second)), isAskedFor: true,
			expectedAskedFrom: freshEnough.Add(-time.Second)},
		{name: "kept from later in the lead-in asks for everything again",
			kept: keptUntil(settlementStart.Add(8*time.Hour+time.Second), freshEnough), isAskedFor: true,
			expectedAskedFrom: settlementStart},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newSymbolScreeningUnderTest(t, 0)
			run := aQueuedRun()
			run.CandidateCount = 1
			underTest.claimsTheRun(run, "LINKUSDT")
			underTest.runWritesSucceed()
			underTest.scriptTradesEveryTenBars()
			underTest.symbolLookupProxy.EXPECT().LookUpSymbol(mock.Anything, "LINKUSDT").Return(screeningListing("LINKUSDT"), nil).Once()
			underTest.kCandleRepository.EXPECT().ListInRange(mock.Anything, "LINKUSDT", "1d", mock.Anything, mock.Anything).Return(nil, nil).Once()
			underTest.marketDataProxy.EXPECT().FetchAggregatedKCandles(mock.Anything, mock.Anything).
				Return(dailyBars("LINKUSDT", fetchStart.Add(400*screeningDay), 0.01), nil).Once()
			underTest.kCandleRepository.EXPECT().SaveAll(mock.Anything, mock.Anything).Return(nil).Once()
			underTest.settlementRepository.EXPECT().ListInRange(mock.Anything, "LINKUSDT", settlementStart, screeningPeriodEnd).
				Return(testCase.kept, nil).Once()
			if testCase.isAskedFor {
				underTest.fundingRateProxy.EXPECT().
					FetchFundingRateSettlements(mock.Anything, "LINKUSDT", testCase.expectedAskedFrom).Return(nil, nil).Once()
				underTest.settlementRepository.EXPECT().SaveAll(mock.Anything, mock.MatchedBy(func(items []SymbolScreeningFundingRateSettlement) bool { return len(items) == 0 })).Return(nil).Once()
			}

			underTest.startsScreening(t)
			underTest.endingOf(t)

			assert.Equal(t, "passed", underTest.candidateSaved("LINKUSDT").Status)
		})
	}
}

func TestSymbolScreeningRunUseCase_FailsWhatAVanishedReplicaLeftRunning(t *testing.T) {
	testCases := []struct {
		name          string
		failError     error
		cancelError   error
		expectedCount int
		expectedError error
	}{
		{name: "the runs fail together with their unfinished candidates", expectedCount: 2},
		{name: "the runs cannot be failed", failError: errStorageUnavailable, expectedError: errStorageUnavailable},
		{name: "the candidates cannot be cancelled", cancelError: errStorageUnavailable, expectedError: errStorageUnavailable},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newSymbolScreeningUnderTest(t, 0)
			underTest.runRepository.EXPECT().
				FailRunningOutside(mock.Anything, []string{"replica-b"}, "被重新啟動打斷", screeningMoment).
				Return([]uint{3, 5}, testCase.failError).Once()
			if testCase.failError == nil {
				underTest.candidateRepository.EXPECT().CancelUnfinishedOfRuns(mock.Anything, []uint{3, 5}).Return(testCase.cancelError).Once()
			}

			failedCount, err := underTest.runs.FailInterruptedWork(t.Context(), []string{"replica-b"})

			assert.ErrorIs(t, err, testCase.expectedError)
			assert.Equal(t, testCase.expectedCount, failedCount)
		})
	}
}

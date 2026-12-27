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
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// writesDownEveryStep notes every write of the run in the order it lands, and hands the ending on.
func (underTest symbolScreeningUnderTest) writesDownEveryStep(run SymbolScreeningRun, symbols ...string) *[]string {
	steps := &[]string{}
	underTest.runRepository.EXPECT().LockOldestQueued(gomock.Any()).Return(run, true, nil)
	underTest.runRepository.EXPECT().SaveClaim(gomock.Any(), gomock.Any()).Return(nil)
	underTest.marginTierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).
		DoAndReturn(func(context.Context) ([]contractmarketdata.ContractMaintenanceMarginLadderVo, error) {
			*steps = append(*steps, "read the margin ladders")
			return nil, nil
		})
	underTest.candidateRepository.EXPECT().FindByRun(gomock.Any(), screeningRunID).
		DoAndReturn(func(context.Context, uint) ([]SymbolScreeningCandidate, error) {
			*steps = append(*steps, "read the candidates")
			return screeningCandidates(symbols...), nil
		})
	underTest.candidateRepository.EXPECT().Save(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, candidate SymbolScreeningCandidate) error {
			*steps = append(*steps, fmt.Sprintf("%s %s", candidate.Symbol, candidate.Status))
			return nil
		}).AnyTimes()
	underTest.runRepository.EXPECT().UpdateIfRunning(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, written SymbolScreeningRun) (bool, error) {
			*steps = append(*steps, fmt.Sprintf("run %s %d", written.Status, written.ProcessedCandidateCount))
			if written.Status != "running" {
				underTest.runEnded <- written
			}
			return true, nil
		}).AnyTimes()

	return steps
}

func TestSymbolScreeningRunWritesEveryStepInOrder(t *testing.T) {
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

func TestSymbolScreeningRunReplaysWithoutTheMarginLaddersItCannotRead(t *testing.T) {
	logged := &bytes.Buffer{}
	previousOutput := log.Writer()
	log.SetOutput(logged)
	t.Cleanup(func() { log.SetOutput(previousOutput) })
	underTest := newSymbolScreeningUnderTest(t, 0)
	run := aQueuedRun()
	run.CandidateCount = 1
	underTest.marginTierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).Return(nil, errors.New("account locked"))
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
func TestSymbolScreeningRunAsksOnlyForTheBaselineItNeeds(t *testing.T) {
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

func TestSymbolScreeningFetchesOnlyTheCandlesItIsMissing(t *testing.T) {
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
			underTest.symbolLookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "LINKUSDT").Return(screeningListing("LINKUSDT"), nil)
			underTest.kCandleRepository.EXPECT().FindInRange(gomock.Any(), "LINKUSDT", "1d", fetchStart, screeningPeriodEnd).
				Return(testCase.kept, nil)
			underTest.marketDataProxy.EXPECT().FetchAggregatedKCandles(gomock.Any(), kcandle.AggregatedKCandleFetchWindowVo{
				Symbol: "LINKUSDT", Interval: "1d", Step: screeningDay,
				StartTime: allBars[testCase.expectedFetchFrom].OpenTime, EndTime: screeningPeriodEnd.Add(-time.Millisecond),
			}).Return(allBars[testCase.expectedFetchFrom:], nil)
			underTest.kCandleRepository.EXPECT().SaveAll(gomock.Any(), gomock.Len(len(allBars)-testCase.expectedFetchFrom)).Return(nil)
			underTest.settlementRepository.EXPECT().FindInRange(gomock.Any(), "LINKUSDT", gomock.Any(), gomock.Any()).Return(nil, nil)
			underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "LINKUSDT", gomock.Any()).Return(nil, nil)
			underTest.settlementRepository.EXPECT().SaveAll(gomock.Any(), gomock.Len(0)).Return(nil)

			underTest.startsScreening(t)
			underTest.endingOf(t)

			candidate := underTest.candidateSaved("LINKUSDT")
			assert.Equal(t, "passed", candidate.Status)
			assert.Equal(t, 180, *candidate.Findings.HistoryDays)
		})
	}
}

func TestSymbolScreeningKeepsWhatItFetchedWithTheMomentItWasFetched(t *testing.T) {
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
	underTest.symbolLookupProxy.EXPECT().LookUpSymbol(gomock.Any(), "LINKUSDT").Return(tradingsymbol.ContractSymbolListingVo{
		IsListed: true, IsKnownToVenue: true, Specification: screeningSpecification}, nil)
	underTest.kCandleRepository.EXPECT().FindInRange(gomock.Any(), "LINKUSDT", "1d", gomock.Any(), gomock.Any()).Return(nil, nil)
	underTest.marketDataProxy.EXPECT().FetchAggregatedKCandles(gomock.Any(), gomock.Any()).Return(bars, nil)
	keptKCandles := []SymbolScreeningKCandle{}
	underTest.kCandleRepository.EXPECT().SaveAll(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, kCandles []SymbolScreeningKCandle) error {
			keptKCandles = kCandles
			return nil
		})
	underTest.settlementRepository.EXPECT().FindInRange(gomock.Any(), "LINKUSDT", gomock.Any(), gomock.Any()).Return(nil, nil)
	underTest.fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), "LINKUSDT", gomock.Any()).
		Return([]contractmarketdata.ContractFundingRateSettlementVo{
			{Symbol: "LINKUSDT", SettlementTime: settledEarly, FundingRate: decimal.RequireFromString("0.0001")},
			{Symbol: "LINKUSDT", SettlementTime: settledLast, FundingRate: decimal.Zero},
			{Symbol: "LINKUSDT", SettlementTime: screeningPeriodEnd, FundingRate: decimal.Zero},
		}, nil)
	underTest.settlementRepository.EXPECT().SaveAll(gomock.Any(), []SymbolScreeningFundingRateSettlement{
		{Symbol: "LINKUSDT", SettlementTime: settledEarly, FundingRate: decimal.RequireFromString("0.0001"), FetchedAt: screeningMoment},
		{Symbol: "LINKUSDT", SettlementTime: settledLast, FundingRate: decimal.Zero, FetchedAt: screeningMoment},
	}).Return(nil)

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

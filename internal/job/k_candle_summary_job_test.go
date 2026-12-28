package job

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandlesummary"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/replica"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// newSummaryJobUnderTest signals every round, which always starts by reading the spot watchlist.
func newSummaryJobUnderTest(
	t *testing.T, jobLeadershipUseCase *replica.JobLeadershipUseCase, err error,
) seriesJobUnderTest {
	t.Helper()

	rounds := make(chan string, 256)
	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(t)
	tradingSymbolRepository.EXPECT().ListWatched(mock.Anything).RunAndReturn(
		func(context.Context) ([]tradingsymbol.TradingSymbol, error) {
			rounds <- "round"

			return nil, err
		}).Maybe()
	contractTradingSymbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(t)
	contractTradingSymbolRepository.EXPECT().ListWatched(mock.Anything).Return(nil, nil).Maybe()
	now := func() time.Time { return currentTime }

	summaryJob := NewKCandleSummaryJob(
		kcandlesummary.NewKCandleSummaryUseCase(
			kcandle.NewMockKCandleRepository(t), kcandle.NewMockKCandleSummaryDayRepository(t),
			contractkcandle.NewMockContractKCandleRepository(t),
			contractkcandle.NewMockContractKCandleSummaryDayRepository(t),
			tradingSymbolRepository, contractTradingSymbolRepository, now,
			market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}), nil, nil),
		jobLeadershipUseCase, testInterval)
	t.Cleanup(summaryJob.Stop)

	return seriesJobUnderTest{job: summaryJob, rounds: rounds}
}

func TestKCandleSummaryJob_SummaryJobOnDutyRunsARoundOnStartAndAgainAfterAFailedOne(t *testing.T) {
	underTest := newSummaryJobUnderTest(t, onDuty(t), errors.New("watchlist unreadable"))

	underTest.job.Start(t.Context())

	for range 2 {
		select {
		case <-underTest.rounds:
		case <-time.After(2 * time.Second):
			t.Fatal("the summary job stopped running rounds")
		}
	}
}

func TestKCandleSummaryJob_SummaryJobOffDutyRunsNoRound(t *testing.T) {
	duty := newDuty(t, false)
	underTest := newSummaryJobUnderTest(t, duty.application, nil)

	underTest.job.Start(t.Context())
	duty.waitForChecks(t, 3)

	assert.Empty(t, underTest.rounds)
}

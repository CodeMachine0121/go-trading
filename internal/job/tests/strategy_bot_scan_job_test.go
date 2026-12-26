package job_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/indicator"
	"github.com/CodeMachine0121/go-trading/internal/job"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/autoordertest"
	"github.com/CodeMachine0121/go-trading/internal/testsupport/contractorderflowtest"
	"github.com/CodeMachine0121/go-trading/internal/tradingstrategy"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// scanInterval is short so a test sees several turns quickly.
var scanNow = time.Date(2026, 9, 16, 13, 0, 0, 0, time.UTC)

const scanInterval = 20 * time.Millisecond

// newStrategyBotScanJobUnderTest reports each scan as it reaches storage, the only outward sign of a scan.
func newStrategyBotScanJobUnderTest(
	t *testing.T, scans chan<- struct{}, findDueError error,
) *job.StrategyBotScanJob {
	t.Helper()

	return newStrategyBotScanJobScanning(t, func() error {
		select {
		case scans <- struct{}{}:
		default:
		}

		return findDueError
	})
}

// newStrategyBotScanJobScanning calls scan each time a scan reaches storage; what it returns is how the scan ended.
func newStrategyBotScanJobScanning(t *testing.T, scan func() error) *job.StrategyBotScanJob {
	t.Helper()

	mockController := gomock.NewController(t)

	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(scanNow).AnyTimes()

	strategyBotRepository := mocks.NewMockIStrategyBotRepository(mockController)
	// 歷史每一輪都會寫，但寫入成敗不是這些測試關心的事。
	strategyBotRunRecordRepository := mocks.NewMockIStrategyBotRunRecordRepository(mockController)
	strategyBotRunRecordRepository.EXPECT().Append(gomock.Any(), gomock.Any()).Return(1, nil).AnyTimes()
	strategyBotRepository.EXPECT().ClaimDue(gomock.Any(), scanNow, gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(
			_ context.Context, _ time.Time, _ int, _ string, _ time.Time,
		) ([]entities.StrategyBot, error) {
			return []entities.StrategyBot{}, scan()
		}).AnyTimes()

	publishedStrategyScriptRepository := strategyscript.NewMockPublishedStrategyScriptRepository(mockController)
	publishedStrategyScriptRepository.EXPECT().FindOne(gomock.Any(), gomock.Any()).
		Return(strategyscript.PublishedStrategyScript{}, strategyscript.ErrStrategyScriptNotPublished).AnyTimes()

	tradingSymbolRepository := tradingsymbol.NewMockTradingSymbolRepository(mockController)
	tradingSymbolRepository.EXPECT().FindBySymbol(gomock.Any(), gomock.Any()).
		Return(tradingsymbol.TradingSymbol{Market: string(market.MarketCrypto)}, true, nil).AnyTimes()

	kCandleRepository := kcandle.NewMockKCandleRepository(mockController)

	return job.NewStrategyBotScanJob(
		application.NewStrategyBotRunApplication(
			service.NewStrategyBotService(
				strategyBotRepository, strategyBotRunRecordRepository,
				tradingsymbol.NewMockContractTradingSymbolRepository(mockController),
				contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController),
				contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController), nil, autoordertest.NotInvolved(t), nil,
				clockProxy),
			tradingstrategy.NewTradingStrategyService(
				tradingstrategy.NewMockTradingStrategyRepository(mockController)),
			strategyscript.NewStrategyScriptService(
				strategyscript.NewMockStrategyScriptRepository(mockController), publishedStrategyScriptRepository),
			indicator.NewIndicatorCalculationService(
				kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(mockController), tradingSymbolRepository,
				indicator.NewMockIndicatorScriptProxy(mockController), clockProxy.Now,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				1000, nil),
			indicator.NewContractIndicatorCalculationService(
				contractkcandle.NewMockKCandleContractRepository(mockController), contractkcandle.NewMockKCandleContractSummaryDayRepository(mockController),
				contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController),
				contractmarketdata.NewMockContractPositionStatisticRepository(mockController),
				indicator.NewMockContractIndicatorScriptProxy(mockController), contractorderflowtest.NoOrderFlow(t), clockProxy.Now,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				1000, nil),
			kcandle.NewKCandleService(
				kCandleRepository, kcandle.NewMockKCandleSummaryDayRepository(mockController), tradingSymbolRepository, tradingSymbolRepository, clockProxy.Now,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				1000, nil),
			contractkcandle.NewKCandleContractService(
				contractkcandle.NewMockKCandleContractRepository(mockController), contractkcandle.NewMockKCandleContractSummaryDayRepository(mockController),
				tradingsymbol.NewMockContractTradingSymbolRepository(mockController), clockProxy.Now,
				market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}}),
				1000, nil),
			service.NewTradeJournalLinkService(
				user.NewMockOpaqueIdentifierProxy(mockController), nil, nil, "https://app.example.com"),
			clockProxy,
			"replica-under-test",
			4,
			time.Minute,
			0,
		),
		scanInterval)
}

func TestStrategyBotScanJobScansImmediatelyAndThenKeepsScanning(t *testing.T) {
	scans := make(chan struct{}, 8)
	scanJob := newStrategyBotScanJobUnderTest(t, scans, nil)

	scanJob.Start(t.Context())
	t.Cleanup(scanJob.Stop)

	requireScanWithin(t, scans, "the first scan")
	requireScanWithin(t, scans, "the scan after the first interval")
}

func TestStrategyBotScanJobKeepsGoingAfterAScanThatFailed(t *testing.T) {
	scans := make(chan struct{}, 8)
	scanJob := newStrategyBotScanJobUnderTest(t, scans, assert.AnError)

	scanJob.Start(t.Context())
	t.Cleanup(scanJob.Stop)

	requireScanWithin(t, scans, "the first scan")
	// One unreachable database must not switch off every bot.
	requireScanWithin(t, scans, "the scan after the failure")
}

func TestStrategyBotScanJobStopsScanningWhenStopped(t *testing.T) {
	scans := make(chan struct{}, 8)
	scanJob := newStrategyBotScanJobUnderTest(t, scans, nil)

	scanJob.Start(t.Context())
	requireScanWithin(t, scans, "the first scan")

	scanJob.Stop()
	// Stop must be idempotent, since a second channel close would panic.
	scanJob.Stop()

	drainScans(scans)
	assert.Never(t, func() bool { return len(scans) > 0 }, 80*time.Millisecond, 10*time.Millisecond)
}

func TestStrategyBotScanJobStopsScanningWhenTheContextIsDone(t *testing.T) {
	scans := make(chan struct{}, 8)
	scanJob := newStrategyBotScanJobUnderTest(t, scans, nil)

	executionContext, endExecution := context.WithCancel(t.Context())
	scanJob.Start(executionContext)
	requireScanWithin(t, scans, "the first scan")

	endExecution()
	t.Cleanup(scanJob.Stop)

	drainScans(scans)
	assert.Never(t, func() bool { return len(scans) > 0 }, 80*time.Millisecond, 10*time.Millisecond)
}

func requireScanWithin(t *testing.T, scans <-chan struct{}, what string) {
	t.Helper()

	select {
	case <-scans:
	case <-time.After(time.Second):
		require.Fail(t, "timed out waiting for "+what)
	}
}

func drainScans(scans chan struct{}) {
	for {
		select {
		case <-scans:
		default:
			return
		}
	}
}

func TestStrategyBotScanJobScansWhenThereAreBotsToRun(t *testing.T) {
	scans := make(chan struct{}, 8)
	scanJob := newStrategyBotScanJobUnderTest(t, scans, nil)

	scanJob.Start(t.Context())
	t.Cleanup(scanJob.Stop)

	requireScanWithin(t, scans, "the first scan")
	requireScanWithin(t, scans, "the second scan")
	requireScanWithin(t, scans, "the third scan")
}

// Whether a waiting turn or the stop is seen first is chance, so each case is played many times.
func TestStrategyBotScanJobDropsTheTurnThatCameDueBeforeTheStop(t *testing.T) {
	testCases := []struct {
		name string
		stop func(scanJob *job.StrategyBotScanJob, endExecution context.CancelFunc)
	}{
		{name: "stopped", stop: func(scanJob *job.StrategyBotScanJob, _ context.CancelFunc) { scanJob.Stop() }},
		{name: "its context ended", stop: func(_ *job.StrategyBotScanJob, endExecution context.CancelFunc) { endExecution() }},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			for range 30 {
				synctest.Test(t, func(t *testing.T) {
					scanCount := 0
					finishScan := make(chan struct{})
					scanJob := newStrategyBotScanJobScanning(t, func() error {
						scanCount++
						<-finishScan

						return nil
					})
					executionContext, endExecution := context.WithCancel(t.Context())
					defer endExecution()

					scanJob.Start(executionContext)
					// The next turn comes due while the first scan is still running.
					time.Sleep(2 * scanInterval)
					testCase.stop(scanJob, endExecution)
					close(finishScan)
					<-scanJob.Finished()

					assert.Equal(t, 1, scanCount)
				})
			}
		})
	}
}

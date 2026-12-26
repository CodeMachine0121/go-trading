package job_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/job"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

type startableJob interface {
	Start(executionContext context.Context)
	Stop()
}

// seriesJobUnderTest runs a job over the real application and service, signalling each round that reads the watchlist.
type seriesJobUnderTest struct {
	job    startableJob
	rounds chan string
}

func watchlistSignalling(
	mockController *gomock.Controller, rounds chan string, watchlistError error,
) *tradingsymbol.MockContractTradingSymbolRepository {
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	watched := []tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT", IsWatched: true}}
	symbolRepository.EXPECT().FindWatched(gomock.Any()).DoAndReturn(
		func(context.Context) ([]tradingsymbol.ContractTradingSymbol, error) {
			rounds <- "round"
			if watchlistError != nil {
				return nil, watchlistError
			}

			return watched, nil
		}).AnyTimes()
	symbolRepository.EXPECT().FindAll(gomock.Any()).DoAndReturn(
		func(context.Context) ([]tradingsymbol.ContractTradingSymbol, error) {
			rounds <- "round"
			if watchlistError != nil {
				return nil, watchlistError
			}

			return watched, nil
		}).AnyTimes()

	return symbolRepository
}

func newFundingRateJobUnderTest(
	t *testing.T, jobLeadershipApplication *application.JobLeadershipApplication, venueError error, watchlistError error) seriesJobUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	rounds := make(chan string, 256)
	settlementRepository := contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController)
	fundingRateProxy := contractmarketdata.NewMockContractFundingRateProxy(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()
	settlementRepository.EXPECT().FindLatest(gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractFundingRateSettlement{}, false, nil).AnyTimes()
	// One refused settlement guarantees something to log.
	fundingRateProxy.EXPECT().FetchFundingRateSettlements(gomock.Any(), gomock.Any(), gomock.Any()).Return(
		[]contractmarketdata.ContractFundingRateSettlementVo{{
			Symbol: "BTCUSDT", SettlementTime: currentTime.Add(-time.Hour),
			FundingRate: decimal.RequireFromString("0.0001"),
			MarkPrice:   decimal.NewNullDecimal(decimal.Zero),
		}}, venueError).AnyTimes()
	settlementRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()

	fundingRateJob := job.NewContractFundingRateIngestionJob(
		contractmarketdata.NewContractFundingRateApplication(contractmarketdata.NewContractFundingRateService(
			settlementRepository, watchlistSignalling(mockController, rounds, watchlistError),
			fundingRateProxy, clockProxy.Now, 1000)),
		jobLeadershipApplication, testInterval)
	t.Cleanup(fundingRateJob.Stop)

	return seriesJobUnderTest{job: fundingRateJob, rounds: rounds}
}

func newPositionStatisticJobUnderTest(
	t *testing.T, jobLeadershipApplication *application.JobLeadershipApplication, venueError error) seriesJobUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	rounds := make(chan string, 256)
	statisticRepository := contractmarketdata.NewMockContractPositionStatisticRepository(mockController)
	statisticProxy := contractmarketdata.NewMockContractPositionStatisticProxy(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()
	statisticRepository.EXPECT().FindLatest(gomock.Any(), gomock.Any()).
		Return(contractmarketdata.ContractPositionStatistic{}, false, nil).AnyTimes()
	statisticProxy.EXPECT().FetchPositionStatistics(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(nil, venueError).AnyTimes()
	statisticRepository.EXPECT().SaveAllIfAbsent(gomock.Any(), gomock.Any()).Return(0, nil).AnyTimes()

	positionStatisticJob := job.NewContractPositionStatisticIngestionJob(
		contractmarketdata.NewContractPositionStatisticApplication(contractmarketdata.NewContractPositionStatisticService(
			statisticRepository, watchlistSignalling(mockController, rounds, nil),
			statisticProxy, contractmarketdata.NewMockContractPositionStatisticArchiveProxy(mockController), clockProxy.Now, 1000)),
		jobLeadershipApplication, testInterval)
	t.Cleanup(positionStatisticJob.Stop)

	return seriesJobUnderTest{job: positionStatisticJob, rounds: rounds}
}

func newSpecificationRefreshJobUnderTest(
	t *testing.T, jobLeadershipApplication *application.JobLeadershipApplication, catalogueError error) seriesJobUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	rounds := make(chan string, 256)
	lookupProxy := tradingsymbol.NewMockContractSymbolLookupProxy(mockController)
	lookupProxy.EXPECT().FetchTradingSpecifications(gomock.Any()).
		Return([]tradingsymbol.ContractTradingSpecificationVo{}, catalogueError).AnyTimes()

	refreshJob := job.NewContractTradingSpecificationRefreshJob(
		tradingsymbol.NewContractTradingSymbolApplication(
			tradingsymbol.NewContractTradingSymbolService(
				watchlistSignalling(mockController, rounds, nil),
				tradingsymbol.NewMockContractKCandleSymbolLister(mockController), lookupProxy,
				func() time.Time { return currentTime })),
		jobLeadershipApplication, testInterval)
	t.Cleanup(refreshJob.Stop)

	return seriesJobUnderTest{job: refreshJob, rounds: rounds}
}

func everySeriesJob(t *testing.T) map[string]func() seriesJobUnderTest {
	return map[string]func() seriesJobUnderTest{
		"資金費率":   func() seriesJobUnderTest { return newFundingRateJobUnderTest(t, onDuty(t), nil, nil) },
		"持倉統計":   func() seriesJobUnderTest { return newPositionStatisticJobUnderTest(t, onDuty(t), nil) },
		"交易規格刷新": func() seriesJobUnderTest { return newSpecificationRefreshJobUnderTest(t, onDuty(t), nil) },
	}
}

func TestEverySeriesJobRunsARoundOnStartAndThenEveryInterval(t *testing.T) {
	for name, build := range everySeriesJob(t) {
		t.Run(name, func(t *testing.T) {
			underTest := build()

			underTest.job.Start(t.Context())

			assert.Equal(t, "round", nextFrom(t, underTest.rounds))
			assert.Equal(t, "round", nextFrom(t, underTest.rounds))
			assert.Equal(t, "round", nextFrom(t, underTest.rounds))
		})
	}
}

func TestEverySeriesJobRunsTheStartRoundBeforeTheFirstTick(t *testing.T) {
	underTest := newFundingRateJobUnderTest(t, onDuty(t), nil, nil)
	started := time.Now()

	underTest.job.Start(t.Context())

	require.Equal(t, "round", nextFrom(t, underTest.rounds))
	assert.Less(t, time.Since(started), testInterval, "啟動那一輪不該等第一個間隔")
}

func TestAStoppedSeriesJobRunsNoFurtherRounds(t *testing.T) {
	for name, build := range everySeriesJob(t) {
		t.Run(name, func(t *testing.T) {
			underTest := build()
			underTest.job.Start(t.Context())
			require.Equal(t, "round", nextFrom(t, underTest.rounds))

			underTest.job.Stop()
			underTest.job.Stop()
			time.Sleep(5 * testInterval)
			drainedRounds := len(underTest.rounds)
			time.Sleep(5 * testInterval)

			assert.Equal(t, drainedRounds, len(underTest.rounds), "停下來之後不該再多跑任何一輪")
		})
	}
}

func TestASeriesJobWhoseContextIsDoneRunsNoFurtherRounds(t *testing.T) {
	underTest := newPositionStatisticJobUnderTest(t, onDuty(t), nil)
	abandonedContext, abandon := context.WithCancel(t.Context())

	underTest.job.Start(abandonedContext)
	require.Equal(t, "round", nextFrom(t, underTest.rounds))
	abandon()
	time.Sleep(5 * testInterval)
	drainedRounds := len(underTest.rounds)
	time.Sleep(5 * testInterval)

	assert.Equal(t, drainedRounds, len(underTest.rounds))
}

func TestTheSeriesJobsWriteDownWhatWentWrongWithoutStopping(t *testing.T) {
	testCases := []struct {
		name     string
		build    func(t *testing.T) seriesJobUnderTest
		recorded string
	}{
		{name: "資金費率來源不答話", build: func(t *testing.T) seriesJobUnderTest {
			return newFundingRateJobUnderTest(t, onDuty(t), errors.New("funding venue unreachable"), nil)
		}, recorded: "contract funding rate round got no answer for BTCUSDT: funding venue unreachable"},
		{name: "資金費率有一筆不合規則", build: func(t *testing.T) seriesJobUnderTest {
			return newFundingRateJobUnderTest(t, onDuty(t), nil, nil)
		}, recorded: "contract funding rate round skipped BTCUSDT"},
		{name: "資金費率讀不到名單", build: func(t *testing.T) seriesJobUnderTest {
			return newFundingRateJobUnderTest(t, onDuty(t), nil, errors.New("watchlist unreadable"))
		}, recorded: "contract funding rate round did not run: watchlist unreadable"},
		{name: "持倉統計來源不答話", build: func(t *testing.T) seriesJobUnderTest {
			return newPositionStatisticJobUnderTest(t, onDuty(t), errors.New("statistics venue unreachable"))
		}, recorded: "contract position statistic round got no answer for BTCUSDT: statistics venue unreachable"},
		{name: "交易規格來源不答話", build: func(t *testing.T) seriesJobUnderTest {
			return newSpecificationRefreshJobUnderTest(t, onDuty(t), errors.New("catalogue unreachable"))
		}, recorded: "contract trading specification refresh did not run"},
		{name: "交易規格刷新完成", build: func(t *testing.T) seriesJobUnderTest {
			return newSpecificationRefreshJobUnderTest(t, onDuty(t), nil)
		}, recorded: "contract trading specification refresh updated 0 contracts"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorded := captureRecords(t)
			underTest := testCase.build(t)

			underTest.job.Start(t.Context())

			recorded.waitFor(t, testCase.recorded)
			// A second round proves the first failure did not end the job.
			require.Equal(t, "round", nextFrom(t, underTest.rounds))
			require.Equal(t, "round", nextFrom(t, underTest.rounds))
		})
	}
}

// fundingRateJobWithASlowRound holds each round until released, so a stop can land mid-round.
func fundingRateJobWithASlowRound(t *testing.T) (startableJob, chan string, chan struct{}) {
	t.Helper()

	mockController := gomock.NewController(t)
	rounds := make(chan string, 256)
	release := make(chan struct{})
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	symbolRepository.EXPECT().FindWatched(gomock.Any()).DoAndReturn(
		func(context.Context) ([]tradingsymbol.ContractTradingSymbol, error) {
			rounds <- "round"
			<-release

			return []tradingsymbol.ContractTradingSymbol{}, nil
		}).AnyTimes()
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()

	fundingRateJob := job.NewContractFundingRateIngestionJob(
		contractmarketdata.NewContractFundingRateApplication(contractmarketdata.NewContractFundingRateService(
			contractmarketdata.NewMockContractFundingRateSettlementRepository(mockController), symbolRepository,
			contractmarketdata.NewMockContractFundingRateProxy(mockController), clockProxy.Now, 1000)),
		onDuty(t), testInterval)

	return fundingRateJob, rounds, release
}

func TestASeriesJobStoppedDuringALongRoundRunsNoRoundAfterIt(t *testing.T) {
	// A tick piles up behind the running round, so on release the tick and stop race in select; repetition covers both outcomes.
	stoppings := []struct {
		name string
		stop func(job startableJob, abandon context.CancelFunc)
	}{
		{name: "Stop", stop: func(stoppedJob startableJob, _ context.CancelFunc) { stoppedJob.Stop() }},
		{name: "context", stop: func(_ startableJob, abandon context.CancelFunc) { abandon() }},
	}

	for _, stopping := range stoppings {
		t.Run(stopping.name, func(t *testing.T) {
			for range 20 {
				slowJob, rounds, release := fundingRateJobWithASlowRound(t)
				jobContext, abandon := context.WithCancel(t.Context())
				slowJob.Start(jobContext)
				require.Equal(t, "round", nextFrom(t, rounds))
				release <- struct{}{}
				require.Equal(t, "round", nextFrom(t, rounds))

				stopping.stop(slowJob, abandon)
				time.Sleep(3 * testInterval)
				close(release)
				time.Sleep(3 * testInterval)

				assert.Empty(t, rounds, "停下來之後不該再多跑任何一輪")
				slowJob.Stop()
				abandon()
			}
		})
	}
}

func newMarginTierRefreshJobUnderTest(
	t *testing.T, jobLeadershipApplication *application.JobLeadershipApplication, fetchError error, ladders []contractmarketdata.ContractMaintenanceMarginLadderVo) seriesJobUnderTest {
	t.Helper()

	mockController := gomock.NewController(t)
	rounds := make(chan string, 256)
	tierProxy := contractmarketdata.NewMockContractMaintenanceMarginTierProxy(mockController)
	tierRepository := contractmarketdata.NewMockContractMaintenanceMarginTierRepository(mockController)
	clockProxy := mocks.NewMockIClockProxy(mockController)
	clockProxy.EXPECT().Now().Return(currentTime).AnyTimes()
	tierProxy.EXPECT().FetchMaintenanceMarginLadders(gomock.Any()).DoAndReturn(
		func(context.Context) ([]contractmarketdata.ContractMaintenanceMarginLadderVo, error) {
			rounds <- "round"

			return ladders, fetchError
		}).AnyTimes()
	symbolRepository := tradingsymbol.NewMockContractTradingSymbolRepository(mockController)
	symbolRepository.EXPECT().FindAll(gomock.Any()).
		Return([]tradingsymbol.ContractTradingSymbol{{Symbol: "BTCUSDT"}}, nil).AnyTimes()
	tierRepository.EXPECT().ReplaceLadders(gomock.Any(), gomock.Any()).Return(nil).AnyTimes()

	refreshJob := job.NewContractMaintenanceMarginTierRefreshJob(
		contractmarketdata.NewContractMaintenanceMarginTierApplication(contractmarketdata.NewContractMaintenanceMarginTierService(
			tierRepository, symbolRepository, tierProxy, clockProxy.Now)),
		jobLeadershipApplication, testInterval)
	t.Cleanup(refreshJob.Stop)

	return seriesJobUnderTest{job: refreshJob, rounds: rounds}
}

func TestTheMaintenanceMarginJobRefreshesOnStartAndEveryIntervalAndSaysWhatHappened(t *testing.T) {
	sensibleTier := contractmarketdata.ContractMaintenanceMarginTierVo{
		Tier: 1, NotionalFloor: decimal.Zero, NotionalCap: decimal.RequireFromString("50000"),
		MaintenanceMarginRate: decimal.RequireFromString("0.004"), MaximumLeverage: 125,
	}
	testCases := []struct {
		name       string
		fetchError error
		ladders    []contractmarketdata.ContractMaintenanceMarginLadderVo
		recorded   string
	}{
		{name: "更新完成", ladders: []contractmarketdata.ContractMaintenanceMarginLadderVo{
			{Symbol: "BTCUSDT", Tiers: []contractmarketdata.ContractMaintenanceMarginTierVo{sensibleTier}}},
			recorded: "contract maintenance margin refresh updated 1 contracts"},
		{name: "一個標的說不通", ladders: []contractmarketdata.ContractMaintenanceMarginLadderVo{{Symbol: "BTCUSDT"}},
			recorded: "contract maintenance margin refresh kept BTCUSDT as it was"},
		{name: "金鑰被拒", fetchError: contractmarketdata.ErrContractAccountCredentialsRefused,
			recorded: "contract maintenance margin refresh did not run"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recorded := captureRecords(t)
			underTest := newMarginTierRefreshJobUnderTest(t, onDuty(t), testCase.fetchError, testCase.ladders)

			underTest.job.Start(t.Context())

			recorded.waitFor(t, testCase.recorded)
			require.Equal(t, "round", nextFrom(t, underTest.rounds))
			require.Equal(t, "round", nextFrom(t, underTest.rounds))
		})
	}
}

func TestEverySeriesJobDoesNothingWhileThisReplicaIsOffDuty(t *testing.T) {
	builders := map[string]func(*application.JobLeadershipApplication) seriesJobUnderTest{
		"資金費率": func(duty *application.JobLeadershipApplication) seriesJobUnderTest {
			return newFundingRateJobUnderTest(t, duty, nil, nil)
		},
		"持倉統計": func(duty *application.JobLeadershipApplication) seriesJobUnderTest {
			return newPositionStatisticJobUnderTest(t, duty, nil)
		},
		"交易規格刷新": func(duty *application.JobLeadershipApplication) seriesJobUnderTest {
			return newSpecificationRefreshJobUnderTest(t, duty, nil)
		},
		"維持保證金分級": func(duty *application.JobLeadershipApplication) seriesJobUnderTest {
			return newMarginTierRefreshJobUnderTest(t, duty, nil, nil)
		},
	}

	for name, build := range builders {
		t.Run(name, func(t *testing.T) {
			duty := newDuty(t, false)
			underTest := build(duty.application)

			underTest.job.Start(t.Context())
			duty.waitForChecks(t, 3)

			assert.Empty(t, underTest.rounds)
		})
	}
}

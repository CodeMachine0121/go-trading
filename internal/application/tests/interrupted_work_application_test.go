package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/domain/interface/mocks"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/service"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const thisSweepingReplica = "replica-this"

var sweptAt = time.Date(2026, 10, 3, 8, 0, 0, 0, time.UTC)

type interruptedWorkUnderTest struct {
	interruptedWorkApplication    *application.InterruptedWorkApplication
	replicaHeartbeatRepository    *mocks.MockIReplicaHeartbeatRepository
	conversationRepository        *mocks.MockIConversationRepository
	historySyncRunRepository      *kcandle.MockKCandleHistorySyncRunRepository
	contractHistorySyncRepository *contractkcandle.MockKCandleContractHistorySyncRunRepository
	backtestRunRepository         *backtest.MockBacktestRunRepository
	screeningRunRepository        *symbolscreening.MockSymbolScreeningRunRepository
	screeningCandidateRepository  *symbolscreening.MockSymbolScreeningCandidateRepository
}

func newInterruptedWorkUnderTest(t *testing.T) interruptedWorkUnderTest {
	controller := gomock.NewController(t)
	replicaHeartbeatRepository := mocks.NewMockIReplicaHeartbeatRepository(controller)
	conversationRepository := mocks.NewMockIConversationRepository(controller)
	historySyncRunRepository := kcandle.NewMockKCandleHistorySyncRunRepository(controller)
	contractHistorySyncRepository := contractkcandle.NewMockKCandleContractHistorySyncRunRepository(controller)
	backtestRunRepository := backtest.NewMockBacktestRunRepository(controller)
	screeningRunRepository := symbolscreening.NewMockSymbolScreeningRunRepository(controller)
	screeningCandidateRepository := symbolscreening.NewMockSymbolScreeningCandidateRepository(controller)
	screeningTransactionRepository := symbolscreening.NewMockTransactionRepository(controller)
	screeningTransactionRepository.EXPECT().Atomically(gomock.Any(), gomock.Any()).
		DoAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).AnyTimes()
	clockProxy := mocks.NewMockIClockProxy(controller)
	clockProxy.EXPECT().Now().Return(sweptAt).AnyTimes()
	catalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	return interruptedWorkUnderTest{
		interruptedWorkApplication: application.NewInterruptedWorkApplication(
			service.NewReplicaPresenceService(replicaHeartbeatRepository, clockProxy, thisSweepingReplica, 10*time.Second),
			service.NewAssistantConversationService(conversationRepository, mocks.NewMockIAssistantProxy(controller),
				[]domaininterface.IAssistantQuery{}, clockProxy.Now, 20, 8, 300000, 2000, thisSweepingReplica),
			kcandle.NewKCandleIngestionService(kcandle.NewMockKCandleRepository(controller), historySyncRunRepository,
				tradingsymbol.NewMockTradingSymbolRepository(controller), kcandle.NewMockMarketDataProxy(controller), clockProxy.Now, clockProxy.Sleep,
				catalog, 5, 24*time.Hour, 2, thisSweepingReplica),
			contractkcandle.NewContractKCandleIngestionService(contractkcandle.NewMockKCandleContractRepository(controller),
				contractHistorySyncRepository, tradingsymbol.NewMockContractTradingSymbolRepository(controller),
				contractkcandle.NewMockContractMarketDataProxy(controller), clockProxy.Now, clockProxy.Sleep, catalog, 5, 24*time.Hour, nil, 2,
				thisSweepingReplica),
			backtest.NewBacktestRunService(
				backtestRunRepository, backtest.NewMockBacktestRunResultRepository(controller),
				backtest.NewMockTransactionRepository(controller), clockProxy.Now, clockProxy.Sleep, nil, nil, nil,
				nil, nil, backtest.NewBacktestRunAdmissionDomain(3), thisSweepingReplica, 30*time.Minute, 0, 100, time.Minute),
			symbolscreening.NewSymbolScreeningRunService(screeningRunRepository, screeningCandidateRepository,
				screeningTransactionRepository, clockProxy.Now, clockProxy.Sleep, nil, nil, thisSweepingReplica, 20,
				2*time.Hour, 200)),
		replicaHeartbeatRepository:    replicaHeartbeatRepository,
		conversationRepository:        conversationRepository,
		historySyncRunRepository:      historySyncRunRepository,
		contractHistorySyncRepository: contractHistorySyncRepository,
		backtestRunRepository:         backtestRunRepository,
		screeningRunRepository:        screeningRunRepository,
		screeningCandidateRepository:  screeningCandidateRepository,
	}
}

// expectSweptOutside expects every kind of work swept, sparing exactly liveReplicaNames.
func (underTest interruptedWorkUnderTest) expectSweptOutside(liveReplicaNames []string) {
	underTest.conversationRepository.EXPECT().
		FailRunningTurnsOutside(gomock.Any(), liveReplicaNames, gomock.Any()).Return(1, nil)
	underTest.historySyncRunRepository.EXPECT().
		FailRunningOutside(gomock.Any(), liveReplicaNames, gomock.Any(), sweptAt).Return(2, nil)
	underTest.contractHistorySyncRepository.EXPECT().
		FailRunningOutside(gomock.Any(), liveReplicaNames, gomock.Any(), sweptAt).Return(3, nil)
	underTest.backtestRunRepository.EXPECT().
		FailRunningOutside(gomock.Any(), liveReplicaNames, "被重新啟動打斷", sweptAt).Return(4, nil)
	underTest.screeningRunRepository.EXPECT().
		FailRunningOutside(gomock.Any(), liveReplicaNames, "被重新啟動打斷", sweptAt).Return([]uint{11, 12, 13, 14, 15}, nil)
	underTest.screeningCandidateRepository.EXPECT().
		CancelUnfinishedOfRuns(gomock.Any(), []uint{11, 12, 13, 14, 15}).Return(nil)
}

func TestInterruptedWorkApplicationAtStartupSparesOnlyOtherLiveReplicas(t *testing.T) {
	underTest := newInterruptedWorkUnderTest(t)
	// Three missed beats of ten seconds make a replica gone; this one is left out of the spared list.
	underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(gomock.Any(), sweptAt.Add(-30*time.Second)).
		Return([]string{"replica-other", thisSweepingReplica}, nil)
	underTest.expectSweptOutside([]string{"replica-other"})

	interrupted, sweepError := underTest.interruptedWorkApplication.FailWorkLeftByLastRun(t.Context())

	require.NoError(t, sweepError)
	assert.Equal(t, dto.InterruptedWorkDto{
		Answers: 1, HistorySyncs: 2, ContractHistorySyncs: 3, BacktestRuns: 4, SymbolScreeningRuns: 5,
	}, interrupted)
}

func TestInterruptedWorkApplicationWhileServingSparesThisReplicaToo(t *testing.T) {
	underTest := newInterruptedWorkUnderTest(t)
	underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(gomock.Any(), gomock.Any()).
		Return([]string{"replica-other"}, nil)
	underTest.expectSweptOutside([]string{"replica-other", thisSweepingReplica})

	_, sweepError := underTest.interruptedWorkApplication.FailWorkOfVanishedReplicas(t.Context())

	require.NoError(t, sweepError)
}

func TestInterruptedWorkApplicationSweepsNothingWhenItCannotTellWhoIsAlive(t *testing.T) {
	underTest := newInterruptedWorkUnderTest(t)
	underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(gomock.Any(), gomock.Any()).
		Return(nil, errors.New("storage unavailable"))
	// No sweep expectations: not knowing who is alive must never fail someone's work in flight.

	_, startupError := underTest.interruptedWorkApplication.FailWorkLeftByLastRun(t.Context())
	underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(gomock.Any(), gomock.Any()).
		Return(nil, errors.New("storage unavailable"))
	_, servingError := underTest.interruptedWorkApplication.FailWorkOfVanishedReplicas(t.Context())

	assert.Error(t, startupError)
	assert.Error(t, servingError)
}

func TestInterruptedWorkApplicationStopsAtTheFirstSweepThatFails(t *testing.T) {
	testCases := []struct {
		name     string
		arrange  func(underTest interruptedWorkUnderTest)
		expected dto.InterruptedWorkDto
	}{
		{
			name: "answers could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(0, errors.New("storage unavailable"))
			},
			expected: dto.InterruptedWorkDto{},
		},
		{
			name: "history syncs could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(1, nil)
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(0, errors.New("storage unavailable"))
			},
			expected: dto.InterruptedWorkDto{Answers: 1},
		},
		{
			name: "contract history syncs could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(1, nil)
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(2, nil)
				underTest.contractHistorySyncRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(0, errors.New("storage unavailable"))
			},
			expected: dto.InterruptedWorkDto{Answers: 1, HistorySyncs: 2},
		},
		{
			name: "backtest runs could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(1, nil)
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(2, nil)
				underTest.contractHistorySyncRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(3, nil)
				underTest.backtestRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(0, errors.New("storage unavailable"))
			},
			expected: dto.InterruptedWorkDto{Answers: 1, HistorySyncs: 2, ContractHistorySyncs: 3},
		},
		{
			name: "symbol screening runs could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(1, nil)
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(2, nil)
				underTest.contractHistorySyncRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(3, nil)
				underTest.backtestRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(4, nil)
				underTest.screeningRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(nil, errors.New("storage unavailable"))
			},
			expected: dto.InterruptedWorkDto{Answers: 1, HistorySyncs: 2, ContractHistorySyncs: 3, BacktestRuns: 4},
		},
		{
			name: "the unfinished candidates of swept symbol screening runs could not be cancelled",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(gomock.Any(), gomock.Any(), gomock.Any()).
					Return(1, nil)
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(2, nil)
				underTest.contractHistorySyncRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(3, nil)
				underTest.backtestRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(4, nil)
				underTest.screeningRunRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return([]uint{11}, nil)
				underTest.screeningCandidateRepository.EXPECT().CancelUnfinishedOfRuns(gomock.Any(), []uint{11}).
					Return(errors.New("storage unavailable"))
			},
			expected: dto.InterruptedWorkDto{Answers: 1, HistorySyncs: 2, ContractHistorySyncs: 3, BacktestRuns: 4},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newInterruptedWorkUnderTest(t)
			underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(gomock.Any(), gomock.Any()).Return(nil, nil)
			testCase.arrange(underTest)

			interrupted, sweepError := underTest.interruptedWorkApplication.FailWorkOfVanishedReplicas(t.Context())

			assert.Error(t, sweepError)
			assert.Equal(t, testCase.expected, interrupted)
		})
	}
}

func TestInterruptedWorkApplicationBeatsUnderThisReplicasName(t *testing.T) {
	underTest := newInterruptedWorkUnderTest(t)
	underTest.replicaHeartbeatRepository.EXPECT().Beat(gomock.Any(), thisSweepingReplica, sweptAt).Return(nil)

	require.NoError(t, underTest.interruptedWorkApplication.BeatHeartbeat(t.Context()))
}

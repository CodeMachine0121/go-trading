package replica_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/CodeMachine0121/go-trading/internal/assistant"
	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/market"
	"github.com/CodeMachine0121/go-trading/internal/replica"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
	"github.com/CodeMachine0121/go-trading/internal/testsupport"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

const thisSweepingReplica = "replica-this"

var sweptAt = time.Date(2026, 10, 3, 8, 0, 0, 0, time.UTC)

type interruptedWorkUnderTest struct {
	interruptedWorkUseCase        *replica.InterruptedWorkUseCase
	replicaHeartbeatRepository    *replica.MockReplicaHeartbeatRepository
	conversationRepository        *assistant.MockConversationRepository
	historySyncRunRepository      *kcandle.MockKCandleHistorySyncRunRepository
	contractHistorySyncRepository *contractkcandle.MockKCandleContractHistorySyncRunRepository
	backtestRunRepository         *backtest.MockBacktestRunRepository
	screeningRunRepository        *symbolscreening.MockSymbolScreeningRunRepository
	screeningCandidateRepository  *symbolscreening.MockSymbolScreeningCandidateRepository
}

func newInterruptedWorkUnderTest(t *testing.T) interruptedWorkUnderTest {
	controller := gomock.NewController(t)
	replicaHeartbeatRepository := replica.NewMockReplicaHeartbeatRepository(t)
	conversationRepository := assistant.NewMockConversationRepository(t)
	historySyncRunRepository := kcandle.NewMockKCandleHistorySyncRunRepository(t)
	contractHistorySyncRepository := contractkcandle.NewMockKCandleContractHistorySyncRunRepository(controller)
	backtestRunRepository := backtest.NewMockBacktestRunRepository(t)
	screeningRunRepository := symbolscreening.NewMockSymbolScreeningRunRepository(t)
	screeningCandidateRepository := symbolscreening.NewMockSymbolScreeningCandidateRepository(t)
	screeningTransactionRepository := symbolscreening.NewMockTransactionRepository(t)
	screeningTransactionRepository.EXPECT().Atomically(mock.Anything, mock.Anything).
		RunAndReturn(func(executionContext context.Context, work func(context.Context) error) error {
			return work(executionContext)
		}).Maybe()
	now := func() time.Time { return sweptAt }
	catalog := market.NewMarketCatalogDomain(map[market.MarketVo]market.MarketRulesVo{market.MarketCrypto: {}})

	return interruptedWorkUnderTest{
		interruptedWorkUseCase: replica.NewInterruptedWorkUseCase(
			replica.NewReplicaPresenceUseCase(replicaHeartbeatRepository, now, thisSweepingReplica, 10*time.Second),
			assistant.NewAssistantConversationUseCase(conversationRepository, assistant.NewMockAssistantProxy(t),
				[]assistant.IAssistantQuery{}, now, 20, 8, 300000, 2000, thisSweepingReplica),
			kcandle.NewKCandleIngestionUseCase(kcandle.NewMockKCandleRepository(t), historySyncRunRepository,
				tradingsymbol.NewMockTradingSymbolRepository(t), kcandle.NewMockMarketDataProxy(t), now, testsupport.NeverSleeps(t),
				catalog, 5, 24*time.Hour, 2, thisSweepingReplica),
			contractkcandle.NewContractKCandleIngestionUseCase(contractkcandle.NewMockKCandleContractRepository(controller),
				contractHistorySyncRepository, tradingsymbol.NewMockContractTradingSymbolRepository(t),
				contractkcandle.NewMockContractMarketDataProxy(controller), now, testsupport.NeverSleeps(t), catalog, 5, 24*time.Hour, nil, 2,
				thisSweepingReplica),
			backtest.NewBacktestRunUseCase(
				backtestRunRepository, backtest.NewMockBacktestRunResultRepository(t), backtest.NewMockTransactionRepository(t), now, testsupport.NeverSleeps(t),
				nil, nil, nil, nil, nil,
				backtest.NewBacktestRunAdmissionDomain(3), backtest.BacktestRunSettingsDto{
					ReplicaName: thisSweepingReplica, TimeAllowance: 30 * time.Minute, ProgressWriteEveryBars: 100,
					StatusCheckInterval: time.Minute,
				}),
			symbolscreening.NewSymbolScreeningRunUseCase(screeningRunRepository, screeningCandidateRepository,
				screeningTransactionRepository, now, testsupport.NeverSleeps(t), nil, nil, nil,
				symbolscreening.SymbolScreeningRunSettingsDto{
					ReplicaName: thisSweepingReplica, MaximumCandidateCount: 20, TimeAllowance: 2 * time.Hour,
					DefaultWarmupBarCount: 200,
				})),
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
		FailRunningTurnsOutside(mock.Anything, liveReplicaNames, mock.Anything).Return(1, nil).Once()
	underTest.historySyncRunRepository.EXPECT().
		FailRunningOutside(mock.Anything, liveReplicaNames, mock.Anything, sweptAt).Return(2, nil).Once()
	underTest.contractHistorySyncRepository.EXPECT().
		FailRunningOutside(gomock.Any(), liveReplicaNames, gomock.Any(), sweptAt).Return(3, nil)
	underTest.backtestRunRepository.EXPECT().
		FailRunningOutside(mock.Anything, liveReplicaNames, "被重新啟動打斷", sweptAt).Return(4, nil).Once()
	underTest.screeningRunRepository.EXPECT().
		FailRunningOutside(mock.Anything, liveReplicaNames, "被重新啟動打斷", sweptAt).Return([]uint{11, 12, 13, 14, 15}, nil).Once()
	underTest.screeningCandidateRepository.EXPECT().
		CancelUnfinishedOfRuns(mock.Anything, []uint{11, 12, 13, 14, 15}).Return(nil).Once()
}

func TestInterruptedWorkUseCaseAtStartupSparesOnlyOtherLiveReplicas(t *testing.T) {
	underTest := newInterruptedWorkUnderTest(t)
	// Three missed beats of ten seconds make a replica gone; this one is left out of the spared list.
	underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(mock.Anything, sweptAt.Add(-30*time.Second)).
		Return([]string{"replica-other", thisSweepingReplica}, nil).Once()
	underTest.expectSweptOutside([]string{"replica-other"})

	interrupted, sweepError := underTest.interruptedWorkUseCase.FailWorkLeftByLastRun(t.Context())

	require.NoError(t, sweepError)
	assert.Equal(t, replica.InterruptedWorkDto{
		Answers: 1, HistorySyncs: 2, ContractHistorySyncs: 3, BacktestRuns: 4, SymbolScreeningRuns: 5,
	}, interrupted)
}

func TestInterruptedWorkUseCaseWhileServingSparesThisReplicaToo(t *testing.T) {
	underTest := newInterruptedWorkUnderTest(t)
	underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(mock.Anything, mock.Anything).
		Return([]string{"replica-other"}, nil).Once()
	underTest.expectSweptOutside([]string{"replica-other", thisSweepingReplica})

	_, sweepError := underTest.interruptedWorkUseCase.FailWorkOfVanishedReplicas(t.Context())

	require.NoError(t, sweepError)
}

func TestInterruptedWorkUseCaseSweepsNothingWhenItCannotTellWhoIsAlive(t *testing.T) {
	underTest := newInterruptedWorkUnderTest(t)
	underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(mock.Anything, mock.Anything).
		Return(nil, errors.New("storage unavailable")).Once()
	// No sweep expectations: not knowing who is alive must never fail someone's work in flight.

	_, startupError := underTest.interruptedWorkUseCase.FailWorkLeftByLastRun(t.Context())
	underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(mock.Anything, mock.Anything).
		Return(nil, errors.New("storage unavailable")).Once()
	_, servingError := underTest.interruptedWorkUseCase.FailWorkOfVanishedReplicas(t.Context())

	assert.Error(t, startupError)
	assert.Error(t, servingError)
}

func TestInterruptedWorkUseCaseStopsAtTheFirstSweepThatFails(t *testing.T) {
	testCases := []struct {
		name     string
		arrange  func(underTest interruptedWorkUnderTest)
		expected replica.InterruptedWorkDto
	}{
		{
			name: "answers could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(mock.Anything, mock.Anything, mock.Anything).
					Return(0, errors.New("storage unavailable")).Once()
			},
			expected: replica.InterruptedWorkDto{},
		},
		{
			name: "history syncs could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(mock.Anything, mock.Anything, mock.Anything).
					Return(1, nil).Once()
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(0, errors.New("storage unavailable")).Once()
			},
			expected: replica.InterruptedWorkDto{Answers: 1},
		},
		{
			name: "contract history syncs could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(mock.Anything, mock.Anything, mock.Anything).
					Return(1, nil).Once()
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(2, nil).Once()
				underTest.contractHistorySyncRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(0, errors.New("storage unavailable"))
			},
			expected: replica.InterruptedWorkDto{Answers: 1, HistorySyncs: 2},
		},
		{
			name: "backtest runs could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(mock.Anything, mock.Anything, mock.Anything).
					Return(1, nil).Once()
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(2, nil).Once()
				underTest.contractHistorySyncRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(3, nil)
				underTest.backtestRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(0, errors.New("storage unavailable")).Once()
			},
			expected: replica.InterruptedWorkDto{Answers: 1, HistorySyncs: 2, ContractHistorySyncs: 3},
		},
		{
			name: "symbol screening runs could not be swept",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(mock.Anything, mock.Anything, mock.Anything).
					Return(1, nil).Once()
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(2, nil).Once()
				underTest.contractHistorySyncRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(3, nil)
				underTest.backtestRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(4, nil).Once()
				underTest.screeningRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(nil, errors.New("storage unavailable")).Once()
			},
			expected: replica.InterruptedWorkDto{Answers: 1, HistorySyncs: 2, ContractHistorySyncs: 3, BacktestRuns: 4},
		},
		{
			name: "the unfinished candidates of swept symbol screening runs could not be cancelled",
			arrange: func(underTest interruptedWorkUnderTest) {
				underTest.conversationRepository.EXPECT().FailRunningTurnsOutside(mock.Anything, mock.Anything, mock.Anything).
					Return(1, nil).Once()
				underTest.historySyncRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(2, nil).Once()
				underTest.contractHistorySyncRepository.EXPECT().FailRunningOutside(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
					Return(3, nil)
				underTest.backtestRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(4, nil).Once()
				underTest.screeningRunRepository.EXPECT().FailRunningOutside(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return([]uint{11}, nil).Once()
				underTest.screeningCandidateRepository.EXPECT().CancelUnfinishedOfRuns(mock.Anything, []uint{11}).
					Return(errors.New("storage unavailable")).Once()
			},
			expected: replica.InterruptedWorkDto{Answers: 1, HistorySyncs: 2, ContractHistorySyncs: 3, BacktestRuns: 4},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			underTest := newInterruptedWorkUnderTest(t)
			underTest.replicaHeartbeatRepository.EXPECT().FindSeenSince(mock.Anything, mock.Anything).Return(nil, nil).Once()
			testCase.arrange(underTest)

			interrupted, sweepError := underTest.interruptedWorkUseCase.FailWorkOfVanishedReplicas(t.Context())

			assert.Error(t, sweepError)
			assert.Equal(t, testCase.expected, interrupted)
		})
	}
}

func TestInterruptedWorkUseCaseBeatsUnderThisReplicasName(t *testing.T) {
	underTest := newInterruptedWorkUnderTest(t)
	underTest.replicaHeartbeatRepository.EXPECT().Beat(mock.Anything, thisSweepingReplica, sweptAt).Return(nil).Once()

	require.NoError(t, underTest.interruptedWorkUseCase.BeatHeartbeat(t.Context()))
}

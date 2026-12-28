package symbolscreening

import (
	"context"
	"errors"
	"log"
	"runtime/debug"
	"sync"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

const symbolScreeningWriteTimeout = 10 * time.Second

// errSymbolScreeningRunEndedElsewhere stops a runner whose run was cancelled or swept while it worked.
var errSymbolScreeningRunEndedElsewhere = errors.New("symbol screening run ended elsewhere")

type symbolScreeningRunner struct {
	runUseCase       *SymbolScreeningRunUseCase
	runID            uint
	screeningRun     SymbolScreeningRunDomain
	screeningContext context.Context
	stopScreening    func()
	mutex            sync.Mutex
	interrupted      bool
	cancelled        bool
	ended            bool
}

func newSymbolScreeningRunner(
	runUseCase *SymbolScreeningRunUseCase, run SymbolScreeningRunDomain,
) *symbolScreeningRunner {
	baseContext, cancelBase := context.WithCancel(context.Background())
	screeningContext, cancelTimed := baseContext, context.CancelFunc(func() {})
	if runUseCase.settings.TimeAllowance > 0 {
		screeningContext, cancelTimed = context.WithTimeoutCause(
			baseContext, runUseCase.settings.TimeAllowance, backtest.ErrBacktestTimeAllowanceSpent)
	}

	return &symbolScreeningRunner{
		runUseCase:       runUseCase,
		runID:            run.ToEntity().ID,
		screeningRun:     run,
		screeningContext: screeningContext,
		stopScreening: func() {
			cancelTimed()
			cancelBase()
		},
	}
}

// run screens each candidate in the pasted order, then compares the passed ones with the baseline and ranks them all.
func (s *symbolScreeningRunner) run() {
	useCase := s.runUseCase
	defer useCase.runnerFinished()
	defer s.stopScreening()
	defer func() {
		if panicValue := recover(); panicValue != nil {
			log.Printf("symbol screening run %d panicked: %v\n%s", s.runID, panicValue, debug.Stack())
			s.end(ErrSymbolScreeningBrokeDown, nil, "")
		}
	}()

	snapshot := s.screeningRun.Snapshot()
	period := NewSymbolScreeningPeriodDomain(snapshot, useCase.now(), useCase.settings.DefaultWarmupBarCount)
	marginTiersBySymbol, tiersError := useCase.marketDataUseCase.MarginTiersBySymbol(s.screeningContext)
	if tiersError != nil {
		log.Printf("symbol screening run %d replays without margin ladders: %v", s.runID, tiersError)
	}
	screening := symbolScreening{
		marketDataUseCase:       useCase.marketDataUseCase,
		contractBacktestUseCase: useCase.contractBacktestUseCase,
		snapshot:                snapshot,
		period:                  period,
		marginTiersBySymbol:     marginTiersBySymbol,
	}

	candidates, findError := useCase.candidateRepository.ListByRun(s.screeningContext, s.runID)
	if findError != nil {
		s.end(findError, nil, "")
		return
	}

	closedTradesBySymbol := map[string][]position.ContractClosedTradeDto{}
	for index, waiting := range candidates {
		processing := NewSymbolScreeningCandidateDomain(waiting).Processing()
		if recordError := s.record(processing.ToEntity(), index); recordError != nil {
			s.end(recordError, nil, "")
			return
		}
		judged, closedTrades, stopped := screening.judge(s.screeningContext, processing)
		if stopped != nil {
			s.end(stopped, nil, "")
			return
		}
		if recordError := s.record(judged.ToEntity(), index+1); recordError != nil {
			s.end(recordError, nil, "")
			return
		}
		candidates[index] = judged.ToEntity()
		closedTradesBySymbol[waiting.Symbol] = closedTrades
	}

	baseline := NewSymbolScreeningBaselineDomain(period)
	if len(snapshot.BaselineSymbols) > 0 && NewSymbolScreeningRecommendationDomain(candidates).HasPassed() {
		replayedBaseline, stopped := screening.baseline(s.screeningContext)
		if stopped != nil {
			s.end(stopped, nil, "")
			return
		}
		baseline = replayedBaseline
		candidates = baseline.Compared(candidates, closedTradesBySymbol)
	}

	s.end(nil, NewSymbolScreeningRecommendationDomain(candidates).Ranked(), baseline.UnavailableReason())
}

// record lands a candidate together with the progress only while the run is still running, so a run cancelled or swept meanwhile keeps the candidates it was left with.
func (s *symbolScreeningRunner) record(candidate SymbolScreeningCandidate, processedCandidateCount int) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	advanced := s.screeningRun.Advanced(processedCandidateCount)
	writeError := s.writeWhileRunning(advanced, []SymbolScreeningCandidate{candidate})
	if errors.Is(writeError, errSymbolScreeningRunEndedElsewhere) {
		s.cancelled = true
	}
	if writeError != nil {
		return writeError
	}
	s.screeningRun = advanced

	return nil
}

func (s *symbolScreeningRunner) cancel() {
	s.mutex.Lock()
	s.cancelled = true
	s.mutex.Unlock()

	s.stopScreening()
}

func (s *symbolScreeningRunner) interrupt() {
	s.mutex.Lock()
	s.interrupted = true
	s.mutex.Unlock()

	s.stopScreening()
}

// end writes the ending once; a run cancelled meanwhile is left as the cancel wrote it.
func (s *symbolScreeningRunner) end(
	screeningError error, rankedCandidates []SymbolScreeningCandidate, contributionFailureReason string,
) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if s.ended {
		return
	}
	s.ended = true
	if s.cancelled || (errors.Is(screeningError, errSymbolScreeningRunEndedElsewhere) && !s.interrupted) {
		return
	}

	now := s.runUseCase.now()
	if screeningError == nil {
		s.screeningRun = s.screeningRun.Succeeded(contributionFailureReason, now)
	} else {
		s.screeningRun = s.screeningRun.FailedFor(screeningError, s.interrupted, now)
	}

	writeError := s.writeWhileRunning(s.screeningRun, rankedCandidates)
	if writeError != nil && !errors.Is(writeError, errSymbolScreeningRunEndedElsewhere) {
		log.Printf("symbol screening run %d ending could not be written: %v", s.runID, writeError)
	}
}

// writeWhileRunning lands the run together with these candidates, or nothing at all when it was ended elsewhere. A failed run
// takes its unfinished candidates with it. The write has a time limit of its own, since the run's own time may be up.
func (s *symbolScreeningRunner) writeWhileRunning(
	run SymbolScreeningRunDomain, candidates []SymbolScreeningCandidate,
) error {
	useCase := s.runUseCase
	writeContext, endWrite := context.WithTimeout(context.Background(), symbolScreeningWriteTimeout)
	defer endWrite()

	return useCase.transactionRepository.Atomically(writeContext, func(transactionContext context.Context) error {
		for _, candidate := range candidates {
			if saveError := useCase.candidateRepository.Save(transactionContext, candidate); saveError != nil {
				return saveError
			}
		}
		stillRunning, updateError := useCase.runRepository.UpdateIfRunning(transactionContext, run.ToEntity())
		if updateError != nil {
			return updateError
		}
		if !stillRunning {
			return errSymbolScreeningRunEndedElsewhere
		}
		if run.HasFailed() {
			return useCase.candidateRepository.CancelUnfinished(transactionContext, s.runID)
		}

		return nil
	})
}

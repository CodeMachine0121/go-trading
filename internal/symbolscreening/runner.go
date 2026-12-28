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
func (runner *symbolScreeningRunner) run() {
	useCase := runner.runUseCase
	defer useCase.runnerFinished()
	defer runner.stopScreening()
	defer func() {
		if panicValue := recover(); panicValue != nil {
			log.Printf("symbol screening run %d panicked: %v\n%s", runner.runID, panicValue, debug.Stack())
			runner.end(ErrSymbolScreeningBrokeDown, nil, "")
		}
	}()

	snapshot := runner.screeningRun.Snapshot()
	period := NewSymbolScreeningPeriodDomain(snapshot, useCase.now(), useCase.settings.DefaultWarmupBarCount)
	marginTiersBySymbol, tiersError := useCase.marketDataUseCase.MarginTiersBySymbol(runner.screeningContext)
	if tiersError != nil {
		log.Printf("symbol screening run %d replays without margin ladders: %v", runner.runID, tiersError)
	}
	screening := symbolScreening{
		marketDataUseCase:       useCase.marketDataUseCase,
		contractBacktestUseCase: useCase.contractBacktestUseCase,
		snapshot:                snapshot,
		period:                  period,
		marginTiersBySymbol:     marginTiersBySymbol,
	}

	candidates, findError := useCase.candidateRepository.ListByRun(runner.screeningContext, runner.runID)
	if findError != nil {
		runner.end(findError, nil, "")
		return
	}

	closedTradesBySymbol := map[string][]position.ContractClosedTradeDto{}
	for index, waiting := range candidates {
		processing := NewSymbolScreeningCandidateDomain(waiting).Processing()
		if recordError := runner.record(processing.ToEntity(), index); recordError != nil {
			runner.end(recordError, nil, "")
			return
		}
		judged, closedTrades, stopped := screening.judge(runner.screeningContext, processing)
		if stopped != nil {
			runner.end(stopped, nil, "")
			return
		}
		if recordError := runner.record(judged.ToEntity(), index+1); recordError != nil {
			runner.end(recordError, nil, "")
			return
		}
		candidates[index] = judged.ToEntity()
		closedTradesBySymbol[waiting.Symbol] = closedTrades
	}

	baseline := NewSymbolScreeningBaselineDomain(period)
	if len(snapshot.BaselineSymbols) > 0 && NewSymbolScreeningRecommendationDomain(candidates).HasPassed() {
		replayedBaseline, stopped := screening.baseline(runner.screeningContext)
		if stopped != nil {
			runner.end(stopped, nil, "")
			return
		}
		baseline = replayedBaseline
		candidates = baseline.Compared(candidates, closedTradesBySymbol)
	}

	runner.end(nil, NewSymbolScreeningRecommendationDomain(candidates).Ranked(), baseline.UnavailableReason())
}

// record lands a candidate together with the progress only while the run is still running, so a run cancelled or swept meanwhile keeps the candidates it was left with.
func (runner *symbolScreeningRunner) record(candidate SymbolScreeningCandidate, processedCandidateCount int) error {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()

	advanced := runner.screeningRun.Advanced(processedCandidateCount)
	writeError := runner.writeWhileRunning(advanced, []SymbolScreeningCandidate{candidate})
	if errors.Is(writeError, errSymbolScreeningRunEndedElsewhere) {
		runner.cancelled = true
	}
	if writeError != nil {
		return writeError
	}
	runner.screeningRun = advanced

	return nil
}

func (runner *symbolScreeningRunner) cancel() {
	runner.mutex.Lock()
	runner.cancelled = true
	runner.mutex.Unlock()

	runner.stopScreening()
}

func (runner *symbolScreeningRunner) interrupt() {
	runner.mutex.Lock()
	runner.interrupted = true
	runner.mutex.Unlock()

	runner.stopScreening()
}

// end writes the ending once; a run cancelled meanwhile is left as the cancel wrote it.
func (runner *symbolScreeningRunner) end(
	screeningError error, rankedCandidates []SymbolScreeningCandidate, contributionFailureReason string,
) {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()

	if runner.ended {
		return
	}
	runner.ended = true
	if runner.cancelled || (errors.Is(screeningError, errSymbolScreeningRunEndedElsewhere) && !runner.interrupted) {
		return
	}

	now := runner.runUseCase.now()
	if screeningError == nil {
		runner.screeningRun = runner.screeningRun.Succeeded(contributionFailureReason, now)
	} else {
		runner.screeningRun = runner.screeningRun.FailedFor(screeningError, runner.interrupted, now)
	}

	writeError := runner.writeWhileRunning(runner.screeningRun, rankedCandidates)
	if writeError != nil && !errors.Is(writeError, errSymbolScreeningRunEndedElsewhere) {
		log.Printf("symbol screening run %d ending could not be written: %v", runner.runID, writeError)
	}
}

// writeWhileRunning lands the run together with these candidates, or nothing at all when it was ended elsewhere. A failed run
// takes its unfinished candidates with it. The write has a time limit of its own, since the run's own time may be up.
func (runner *symbolScreeningRunner) writeWhileRunning(
	run SymbolScreeningRunDomain, candidates []SymbolScreeningCandidate,
) error {
	useCase := runner.runUseCase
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
			return useCase.candidateRepository.CancelUnfinished(transactionContext, runner.runID)
		}

		return nil
	})
}

package symbolscreening

import (
	"errors"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

const (
	SymbolScreeningInterruptedReason   = "被重新啟動打斷"
	symbolScreeningOverAllowanceReason = "超過時間上限"
	symbolScreeningBrokeDownReason     = "篩選服務壞掉了，這筆沒有跑完"
)

type SymbolScreeningRunDomain struct {
	run    SymbolScreeningRun
	status SymbolScreeningRunStatusVo
}

func NewSymbolScreeningRunDomain(run SymbolScreeningRun) SymbolScreeningRunDomain {
	return SymbolScreeningRunDomain{run: run, status: NewSymbolScreeningRunStatusVo(run.Status)}
}

// NewSubmittedSymbolScreeningRunDomain queues the run with every symbol waiting in the order it was pasted.
func NewSubmittedSymbolScreeningRunDomain(
	ownerID uint,
	profileID uint,
	snapshot SymbolScreeningSnapshotDto,
	symbols []string,
	submittedAt time.Time,
) SymbolScreeningRunDomain {
	candidates := make([]SymbolScreeningCandidate, 0, len(symbols))
	for index, symbol := range symbols {
		candidates = append(candidates, SymbolScreeningCandidate{
			Position: index + 1,
			Symbol:   symbol,
			Status:   string(SymbolScreeningCandidateWaiting),
		})
	}

	return NewSymbolScreeningRunDomain(SymbolScreeningRun{
		OwnerID:        ownerID,
		ProfileID:      &profileID,
		ProfileName:    snapshot.ProfileName,
		Snapshot:       snapshot,
		Status:         string(SymbolScreeningRunQueued),
		CandidateCount: len(symbols),
		SubmittedAt:    submittedAt.UTC(),
		Candidates:     candidates,
	})
}

func (runDomain SymbolScreeningRunDomain) IsActive() bool {
	return runDomain.status == SymbolScreeningRunQueued || runDomain.status == SymbolScreeningRunRunning
}

func (runDomain SymbolScreeningRunDomain) HasFailed() bool {
	return runDomain.status == SymbolScreeningRunFailed
}

func (runDomain SymbolScreeningRunDomain) Snapshot() SymbolScreeningSnapshotDto {
	return runDomain.run.Snapshot
}

func (runDomain SymbolScreeningRunDomain) ProgressPercent() int {
	if runDomain.status == SymbolScreeningRunSucceeded {
		return 100
	}
	if runDomain.run.CandidateCount <= 0 {
		return 0
	}

	return min(100, runDomain.run.ProcessedCandidateCount*100/runDomain.run.CandidateCount)
}

func (runDomain SymbolScreeningRunDomain) Claimed(replicaName string, startedAt time.Time) SymbolScreeningRunDomain {
	startedAtUtc := startedAt.UTC()
	runDomain.run.Status = string(SymbolScreeningRunRunning)
	runDomain.run.ReplicaName = replicaName
	runDomain.run.StartedAt = &startedAtUtc
	runDomain.status = SymbolScreeningRunRunning

	return runDomain
}

func (runDomain SymbolScreeningRunDomain) Advanced(processedCandidateCount int) SymbolScreeningRunDomain {
	runDomain.run.ProcessedCandidateCount = processedCandidateCount

	return runDomain
}

func (runDomain SymbolScreeningRunDomain) Succeeded(
	contributionFailureReason string, finishedAt time.Time,
) SymbolScreeningRunDomain {
	finishedAtUtc := finishedAt.UTC()
	runDomain.run.Status = string(SymbolScreeningRunSucceeded)
	runDomain.run.ProcessedCandidateCount = runDomain.run.CandidateCount
	runDomain.run.ContributionFailureReason = contributionFailureReason
	runDomain.run.FinishedAt = &finishedAtUtc
	runDomain.status = SymbolScreeningRunSucceeded

	return runDomain
}

// FailedFor words why the run stopped: a restart says so whatever the screening reported.
func (runDomain SymbolScreeningRunDomain) FailedFor(
	screeningError error, interrupted bool, finishedAt time.Time,
) SymbolScreeningRunDomain {
	reason := symbolScreeningBrokeDownReason
	switch {
	case interrupted:
		reason = SymbolScreeningInterruptedReason
	case errors.Is(screeningError, backtest.ErrBacktestTimeAllowanceSpent):
		reason = symbolScreeningOverAllowanceReason
	case screeningError != nil && !errors.Is(screeningError, ErrSymbolScreeningBrokeDown):
		reason = screeningError.Error()
	}

	finishedAtUtc := finishedAt.UTC()
	runDomain.run.Status = string(SymbolScreeningRunFailed)
	runDomain.run.FailureReason = reason
	runDomain.run.FinishedAt = &finishedAtUtc
	runDomain.status = SymbolScreeningRunFailed

	return runDomain
}

func (runDomain SymbolScreeningRunDomain) Cancelled(cancelledAt time.Time) (SymbolScreeningRunDomain, error) {
	if !runDomain.IsActive() {
		return SymbolScreeningRunDomain{}, ErrSymbolScreeningRunAlreadyEnded
	}

	cancelledAtUtc := cancelledAt.UTC()
	runDomain.run.Status = string(SymbolScreeningRunCancelled)
	runDomain.run.FinishedAt = &cancelledAtUtc
	runDomain.status = SymbolScreeningRunCancelled

	return runDomain, nil
}

func (runDomain SymbolScreeningRunDomain) ToEntity() SymbolScreeningRun {
	return runDomain.run
}

func (runDomain SymbolScreeningRunDomain) ToDto() SymbolScreeningRunDto {
	run := runDomain.run
	startedAt := (*time.Time)(nil)
	if run.StartedAt != nil {
		startedAtUtc := run.StartedAt.UTC()
		startedAt = &startedAtUtc
	}
	finishedAt := (*time.Time)(nil)
	if run.FinishedAt != nil {
		finishedAtUtc := run.FinishedAt.UTC()
		finishedAt = &finishedAtUtc
	}

	return SymbolScreeningRunDto{
		ID:                        run.ID,
		ProfileID:                 run.ProfileID,
		ProfileName:               run.ProfileName,
		Status:                    string(runDomain.status),
		ProcessedCandidateCount:   run.ProcessedCandidateCount,
		CandidateCount:            run.CandidateCount,
		ProgressPercent:           runDomain.ProgressPercent(),
		FailureReason:             run.FailureReason,
		ContributionFailureReason: run.ContributionFailureReason,
		SubmittedAt:               run.SubmittedAt.UTC(),
		StartedAt:                 startedAt,
		FinishedAt:                finishedAt,
	}
}

// ToDetailDto lists ranked candidates first by rank, the rest by the order they were pasted.
func (runDomain SymbolScreeningRunDomain) ToDetailDto(
	candidates []SymbolScreeningCandidate,
) SymbolScreeningRunDetailDto {
	ordered := NewSymbolScreeningRecommendationDomain(candidates).InDisplayOrder()
	candidateDtos := make([]SymbolScreeningCandidateDto, 0, len(ordered))
	for _, candidate := range ordered {
		candidateDtos = append(candidateDtos, candidate.ToDto())
	}

	return SymbolScreeningRunDetailDto{
		SymbolScreeningRunDto: runDomain.ToDto(),
		Snapshot:              runDomain.run.Snapshot,
		Candidates:            candidateDtos,
	}
}

// SymbolScreeningAdmissionDomain lets one administrator have a single run queued or running, since the duty replica screens one run at a time.
type SymbolScreeningAdmissionDomain struct{}

func NewSymbolScreeningAdmissionDomain() SymbolScreeningAdmissionDomain {
	return SymbolScreeningAdmissionDomain{}
}

func (admissionDomain SymbolScreeningAdmissionDomain) CheckActiveCount(ownerActiveCount int) error {
	if ownerActiveCount > 0 {
		return ErrSymbolScreeningRunAlreadyActive
	}

	return nil
}

const (
	symbolScreeningRecentDays = 30
	symbolScreeningDay        = 24 * time.Hour
)

// SymbolScreeningInitialCapital is the same for every segment so returns compare across candidates.
var SymbolScreeningInitialCapital = decimal.NewFromInt(10_000)

// SymbolScreeningPeriodDomain is the stretch a run screens: it ends at the last finished UTC symbolScreeningDay and is cut into equal segments on bar boundaries.
type SymbolScreeningPeriodDomain struct {
	snapshot       SymbolScreeningSnapshotDto
	startTime      time.Time
	endTime        time.Time
	step           time.Duration
	warmupBarCount int
}

func NewSymbolScreeningPeriodDomain(
	snapshot SymbolScreeningSnapshotDto, now time.Time, defaultWarmupBarCount int,
) SymbolScreeningPeriodDomain {
	endTime := now.UTC().Truncate(symbolScreeningDay)
	step, isScreenable := symbolScreeningIntervalSteps[snapshot.AggregationInterval]
	if !isScreenable {
		step = symbolScreeningDay
	}

	warmupBarCount := defaultWarmupBarCount
	if parameters, parametersError := strategyscript.NewStrategyScriptParametersDomain(snapshot.Parameters); parametersError == nil {
		if applied, applyError := parameters.Applying(snapshot.ParameterValues); applyError == nil &&
			applied.MaximumLookbackCount() > 0 {
			warmupBarCount = applied.MaximumLookbackCount()
		}
	}

	return SymbolScreeningPeriodDomain{
		snapshot:       snapshot,
		startTime:      endTime.Add(-time.Duration(snapshot.HistoryDays) * symbolScreeningDay),
		endTime:        endTime,
		step:           step,
		warmupBarCount: max(warmupBarCount, 0),
	}
}

func (periodDomain SymbolScreeningPeriodDomain) StartTime() time.Time {
	return periodDomain.startTime
}

func (periodDomain SymbolScreeningPeriodDomain) EndTime() time.Time {
	return periodDomain.endTime
}

// FetchStartTime reaches back far enough for the first segment to warm up.
func (periodDomain SymbolScreeningPeriodDomain) FetchStartTime() time.Time {
	return periodDomain.startTime.Add(-time.Duration(periodDomain.warmupBarCount) * periodDomain.step)
}

// SettlementStartTime reaches back past the first candle fetched, so it opens with a funding rate already in force.
func (periodDomain SymbolScreeningPeriodDomain) SettlementStartTime() time.Time {
	return periodDomain.FetchStartTime().Add(-symbolScreeningSettlementLeadIn)
}

func (periodDomain SymbolScreeningPeriodDomain) FetchWindow(symbol string) kcandle.AggregatedKCandleFetchWindowVo {
	return kcandle.AggregatedKCandleFetchWindowVo{
		Symbol:    symbol,
		Interval:  periodDomain.snapshot.AggregationInterval,
		Step:      periodDomain.step,
		StartTime: periodDomain.FetchStartTime(),
		EndTime:   periodDomain.endTime.Add(-time.Millisecond),
	}
}

func (periodDomain SymbolScreeningPeriodDomain) Segments() []SymbolScreeningSegmentVo {
	segmentCount := max(periodDomain.snapshot.SegmentCount, 1)
	totalSteps := int64(periodDomain.endTime.Sub(periodDomain.startTime) / periodDomain.step)
	segments := make([]SymbolScreeningSegmentVo, 0, segmentCount)
	for index := range segmentCount {
		startStep := totalSteps * int64(index) / int64(segmentCount)
		endStep := totalSteps * int64(index+1) / int64(segmentCount)
		segments = append(segments, SymbolScreeningSegmentVo{
			StartTime: periodDomain.startTime.Add(time.Duration(startStep) * periodDomain.step),
			EndTime:   periodDomain.startTime.Add(time.Duration(endStep) * periodDomain.step),
		})
	}

	return segments
}

// ClosedTradesOf gathers the trades of one replay per segment, a position still held at a segment's end counted as closed there so holding time is not lost at the edge.
func (periodDomain SymbolScreeningPeriodDomain) ClosedTradesOf(
	segmentResults []backtest.ContractBacktestResultDto,
) []position.ContractClosedTradeDto {
	segments := periodDomain.Segments()
	trades := []position.ContractClosedTradeDto{}
	for segmentIndex, result := range segmentResults {
		trades = append(trades, result.ClosedTrades...)
		if result.OpenPositionEntryTime != nil && segmentIndex < len(segments) {
			trades = append(trades, position.ContractClosedTradeDto{
				EntryTime: *result.OpenPositionEntryTime, ExitTime: segments[segmentIndex].EndTime,
			})
		}
	}

	return trades
}

// ReplayRequests replays each segment from the same capital, filling on the next open and staking everything.
func (periodDomain SymbolScreeningPeriodDomain) ReplayRequests(symbol string) []backtest.ContractBacktestRequestDto {
	snapshot := periodDomain.snapshot
	segments := periodDomain.Segments()
	requests := make([]backtest.ContractBacktestRequestDto, 0, len(segments))
	for _, segment := range segments {
		requests = append(requests, backtest.ContractBacktestRequestDto{
			Symbol:                symbol,
			AggregationInterval:   snapshot.AggregationInterval,
			StartTime:             segment.StartTime,
			EndTime:               segment.EndTime.Add(-time.Second),
			Script:                snapshot.Script,
			Parameters:            snapshot.Parameters,
			ParameterValues:       snapshot.ParameterValues,
			InitialCapital:        SymbolScreeningInitialCapital,
			PositionSizingMode:    string(position.PositionSizingModeAllIn),
			EntryCostPercentage:   snapshot.EntryCostPercentage,
			ExitCostPercentage:    snapshot.EntryCostPercentage,
			FillTiming:            string(backtest.FillTimingNextOpen),
			Leverage:              snapshot.Leverage,
			TradingMode:           snapshot.TradingMode,
			SlippagePercentage:    snapshot.SlippagePercentage,
			DefaultWarmupBarCount: periodDomain.warmupBarCount,
		})
	}

	return requests
}

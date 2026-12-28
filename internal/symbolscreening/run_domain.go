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

// SymbolScreeningRunDomain decides how a run moves from queued to an ending, and what a reader is told about it.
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

func (s SymbolScreeningRunDomain) IsActive() bool {
	return s.status == SymbolScreeningRunQueued || s.status == SymbolScreeningRunRunning
}

func (s SymbolScreeningRunDomain) HasFailed() bool {
	return s.status == SymbolScreeningRunFailed
}

func (s SymbolScreeningRunDomain) Snapshot() SymbolScreeningSnapshotDto {
	return s.run.Snapshot
}

func (s SymbolScreeningRunDomain) ProgressPercent() int {
	if s.status == SymbolScreeningRunSucceeded {
		return 100
	}
	if s.run.CandidateCount <= 0 {
		return 0
	}

	return min(100, s.run.ProcessedCandidateCount*100/s.run.CandidateCount)
}

func (s SymbolScreeningRunDomain) Claimed(replicaName string, startedAt time.Time) SymbolScreeningRunDomain {
	startedAtUtc := startedAt.UTC()
	s.run.Status = string(SymbolScreeningRunRunning)
	s.run.ReplicaName = replicaName
	s.run.StartedAt = &startedAtUtc
	s.status = SymbolScreeningRunRunning

	return s
}

func (s SymbolScreeningRunDomain) Advanced(processedCandidateCount int) SymbolScreeningRunDomain {
	s.run.ProcessedCandidateCount = processedCandidateCount

	return s
}

func (s SymbolScreeningRunDomain) Succeeded(
	contributionFailureReason string, finishedAt time.Time,
) SymbolScreeningRunDomain {
	finishedAtUtc := finishedAt.UTC()
	s.run.Status = string(SymbolScreeningRunSucceeded)
	s.run.ProcessedCandidateCount = s.run.CandidateCount
	s.run.ContributionFailureReason = contributionFailureReason
	s.run.FinishedAt = &finishedAtUtc
	s.status = SymbolScreeningRunSucceeded

	return s
}

// FailedFor words why the run stopped: a restart says so whatever the screening reported.
func (s SymbolScreeningRunDomain) FailedFor(
	err error, interrupted bool, finishedAt time.Time,
) SymbolScreeningRunDomain {
	reason := symbolScreeningBrokeDownReason
	switch {
	case interrupted:
		reason = SymbolScreeningInterruptedReason
	case errors.Is(err, backtest.ErrBacktestTimeAllowanceSpent):
		reason = symbolScreeningOverAllowanceReason
	case err != nil && !errors.Is(err, ErrSymbolScreeningBrokeDown):
		reason = err.Error()
	}

	finishedAtUtc := finishedAt.UTC()
	s.run.Status = string(SymbolScreeningRunFailed)
	s.run.FailureReason = reason
	s.run.FinishedAt = &finishedAtUtc
	s.status = SymbolScreeningRunFailed

	return s
}

func (s SymbolScreeningRunDomain) Cancelled(cancelledAt time.Time) (SymbolScreeningRunDomain, error) {
	if !s.IsActive() {
		return SymbolScreeningRunDomain{}, ErrSymbolScreeningRunAlreadyEnded
	}

	cancelledAtUtc := cancelledAt.UTC()
	s.run.Status = string(SymbolScreeningRunCancelled)
	s.run.FinishedAt = &cancelledAtUtc
	s.status = SymbolScreeningRunCancelled

	return s, nil
}

func (s SymbolScreeningRunDomain) ToEntity() SymbolScreeningRun {
	return s.run
}

func (s SymbolScreeningRunDomain) ToDto() SymbolScreeningRunDto {
	run := s.run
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
		Status:                    string(s.status),
		ProcessedCandidateCount:   run.ProcessedCandidateCount,
		CandidateCount:            run.CandidateCount,
		ProgressPercent:           s.ProgressPercent(),
		FailureReason:             run.FailureReason,
		ContributionFailureReason: run.ContributionFailureReason,
		SubmittedAt:               run.SubmittedAt.UTC(),
		StartedAt:                 startedAt,
		FinishedAt:                finishedAt,
	}
}

// ToDetailDto lists ranked candidates first by rank, the rest by the order they were pasted.
func (s SymbolScreeningRunDomain) ToDetailDto(
	candidates []SymbolScreeningCandidate,
) SymbolScreeningRunDetailDto {
	ordered := NewSymbolScreeningRecommendationDomain(candidates).InDisplayOrder()
	candidateDtos := make([]SymbolScreeningCandidateDto, 0, len(ordered))
	for _, candidate := range ordered {
		candidateDtos = append(candidateDtos, candidate.ToDto())
	}

	return SymbolScreeningRunDetailDto{
		SymbolScreeningRunDto: s.ToDto(),
		Snapshot:              s.run.Snapshot,
		Candidates:            candidateDtos,
	}
}

// SymbolScreeningAdmissionDomain lets one administrator have a single run queued or running, since the duty replica
// screens one run at a time.
type SymbolScreeningAdmissionDomain struct{}

func NewSymbolScreeningAdmissionDomain() SymbolScreeningAdmissionDomain {
	return SymbolScreeningAdmissionDomain{}
}

func (s SymbolScreeningAdmissionDomain) CheckActiveCount(ownerActiveCount int) error {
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

// SymbolScreeningPeriodDomain is the stretch a run screens: it ends at the last finished UTC symbolScreeningDay and is
// cut into equal segments on bar boundaries.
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
	if parameters, err := strategyscript.NewStrategyScriptParametersDomain(snapshot.Parameters); err == nil {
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

func (s SymbolScreeningPeriodDomain) StartTime() time.Time {
	return s.startTime
}

func (s SymbolScreeningPeriodDomain) EndTime() time.Time {
	return s.endTime
}

// FetchStartTime reaches back far enough for the first segment to warm up.
func (s SymbolScreeningPeriodDomain) FetchStartTime() time.Time {
	return s.startTime.Add(-time.Duration(s.warmupBarCount) * s.step)
}

// SettlementStartTime reaches back past the first candle fetched, so it opens with a funding rate already in force.
func (s SymbolScreeningPeriodDomain) SettlementStartTime() time.Time {
	return s.FetchStartTime().Add(-symbolScreeningSettlementLeadIn)
}

func (s SymbolScreeningPeriodDomain) FetchWindow(symbol string) kcandle.AggregatedKCandleFetchWindowVo {
	return kcandle.AggregatedKCandleFetchWindowVo{
		Symbol:    symbol,
		Interval:  s.snapshot.AggregationInterval,
		Step:      s.step,
		StartTime: s.FetchStartTime(),
		EndTime:   s.endTime.Add(-time.Millisecond),
	}
}

func (s SymbolScreeningPeriodDomain) Segments() []SymbolScreeningSegmentVo {
	segmentCount := max(s.snapshot.SegmentCount, 1)
	totalSteps := int64(s.endTime.Sub(s.startTime) / s.step)
	segments := make([]SymbolScreeningSegmentVo, 0, segmentCount)
	for index := range segmentCount {
		startStep := totalSteps * int64(index) / int64(segmentCount)
		endStep := totalSteps * int64(index+1) / int64(segmentCount)
		segments = append(segments, SymbolScreeningSegmentVo{
			StartTime: s.startTime.Add(time.Duration(startStep) * s.step),
			EndTime:   s.startTime.Add(time.Duration(endStep) * s.step),
		})
	}

	return segments
}

// ClosedTradesOf gathers the trades of one replay per segment, a position still held at a segment's end counted as
// closed there so holding time is not lost at the edge.
func (s SymbolScreeningPeriodDomain) ClosedTradesOf(
	segmentResults []backtest.ContractBacktestResultDto,
) []position.ContractClosedTradeDto {
	segments := s.Segments()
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
func (s SymbolScreeningPeriodDomain) ReplayRequests(symbol string) []backtest.ContractBacktestRequestDto {
	snapshot := s.snapshot
	segments := s.Segments()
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
			DefaultWarmupBarCount: s.warmupBarCount,
		})
	}

	return requests
}

package symbolscreening

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// SymbolScreeningCandidateDomain moves one candidate through its verdicts, so a stage is only ever set together with its reason.
type SymbolScreeningCandidateDomain struct {
	candidate SymbolScreeningCandidate
}

func NewSymbolScreeningCandidateDomain(candidate SymbolScreeningCandidate) SymbolScreeningCandidateDomain {
	return SymbolScreeningCandidateDomain{candidate: candidate}
}

func (candidateDomain SymbolScreeningCandidateDomain) Symbol() string {
	return candidateDomain.candidate.Symbol
}

func (candidateDomain SymbolScreeningCandidateDomain) Processing() SymbolScreeningCandidateDomain {
	candidateDomain.candidate.Status = string(SymbolScreeningCandidateProcessing)

	return candidateDomain
}

func (candidateDomain SymbolScreeningCandidateDomain) Passed(findings SymbolScreeningFindingsDto) SymbolScreeningCandidateDomain {
	return candidateDomain.endedAs(SymbolScreeningCandidatePassed, SymbolScreeningStageNone, "", findings)
}

func (candidateDomain SymbolScreeningCandidateDomain) Rejected(
	stage SymbolScreeningStageVo, reason string, findings SymbolScreeningFindingsDto,
) SymbolScreeningCandidateDomain {
	return candidateDomain.endedAs(SymbolScreeningCandidateRejected, stage, reason, findings)
}

// Unfinished keeps whatever figures were gathered before the failure.
func (candidateDomain SymbolScreeningCandidateDomain) Unfinished(
	reason string, findings SymbolScreeningFindingsDto,
) SymbolScreeningCandidateDomain {
	return candidateDomain.endedAs(SymbolScreeningCandidateUnfinished, SymbolScreeningStageNone, reason, findings)
}

func (candidateDomain SymbolScreeningCandidateDomain) endedAs(
	status SymbolScreeningCandidateStatusVo, stage SymbolScreeningStageVo, reason string,
	findings SymbolScreeningFindingsDto,
) SymbolScreeningCandidateDomain {
	candidateDomain.candidate.Status = string(status)
	candidateDomain.candidate.Stage = string(stage)
	candidateDomain.candidate.Reason = reason
	candidateDomain.candidate.Findings = findings

	return candidateDomain
}

func (candidateDomain SymbolScreeningCandidateDomain) ToEntity() SymbolScreeningCandidate {
	return candidateDomain.candidate
}

// SymbolScreeningBaselineDomain is the administrator's current portfolio that passed candidates are compared with; one symbol that cannot be replayed leaves the whole comparison out.
type SymbolScreeningBaselineDomain struct {
	period            SymbolScreeningPeriodDomain
	closedTrades      []position.ContractClosedTradeDto
	unavailableReason string
}

func NewSymbolScreeningBaselineDomain(period SymbolScreeningPeriodDomain) SymbolScreeningBaselineDomain {
	return SymbolScreeningBaselineDomain{period: period, closedTrades: []position.ContractClosedTradeDto{}}
}

func (baselineDomain SymbolScreeningBaselineDomain) Including(
	segmentResults []backtest.ContractBacktestResultDto,
) SymbolScreeningBaselineDomain {
	baselineDomain.closedTrades = append(
		append([]position.ContractClosedTradeDto{}, baselineDomain.closedTrades...), baselineDomain.period.ClosedTradesOf(segmentResults)...)

	return baselineDomain
}

func (baselineDomain SymbolScreeningBaselineDomain) Unavailable(symbol string, cause error) SymbolScreeningBaselineDomain {
	baselineDomain.unavailableReason = fmt.Sprintf("現有組合標的 %s 無法比較：%s", symbol, cause.Error())

	return baselineDomain
}

// UnavailableReason is empty unless a baseline symbol could not be replayed.
func (baselineDomain SymbolScreeningBaselineDomain) UnavailableReason() string {
	return baselineDomain.unavailableReason
}

// Compared adds each passed candidate's contribution to the baseline, leaving the candidates as they were when the baseline is unavailable.
func (baselineDomain SymbolScreeningBaselineDomain) Compared(
	candidates []SymbolScreeningCandidate, closedTradesBySymbol map[string][]position.ContractClosedTradeDto,
) []SymbolScreeningCandidate {
	if baselineDomain.unavailableReason != "" {
		return candidates
	}

	period := baselineDomain.period
	baseline := NewSymbolScreeningHoldingTimelineDomain(baselineDomain.closedTrades, period.StartTime(), period.EndTime())
	compared := append([]SymbolScreeningCandidate{}, candidates...)
	for index, candidate := range compared {
		if candidate.Status != string(SymbolScreeningCandidatePassed) {
			continue
		}
		contribution := NewSymbolScreeningHoldingTimelineDomain(
			closedTradesBySymbol[candidate.Symbol], period.StartTime(), period.EndTime()).ContributionAgainst(baseline)
		compared[index].Findings.Contribution = &contribution
	}

	return compared
}

// SymbolScreeningHoldingTimelineDomain is when a set of symbols held a position during the screened period, merged so overlaps count once.
type SymbolScreeningHoldingTimelineDomain struct {
	holdings  []SymbolScreeningHoldingVo
	startTime time.Time
	endTime   time.Time
}

func NewSymbolScreeningHoldingTimelineDomain(
	closedTrades []position.ContractClosedTradeDto, startTime time.Time, endTime time.Time,
) SymbolScreeningHoldingTimelineDomain {
	holdings := make([]SymbolScreeningHoldingVo, 0, len(closedTrades))
	for _, closedTrade := range closedTrades {
		holdingStart := closedTrade.EntryTime.UTC()
		if holdingStart.Before(startTime) {
			holdingStart = startTime
		}
		holdingEnd := closedTrade.ExitTime.UTC()
		if holdingEnd.After(endTime) {
			holdingEnd = endTime
		}
		if holdingEnd.After(holdingStart) {
			holdings = append(holdings, SymbolScreeningHoldingVo{StartTime: holdingStart, EndTime: holdingEnd})
		}
	}
	slices.SortFunc(holdings, func(earlier, later SymbolScreeningHoldingVo) int {
		return earlier.StartTime.Compare(later.StartTime)
	})

	merged := make([]SymbolScreeningHoldingVo, 0, len(holdings))
	for _, holding := range holdings {
		if last := len(merged) - 1; last >= 0 && !holding.StartTime.After(merged[last].EndTime) {
			if holding.EndTime.After(merged[last].EndTime) {
				merged[last].EndTime = holding.EndTime
			}
			continue
		}
		merged = append(merged, holding)
	}

	return SymbolScreeningHoldingTimelineDomain{holdings: merged, startTime: startTime, endTime: endTime}
}

// ContributionAgainst compares this candidate with the baseline it would join.
func (timelineDomain SymbolScreeningHoldingTimelineDomain) ContributionAgainst(
	baseline SymbolScreeningHoldingTimelineDomain,
) SymbolScreeningContributionDto {
	combinedTrades := []position.ContractClosedTradeDto{}
	overlap := time.Duration(0)
	for _, holding := range slices.Concat(timelineDomain.holdings, baseline.holdings) {
		combinedTrades = append(combinedTrades, position.ContractClosedTradeDto{EntryTime: holding.StartTime, ExitTime: holding.EndTime})
	}
	for _, own := range timelineDomain.holdings {
		for _, other := range baseline.holdings {
			overlapStart := own.StartTime
			if other.StartTime.After(overlapStart) {
				overlapStart = other.StartTime
			}
			overlapEnd := own.EndTime
			if other.EndTime.Before(overlapEnd) {
				overlapEnd = other.EndTime
			}
			if overlapEnd.After(overlapStart) {
				overlap += overlapEnd.Sub(overlapStart)
			}
		}
	}
	combined := NewSymbolScreeningHoldingTimelineDomain(combinedTrades, timelineDomain.startTime, timelineDomain.endTime)
	longestGapDaysOf := func(timeline SymbolScreeningHoldingTimelineDomain) int {
		longestGap := time.Duration(0)
		cursor := timeline.startTime
		for _, holding := range timeline.holdings {
			longestGap = max(longestGap, holding.StartTime.Sub(cursor))
			cursor = holding.EndTime
		}

		return int(max(longestGap, timeline.endTime.Sub(cursor)) / symbolScreeningDay)
	}

	held := time.Duration(0)
	for _, holding := range timelineDomain.holdings {
		held += holding.EndTime.Sub(holding.StartTime)
	}
	overlapShare := 0.0
	if held > 0 {
		overlapShare = float64(overlap) / float64(held)
	}
	inMarketShare := 0.0
	if total := timelineDomain.endTime.Sub(timelineDomain.startTime); total > 0 {
		inMarketShare = float64(held) / float64(total)
	}
	baselineLongestGapDays := longestGapDaysOf(baseline)
	combinedLongestGapDays := longestGapDaysOf(combined)

	return SymbolScreeningContributionDto{
		InMarketShare:          inMarketShare,
		OverlapShare:           overlapShare,
		BaselineLongestGapDays: baselineLongestGapDays,
		CombinedLongestGapDays: combinedLongestGapDays,
		GapReductionDays:       baselineLongestGapDays - combinedLongestGapDays,
	}
}

// SymbolScreeningRecommendationDomain puts passed candidates first, those that shorten the baseline's longest gap most ahead, then by return without the best segment; the rest keep the pasted order.
type SymbolScreeningRecommendationDomain struct {
	candidates []SymbolScreeningCandidate
}

func NewSymbolScreeningRecommendationDomain(
	candidates []SymbolScreeningCandidate,
) SymbolScreeningRecommendationDomain {
	return SymbolScreeningRecommendationDomain{candidates: slices.Clone(candidates)}
}

func (recommendationDomain SymbolScreeningRecommendationDomain) HasPassed() bool {
	return slices.ContainsFunc(recommendationDomain.candidates, func(candidate SymbolScreeningCandidate) bool {
		return candidate.Status == string(SymbolScreeningCandidatePassed)
	})
}

func (recommendationDomain SymbolScreeningRecommendationDomain) Ranked() []SymbolScreeningCandidate {
	ranked := slices.Clone(recommendationDomain.candidates)
	slices.SortStableFunc(ranked, func(earlier, later SymbolScreeningCandidate) int {
		earlierPassed := earlier.Status == string(SymbolScreeningCandidatePassed)
		laterPassed := later.Status == string(SymbolScreeningCandidatePassed)
		if earlierPassed != laterPassed {
			if earlierPassed {
				return -1
			}
			return 1
		}
		if earlierPassed {
			if earlier.Findings.Contribution != nil && later.Findings.Contribution != nil {
				if byGap := cmp.Compare(later.Findings.Contribution.GapReductionDays,
					earlier.Findings.Contribution.GapReductionDays); byGap != 0 {
					return byGap
				}
			}
			earlierReturn, laterReturn := 0.0, 0.0
			if earlier.Findings.ReturnWithoutBestSegment != nil {
				earlierReturn = *earlier.Findings.ReturnWithoutBestSegment
			}
			if later.Findings.ReturnWithoutBestSegment != nil {
				laterReturn = *later.Findings.ReturnWithoutBestSegment
			}
			if byReturn := cmp.Compare(laterReturn, earlierReturn); byReturn != 0 {
				return byReturn
			}
		}

		return cmp.Compare(earlier.Position, later.Position)
	})
	for index := range ranked {
		rank := index + 1
		ranked[index].RecommendationRank = &rank
	}

	return ranked
}

// InDisplayOrder shows ranked candidates by rank and unranked ones, during a run, by the pasted order.
func (recommendationDomain SymbolScreeningRecommendationDomain) InDisplayOrder() []SymbolScreeningCandidate {
	ordered := slices.Clone(recommendationDomain.candidates)
	slices.SortStableFunc(ordered, func(earlier, later SymbolScreeningCandidate) int {
		if earlier.RecommendationRank != nil && later.RecommendationRank != nil {
			return cmp.Compare(*earlier.RecommendationRank, *later.RecommendationRank)
		}

		return cmp.Compare(earlier.Position, later.Position)
	})

	return ordered
}

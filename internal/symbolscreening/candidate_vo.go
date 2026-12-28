package symbolscreening

import "time"

// SymbolScreeningCandidateStatusVo is how far a candidate has come; it is stored, so its values never change.
type SymbolScreeningCandidateStatusVo string

const (
	SymbolScreeningCandidateWaiting    SymbolScreeningCandidateStatusVo = "waiting"
	SymbolScreeningCandidateProcessing SymbolScreeningCandidateStatusVo = "processing"
	SymbolScreeningCandidatePassed     SymbolScreeningCandidateStatusVo = "passed"
	SymbolScreeningCandidateRejected   SymbolScreeningCandidateStatusVo = "rejected"
	SymbolScreeningCandidateUnfinished SymbolScreeningCandidateStatusVo = "unfinished"
	SymbolScreeningCandidateCancelled  SymbolScreeningCandidateStatusVo = "cancelled"
)

// SymbolScreeningHoldingVo is one stretch a position was held during the screened period.
type SymbolScreeningHoldingVo struct {
	StartTime time.Time
	EndTime   time.Time
}

// SymbolScreeningSegmentVo is one stretch replayed on its own; EndTime is exclusive.
type SymbolScreeningSegmentVo struct {
	StartTime time.Time
	EndTime   time.Time
}

// SymbolScreeningStageVo names the gate a rejected candidate stopped at; contribution only ranks, so it is not a stage.
type SymbolScreeningStageVo string

const (
	SymbolScreeningStageNone           SymbolScreeningStageVo = ""
	SymbolScreeningStageBasicCondition SymbolScreeningStageVo = "basicCondition"
	SymbolScreeningStagePortability    SymbolScreeningStageVo = "portability"
)

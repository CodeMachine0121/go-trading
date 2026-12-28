package symbolscreening

import "time"

// SymbolScreeningRunDto is a run without its candidates.
type SymbolScreeningRunDto struct {
	ID                        uint       `json:"id"`
	ProfileID                 *uint      `json:"profileId"`
	ProfileName               string     `json:"profileName"`
	Status                    string     `json:"status"`
	ProcessedCandidateCount   int        `json:"processedCandidateCount"`
	CandidateCount            int        `json:"candidateCount"`
	ProgressPercent           int        `json:"progressPercent"`
	FailureReason             string     `json:"failureReason"`
	ContributionFailureReason string     `json:"contributionFailureReason"`
	SubmittedAt               time.Time  `json:"submittedAt"`
	StartedAt                 *time.Time `json:"startedAt"`
	FinishedAt                *time.Time `json:"finishedAt"`
}

// SymbolScreeningRunDetailDto lists candidates in recommendation order and carries the settings the run used.
type SymbolScreeningRunDetailDto struct {
	SymbolScreeningRunDto
	Snapshot   SymbolScreeningSnapshotDto    `json:"snapshot"`
	Candidates []SymbolScreeningCandidateDto `json:"candidates"`
}

// SymbolScreeningRunPageDto is the newest runs that match, with the count of all of them.
type SymbolScreeningRunPageDto struct {
	Runs       []SymbolScreeningRunDto `json:"runs"`
	TotalCount int64                   `json:"totalCount"`
}

// SymbolScreeningRunListQueryDto narrows a person's runs; a blank status matches everything.
type SymbolScreeningRunListQueryDto struct {
	Status string
	Limit  int
}

// SymbolScreeningRunSubmissionDto asks to screen a list of symbols, still as the text that was typed, with a saved
// profile.
type SymbolScreeningRunSubmissionDto struct {
	ProfileID  uint
	SymbolList string
}

// SymbolScreeningCandidateDto is one candidate as its reader sees it: where it stopped, why, and what was found.
type SymbolScreeningCandidateDto struct {
	Symbol             string                     `json:"symbol"`
	Position           int                        `json:"position"`
	Status             string                     `json:"status"`
	Stage              string                     `json:"stage"`
	Reason             string                     `json:"reason"`
	Findings           SymbolScreeningFindingsDto `json:"findings"`
	RecommendationRank *int                       `json:"recommendationRank"`
}

// SymbolScreeningRunSettingsDto is how the operator has runs screened and how long what they leave is kept.
type SymbolScreeningRunSettingsDto struct {
	// ReplicaName marks the runs this replica screens.
	ReplicaName string
	// MaximumCandidateCount is at least one, whatever is set.
	MaximumCandidateCount int
	// TimeAllowance bounds one run; zero or less leaves it unbounded.
	TimeAllowance         time.Duration
	DefaultWarmupBarCount int
	RunRetention          time.Duration
	MarketDataRetention   time.Duration
}

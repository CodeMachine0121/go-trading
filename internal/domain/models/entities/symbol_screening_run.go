package entities

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// SymbolScreeningRun is the queued work the duty replica claims; the snapshot keeps it independent of later profile or script edits.
type SymbolScreeningRun struct {
	ID          uint                           `gorm:"column:id;primaryKey;index:idx_symbol_screening_runs_owner_id_id,priority:2,sort:desc;index:idx_symbol_screening_runs_status_id,priority:2"`
	OwnerID     uint                           `gorm:"column:owner_id;not null;index:idx_symbol_screening_runs_owner_id_id,priority:1"`
	ProfileID   *uint                          `gorm:"column:profile_id;index:idx_SymbolScreeningRuns_profile_id"`
	ProfileName string                         `gorm:"column:profile_name;size:128;not null"`
	Snapshot    dto.SymbolScreeningSnapshotDto `gorm:"column:snapshot;serializer:json;type:jsonb;not null"`
	Status      string                         `gorm:"column:status;size:16;not null;index:idx_symbol_screening_runs_status_id,priority:1"`
	// ProcessedCandidateCount counts candidates that reached a verdict, so progress never runs backwards.
	ProcessedCandidateCount int    `gorm:"column:processed_candidate_count;not null;default:0"`
	CandidateCount          int    `gorm:"column:candidate_count;not null"`
	ReplicaName             string `gorm:"column:replica_name;size:255;not null;default:''"`
	FailureReason           string `gorm:"column:failure_reason;type:text;not null;default:''"`
	// ContributionFailureReason says why the baseline could not be compared, without failing the run.
	ContributionFailureReason string     `gorm:"column:contribution_failure_reason;type:text;not null;default:''"`
	SubmittedAt               time.Time  `gorm:"column:submitted_at;type:timestamptz;not null"`
	StartedAt                 *time.Time `gorm:"column:started_at;type:timestamptz"`
	FinishedAt                *time.Time `gorm:"column:finished_at;type:timestamptz;index:idx_SymbolScreeningRuns_finished_at"`

	Owner      user.User                  `gorm:"foreignKey:OwnerID;constraint:fk_SymbolScreeningRuns_owner,OnDelete:CASCADE"`
	Profile    *SymbolScreeningProfile    `gorm:"foreignKey:ProfileID;constraint:fk_SymbolScreeningRuns_profile,OnDelete:SET NULL"`
	Candidates []SymbolScreeningCandidate `gorm:"foreignKey:RunID;constraint:fk_SymbolScreeningRuns_candidates,OnDelete:CASCADE"`
}

func (symbolScreeningRun SymbolScreeningRun) TableName() string {
	return "SymbolScreeningRuns"
}

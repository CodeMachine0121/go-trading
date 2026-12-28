package symbolscreening

// SymbolScreeningCandidate is one symbol of a run, with how far it came and what was found.
type SymbolScreeningCandidate struct {
	ID       uint                       `gorm:"column:id;primaryKey"`
	RunID    uint                       `gorm:"column:run_id;not null;index:idx_symbol_screening_candidates_run_id_position,priority:1"`
	Position int                        `gorm:"column:position;not null;index:idx_symbol_screening_candidates_run_id_position,priority:2"`
	Symbol   string                     `gorm:"column:symbol;size:64;not null"`
	Status   string                     `gorm:"column:status;size:16;not null"`
	Stage    string                     `gorm:"column:stage;size:32;not null;default:''"`
	Reason   string                     `gorm:"column:reason;type:text;not null;default:''"`
	Findings SymbolScreeningFindingsDto `gorm:"column:findings;serializer:json;type:jsonb;not null"`
	// RecommendationRank is nil until the run ranks its candidates at the end.
	RecommendationRank *int `gorm:"column:recommendation_rank"`
}

func (s SymbolScreeningCandidate) TableName() string {
	return "SymbolScreeningCandidates"
}

func (s SymbolScreeningCandidate) ToDto() SymbolScreeningCandidateDto {
	return SymbolScreeningCandidateDto{
		Symbol:             s.Symbol,
		Position:           s.Position,
		Status:             s.Status,
		Stage:              s.Stage,
		Reason:             s.Reason,
		Findings:           s.Findings,
		RecommendationRank: s.RecommendationRank,
	}
}

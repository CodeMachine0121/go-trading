package symbolscreening

import (
	"context"
)

//go:generate go tool mockgen -source=i_symbol_screening_candidate_repository.go -destination=i_symbol_screening_candidate_repository_mock.go -package=symbolscreening -self_package=github.com/CodeMachine0121/go-trading/internal/symbolscreening -mock_names=ISymbolScreeningCandidateRepository=MockSymbolScreeningCandidateRepository

type ISymbolScreeningCandidateRepository interface {
	FindByRun(executionContext context.Context, runID uint) ([]SymbolScreeningCandidate, error)
	Save(executionContext context.Context, candidate SymbolScreeningCandidate) error
	// CancelUnfinished marks every candidate still waiting or being screened as cancelled.
	CancelUnfinished(executionContext context.Context, runID uint) error
	CancelUnfinishedOfRuns(executionContext context.Context, runIDs []uint) error
}

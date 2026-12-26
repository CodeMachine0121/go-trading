package symbolscreening

import (
	"context"
)

//go:generate go tool mockgen -source=i_symbol_screening_profile_repository.go -destination=i_symbol_screening_profile_repository_mock.go -package=symbolscreening -self_package=github.com/CodeMachine0121/go-trading/internal/symbolscreening -mock_names=ISymbolScreeningProfileRepository=MockSymbolScreeningProfileRepository

type ISymbolScreeningProfileRepository interface {
	// Save creates a profile without an ID and rewrites the one with it.
	Save(executionContext context.Context, profile SymbolScreeningProfile) (SymbolScreeningProfile, error)
	FindOneOwned(executionContext context.Context, ownerID uint, id uint) (SymbolScreeningProfile, bool, error)
	FindAllByOwner(executionContext context.Context, ownerID uint) ([]SymbolScreeningProfile, error)
	// ExistsName ignores the profile being rewritten, so keeping one's own name is not a clash.
	ExistsName(executionContext context.Context, ownerID uint, name string, exceptID uint) (bool, error)
	DeleteOwned(executionContext context.Context, ownerID uint, id uint) error
	// FindNamesByStrategyScript names, in name order, the profiles screening with the script.
	FindNamesByStrategyScript(executionContext context.Context, strategyScriptID uint) ([]string, error)
}

package _interface

import (
	"context"
)

//go:generate go tool mockgen -source=i_symbol_screening_profile_name_reader.go -destination=mocks/mock_i_symbol_screening_profile_name_reader.go -package=mocks

// ISymbolScreeningProfileNameReader names the screening profiles that screen with a strategy script.
type ISymbolScreeningProfileNameReader interface {
	ReadNamesUsingStrategyScript(executionContext context.Context, strategyScriptID uint) ([]string, error)
}

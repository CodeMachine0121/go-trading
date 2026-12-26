package strategyscript

import (
	"context"
)

//go:generate go tool mockgen -source=i_symbol_screening_profile_name_reader.go -destination=i_symbol_screening_profile_name_reader_mock.go -package=strategyscript -self_package=github.com/CodeMachine0121/go-trading/internal/strategyscript -mock_names=ISymbolScreeningProfileNameReader=MockSymbolScreeningProfileNameReader

// ISymbolScreeningProfileNameReader names the screening profiles that screen with a strategy script.
type ISymbolScreeningProfileNameReader interface {
	ReadNamesUsingStrategyScript(executionContext context.Context, strategyScriptID uint) ([]string, error)
}

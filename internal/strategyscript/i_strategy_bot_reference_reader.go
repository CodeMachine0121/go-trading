package strategyscript

import (
	"context"
)

//go:generate go tool mockgen -source=i_strategy_bot_reference_reader.go -destination=i_strategy_bot_reference_reader_mock.go -package=strategyscript -self_package=github.com/CodeMachine0121/go-trading/internal/strategyscript -mock_names=IStrategyBotReferenceReader=MockStrategyBotReferenceReader

// IStrategyBotReferenceReader tells which strategy bots run a strategy script, so a rewrite of it can be refused or announced.
type IStrategyBotReferenceReader interface {
	// ReadReferencesToStrategyScript counts every bot that runs the script and names the owner's running ones, which the owner can stop.
	ReadReferencesToStrategyScript(
		executionContext context.Context, ownerID uint, strategyScriptID uint,
	) (StrategyScriptReferencesDto, error)
}

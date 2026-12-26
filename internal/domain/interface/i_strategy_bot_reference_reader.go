package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

//go:generate go tool mockgen -source=i_strategy_bot_reference_reader.go -destination=mocks/mock_i_strategy_bot_reference_reader.go -package=mocks

// IStrategyBotReferenceReader tells which strategy bots run a strategy script, so a rewrite of it can be refused or announced.
type IStrategyBotReferenceReader interface {
	// ReadReferencesToStrategyScript counts every bot that runs the script and names the owner's running ones, which the owner can stop.
	ReadReferencesToStrategyScript(
		executionContext context.Context, ownerID uint, strategyScriptID uint,
	) (dto.StrategyScriptReferencesDto, error)
}

package _interface

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
)

//go:generate go tool mockgen -source=i_strategy_bot_position_recorder.go -destination=mocks/mock_i_strategy_bot_position_recorder.go -package=mocks

// IStrategyBotPositionRecorder writes down what auto orders left a strategy bot holding.
type IStrategyBotPositionRecorder interface {
	// UpdateAutoOrderPosition writes only the auto-order position of one watched symbol and takes part in a surrounding transaction.
	UpdateAutoOrderPosition(
		executionContext context.Context, id uint, symbol string, position vo.AutoOrderPositionVo,
	) error
}

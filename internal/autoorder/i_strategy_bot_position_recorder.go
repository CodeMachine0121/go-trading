package autoorder

import (
	"context"
)

//go:generate go tool mockgen -source=i_strategy_bot_position_recorder.go -destination=i_strategy_bot_position_recorder_mock.go -package=autoorder -self_package=github.com/CodeMachine0121/go-trading/internal/autoorder -mock_names=IStrategyBotPositionRecorder=MockStrategyBotPositionRecorder

// IStrategyBotPositionRecorder writes down what auto orders left a strategy bot holding.
type IStrategyBotPositionRecorder interface {
	// UpdateAutoOrderPosition writes only the auto-order position of one watched symbol and takes part in a surrounding transaction.
	UpdateAutoOrderPosition(
		executionContext context.Context, id uint, symbol string, position AutoOrderPositionVo,
	) error
}

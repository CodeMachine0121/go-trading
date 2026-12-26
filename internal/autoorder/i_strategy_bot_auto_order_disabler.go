package autoorder

import "context"

//go:generate go tool mockgen -source=i_strategy_bot_auto_order_disabler.go -destination=i_strategy_bot_auto_order_disabler_mock.go -package=autoorder -self_package=github.com/CodeMachine0121/go-trading/internal/autoorder -mock_names=IStrategyBotAutoOrderDisabler=MockStrategyBotAutoOrderDisabler

// IStrategyBotAutoOrderDisabler takes auto order away from the strategy bots a trading key can no longer back.
type IStrategyBotAutoOrderDisabler interface {
	// DisableAutoOrderByOwner switches auto order off on the owner's bots of the given market data kinds, or on all of them when none is given; it takes part in a surrounding transaction.
	DisableAutoOrderByOwner(executionContext context.Context, ownerID uint, marketDataKinds []string) error
}

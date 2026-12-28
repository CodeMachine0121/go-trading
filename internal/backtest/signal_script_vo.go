package backtest

import "github.com/CodeMachine0121/go-trading/internal/strategyscript"

// SignalScriptVo is one script a replay reads signals from, with its declared parameters resolved.
type SignalScriptVo struct {
	Script     string
	Parameters strategyscript.StrategyScriptParametersDomain
}

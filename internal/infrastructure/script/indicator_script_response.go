package script

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

// scriptTypes are the types of ours a script can name, so the interpreter can name them in what it says about a script.
var scriptTypes = []reflect.Type{
	reflect.TypeFor[kcandle.KCandleVo](), reflect.TypeFor[contractkcandle.ContractKCandleVo](), reflect.TypeFor[contractkcandle.PriceLineVo](),
	reflect.TypeFor[contractkcandle.OrderFlowFootprintVo](), reflect.TypeFor[contractkcandle.OrderFlowPriceLevelVo](), reflect.TypeFor[position.SignalVo](),
}

// indicatorScriptResponse is one message from the compartment: a replay sends one element message per bar as it goes, then a closing message that holds single-run values, nothing, or a failure.
type indicatorScriptResponse struct {
	Values         indicatorValuesWire
	ElementValues  indicatorValuesWire
	IsElement      bool
	FailureMessage string
	HasFailure     bool
	// UndeclaredParameterName is a separate field so callers never parse it out of the message.
	UndeclaredParameterName string
	HasUndeclaredParameter  bool
}

// failure rebuilds the compartment's error as the service's sentinel; nil means success.
func (response indicatorScriptResponse) failure() error {
	if response.HasUndeclaredParameter {
		return domains.UndeclaredParameter(response.UndeclaredParameterName)
	}
	if !response.HasFailure {
		return nil
	}

	// The message already starts with the sentinel's prefix, so it is not wrapped a second time.
	return fmt.Errorf("%w%s", strategyscript.ErrIndicatorScriptFailed,
		strings.TrimPrefix(response.FailureMessage, strategyscript.ErrIndicatorScriptFailed.Error()))
}

func (response indicatorScriptResponse) values() map[string]vo.IndicatorValueVo {
	return response.Values.toIndicatorValues()
}

func newElementIndicatorScriptResponse(indicatorValues map[string]vo.IndicatorValueVo) indicatorScriptResponse {
	return indicatorScriptResponse{ElementValues: newIndicatorValuesWire(indicatorValues), IsElement: true}
}

func newFailedIndicatorScriptResponse(runError error) indicatorScriptResponse {
	if parameterName, isUndeclared := domains.UndeclaredParameterName(runError); isUndeclared {
		return indicatorScriptResponse{UndeclaredParameterName: parameterName, HasUndeclaredParameter: true}
	}
	if !errors.Is(runError, strategyscript.ErrIndicatorScriptFailed) {
		runError = fmt.Errorf("%w: %w", strategyscript.ErrIndicatorScriptFailed, runError)
	}

	return indicatorScriptResponse{
		FailureMessage: wiretypename.KeepInScript(runError.Error(), scriptTypes...), HasFailure: true,
	}
}

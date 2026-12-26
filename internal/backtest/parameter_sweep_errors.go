package backtest

import "errors"

// ErrParameterSweepInvalid marks a sweep refused at submit, before any run is recorded; the message says which axis and why.
var ErrParameterSweepInvalid = errors.New("parameter sweep invalid")

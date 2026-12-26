package backtest

import "errors"

// ErrWalkForwardValidationInvalid marks a walk-forward validation refused at submit, before any run is recorded; the message says why.
var ErrWalkForwardValidationInvalid = errors.New("walk-forward validation invalid")

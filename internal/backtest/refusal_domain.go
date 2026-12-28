package backtest

import (
	"errors"
	"fmt"
)

// ErrBacktestValidation marks a replay request the caller must fix; knob mismatches and script failures keep their own
// sentinels.
var ErrBacktestValidation = errors.New("backtest validation failed")

// Field names a refusal can point at; callers translate them into their own UI labels.
const (
	// BacktestTimeRangeField covers both moments and the aggregation interval.
	BacktestTimeRangeField           = "timeRange"
	BacktestInitialCapitalField      = "initialCapital"
	BacktestPositionSizingValueField = "positionSizingValue"
	BacktestTradingModeField         = "tradingMode"
	// BacktestExitLevelsField covers both exit distances; the message says which.
	BacktestExitLevelsField = "exitLevels"
	// BacktestTransactionCostsField covers both cost rates; the message says which.
	BacktestTransactionCostsField = "transactionCosts"
	// BacktestLeverageField covers the multiplier and maintenance margin rate; the message says which.
	BacktestLeverageField      = "leverage"
	BacktestSignalSourcesField = "signalSources"
	// BacktestSlippageField is how far every replay fill lands on the wrong side of its price.
	BacktestSlippageField = "slippage"
	// BacktestMaintenanceMarginRateField marks a rate the caller supplied, which only the symbol's ladder may set.
	BacktestMaintenanceMarginRateField = "maintenanceMarginRate"
	BacktestFillTimingField            = "fillTiming"
	BacktestValidationStartTimeField   = "validationStartTime"

	BacktestExecutionModeField            = "executionMode"
	BacktestAllowScaleInField             = "allowScaleIn"
	BacktestRecurringDepositField         = "recurringDeposit"
	BacktestRecurringDepositAmountField   = "recurringDeposit.amount"
	BacktestRecurringDepositIntervalField = "recurringDeposit.interval"
	BacktestRecurringDepositDayField      = "recurringDeposit.depositDay"
	BacktestForceDeployDaysBeforeEndField = "recurringDeposit.forceDeployDaysBeforeEnd"
	BacktestOrderSizingField              = "orderSizing"
	BacktestOrderSizingModeField          = "orderSizing.mode"
	BacktestOrderSizingValueField         = "orderSizing.value"
	BacktestPortfolioSymbolsField         = "portfolio.symbols"
	BacktestPortfolioWeightsField         = "portfolio.weights"
	BacktestParameterSweepField           = "parameterSweep"
	BacktestWalkForwardValidationField    = "walkForwardValidation"
)

// BacktestFieldName extracts the field a refusal is about, so callers never match on message text.
func BacktestFieldName(err error) (string, bool) {
	var fieldError *backtestFieldError
	if !errors.As(err, &fieldError) {
		return "", false
	}

	return fieldError.field, true
}

// BacktestValidationFailure refuses one named field of a request, so a caller can point at it.
func BacktestValidationFailure(field string, reason string) error {
	return &backtestFieldError{field: field, reason: reason}
}

type backtestFieldError struct {
	field  string
	reason string
}

func (b *backtestFieldError) Error() string {
	return fmt.Sprintf("%v: %s", ErrBacktestValidation, b.reason)
}

func (b *backtestFieldError) Unwrap() error {
	return ErrBacktestValidation
}

// notEnoughKCandlesForBacktest is the single refusal for any stretch too short to replay.
func notEnoughKCandlesForBacktest(availableKCandleCount int) error {
	return BacktestValidationFailure(BacktestTimeRangeField, fmt.Sprintf(
		"這段期間湊不出足夠的 K 線，目前湊得出 %d 根，至少需要 %d 根",
		availableKCandleCount, minimumBacktestKCandleCount))
}

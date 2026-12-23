package dto

// BacktestExecutionDto is how a spot replay spends its money, as declared; its zero value is the single position every replay used before accumulation existed.
type BacktestExecutionDto struct {
	ExecutionMode string `json:"executionMode,omitempty"`
	// AllowScaleIn is nil when undeclared, since accumulating defaults it to true.
	AllowScaleIn     *bool                `json:"allowScaleIn,omitempty"`
	RecurringDeposit *RecurringDepositDto `json:"recurringDeposit,omitempty"`
	OrderSizing      *OrderSizingDto      `json:"orderSizing,omitempty"`
}

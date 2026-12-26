package domains

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// DcaPlanDomain is the validated way a replay accumulates out of recurring deposits; its zero value does not accumulate and leaves the single-position rules alone.
type DcaPlanDomain struct {
	accumulates            bool
	allowsScaleIn          bool
	depositAmount          decimal.Decimal
	depositInterval        DepositIntervalDomain
	forcedPurchaseDayCount int
	trancheMode            backtest.OrderSizingModeVo
	trancheAmount          decimal.Decimal
}

// NewDcaPlanDomain refuses accumulation settings on a single position rather than ignoring them, since the report would silently answer a different question.
func NewDcaPlanDomain(execution backtest.BacktestExecutionDto) (DcaPlanDomain, error) {
	executionMode := strings.TrimSpace(execution.ExecutionMode)
	if executionMode == "" || strings.EqualFold(executionMode, string(backtest.BacktestExecutionModeSinglePosition)) {
		switch {
		case execution.RecurringDeposit != nil:
			return DcaPlanDomain{}, BacktestValidationFailure(
				BacktestRecurringDepositField, "定期入金只有定期定額累積（dcaAccumulation）用得到，單一倉位不能帶")
		case execution.OrderSizing != nil:
			return DcaPlanDomain{}, BacktestValidationFailure(
				BacktestOrderSizingField, "單筆下單金額只有定期定額累積（dcaAccumulation）用得到，單一倉位請用 positionSizingMode")
		case execution.AllowScaleIn != nil && *execution.AllowScaleIn:
			return DcaPlanDomain{}, BacktestValidationFailure(
				BacktestAllowScaleInField, "持有中加碼只有定期定額累積（dcaAccumulation）用得到，單一倉位不能開")
		}

		return DcaPlanDomain{}, nil
	}
	if !strings.EqualFold(executionMode, string(backtest.BacktestExecutionModeDcaAccumulation)) {
		return DcaPlanDomain{}, BacktestValidationFailure(BacktestExecutionModeField, fmt.Sprintf(
			"執行模式只能是 %s（單一倉位）或 %s（定期定額累積）",
			backtest.BacktestExecutionModeSinglePosition, backtest.BacktestExecutionModeDcaAccumulation))
	}

	deposit := execution.RecurringDeposit
	if deposit == nil {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestRecurringDepositField, "定期定額累積一定要說每期入金多少")
	}
	if !deposit.Amount.IsPositive() {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestRecurringDepositAmountField, "每期入金金額必須大於零")
	}
	depositInterval, intervalError := NewDepositIntervalDomain(deposit.Interval)
	if intervalError != nil {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestRecurringDepositIntervalField, intervalError.Error())
	}
	if depositDay := strings.TrimSpace(deposit.DepositDay); depositDay != "" &&
		!strings.EqualFold(depositDay, string(backtest.DepositDayFirstTradingDay)) {
		return DcaPlanDomain{}, BacktestValidationFailure(BacktestRecurringDepositDayField, fmt.Sprintf(
			"入金日目前只能是 %s（每期第一個交易日）", backtest.DepositDayFirstTradingDay))
	}
	if deposit.ForceDeployDaysBeforeEnd < 0 {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestForceDeployDaysBeforeEndField, "期末強制買進的天數不得為負——不要強制買進請填 0")
	}

	sizing := execution.OrderSizing
	if sizing == nil {
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestOrderSizingField, "定期定額累積一定要說一次買入信號花多少")
	}
	plan := DcaPlanDomain{
		accumulates:            true,
		allowsScaleIn:          execution.AllowScaleIn == nil || *execution.AllowScaleIn,
		depositAmount:          deposit.Amount,
		depositInterval:        depositInterval,
		forcedPurchaseDayCount: deposit.ForceDeployDaysBeforeEnd,
	}
	switch trancheMode := strings.TrimSpace(sizing.Mode); {
	case strings.EqualFold(trancheMode, string(backtest.OrderSizingModeHalfRemainingBudget)):
		plan.trancheMode = backtest.OrderSizingModeHalfRemainingBudget
	case !strings.EqualFold(trancheMode, string(backtest.OrderSizingModeFixedAmount)):
		return DcaPlanDomain{}, BacktestValidationFailure(BacktestOrderSizingModeField, fmt.Sprintf(
			"單筆下單金額只能是 %s（固定金額）或 %s（當期剩餘預算的一半）",
			backtest.OrderSizingModeFixedAmount, backtest.OrderSizingModeHalfRemainingBudget))
	case !sizing.Value.IsPositive():
		return DcaPlanDomain{}, BacktestValidationFailure(
			BacktestOrderSizingValueField, "固定的單筆下單金額必須大於零")
	default:
		plan.trancheMode, plan.trancheAmount = backtest.OrderSizingModeFixedAmount, sizing.Value
	}

	return plan, nil
}

func (planDomain DcaPlanDomain) Accumulates() bool {
	return planDomain.accumulates
}

func (planDomain DcaPlanDomain) ExecutionMode() backtest.BacktestExecutionModeVo {
	if planDomain.accumulates {
		return backtest.BacktestExecutionModeDcaAccumulation
	}

	return backtest.BacktestExecutionModeSinglePosition
}

// Settle refuses what an accumulating replay cannot use and fills in its own default fill timing; a single position's request comes back untouched.
func (planDomain DcaPlanDomain) Settle(requestDto backtest.BacktestRequestDto) (backtest.BacktestRequestDto, error) {
	if !planDomain.accumulates {
		return requestDto, nil
	}

	switch {
	case !requestDto.InitialCapital.IsZero():
		return backtest.BacktestRequestDto{}, BacktestValidationFailure(
			BacktestInitialCapitalField, "定期定額累積從零開始、只靠定期入金，不能另外給初始資金")
	case strings.TrimSpace(requestDto.PositionSizingMode) != "" || !requestDto.PositionSizingValue.IsZero():
		return backtest.BacktestRequestDto{}, BacktestValidationFailure(
			BacktestPositionSizingValueField, "定期定額累積用單筆下單金額（orderSizing）決定買多少，不能另外給每次開倉押多少")
	case !requestDto.StopLossPercentage.IsZero() || !requestDto.TakeProfitPercentage.IsZero():
		return backtest.BacktestRequestDto{}, BacktestValidationFailure(
			BacktestExitLevelsField, "定期定額累積只買不賣，不能設停損或停利")
	case !requestDto.ValidationStartTime.IsZero():
		return backtest.BacktestRequestDto{}, BacktestValidationFailure(
			BacktestValidationStartTimeField, "定期定額累積不能切成樣本內與驗證兩段")
	}
	if strings.TrimSpace(requestDto.FillTiming) == "" {
		requestDto.FillTiming = string(backtest.FillTimingNextOpen)
	}

	return requestDto, nil
}

// TrancheFrom is what one buy signal spends, never more than what is left of the period's budget.
func (planDomain DcaPlanDomain) TrancheFrom(remainingBudget decimal.Decimal) decimal.Decimal {
	if planDomain.trancheMode == backtest.OrderSizingModeHalfRemainingBudget {
		return remainingBudget.Div(decimal.NewFromInt(2))
	}

	return decimal.Min(planDomain.trancheAmount, remainingBudget)
}

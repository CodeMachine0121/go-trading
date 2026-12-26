package domains

import (
	"github.com/CodeMachine0121/go-trading/internal/backtest"
)

// ContractReplayExecutionDomain is a gate that refuses spot-only ways of spending money on a contract replay; it carries no state.
type ContractReplayExecutionDomain struct{}

// NewContractReplayExecutionDomain refuses any such declaration, the single-position default included, rather than reporting a replay that ignored it.
func NewContractReplayExecutionDomain(
	execution backtest.BacktestExecutionDto, portfolio *backtest.BacktestPortfolioDto,
) (ContractReplayExecutionDomain, error) {
	refusedField := ""
	switch {
	case execution.ExecutionMode != "":
		refusedField = BacktestExecutionModeField
	case execution.AllowScaleIn != nil:
		refusedField = BacktestAllowScaleInField
	case execution.RecurringDeposit != nil:
		refusedField = BacktestRecurringDepositField
	case execution.OrderSizing != nil:
		refusedField = BacktestOrderSizingField
	case portfolio != nil:
		refusedField = BacktestPortfolioSymbolsField
	default:
		return ContractReplayExecutionDomain{}, nil
	}

	return ContractReplayExecutionDomain{}, BacktestValidationFailure(
		refusedField, "只有現貨回測支援執行模式、定期定額累積與投資組合，合約回測不能帶")
}

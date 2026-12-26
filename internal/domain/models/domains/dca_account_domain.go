package domains

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// DcaAccountDomain starts empty, takes deposits and only ever buys; the first-day baseline is another of these that spends each deposit at once, so both pay by the same rules.
type DcaAccountDomain struct {
	symbol        string
	plan          DcaPlanDomain
	positionTerms position.BacktestPositionTermsDomain
	cash          decimal.Decimal
	// remainingBudget is what is left of the current deposit; older unspent cash is no longer part of it.
	remainingBudget  decimal.Decimal
	totalDeposited   decimal.Decimal
	totalSpent       decimal.Decimal
	units            decimal.Decimal
	depositDtos      []dto.DcaDepositDto
	orderDtos        []dto.DcaOrderDto
	transactionCosts decimal.Decimal
}

func NewDcaAccountDomain(
	symbol string, plan DcaPlanDomain, positionTerms position.BacktestPositionTermsDomain,
) *DcaAccountDomain {
	return &DcaAccountDomain{
		symbol:        symbol,
		plan:          plan,
		positionTerms: positionTerms,
		depositDtos:   make([]dto.DcaDepositDto, 0),
		orderDtos:     make([]dto.DcaOrderDto, 0),
	}
}

// Deposit resets the budget to this deposit instead of adding to it, and answers how much was paid in.
func (accountDomain *DcaAccountDomain) Deposit(depositTime time.Time) decimal.Decimal {
	amount := accountDomain.plan.depositAmount
	accountDomain.cash = accountDomain.cash.Add(amount)
	accountDomain.totalDeposited = accountDomain.totalDeposited.Add(amount)
	accountDomain.remainingBudget = amount
	accountDomain.depositDtos = append(accountDomain.depositDtos, dto.DcaDepositDto{
		Symbol:                accountDomain.symbol,
		Time:                  depositTime,
		Amount:                amount,
		CashBalance:           accountDomain.cash,
		RemainingBudget:       accountDomain.remainingBudget,
		TotalDepositedCapital: accountDomain.totalDeposited,
	})

	return amount
}

// BuyOnSignal ignores every signal but a buy, since an accumulating account never sells.
func (accountDomain *DcaAccountDomain) BuyOnSignal(
	signal position.SignalDomain, fillTime time.Time, fillPrice decimal.Decimal,
) {
	if signal.TargetPosition() != position.TargetPositionLong {
		return
	}
	if accountDomain.units.IsPositive() && !accountDomain.plan.allowsScaleIn {
		return
	}

	accountDomain.spend(accountDomain.plan.TrancheFrom(accountDomain.remainingBudget),
		vo.DcaOrderReasonSignal, fillTime, fillPrice)
}

// SpendRemainingBudget buys with whatever is left of the period's budget, scale-in or not.
func (accountDomain *DcaAccountDomain) SpendRemainingBudget(fillTime time.Time, fillPrice decimal.Decimal) {
	accountDomain.spend(accountDomain.remainingBudget,
		vo.DcaOrderReasonForceDeployAtPeriodEnd, fillTime, fillPrice)
}

func (accountDomain *DcaAccountDomain) spend(
	amount decimal.Decimal, reason vo.DcaOrderReasonVo, fillTime time.Time, fillPrice decimal.Decimal,
) {
	purchase, isAffordable := accountDomain.positionTerms.PurchaseFor(amount, fillPrice)
	if !isAffordable {
		return
	}

	accountDomain.cash = accountDomain.cash.Sub(amount)
	accountDomain.remainingBudget = accountDomain.remainingBudget.Sub(amount)
	accountDomain.totalSpent = accountDomain.totalSpent.Add(amount)
	accountDomain.units = accountDomain.units.Add(purchase.Units)
	accountDomain.transactionCosts = accountDomain.transactionCosts.Add(purchase.TransactionCost)
	accountDomain.orderDtos = append(accountDomain.orderDtos, dto.DcaOrderDto{
		Symbol:            accountDomain.symbol,
		Time:              fillTime,
		Reason:            string(reason),
		Amount:            amount,
		Price:             purchase.Price,
		Units:             purchase.Units,
		TransactionCost:   purchase.TransactionCost,
		CashBalance:       accountDomain.cash,
		RemainingBudget:   accountDomain.remainingBudget,
		AverageEntryPrice: accountDomain.AverageEntryPrice().Decimal,
	})
}

func (accountDomain *DcaAccountDomain) EquityAt(closePrice decimal.Decimal) decimal.Decimal {
	return accountDomain.cash.Add(accountDomain.units.Mul(closePrice))
}

func (accountDomain *DcaAccountDomain) TotalTransactionCost() decimal.Decimal {
	return accountDomain.transactionCosts
}

func (accountDomain *DcaAccountDomain) DepositDtos() []dto.DcaDepositDto {
	return accountDomain.depositDtos
}

func (accountDomain *DcaAccountDomain) OrderDtos() []dto.DcaOrderDto {
	return accountDomain.orderDtos
}

// AverageEntryPrice includes costs, and is null when nothing was bought so it is not read as a free share.
func (accountDomain *DcaAccountDomain) AverageEntryPrice() decimal.NullDecimal {
	if !accountDomain.units.IsPositive() {
		return decimal.NullDecimal{}
	}

	return decimal.NewNullDecimal(accountDomain.totalSpent.Div(accountDomain.units))
}

func (accountDomain *DcaAccountDomain) ComparedWith(baseline *DcaAccountDomain) dto.DcaBaselineComparisonDto {
	comparisonDto := dto.DcaBaselineComparisonDto{
		BaselineAverageEntryPrice: baseline.AverageEntryPrice(),
		StrategyAverageEntryPrice: accountDomain.AverageEntryPrice(),
		ExcessShares:              accountDomain.units.Sub(baseline.units),
	}
	if comparisonDto.BaselineAverageEntryPrice.Valid && comparisonDto.StrategyAverageEntryPrice.Valid {
		baselineAverage := comparisonDto.BaselineAverageEntryPrice.Decimal
		costReductionRate, _ := baselineAverage.Sub(comparisonDto.StrategyAverageEntryPrice.Decimal).
			Div(baselineAverage).Float64()
		comparisonDto.CostReductionRate = &costReductionRate
	}

	return comparisonDto
}

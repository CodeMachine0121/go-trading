package tradejournal

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

const outcomeUnavailableNotClosed = "notClosed"

// contractPlausibleFeeRateBand is far wider than any contract venue's rate, so only a fee written against the wrong
// unit falls outside it.
var contractPlausibleFeeRateBand = PlausibleFeeRateBandVo{
	LowestPercentage:  decimal.RequireFromString("0.001"),
	HighestPercentage: decimal.RequireFromString("0.5"),
}

// ContractTradeOutcomeDomain puts a trade's fills, plan and market facts together into what it came to.
type ContractTradeOutcomeDomain struct {
	record      ContractTradeRecordDomain
	ledger      TradeLedgerDomain
	figures     TradeOutcomeDomain
	funding     ContractTradeFundingDto
	liquidation ContractTradeLiquidationDomain
}

func NewContractTradeOutcomeDomain(
	recordDomain ContractTradeRecordDomain, facts ContractTradeMarketFactsVo,
) ContractTradeOutcomeDomain {
	ledger, direction := recordDomain.Ledger(), recordDomain.Direction()

	return ContractTradeOutcomeDomain{
		record: recordDomain,
		ledger: ledger,
		figures: NewTradeOutcomeDomain(
			ledger, direction, recordDomain.IsOpen(), recordDomain.record.PlannedStopLossPrice, facts.ToPriceFacts()),
		funding:     NewContractTradeFundingDomain(ledger, direction).FundingFor(facts),
		liquidation: NewContractTradeLiquidationDomain(ledger, direction, recordDomain.record.Leverage),
	}
}

// WithTradingRules asks for a liquidation estimate; hasTradingRules false means the symbol has no specification yet.
func (c ContractTradeOutcomeDomain) WithTradingRules(
	tradingRules position.ContractTradingRulesDomain, hasTradingRules bool,
) ContractTradeOutcomeDomain {
	c.liquidation = c.liquidation.WithTradingRules(tradingRules, hasTradingRules)

	return c
}

func (c ContractTradeOutcomeDomain) Outcome() ContractTradeOutcomeDto {
	ledger, figures, funding := c.ledger, c.figures, c.funding
	isHeld := c.record.IsOpen()

	totalFee := ledger.TotalFee()
	netProfit := figures.GrossProfit().Sub(totalFee)
	if funding.Available {
		netProfit = netProfit.Add(funding.Amount)
	}

	entryNotional := ledger.EntryValue()
	entryMargin := entryNotional.DivRound(c.record.EntryLeverage(), averagePriceScale)

	outcomeDto := ContractTradeOutcomeDto{
		GrossProfit:                figures.GrossProfit(),
		TotalFee:                   totalFee,
		FeeRateMissing:             c.record.IsFeeRateMissing(),
		Funding:                    funding,
		NetProfit:                  netProfit,
		NetProfitExcludesFunding:   !funding.Available,
		PlannedRisk:                figures.PlannedRisk(),
		RMultiple:                  figures.RMultipleOf(netProfit),
		RMultipleUnavailableReason: figures.RMultipleUnavailableReason(),
		Excursion:                  figures.Excursion(),
		ProfitCaptureRate:          figures.ProfitCaptureRate(),
		FloatingProfit:             figures.FloatingProfit(),
		LiquidationPrice:           c.liquidation.Estimate(isHeld),
		EntrySlippagePercentage:    figures.EntrySlippagePercentage(c.record.record.SourceReferencePrice),
		EntryNotional:              entryNotional,
		EntryMargin:                entryMargin,
		ImplausibleFeeFillIDs:      ledger.ImplausibleFeeFillIDs(contractPlausibleFeeRateBand),
	}

	switch {
	case isHeld:
		outcomeDto.ReturnOnMarginUnavailableReason = outcomeUnavailableNotClosed
	case entryMargin.IsPositive():
		returnOnMarginPercentage := netProfit.Div(entryMargin).Mul(tradeJournalHundredPercent).InexactFloat64()
		outcomeDto.ReturnOnMarginPercentage = &returnOnMarginPercentage
	}

	return outcomeDto
}

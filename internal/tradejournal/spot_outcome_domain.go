package tradejournal

import (
	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/position"
)

// SpotTradeOutcomeDomain puts a spot trade's buys, sells, plan and market facts together into what it came to; spot is only ever long.
type SpotTradeOutcomeDomain struct {
	ledger         TradeLedgerDomain
	figures        TradeOutcomeDomain
	referencePrice decimal.NullDecimal
}

func NewSpotTradeOutcomeDomain(recordDomain SpotTradeRecordDomain, facts TradePriceFactsVo) SpotTradeOutcomeDomain {
	record, ledger := recordDomain.record, recordDomain.Ledger()

	return SpotTradeOutcomeDomain{
		ledger: ledger,
		figures: NewTradeOutcomeDomain(
			ledger, position.PositionDirectionLong, recordDomain.IsOpen(), record.PlannedStopLossPrice, facts),
		referencePrice: record.SourceReferencePrice,
	}
}

func (outcomeDomain SpotTradeOutcomeDomain) Outcome() SpotTradeOutcomeDto {
	figures := outcomeDomain.figures
	totalFee := outcomeDomain.ledger.TotalFee()
	netProfit := figures.GrossProfit().Sub(totalFee)
	buyCost := outcomeDomain.ledger.EntryValue()

	outcomeDto := SpotTradeOutcomeDto{
		GrossProfit:                figures.GrossProfit(),
		TotalFee:                   totalFee,
		NetProfit:                  netProfit,
		BuyCost:                    buyCost,
		PlannedRisk:                figures.PlannedRisk(),
		RMultiple:                  figures.RMultipleOf(netProfit),
		RMultipleUnavailableReason: figures.RMultipleUnavailableReason(),
		Excursion:                  figures.Excursion(),
		ProfitCaptureRate:          figures.ProfitCaptureRate(),
		FloatingProfit:             figures.FloatingProfit(),
		EntrySlippagePercentage:    figures.EntrySlippagePercentage(outcomeDomain.referencePrice),
	}

	if buyCost.IsPositive() {
		returnRate := netProfit.Div(buyCost).InexactFloat64()
		outcomeDto.ReturnRate = &returnRate
	}

	return outcomeDto
}

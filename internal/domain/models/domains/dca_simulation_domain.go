package domains

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/vo"
	"github.com/shopspring/decimal"
)

// DcaSimulationDomain replays an accumulating account candle by candle, with its first-day baseline and buy-and-hold beside it, as pure arithmetic.
type DcaSimulationDomain struct {
	symbol        string
	plan          DcaPlanDomain
	positionTerms BacktestPositionTermsDomain
	fillTiming    BacktestFillTimingDomain
	calendar      DepositPeriodCalendarDomain
	inputKCandles []vo.KCandleVo
	// signals holds exactly one opinion per candle.
	signals            []SignalDomain
	tradingDaysPerYear int
}

func NewDcaSimulationDomain(
	symbol string,
	plan DcaPlanDomain,
	positionTerms BacktestPositionTermsDomain,
	fillTiming BacktestFillTimingDomain,
	calendar DepositPeriodCalendarDomain,
	inputKCandles []vo.KCandleVo,
	signals []SignalDomain,
	tradingDaysPerYear int,
) DcaSimulationDomain {
	return DcaSimulationDomain{
		symbol:             symbol,
		plan:               plan,
		positionTerms:      positionTerms,
		fillTiming:         fillTiming,
		calendar:           calendar,
		inputKCandles:      inputKCandles,
		signals:            signals,
		tradingDaysPerYear: tradingDaysPerYear,
	}
}

// ToDto walks once in the order that keeps a report honest: a deposit lands, then what was decided is bought, then the account is valued.
func (simulationDomain DcaSimulationDomain) ToDto() dto.BacktestResultDto {
	strategy := NewDcaAccountDomain(simulationDomain.symbol, simulationDomain.plan, simulationDomain.positionTerms)
	baseline := NewDcaAccountDomain(simulationDomain.symbol, simulationDomain.plan, simulationDomain.positionTerms)
	ledger := NewCashFlowLedgerDomain()
	// The benchmark is measured against the unit value, which also starts at one.
	buyAndHold := simulationDomain.positionTerms.BuyAndHold(oneWhole)
	fillsAtNextOpen := simulationDomain.fillTiming.FillsAtNextOpen()

	for candleIndex, inputKCandle := range simulationDomain.inputKCandles {
		candleTime := time.Unix(inputKCandle.OpenTimeUnixSeconds, 0).UTC()
		openPrice := decimal.NewFromFloat(inputKCandle.Open)
		closePrice := decimal.NewFromFloat(inputKCandle.Close)
		fillPrice := closePrice
		if fillsAtNextOpen {
			fillPrice = openPrice
		}

		deposited := decimal.Zero
		if simulationDomain.calendar.ReceivesDepositAt(candleIndex) {
			deposited = strategy.Deposit(candleTime)
			baseline.Deposit(candleTime)
			baseline.SpendRemainingBudget(candleTime, fillPrice)
		}

		// decidingIndex is the candle whose decision fills now; the first candle has none before it to fill at its open.
		decidingIndex := candleIndex
		if fillsAtNextOpen {
			decidingIndex = candleIndex - 1
		}
		if decidingIndex >= 0 {
			strategy.BuyOnSignal(simulationDomain.signals[decidingIndex], candleTime, fillPrice)
			buyAndHold.FillAt(fillPrice)
			if simulationDomain.calendar.ForcesPurchaseAfter(decidingIndex) &&
				simulationDomain.calendar.ContinuesPeriodAfter(decidingIndex) {
				strategy.SpendRemainingBudget(candleTime, fillPrice)
			}
		}
		// Decided on the period's last candle, a forced purchase cannot wait for an open that belongs to the next period.
		if simulationDomain.calendar.ForcesPurchaseAfter(candleIndex) &&
			!simulationDomain.calendar.ContinuesPeriodAfter(candleIndex) {
			strategy.SpendRemainingBudget(candleTime, closePrice)
		}

		ledger.Record(candleTime, deposited, strategy.EquityAt(closePrice))
		buyAndHold.Record(candleTime, closePrice)
	}

	reportDto := NewDcaPerformanceDomain(ledger, simulationDomain.calendar.CompleteMonths(),
		strategy.DepositDtos(), strategy.OrderDtos()).ToDto()
	comparisonDto := strategy.ComparedWith(baseline)
	reportDto.DcaBaselineComparison = &comparisonDto

	return dto.BacktestResultDto{
		FillTiming:      string(simulationDomain.fillTiming.Value()),
		UsedCandleCount: len(simulationDomain.inputKCandles),
		Summary: dto.BacktestSummaryDto{
			InitialCapital:       decimal.Zero,
			FinalEquity:          ledger.moneyCurve.FinalEquity(),
			TotalReturnRate:      ledger.TimeWeightedReturn(),
			MaximumDrawdown:      ledger.unitValueCurve.MaximumDrawdown(),
			PositionOpenCount:    len(strategy.OrderDtos()),
			TotalTransactionCost: strategy.TotalTransactionCost(),
			BacktestRiskAdjustedReturnDto: ledger.unitValueCurve.RiskAdjustedReturnDto(
				simulationDomain.tradingDaysPerYear),
			BacktestBuyAndHoldBenchmarkDto: buyAndHold.ToDto(ledger.unitValueCurve.FinalEquity()),
		},
		ClosedTrades: []dto.ClosedTradeDto{},
		EquityCurve:  ledger.moneyCurve.PointDtos(),
		DcaReportDto: &reportDto,
	}
}

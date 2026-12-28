package position

import (
	"errors"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// BacktestPositionDomain is a replay's single long spot position; unit count and exit prices are fixed at entry so
// valuations never drift from re-division.
type BacktestPositionDomain struct {
	entryTime  time.Time
	entryPrice decimal.Decimal
	// stake is both the cash withdrawn and the amount at risk, since spot borrows nothing.
	stake      decimal.Decimal
	unitCount  decimal.Decimal
	exitPrices ExitPricesVo
	// transactionCosts are carried so the exit is charged at the rates the position was opened under.
	transactionCosts TransactionCostsDomain
	// slippage is carried for the same reason: every exit fills under the terms the position was opened under.
	slippage SlippageDomain
	// entryCost is fixed at entry and is the only record that it was already paid.
	entryCost decimal.Decimal
}

func (b BacktestPositionDomain) Stake() decimal.Decimal {
	return b.stake
}

func (b BacktestPositionDomain) EntryCost() decimal.Decimal {
	return b.entryCost
}

func (b BacktestPositionDomain) ProfitAt(
	price decimal.Decimal,
) decimal.Decimal {
	return b.unitCount.Mul(
		price.Sub(b.entryPrice))
}

// ValueAt is the stake plus profit at price, deliberately gross of exit cost, which is only deducted when the position
// is actually closed. A replay ending with an open position therefore reports final equity one exit charge too high.
func (b BacktestPositionDomain) ValueAt(
	price decimal.Decimal,
) decimal.Decimal {
	return b.stake.Add(b.ProfitAt(price))
}

// ExitOn checks the candle's low and high (not its close) against the exit prices, testing the stop first so bars
// touching both never flatter the strategy. A stop gapped through at the open fills at the open; a gapped take profit
// still fills at its own price, which can only understate it. Touches are judged on the unslipped levels; only the fill
// itself is moved down by slippage.
func (b BacktestPositionDomain) ExitOn(
	kCandle kcandle.KCandleVo, exitTime time.Time,
) (ClosedTradeVo, bool) {
	candleHigh := decimal.NewFromFloat(kCandle.High)
	candleLow := decimal.NewFromFloat(kCandle.Low)

	if b.exitPrices.HasStopLoss &&
		candleLow.LessThanOrEqual(b.exitPrices.StopLossPrice) {
		return b.ClosedAt(
			exitTime, b.slippage.SellingAt(
				decimal.Min(decimal.NewFromFloat(kCandle.Open),
					b.exitPrices.StopLossPrice)),
			TradeExitReasonStopLoss), true
	}

	if b.exitPrices.HasTakeProfit &&
		candleHigh.GreaterThanOrEqual(b.exitPrices.TakeProfitPrice) {
		return b.ClosedAt(
			exitTime, b.slippage.SellingAt(
				b.exitPrices.TakeProfitPrice),
			TradeExitReasonTakeProfit), true
	}

	return ClosedTradeVo{}, false
}

// ClosedBySignalAt sells at the fill price moved down by slippage.
func (b BacktestPositionDomain) ClosedBySignalAt(
	exitTime time.Time, fillPrice decimal.Decimal,
) ClosedTradeVo {
	return b.ClosedAt(
		exitTime, b.slippage.SellingAt(fillPrice), TradeExitReasonSignal)
}

// ClosedAt records the exit reason explicitly and reports profit net of both charges, so the win rate cannot flatter a
// strategy whose edge is eaten by costs.
func (b BacktestPositionDomain) ClosedAt(
	exitTime time.Time, exitPrice decimal.Decimal, exitReason TradeExitReasonVo,
) ClosedTradeVo {
	exitCost := b.transactionCosts.ExitCostFor(
		b.unitCount.Mul(exitPrice))

	return ClosedTradeVo{
		Direction:  PositionDirectionLong,
		EntryTime:  b.entryTime,
		EntryPrice: b.entryPrice,
		ExitTime:   exitTime.UTC(),
		ExitPrice:  exitPrice,
		Stake:      b.stake,
		EntryCost:  b.entryCost,
		ExitCost:   exitCost,
		Profit: b.ProfitAt(exitPrice).
			Sub(b.entryCost).Sub(exitCost),
		ExitReason: exitReason,
	}
}

// CashReturnedFor is the position's value at the exit price less the exit charge; no floor is needed since a spot
// position cannot go below zero.
func (b BacktestPositionDomain) CashReturnedFor(
	closedTrade ClosedTradeVo,
) decimal.Decimal {
	return b.ValueAt(closedTrade.ExitPrice).Sub(closedTrade.ExitCost)
}

// spotDeclaration is still accepted because declaring "spot" asks for the same replay as declaring nothing.
const spotDeclaration = "spot"

// noBorrowing treats zero and one-times leverage alike: a fully paid position.
var noBorrowing = decimal.NewFromInt(1)

// Sentinels for declarations this spot-only system refuses, kept here as the single source of their wording.
var (
	ErrSpotOnlyTradingMode = errors.New(
		"這個系統只重演現貨，沒有交易模式可以指定——" +
			"借錢、做空與強制平倉是合約帳戶的事，那是另外一件事")
	ErrSpotOnlyBorrowing = errors.New(
		"這個系統只重演現貨，開不了槓桿——現貨是拿現金換東西，沒有人借錢給你")
	// ErrSpotOnlyMaintenanceMarginRate is refused rather than ignored because the rate only means something to a
	// borrowing account.
	ErrSpotOnlyMaintenanceMarginRate = errors.New(
		"這個系統只重演現貨，沒有維持保證金率——強制平倉是合約帳戶的事，那是另外一件事")
	// ErrLeverageMultiplierBelowOne keeps its own wording so 0.5 reads as half a position, not a loan.
	ErrLeverageMultiplierBelowOne = errors.New("槓桿倍數不得小於 1 倍")
)

// SpotOnlyReplayDomain is a temporary gate that refuses contract-only declarations and carries no state, so no
// downstream code can branch on a trading mode.
type SpotOnlyReplayDomain struct{}

// NewSpotOnlyReplayDomain accepts empty/"spot"/unleveraged declarations and refuses anything that would silently replay
// a different kind of run; zero values mean "not declared".
func NewSpotOnlyReplayDomain(
	declaredTradingMode string,
	declaredLeverageMultiplier decimal.Decimal,
	declaredMaintenanceMarginRate decimal.Decimal,
) (SpotOnlyReplayDomain, error) {
	normalizedDeclaration := strings.TrimSpace(declaredTradingMode)
	if normalizedDeclaration != "" &&
		!strings.EqualFold(normalizedDeclaration, spotDeclaration) {
		return SpotOnlyReplayDomain{}, ErrSpotOnlyTradingMode
	}

	// Checked before the borrowing rule so half a position gets its own message.
	if !declaredLeverageMultiplier.IsZero() &&
		declaredLeverageMultiplier.LessThan(noBorrowing) {
		return SpotOnlyReplayDomain{}, ErrLeverageMultiplierBelowOne
	}

	if declaredLeverageMultiplier.GreaterThan(noBorrowing) {
		return SpotOnlyReplayDomain{}, ErrSpotOnlyBorrowing
	}

	if !declaredMaintenanceMarginRate.IsZero() {
		return SpotOnlyReplayDomain{}, ErrSpotOnlyMaintenanceMarginRate
	}

	return SpotOnlyReplayDomain{}, nil
}

package domains

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/entities"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// maximumSplitSuspension outlasts any halt a split needs; across a longer gap an ordinary market could have moved that far.
const maximumSplitSuspension = 15 * 24 * time.Hour

// PriceAdjustmentDomain restates prices from before a stock split on the scale of the newest one, so a split is never read as a crash.
// Nothing records the splits: where a market limits how far a price moves in a day, an overnight jump beyond it can only be one. Dividends are left in.
type PriceAdjustmentDomain struct {
	market market.MarketDomain
}

func NewPriceAdjustmentDomain(market market.MarketDomain) PriceAdjustmentDomain {
	return PriceAdjustmentDomain{market: market}
}

// Adjusted takes candles oldest first and never changes what it was given; without a split it hands the same candles back.
func (priceAdjustmentDomain PriceAdjustmentDomain) Adjusted(kCandles []entities.KCandle) []entities.KCandle {
	dailyPriceLimitRate := priceAdjustmentDomain.market.DailyPriceLimitRate()
	if !dailyPriceLimitRate.IsPositive() {
		return kCandles
	}

	adjustedKCandles := kCandles
	// The scale is kept as a fraction so a 1-for-3 split divides once instead of multiplying by a rounded third.
	whole := decimal.NewFromInt(1)
	numerator, denominator := whole, whole
	for candleIndex := len(kCandles) - 2; candleIndex >= 0; candleIndex-- {
		earlier, later := kCandles[candleIndex], kCandles[candleIndex+1]
		suspension := priceAdjustmentDomain.market.CalendarDateOf(later.OpenTime).
			Sub(priceAdjustmentDomain.market.CalendarDateOf(earlier.OpenTime))
		lowerPrice, higherPrice := decimal.Min(earlier.Close, later.Open), decimal.Max(earlier.Close, later.Open)
		if suspension > 0 && suspension <= maximumSplitSuspension && lowerPrice.IsPositive() {
			// The jump may differ from the whole ratio by no more than one day's ordinary move; an ordinary day is a ratio of one, which changes nothing.
			splitRatio := higherPrice.Div(lowerPrice).Round(0)
			splitPrice := lowerPrice.Mul(splitRatio)
			isSplit := higherPrice.GreaterThanOrEqual(splitPrice.Mul(whole.Sub(dailyPriceLimitRate))) &&
				higherPrice.LessThanOrEqual(splitPrice.Mul(whole.Add(dailyPriceLimitRate)))
			switch {
			case isSplit && later.Open.LessThan(earlier.Close):
				denominator = denominator.Mul(splitRatio)
			case isSplit:
				numerator = numerator.Mul(splitRatio)
			}
		}
		if numerator.Equal(denominator) {
			continue
		}

		if &adjustedKCandles[0] == &kCandles[0] {
			adjustedKCandles = append([]entities.KCandle(nil), kCandles...)
		}
		adjusted := &adjustedKCandles[candleIndex]
		adjusted.Open = earlier.Open.Mul(numerator).Div(denominator)
		adjusted.High = earlier.High.Mul(numerator).Div(denominator)
		adjusted.Low = earlier.Low.Mul(numerator).Div(denominator)
		adjusted.Close = earlier.Close.Mul(numerator).Div(denominator)
		// Units move the other way, while quote volumes are money and stay.
		adjusted.Volume = earlier.Volume.Mul(denominator).Div(numerator)
		adjusted.TakerBuyBaseVolume.Decimal = earlier.TakerBuyBaseVolume.Decimal.Mul(denominator).Div(numerator)
	}

	return adjustedKCandles
}

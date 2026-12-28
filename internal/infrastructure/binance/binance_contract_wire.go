package binance

import (
	"encoding/json"
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractkcandle"
)

// tradeCountIndex is contract-only because spot K candles do not record the trade count.
const tradeCountIndex = 8

// priceLineFigures keeps only the four prices of a mark, index or premium answer; its volume fields are placeholder "0"s that would be indistinguishable from real zero volume.
type priceLineFigures struct {
	open  decimal.Decimal
	high  decimal.Decimal
	low   decimal.Decimal
	close decimal.Decimal
}

func (p priceLineFigures) toNullDecimals() (
	decimal.NullDecimal, decimal.NullDecimal, decimal.NullDecimal, decimal.NullDecimal,
) {
	return decimal.NewNullDecimal(p.open), decimal.NewNullDecimal(p.high),
		decimal.NewNullDecimal(p.low), decimal.NewNullDecimal(p.close)
}

// toContractMarketKCandleVo converts the traded klines, leaving mark, index and premium figures absent for the merge to fill; the optional volumes are always present on this venue.
func (b binanceKLine) toContractMarketKCandleVo(symbol string) (contractkcandle.ContractMarketKCandleVo, error) {
	marketKCandle, convertError := b.toMarketKCandleVo(symbol)
	if convertError != nil {
		return contractkcandle.ContractMarketKCandleVo{}, convertError
	}

	// The trade count is a bare JSON number; its index needs no bounds check because the shared conversion already validated the row length.
	var tradeCount int64
	if decodeError := json.Unmarshal(b[tradeCountIndex], &tradeCount); decodeError != nil {
		return contractkcandle.ContractMarketKCandleVo{}, fmt.Errorf("read trade count from market source: %w", decodeError)
	}

	return contractkcandle.ContractMarketKCandleVo{
		Symbol:              marketKCandle.Symbol,
		OpenTime:            marketKCandle.OpenTime,
		Open:                marketKCandle.Open,
		High:                marketKCandle.High,
		Low:                 marketKCandle.Low,
		Close:               marketKCandle.Close,
		Volume:              marketKCandle.Volume,
		QuoteVolume:         marketKCandle.QuoteVolume.Decimal,
		TakerBuyBaseVolume:  marketKCandle.TakerBuyBaseVolume.Decimal,
		TakerBuyQuoteVolume: marketKCandle.TakerBuyQuoteVolume.Decimal,
		TradeCount:          tradeCount,
	}, nil
}

func (b binanceKLine) toPriceLineFigures() (priceLineFigures, error) {
	if len(b) < kLineFieldCount {
		return priceLineFigures{}, fmt.Errorf(
			"price line from market source has %d fields, expected at least %d",
			len(b), kLineFieldCount)
	}

	figures, figureError := b.figures()
	if figureError != nil {
		return priceLineFigures{}, figureError
	}

	return priceLineFigures{
		open:  figures[openIndex],
		high:  figures[highIndex],
		low:   figures[lowIndex],
		close: figures[closeIndex],
	}, nil
}

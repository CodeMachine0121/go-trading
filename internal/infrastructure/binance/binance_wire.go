package binance

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// Binance K candles are positional arrays, so these indexes are the entire wire schema.
const (
	openTimeIndex            = 0
	openIndex                = 1
	highIndex                = 2
	lowIndex                 = 3
	closeIndex               = 4
	volumeIndex              = 5
	quoteVolumeIndex         = 7
	takerBuyBaseVolumeIndex  = 9
	takerBuyQuoteVolumeIndex = 10
	kLineFieldCount          = 11
)

// binanceKLine keeps elements as raw messages so each is decoded to a concrete type where read.
type binanceKLine []json.RawMessage

// toMarketKCandleVo converts without validation; K candle rules are applied later.
func (b binanceKLine) toMarketKCandleVo(symbol string) (kcandle.MarketKCandleVo, error) {
	if len(b) < kLineFieldCount {
		return kcandle.MarketKCandleVo{}, fmt.Errorf(
			"k candle from market source has %d fields, expected at least %d", len(b), kLineFieldCount)
	}

	openTime, err := b.openTime()
	if err != nil {
		return kcandle.MarketKCandleVo{}, err
	}

	figures, err := b.figures()
	if err != nil {
		return kcandle.MarketKCandleVo{}, err
	}

	return kcandle.MarketKCandleVo{
		Symbol:              symbol,
		OpenTime:            openTime,
		Open:                figures[openIndex],
		High:                figures[highIndex],
		Low:                 figures[lowIndex],
		Close:               figures[closeIndex],
		Volume:              figures[volumeIndex],
		QuoteVolume:         decimal.NewNullDecimal(figures[quoteVolumeIndex]),
		TakerBuyBaseVolume:  decimal.NewNullDecimal(figures[takerBuyBaseVolumeIndex]),
		TakerBuyQuoteVolume: decimal.NewNullDecimal(figures[takerBuyQuoteVolumeIndex]),
	}, nil
}

// openTime reads the open time, given in milliseconds.
func (b binanceKLine) openTime() (time.Time, error) {
	var openTimeMilliseconds int64
	if err := json.Unmarshal(b[openTimeIndex], &openTimeMilliseconds); err != nil {
		return time.Time{}, fmt.Errorf("read open time from market source: %w", err)
	}

	return time.UnixMilli(openTimeMilliseconds).UTC(), nil
}

func (b binanceKLine) figures() (map[int]decimal.Decimal, error) {
	figures := make(map[int]decimal.Decimal, 8)
	for _, index := range []int{
		openIndex, highIndex, lowIndex, closeIndex,
		volumeIndex, quoteVolumeIndex, takerBuyBaseVolumeIndex, takerBuyQuoteVolumeIndex,
	} {
		var quotedFigure string
		if err := json.Unmarshal(b[index], &quotedFigure); err != nil {
			return nil, fmt.Errorf("read figure at position %d from market source: %w", index, err)
		}

		figure, err := decimal.NewFromString(quotedFigure)
		if err != nil {
			return nil, fmt.Errorf("read figure at position %d from market source: %w", index, err)
		}
		figures[index] = figure
	}

	return figures, nil
}

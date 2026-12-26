package marketdata

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
	"github.com/CodeMachine0121/go-trading/internal/livefollow"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

type fugleCandlesAnswer struct {
	Symbol string        `json:"symbol"`
	Data   []fugleCandle `json:"data"`
}

// fugleCandle reads numbers as json.Number text so exact decimals survive.
type fugleCandle struct {
	Date   string          `json:"date"`
	Open   decimal.Decimal `json:"open"`
	High   decimal.Decimal `json:"high"`
	Low    decimal.Decimal `json:"low"`
	Close  decimal.Decimal `json:"close"`
	Volume decimal.Decimal `json:"volume"`
}

// toMarketKCandleVo leaves the three figures this venue does not publish absent rather than zero, and keeps volume in shares as reported.
func (fugleCandle fugleCandle) toMarketKCandleVo(symbol string) (kcandle.MarketKCandleVo, error) {
	openTime, parseError := time.Parse(time.RFC3339, fugleCandle.Date)
	if parseError != nil {
		return kcandle.MarketKCandleVo{}, fmt.Errorf(
			"read open time from market source for %s: %w", symbol, parseError)
	}

	return kcandle.MarketKCandleVo{
		Symbol:   symbol,
		OpenTime: openTime.UTC(),
		Open:     fugleCandle.Open,
		High:     fugleCandle.High,
		Low:      fugleCandle.Low,
		Close:    fugleCandle.Close,
		Volume:   fugleCandle.Volume,
	}, nil
}

// toLiveKCandleVo does not decide finality (the live proxy does) and converts nothing, so live and stored candles match exactly.
func (fugleCandle fugleCandle) toLiveKCandleVo(symbol string) (livefollow.LiveKCandleVo, error) {
	openTime, parseError := time.Parse(time.RFC3339, fugleCandle.Date)
	if parseError != nil {
		return livefollow.LiveKCandleVo{}, fmt.Errorf(
			"read open time from market source for %s: %w", symbol, parseError)
	}

	return livefollow.LiveKCandleVo{
		Symbol:   symbol,
		OpenTime: openTime.UTC(),
		Open:     fugleCandle.Open,
		High:     fugleCandle.High,
		Low:      fugleCandle.Low,
		Close:    fugleCandle.Close,
		Volume:   fugleCandle.Volume,
	}, nil
}

// decodeFugleCandles is shared by the scheduled and live proxies so both agree on what is unreadable.
func decodeFugleCandles(body io.Reader, symbol string) (fugleCandlesAnswer, error) {
	var candlesAnswer fugleCandlesAnswer

	answer := json.NewDecoder(body)
	if decodeError := answer.Decode(&candlesAnswer); decodeError != nil {
		return fugleCandlesAnswer{}, fmt.Errorf(
			"read market source answer for %s: %w", symbol,
			wiretypename.Keep(decodeError, wiretypename.MarketData))
	}

	// Trailing data after the value means an unreadable response, not an empty one.
	if answer.More() {
		return fugleCandlesAnswer{}, fmt.Errorf(
			"read market source answer for %s: trailing content after the answer", symbol)
	}

	return candlesAnswer, nil
}

package kcandle

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/market"
)

// ErrKCandleValidation marks any failed K candle rule; the wrapped message names the rule.
var ErrKCandleValidation = errors.New("k candle validation failed")

var ErrKCandleNotFound = errors.New("k candle not found")

// KCandleIntervalMinutes is the interval in whole minutes, the unit every market source uses.
const KCandleIntervalMinutes = int(market.KCandleInterval / time.Minute)

// Fails to compile if KCandleInterval is shorter than a minute, which would make sources ask for "0m" candles and silently get nothing.
const _ = uint(KCandleIntervalMinutes - 1)

// KCandleDomain only exists when every rule passed.
type KCandleDomain struct {
	symbol              string
	openTime            time.Time
	open                decimal.Decimal
	high                decimal.Decimal
	low                 decimal.Decimal
	close               decimal.Decimal
	volume              decimal.Decimal
	quoteVolume         decimal.NullDecimal
	takerBuyBaseVolume  decimal.NullDecimal
	takerBuyQuoteVolume decimal.NullDecimal
}

// NewKCandleDomain validates every K candle rule, judging "in the future" against currentTime.
func NewKCandleDomain(writeDto KCandleWriteDto, currentTime time.Time) (KCandleDomain, error) {
	tradingSymbol, symbolError := market.NewTradingSymbolDomain(writeDto.Symbol)
	if symbolError != nil {
		return KCandleDomain{}, fmt.Errorf("%w: %w", ErrKCandleValidation, symbolError)
	}

	openTime := writeDto.OpenTime.UTC()
	if !openTime.Truncate(market.KCandleInterval).Equal(openTime) {
		return KCandleDomain{}, fmt.Errorf(
			"%w: 起始時間必須落在%d分鐘刻度上", ErrKCandleValidation, KCandleIntervalMinutes)
	}

	if openTime.After(currentTime.UTC()) {
		return KCandleDomain{}, fmt.Errorf("%w: 起始時間不得指向未來", ErrKCandleValidation)
	}

	if writeDto.High.LessThan(writeDto.Low) {
		return KCandleDomain{}, fmt.Errorf("%w: 最高價不得低於最低價", ErrKCandleValidation)
	}

	// Unreported optional figures break no rule.
	figures := []OptionalFigureDomain{
		NewOptionalFigureDomain(decimal.NewNullDecimal(writeDto.Open)),
		NewOptionalFigureDomain(decimal.NewNullDecimal(writeDto.High)),
		NewOptionalFigureDomain(decimal.NewNullDecimal(writeDto.Low)),
		NewOptionalFigureDomain(decimal.NewNullDecimal(writeDto.Close)),
		NewOptionalFigureDomain(decimal.NewNullDecimal(writeDto.Volume)),
		NewOptionalFigureDomain(writeDto.QuoteVolume),
		NewOptionalFigureDomain(writeDto.TakerBuyBaseVolume),
		NewOptionalFigureDomain(writeDto.TakerBuyQuoteVolume),
	}
	for _, figure := range figures {
		if figure.IsNegative() {
			return KCandleDomain{}, fmt.Errorf("%w: 價格與成交數字不得為負數", ErrKCandleValidation)
		}
	}

	return KCandleDomain{
		symbol:              tradingSymbol.Value(),
		openTime:            openTime,
		open:                writeDto.Open,
		high:                writeDto.High,
		low:                 writeDto.Low,
		close:               writeDto.Close,
		volume:              writeDto.Volume,
		quoteVolume:         writeDto.QuoteVolume,
		takerBuyBaseVolume:  writeDto.TakerBuyBaseVolume,
		takerBuyQuoteVolume: writeDto.TakerBuyQuoteVolume,
	}, nil
}

func (k KCandleDomain) ToEntity() KCandle {
	return KCandle{
		Symbol:              k.symbol,
		OpenTime:            k.openTime,
		Open:                k.open,
		High:                k.high,
		Low:                 k.low,
		Close:               k.close,
		Volume:              k.volume,
		QuoteVolume:         k.quoteVolume,
		TakerBuyBaseVolume:  k.takerBuyBaseVolume,
		TakerBuyQuoteVolume: k.takerBuyQuoteVolume,
	}
}

// OptionalFigureDomain keeps "not reported" distinct from zero for figures a market may not publish, with the add, judge and script-handoff rules in one place.
type OptionalFigureDomain struct {
	value decimal.NullDecimal
}

func NewOptionalFigureDomain(value decimal.NullDecimal) OptionalFigureDomain {
	return OptionalFigureDomain{value: value}
}

// Value keeps absent as absent.
func (o OptionalFigureDomain) Value() decimal.NullDecimal {
	return o.value
}

// Plus merges readings: absent plus absent stays absent, and absent plus a number is that number.
func (o OptionalFigureDomain) Plus(added decimal.NullDecimal) OptionalFigureDomain {
	if !added.Valid {
		return o
	}

	if !o.value.Valid {
		return OptionalFigureDomain{value: added}
	}

	return OptionalFigureDomain{value: decimal.NullDecimal{
		Decimal: o.value.Decimal.Add(added.Decimal),
		Valid:   true,
	}}
}

// IsNegative is false for an unreported figure.
func (o OptionalFigureDomain) IsNegative() bool {
	return o.value.Valid && o.value.Decimal.IsNegative()
}

// AsScriptFigure hands absent figures to scripts as zero, the one place the distinction is knowingly lost to avoid changing every script's input shape.
func (o OptionalFigureDomain) AsScriptFigure() float64 {
	if !o.value.Valid {
		return 0
	}

	return o.value.Decimal.InexactFloat64()
}

package contractkcandle

import (
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/kcandle"
)

// ErrContractKCandleValidation marks any failed contract K candle rule; the wrapped message names the rule.
var ErrContractKCandleValidation = errors.New("contract k candle validation failed")

var ErrContractKCandleNotFound = errors.New("contract k candle not found")

// contractPriceLineDomain is one venue-computed OHLC line on a contract K candle, checked for completeness and high >= low; sign rules stay with the candle.
type contractPriceLineDomain struct {
	open  decimal.Decimal
	high  decimal.Decimal
	low   decimal.Decimal
	close decimal.Decimal
}

func newContractPriceLineDomain(
	lineName string, open, high, low, close decimal.NullDecimal,
) (contractPriceLineDomain, error) {
	for _, figure := range []decimal.NullDecimal{open, high, low, close} {
		if !figure.Valid {
			return contractPriceLineDomain{}, fmt.Errorf(
				"%w: %s必填", ErrContractKCandleValidation, lineName)
		}
	}

	if high.Decimal.LessThan(low.Decimal) {
		return contractPriceLineDomain{}, fmt.Errorf(
			"%w: %s最高不得低於最低", ErrContractKCandleValidation, lineName)
	}

	return contractPriceLineDomain{
		open: open.Decimal, high: high.Decimal, low: low.Decimal, close: close.Decimal,
	}, nil
}

// hasNegativeFigure checks all four figures because the high/low ordering says nothing about open and close.
func (contractPriceLineDomain contractPriceLineDomain) hasNegativeFigure() bool {
	for _, figure := range []decimal.Decimal{
		contractPriceLineDomain.open, contractPriceLineDomain.high,
		contractPriceLineDomain.low, contractPriceLineDomain.close,
	} {
		if figure.IsNegative() {
			return true
		}
	}

	return false
}

// ContractKCandleDomain only exists when every rule passed, so no contract candle lacks the mark price that distinguishes it from a spot one.
type ContractKCandleDomain struct {
	kCandle    kcandle.KCandleDomain
	tradeCount int64
	markOpen   decimal.Decimal
	markHigh   decimal.Decimal
	markLow    decimal.Decimal
	markClose  decimal.Decimal
	// indexLine and premiumIndexLine are validated on their own and never compared with traded or mark prices.
	indexLine        contractPriceLineDomain
	premiumIndexLine contractPriceLineDomain
}

// NewContractKCandleDomain applies the shared spot rules by building a spot K candle first, then the contract-only rules.
func NewContractKCandleDomain(
	writeDto ContractKCandleWriteDto, currentTime time.Time,
) (ContractKCandleDomain, error) {
	kCandle, kCandleError := kcandle.NewKCandleDomain(kcandle.KCandleWriteDto{
		Symbol:              writeDto.Symbol,
		OpenTime:            writeDto.OpenTime,
		Open:                writeDto.Open,
		High:                writeDto.High,
		Low:                 writeDto.Low,
		Close:               writeDto.Close,
		Volume:              writeDto.Volume,
		QuoteVolume:         writeDto.QuoteVolume,
		TakerBuyBaseVolume:  writeDto.TakerBuyBaseVolume,
		TakerBuyQuoteVolume: writeDto.TakerBuyQuoteVolume,
	}, currentTime)
	if kCandleError != nil {
		return ContractKCandleDomain{}, fmt.Errorf("%w: %w", ErrContractKCandleValidation, kCandleError)
	}

	// Unlike spot, the single contract source reports every figure, so a missing one means an incomplete candle; listed so the same omission is always named first.
	requiredFigures := []struct {
		name   string
		figure decimal.NullDecimal
	}{
		{"成交額", writeDto.QuoteVolume},
		{"主動買入量", writeDto.TakerBuyBaseVolume},
		{"主動買入額", writeDto.TakerBuyQuoteVolume},
	}
	for _, required := range requiredFigures {
		if !required.figure.Valid {
			return ContractKCandleDomain{}, fmt.Errorf(
				"%w: %s不得留白", ErrContractKCandleValidation, required.name)
		}
	}

	if writeDto.TradeCount == nil {
		// Zero is a lawful trade count, so blank cannot be read as zero.
		return ContractKCandleDomain{}, fmt.Errorf(
			"%w: 成交筆數不得留白", ErrContractKCandleValidation)
	}
	if *writeDto.TradeCount < 0 {
		return ContractKCandleDomain{}, fmt.Errorf(
			"%w: 成交筆數不得為負數", ErrContractKCandleValidation)
	}

	markFigures := []decimal.NullDecimal{
		writeDto.MarkOpen, writeDto.MarkHigh, writeDto.MarkLow, writeDto.MarkClose,
	}
	for _, markFigure := range markFigures {
		if !markFigure.Valid {
			return ContractKCandleDomain{}, fmt.Errorf(
				"%w: 標記價格不得留白", ErrContractKCandleValidation)
		}
		if markFigure.Decimal.IsNegative() {
			return ContractKCandleDomain{}, fmt.Errorf(
				"%w: 標記價格不得為負數", ErrContractKCandleValidation)
		}
	}

	// Mark prices only need high >= low; their distance from traded prices is the market's business.
	if writeDto.MarkHigh.Decimal.LessThan(writeDto.MarkLow.Decimal) {
		return ContractKCandleDomain{}, fmt.Errorf(
			"%w: 標記的最高價不得低於最低價", ErrContractKCandleValidation)
	}

	indexLine, indexError := newContractPriceLineDomain(
		"指數價格", writeDto.IndexOpen, writeDto.IndexHigh, writeDto.IndexLow, writeDto.IndexClose)
	if indexError != nil {
		return ContractKCandleDomain{}, indexError
	}
	// An index averages spot prices, none of which is negative.
	if indexLine.hasNegativeFigure() {
		return ContractKCandleDomain{}, fmt.Errorf(
			"%w: 指數價格不得為負", ErrContractKCandleValidation)
	}

	// The premium index is a proportion that is negative whenever the contract trades below its index, so only high >= low applies.
	premiumIndexLine, premiumIndexError := newContractPriceLineDomain(
		"溢價指數", writeDto.PremiumIndexOpen, writeDto.PremiumIndexHigh,
		writeDto.PremiumIndexLow, writeDto.PremiumIndexClose)
	if premiumIndexError != nil {
		return ContractKCandleDomain{}, premiumIndexError
	}

	return ContractKCandleDomain{
		kCandle:          kCandle,
		tradeCount:       *writeDto.TradeCount,
		markOpen:         writeDto.MarkOpen.Decimal,
		markHigh:         writeDto.MarkHigh.Decimal,
		markLow:          writeDto.MarkLow.Decimal,
		markClose:        writeDto.MarkClose.Decimal,
		indexLine:        indexLine,
		premiumIndexLine: premiumIndexLine,
	}, nil
}

func (contractKCandleDomain ContractKCandleDomain) ToEntity() ContractKCandle {
	kCandle := contractKCandleDomain.kCandle.ToEntity()

	return ContractKCandle{
		Symbol:              kCandle.Symbol,
		OpenTime:            kCandle.OpenTime,
		Open:                kCandle.Open,
		High:                kCandle.High,
		Low:                 kCandle.Low,
		Close:               kCandle.Close,
		Volume:              kCandle.Volume,
		QuoteVolume:         kCandle.QuoteVolume.Decimal,
		TakerBuyBaseVolume:  kCandle.TakerBuyBaseVolume.Decimal,
		TakerBuyQuoteVolume: kCandle.TakerBuyQuoteVolume.Decimal,
		TradeCount:          contractKCandleDomain.tradeCount,
		MarkOpen:            contractKCandleDomain.markOpen,
		MarkHigh:            contractKCandleDomain.markHigh,
		MarkLow:             contractKCandleDomain.markLow,
		MarkClose:           contractKCandleDomain.markClose,
		IndexOpen:           decimal.NewNullDecimal(contractKCandleDomain.indexLine.open),
		IndexHigh:           decimal.NewNullDecimal(contractKCandleDomain.indexLine.high),
		IndexLow:            decimal.NewNullDecimal(contractKCandleDomain.indexLine.low),
		IndexClose:          decimal.NewNullDecimal(contractKCandleDomain.indexLine.close),
		PremiumIndexOpen:    decimal.NewNullDecimal(contractKCandleDomain.premiumIndexLine.open),
		PremiumIndexHigh:    decimal.NewNullDecimal(contractKCandleDomain.premiumIndexLine.high),
		PremiumIndexLow:     decimal.NewNullDecimal(contractKCandleDomain.premiumIndexLine.low),
		PremiumIndexClose:   decimal.NewNullDecimal(contractKCandleDomain.premiumIndexLine.close),
	}
}

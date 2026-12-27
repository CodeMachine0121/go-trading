package tradejournal

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// tradeJournalHundredPercent is what fee rates, slippage and returns are percentages of.
var tradeJournalHundredPercent = decimal.NewFromInt(100)

// DefaultMistakeTagNames are what every person starts with, so the first review has something to pick from.
var DefaultMistakeTagNames = []string{"追價進場", "移動止損", "提早出場", "部位過大", "報復性交易"}

type TradeJournalSettingDomain struct {
	setting TradeJournalSetting
}

// WithFeeRates refuses a negative rate, which would pay the person for trading.
func (tradeJournalSettingDomain TradeJournalSettingDomain) WithFeeRates(
	writeDto TradeJournalSettingWriteDto,
) (TradeJournalSettingDomain, error) {
	for _, feeRate := range []decimal.NullDecimal{writeDto.MakerFeeRate, writeDto.TakerFeeRate} {
		if feeRate.Valid && feeRate.Decimal.IsNegative() {
			return TradeJournalSettingDomain{}, fmt.Errorf(
				"%w: 手續費率不得為負", ErrTradeJournalSettingValidation)
		}
	}

	updatedSetting := tradeJournalSettingDomain.setting
	updatedSetting.MakerFeeRate = writeDto.MakerFeeRate
	updatedSetting.TakerFeeRate = writeDto.TakerFeeRate

	return TradeJournalSettingDomain{setting: updatedSetting}, nil
}

// FeeFor prices a fill at the rate for its liquidity; rateMissing marks a zero that only means no rate was set.
func (tradeJournalSettingDomain TradeJournalSettingDomain) FeeFor(
	price decimal.Decimal, quantity decimal.Decimal, liquidity TradeFillLiquidityVo,
) (fee decimal.Decimal, rateMissing bool) {
	feeRate := tradeJournalSettingDomain.setting.TakerFeeRate
	if liquidity == TradeFillLiquidityMaker {
		feeRate = tradeJournalSettingDomain.setting.MakerFeeRate
	}

	if !feeRate.Valid {
		return decimal.Zero, true
	}

	return price.Mul(quantity).Mul(feeRate.Decimal).Div(tradeJournalHundredPercent), false
}

// TakerFeeRate is zero when unset, which is how a comparison replay treats an unknown cost.
func (tradeJournalSettingDomain TradeJournalSettingDomain) TakerFeeRate() decimal.Decimal {
	return tradeJournalSettingDomain.setting.TakerFeeRate.Decimal
}

func (tradeJournalSettingDomain TradeJournalSettingDomain) NeedsDefaultMistakeTags() bool {
	return tradeJournalSettingDomain.setting.DefaultMistakeTagsSeededAt == nil
}

// DefaultMistakeTags are the tags a person starts with.
func (tradeJournalSettingDomain TradeJournalSettingDomain) DefaultMistakeTags(ownerID uint) []TradeTag {
	defaultTags := make([]TradeTag, 0, len(DefaultMistakeTagNames))
	for _, name := range DefaultMistakeTagNames {
		defaultTags = append(defaultTags, TradeTag{OwnerID: ownerID, Kind: string(TradeTagKindMistake), Name: name})
	}

	return defaultTags
}

func (tradeJournalSettingDomain TradeJournalSettingDomain) ToEntity(userID uint) TradeJournalSetting {
	entity := tradeJournalSettingDomain.setting
	entity.UserID = userID

	return entity
}

// PricedFill turns what the person wrote into a fill: a blank time is now, a blank liquidity is taker (the costlier guess), and a blank fee comes from the rate.
func (tradeJournalSettingDomain TradeJournalSettingDomain) PricedFill(
	writeDto ContractTradeFillWriteDto, now time.Time,
) ContractTradeFill {
	filledAt := now
	if writeDto.FilledAt != nil {
		filledAt = *writeDto.FilledAt
	}

	liquidity := TradeFillLiquidityVo(strings.TrimSpace(writeDto.Liquidity))
	if liquidity == "" {
		liquidity = TradeFillLiquidityTaker
	}

	fill := ContractTradeFill{
		Kind:      strings.TrimSpace(writeDto.Kind),
		FilledAt:  filledAt.UTC(),
		Price:     writeDto.Price,
		Quantity:  writeDto.Quantity,
		Liquidity: string(liquidity),
		Fee:       writeDto.Fee.Decimal,
	}

	if !writeDto.Fee.Valid {
		fill.Fee, fill.FeeRateMissing = tradeJournalSettingDomain.FeeFor(
			writeDto.Price, writeDto.Quantity, liquidity)
	}

	return fill
}

func (tradeJournalSettingDomain TradeJournalSettingDomain) PricedFills(
	writeDtos []ContractTradeFillWriteDto, now time.Time,
) []ContractTradeFill {
	fills := make([]ContractTradeFill, 0, len(writeDtos))
	for _, writeDto := range writeDtos {
		fills = append(fills, tradeJournalSettingDomain.PricedFill(writeDto, now))
	}

	return fills
}

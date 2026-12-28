package strategybot

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/contractmarketdata"
	"github.com/CodeMachine0121/go-trading/internal/position"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// ContractStrategyBotMarketDomain checks at save time that a contract bot watches a followed contract within its
// leverage ceiling, since an unwatched contract has no bars and would silently hold forever. Later watchlist or ladder
// changes do not void an already saved bot.
type ContractStrategyBotMarketDomain struct {
	symbol    string
	isWatched bool
	// maximumLeverage is the smallest tier's limit; hasLadder says whether it is known at all.
	maximumLeverage int
	hasLadder       bool
}

func NewContractStrategyBotMarketDomain(
	symbol string,
	contractTradingSymbol tradingsymbol.ContractTradingSymbol,
	isRegistered bool,
	maintenanceMarginTiers []contractmarketdata.ContractMaintenanceMarginTier,
) ContractStrategyBotMarketDomain {
	maximumLeverage := 0
	for _, maintenanceMarginTier := range maintenanceMarginTiers {
		maximumLeverage = max(maximumLeverage, maintenanceMarginTier.MaximumLeverage)
	}

	return ContractStrategyBotMarketDomain{
		symbol:          symbol,
		isWatched:       isRegistered && contractTradingSymbol.IsWatched,
		maximumLeverage: maximumLeverage,
		hasLadder:       len(maintenanceMarginTiers) > 0,
	}
}

// CheckLeverage refuses an unwatched contract or leverage above the ladder's ceiling, using the same wording as a
// contract replay; no ladder means no ceiling.
func (c ContractStrategyBotMarketDomain) CheckLeverage(leverage decimal.Decimal) error {
	if !c.isWatched {
		return fmt.Errorf(
			"%w: %s 不在合約追蹤名單上，系統沒有在收它的合約行情——請先把它加進合約追蹤名單",
			ErrStrategyBotValidation, c.symbol)
	}

	if c.hasLadder &&
		leverage.GreaterThan(decimal.NewFromInt(int64(c.maximumLeverage))) {
		return fmt.Errorf("%w: %s 最高只能開 %d 倍槓桿",
			ErrStrategyBotValidation, c.symbol, c.maximumLeverage)
	}

	return nil
}

// ContractStrategyBotVenueDomain holds the venue's trading rules and latest funding rate for a bot suggestion; either
// may be missing, which degrades the suggestion rather than failing it.
type ContractStrategyBotVenueDomain struct {
	tradingRules    position.ContractTradingRulesDomain
	hasTradingRules bool
	fundingRate     decimal.Decimal
	hasFundingRate  bool
	// fundingIntervalHours is zero when the specification does not say.
	fundingIntervalHours int
}

func NewContractStrategyBotVenueDomain(
	contractTradingSymbol tradingsymbol.ContractTradingSymbol,
	isRegistered bool,
	maintenanceMarginTiers []contractmarketdata.ContractMaintenanceMarginTier,
	latestSettlement contractmarketdata.ContractFundingRateSettlement,
	hasSettlement bool,
) ContractStrategyBotVenueDomain {
	// A missing specification only means the rules cannot be applied yet, reported via hasTradingRules.
	tradingRules, err := position.NewContractTradingRulesDomain(
		contractTradingSymbol, isRegistered, maintenanceMarginTiers)

	fundingIntervalHours := 0
	if contractTradingSymbol.FundingIntervalHours != nil {
		fundingIntervalHours = *contractTradingSymbol.FundingIntervalHours
	}

	return ContractStrategyBotVenueDomain{
		tradingRules:         tradingRules,
		hasTradingRules:      err == nil,
		fundingRate:          latestSettlement.FundingRate,
		hasFundingRate:       hasSettlement,
		fundingIntervalHours: fundingIntervalHours,
	}
}

func (c ContractStrategyBotVenueDomain) TradingRules() (position.ContractTradingRulesDomain, bool) {
	return c.tradingRules, c.hasTradingRules
}

// WithFundingEstimate adds one settlement's payment at the last rate on the notional (positive rate: long pays, short
// receives), or only the interval when no settlement exists.
func (c ContractStrategyBotVenueDomain) WithFundingEstimate(
	positionPlanDto PositionPlanDto,
) PositionPlanDto {
	positionPlanDto.FundingIntervalHours = c.fundingIntervalHours

	if !c.hasFundingRate {
		return positionPlanDto
	}

	fundingPayment := positionPlanDto.Notional.Mul(c.fundingRate)
	if positionPlanDto.Direction == string(position.PositionDirectionShort) {
		fundingPayment = fundingPayment.Neg()
	}

	positionPlanDto.FundingRate = c.fundingRate
	positionPlanDto.HasFundingRate = true
	positionPlanDto.FundingPayment = fundingPayment

	return positionPlanDto
}

// ContractPlannedOpeningDomain is the position a contract bot would open under the venue's rules, as a replay would
// have opened it.
type ContractPlannedOpeningDomain struct {
	contractPosition position.ContractPositionDomain
	direction        position.PositionDirectionVo
	tradingRules     position.ContractTradingRulesDomain
	exitLevels       position.ExitLevelsDomain
	notional         decimal.Decimal
}

func NewContractPlannedOpeningDomain(
	contractPosition position.ContractPositionDomain, direction position.PositionDirectionVo,
	tradingRules position.ContractTradingRulesDomain, exitLevels position.ExitLevelsDomain,
) ContractPlannedOpeningDomain {
	return ContractPlannedOpeningDomain{
		contractPosition: contractPosition, direction: direction, tradingRules: tradingRules, exitLevels: exitLevels,
		notional: contractPosition.Quantity().Mul(contractPosition.EntryPrice()),
	}
}

// CannotBeLiquidated is judged on the tick-rounded price too, so a liquidation price of zero is never printed.
func (c ContractPlannedOpeningDomain) CannotBeLiquidated() bool {
	liquidationPrice := c.contractPosition.LiquidationPrice()

	return !liquidationPrice.IsPositive() || !c.tradingRules.RoundedToTick(liquidationPrice).IsPositive()
}

// LiquidatesBefore follows the replay's rule: the stop is held against the unrounded liquidation price, and one exactly
// at it fires first.
func (c ContractPlannedOpeningDomain) LiquidatesBefore(stopLossPrice decimal.Decimal) bool {
	if c.CannotBeLiquidated() {
		return false
	}

	switch c.direction {
	case position.PositionDirectionLong:
		return stopLossPrice.LessThan(c.contractPosition.LiquidationPrice())
	case position.PositionDirectionShort:
		return stopLossPrice.GreaterThan(c.contractPosition.LiquidationPrice())
	default:
		return false
	}
}

func (c ContractPlannedOpeningDomain) ToPositionPlanDto(leverage decimal.Decimal) PositionPlanDto {
	exitPrices := c.contractPosition.ExitPrices()
	positionPlanDto := PositionPlanDto{
		Stake:                       c.contractPosition.OpeningMargin(),
		Affordable:                  true,
		StopLossPrice:               exitPrices.StopLossPrice,
		HasStopLoss:                 exitPrices.HasStopLoss,
		TakeProfitPrice:             exitPrices.TakeProfitPrice,
		HasTakeProfit:               exitPrices.HasTakeProfit,
		Direction:                   string(c.direction),
		Leverage:                    leverage,
		Notional:                    c.notional,
		ForContract:                 true,
		Quantity:                    c.contractPosition.Quantity(),
		HasQuantity:                 true,
		CannotBeLiquidated:          c.CannotBeLiquidated(),
		HasLiquidationPrice:         !c.CannotBeLiquidated(),
		LiquidationFromSmallestTier: !c.tradingRules.HasLadder(),
	}

	if positionPlanDto.HasLiquidationPrice {
		positionPlanDto.LiquidationPrice = c.tradingRules.RoundedToTick(
			c.contractPosition.LiquidationPrice())
	}

	if positionPlanDto.HasStopLoss {
		positionPlanDto.LossAtStop = c.exitLevels.LossAtStop(c.notional)
		positionPlanDto.LiquidatesBeforeStop = c.LiquidatesBefore(positionPlanDto.StopLossPrice)
	}

	if positionPlanDto.HasTakeProfit {
		positionPlanDto.GainAtTarget = c.exitLevels.GainAtTarget(c.notional)
	}

	return positionPlanDto
}

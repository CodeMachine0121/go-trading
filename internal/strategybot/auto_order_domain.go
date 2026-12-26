package strategybot

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/autoorder"
	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/position"
)

// StrategyBotAutoOrderDomain decides whether a bot may switch auto order on; switching it off needs no decision, so it is not here.
type StrategyBotAutoOrderDomain struct {
	bot StrategyBot
}

func NewStrategyBotAutoOrderDomain(bot StrategyBot) StrategyBotAutoOrderDomain {
	return StrategyBotAutoOrderDomain{bot: bot}
}

func (autoOrderDomain StrategyBotAutoOrderDomain) IsEnabled() bool {
	return autoOrderDomain.bot.AutoOrderEnabled
}

// RequireEnableable checks that a key exists before checking its markets, since without a key the markets question has no answer.
func (autoOrderDomain StrategyBotAutoOrderDomain) RequireEnableable(
	binanceTradingKeyStatus binancetradingkey.BinanceTradingKeyStatusDto,
) error {
	if !binanceTradingKeyStatus.Configured {
		return fmt.Errorf("%w: 請先完成幣安交易金鑰設定，才能打開自動下單",
			ErrStrategyBotAutoOrderKeyNotConfigured)
	}

	if marketError := binancetradingkey.NewTradableMarketsDomainOf(binanceTradingKeyStatus.TradableMarkets).
		RequireCovering(autoOrderDomain.bot.MarketDataKind); marketError != nil {
		return fmt.Errorf("%w: %w", ErrStrategyBotAutoOrderMarketNotCovered, marketError)
	}

	return nil
}

// ContractAutoOrderIntentDomain is what a contract round would do with real money, read off the same position plan its message shows, so the order never disagrees with what the owner was told.
type ContractAutoOrderIntentDomain struct {
	round StrategyBotRoundDto
}

func NewContractAutoOrderIntentDomain(round StrategyBotRoundDto) ContractAutoOrderIntentDomain {
	return ContractAutoOrderIntentDomain{round: round}
}

// ToDto is false for a spot round, and for a round whose target cannot be named (an unreadable trading mode), since neither has anything to send.
func (intentDomain ContractAutoOrderIntentDomain) ToDto() (autoorder.ContractAutoOrderIntentDto, bool) {
	market := NewStrategyBotMarketDomain(intentDomain.round.MarketDataKind, intentDomain.round.ContractTradingMode)
	if !market.IsContract() {
		return autoorder.ContractAutoOrderIntentDto{}, false
	}

	target := market.TargetFor(position.NewSignalDomain(position.SignalVo(intentDomain.round.Verdict)))
	if target != position.TargetPositionLong && target != position.TargetPositionShort && target != position.TargetPositionFlat {
		return autoorder.ContractAutoOrderIntentDto{}, false
	}

	settings := intentDomain.round.PositionPlanSettings
	leverage := settings.Leverage
	if !leverage.IsPositive() {
		leverage = decimal.NewFromInt(1)
	}

	intent := autoorder.ContractAutoOrderIntentDto{
		TargetPosition:       string(target),
		Leverage:             leverage,
		StopLossPercentage:   settings.StopLossPercentage,
		TakeProfitPercentage: settings.TakeProfitPercentage,
		ReferencePrice:       intentDomain.round.ReferencePrice,
	}
	if target == position.TargetPositionFlat {
		return intent, true
	}

	intent.OpenQuantity, intent.HasOpenQuantity, intent.NoOpenReason = intentDomain.openQuantity()

	return intent, true
}

// openQuantity takes the suggested quantity only when the suggestion is one the venue would accept; every other case names why nothing is opened, in the words the round's message uses.
func (intentDomain ContractAutoOrderIntentDomain) openQuantity() (decimal.Decimal, bool, string) {
	positionPlan := intentDomain.round.PositionPlan

	if !intentDomain.round.PositionPlanSettings.Capital.IsPositive() {
		return decimal.Zero, false, "沒有部位規劃，不下單"
	}
	if !intentDomain.round.HasPositionPlan {
		return decimal.Zero, false, "這一輪算不出建議部位，不下單"
	}
	if !positionPlan.Affordable && positionPlan.PartiallyAllocated {
		return decimal.Zero, false, fmt.Sprintf("這個標的分到的資金不足，押不下 %s，不下單", positionPlan.Stake.String())
	}
	if !positionPlan.Affordable {
		return decimal.Zero, false, fmt.Sprintf("部位資金不足，押不下 %s，不下單", positionPlan.Stake.String())
	}
	if positionPlan.HasVenueRefusal {
		refusal := positionPlan.VenueRefusal

		switch position.ContractOrderRefusalReasonVo(refusal.Reason) {
		case position.ContractOrderRefusalBelowMinimumQuantity:
			return decimal.Zero, false, fmt.Sprintf("交易所不收這一筆：數量 %s 低於最小下單量 %s",
				refusal.Quantity.String(), refusal.MinimumQuantity.String())
		case position.ContractOrderRefusalBelowMinimumNotional:
			return decimal.Zero, false, fmt.Sprintf("交易所不收這一筆：名目 %s 低於最小名目 %s",
				refusal.Notional.String(), refusal.MinimumNotional.String())
		}

		return decimal.Zero, false, fmt.Sprintf("交易所不收這一筆：名目 %s 那一級最高只能開 %d 倍",
			refusal.Notional.String(), refusal.TierMaximumLeverage)
	}
	if !positionPlan.HasQuantity || !positionPlan.Quantity.IsPositive() {
		return decimal.Zero, false, "這個合約標的還沒有交易規格，算不出下單數量，不下單"
	}

	return positionPlan.Quantity, true, ""
}

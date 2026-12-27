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

	intent.OpenQuantity, intent.HasOpenQuantity, intent.NoOpenReason = NewSuggestedPositionDomain(intentDomain.round).OpenQuantity()

	return intent, true
}

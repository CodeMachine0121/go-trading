package strategybot

import (
	"fmt"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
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

package autoorder

import (
	"context"
	"errors"
	"log"

	"github.com/shopspring/decimal"

	"github.com/CodeMachine0121/go-trading/internal/binancetradingkey"
	"github.com/CodeMachine0121/go-trading/internal/tradingsymbol"
)

// orderRunPreparer reads everything the steps of an order decide on: the bot and what it holds, the price tick, and the owner's opened trading key.
type orderRunPreparer struct {
	autoOrderBotReader              IAutoOrderBotReader
	contractTradingSymbolRepository tradingsymbol.IContractTradingSymbolRepository
	binanceTradingKeyRepository     binancetradingkey.IBinanceTradingKeyRepository
	secretSealProxy                 binancetradingkey.ISecretSealProxy
}

// prepare fails for a bot it cannot read; a missing bot means it was deleted and its orders with it, so there is nothing left to do.
// The position is the order's own symbol's, so one symbol's orders never touch another's; a symbol no longer watched holds nothing, since one with an unsettled order cannot be removed.
func (preparer orderRunPreparer) prepare(
	executionContext context.Context, order ContractAutoOrderDomain,
) (orderRun, error) {
	bot, findBotError := preparer.autoOrderBotReader.ReadAutoOrderBot(
		executionContext, order.StrategyBotID(), order.Symbol())
	if findBotError != nil {
		return orderRun{}, findBotError
	}

	run := orderRun{
		order:    order,
		position: bot.Position,
		bot:      bot,
		tickSize: decimal.Zero,
	}

	contractTradingSymbol, isRegistered, findSymbolError := preparer.contractTradingSymbolRepository.
		FindBySymbol(executionContext, order.Symbol())
	if findSymbolError == nil && isRegistered && contractTradingSymbol.TickSize.Valid {
		run.tickSize = contractTradingSymbol.TickSize.Decimal
	}

	binanceTradingKey, findKeyError := preparer.binanceTradingKeyRepository.FindOneByUser(
		executionContext, order.OwnerUserID())
	if errors.Is(findKeyError, binancetradingkey.ErrBinanceTradingKeyNotConfigured) {
		return run, nil
	}
	if findKeyError != nil {
		return orderRun{}, findKeyError
	}
	if !binanceTradingKey.ContractTradingEnabled {
		return run, nil
	}

	apiKey, unsealApiKeyError := preparer.secretSealProxy.Unseal(binanceTradingKey.SealedApiKey)
	secretKey, unsealSecretKeyError := preparer.secretSealProxy.Unseal(binanceTradingKey.SealedSecretKey)
	if unsealError := errors.Join(unsealApiKeyError, unsealSecretKeyError); unsealError != nil {
		log.Printf("contract auto order %d: the trading key could not be opened: %v", order.ID(), unsealError)
		run.unsealable = true

		return run, nil
	}

	run.credential = binancetradingkey.TradingKeyCredentialVo{ApiKey: apiKey, SecretKey: secretKey}
	run.hasCredential = true

	return run, nil
}

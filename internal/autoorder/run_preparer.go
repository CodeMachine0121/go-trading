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

// prepare fills the run in and fails for a bot it cannot read; a missing bot means it was deleted and its orders with it, so there is nothing left to do.
// The position is the order's own symbol's, so one symbol's orders never touch another's; a symbol no longer watched holds nothing, since one with an unsettled order cannot be removed.
func (preparer orderRunPreparer) prepare(executionContext context.Context, run *orderRun) error {
	bot, findBotError := preparer.autoOrderBotReader.ReadAutoOrderBot(
		executionContext, run.order.StrategyBotID(), run.order.Symbol())
	if findBotError != nil {
		return findBotError
	}

	run.bot, run.position, run.tickSize = bot, bot.Position, decimal.Zero

	contractTradingSymbol, isRegistered, findSymbolError := preparer.contractTradingSymbolRepository.
		FindBySymbol(executionContext, run.order.Symbol())
	if findSymbolError == nil && isRegistered && contractTradingSymbol.TickSize.Valid {
		run.tickSize = contractTradingSymbol.TickSize.Decimal
	}

	binanceTradingKey, findKeyError := preparer.binanceTradingKeyRepository.FindOneByUser(
		executionContext, run.order.OwnerUserID())
	if errors.Is(findKeyError, binancetradingkey.ErrBinanceTradingKeyNotConfigured) {
		return nil
	}
	if findKeyError != nil {
		return findKeyError
	}
	if !binanceTradingKey.ContractTradingEnabled {
		return nil
	}

	apiKey, unsealApiKeyError := preparer.secretSealProxy.Unseal(binanceTradingKey.SealedApiKey)
	secretKey, unsealSecretKeyError := preparer.secretSealProxy.Unseal(binanceTradingKey.SealedSecretKey)
	if unsealError := errors.Join(unsealApiKeyError, unsealSecretKeyError); unsealError != nil {
		log.Printf("contract auto order %d: the trading key could not be opened: %v", run.order.ID(), unsealError)
		run.unsealable = true

		return nil
	}

	run.credential = binancetradingkey.TradingKeyCredentialVo{ApiKey: apiKey, SecretKey: secretKey}
	run.hasCredential = true

	return nil
}

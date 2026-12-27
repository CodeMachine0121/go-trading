package binancetradingkey

import (
	"context"
	"errors"

	"github.com/CodeMachine0121/go-trading/internal/domainerror"
)

// BinanceTradingKeyUseCase is the application layer's only entry point for trading keys; nothing in it ever unseals one.
type BinanceTradingKeyUseCase struct {
	binanceTradingKeyRepository IBinanceTradingKeyRepository
	secretSealProxy             ISecretSealProxy
	tradingKeyVerificationProxy ITradingKeyVerificationProxy
}

func NewBinanceTradingKeyUseCase(
	binanceTradingKeyRepository IBinanceTradingKeyRepository,
	secretSealProxy ISecretSealProxy,
	tradingKeyVerificationProxy ITradingKeyVerificationProxy,
) *BinanceTradingKeyUseCase {
	return &BinanceTradingKeyUseCase{
		binanceTradingKeyRepository: binanceTradingKeyRepository,
		secretSealProxy:             secretSealProxy,
		tradingKeyVerificationProxy: tradingKeyVerificationProxy,
	}
}

// GetTradingKey returns the owner's view with the API key tail, or Configured=false when none is stored.
func (binanceTradingKeyUseCase *BinanceTradingKeyUseCase) GetTradingKey(
	executionContext context.Context, userID uint,
) (BinanceTradingKeyDto, error) {
	binanceTradingKey, findError := binanceTradingKeyUseCase.binanceTradingKeyRepository.FindOneByUser(
		executionContext, userID)
	if errors.Is(findError, ErrBinanceTradingKeyNotConfigured) {
		return BinanceTradingKeyDto{Configured: false, TradableMarkets: []string{}}, nil
	}
	if findError != nil {
		return BinanceTradingKeyDto{}, findError
	}

	return binanceTradingKey.ToDto(), nil
}

// GetTradingKeyStatus returns only whether a key is stored and what it may trade, for readers such as connectors that must see no part of the key.
func (binanceTradingKeyUseCase *BinanceTradingKeyUseCase) GetTradingKeyStatus(
	executionContext context.Context, userID uint,
) (BinanceTradingKeyStatusDto, error) {
	binanceTradingKey, findError := binanceTradingKeyUseCase.binanceTradingKeyRepository.FindOneByUser(
		executionContext, userID)
	if errors.Is(findError, ErrBinanceTradingKeyNotConfigured) {
		return BinanceTradingKeyStatusDto{Configured: false, TradableMarkets: []string{}}, nil
	}
	if findError != nil {
		return BinanceTradingKeyStatusDto{}, findError
	}

	return binanceTradingKey.ToStatusDto(), nil
}

// SaveTradingKey seals before asking Binance so a system that cannot store safely refuses without a network round trip; any refusal leaves the stored key and every switch untouched.
func (binanceTradingKeyUseCase *BinanceTradingKeyUseCase) SaveTradingKey(
	executionContext context.Context, userID uint, writeDto BinanceTradingKeyWriteDto,
) (BinanceTradingKeyDto, error) {
	tradingKey, validationError := NewBinanceTradingKeyDomain(writeDto)
	if validationError != nil {
		return BinanceTradingKeyDto{}, validationError
	}

	credential := tradingKey.ToCredentialVo()

	sealedApiKey, sealApiKeyError := binanceTradingKeyUseCase.secretSealProxy.Seal(credential.ApiKey)
	sealedSecretKey, sealSecretKeyError := binanceTradingKeyUseCase.secretSealProxy.Seal(credential.SecretKey)
	if sealError := errors.Join(sealApiKeyError, sealSecretKeyError); sealError != nil {
		// Restated in this feature's words, since the shared sentinel names the Telegram bot key.
		if errors.Is(sealError, domainerror.ErrSecretSealUnavailable) {
			return BinanceTradingKeyDto{}, ErrBinanceTradingKeySealUnavailable
		}

		return BinanceTradingKeyDto{}, sealError
	}

	verification, verifyError := binanceTradingKeyUseCase.tradingKeyVerificationProxy.VerifyTradingKey(
		executionContext, credential)
	if verifyError != nil {
		return BinanceTradingKeyDto{}, verifyError
	}

	tradableMarkets, refusal := NewBinanceTradingKeyVerificationDomain(verification).TradableMarkets()
	if refusal != nil {
		return BinanceTradingKeyDto{}, refusal
	}

	savedTradingKey, saveError := binanceTradingKeyUseCase.binanceTradingKeyRepository.Replace(
		executionContext,
		tradingKey.ToEntity(userID, sealedApiKey, sealedSecretKey, tradableMarkets),
		tradableMarkets.UncoveredBotMarketDataKinds())
	if saveError != nil {
		return BinanceTradingKeyDto{}, saveError
	}

	return savedTradingKey.ToDto(), nil
}

// RemoveTradingKey also switches every one of the user's bots' auto order off; removing nothing is not a failure.
func (binanceTradingKeyUseCase *BinanceTradingKeyUseCase) RemoveTradingKey(
	executionContext context.Context, userID uint,
) error {
	return binanceTradingKeyUseCase.binanceTradingKeyRepository.DeleteByUser(executionContext, userID)
}

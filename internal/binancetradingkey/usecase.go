package binancetradingkey

import (
	"context"
	"errors"

	"github.com/CodeMachine0121/go-trading/internal/domainerror"
)

// BinanceTradingKeyService is the application layer's only entry point for trading keys; nothing in it ever unseals one.
type BinanceTradingKeyService struct {
	binanceTradingKeyRepository IBinanceTradingKeyRepository
	secretSealProxy             ISecretSealProxy
	tradingKeyVerificationProxy ITradingKeyVerificationProxy
}

func NewBinanceTradingKeyService(
	binanceTradingKeyRepository IBinanceTradingKeyRepository,
	secretSealProxy ISecretSealProxy,
	tradingKeyVerificationProxy ITradingKeyVerificationProxy,
) *BinanceTradingKeyService {
	return &BinanceTradingKeyService{
		binanceTradingKeyRepository: binanceTradingKeyRepository,
		secretSealProxy:             secretSealProxy,
		tradingKeyVerificationProxy: tradingKeyVerificationProxy,
	}
}

// GetTradingKey returns the owner's view with the API key tail, or Configured=false when none is stored.
func (binanceTradingKeyService *BinanceTradingKeyService) GetTradingKey(
	executionContext context.Context, userID uint,
) (BinanceTradingKeyDto, error) {
	binanceTradingKey, findError := binanceTradingKeyService.binanceTradingKeyRepository.FindOneByUser(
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
func (binanceTradingKeyService *BinanceTradingKeyService) GetTradingKeyStatus(
	executionContext context.Context, userID uint,
) (BinanceTradingKeyStatusDto, error) {
	binanceTradingKey, findError := binanceTradingKeyService.binanceTradingKeyRepository.FindOneByUser(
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
func (binanceTradingKeyService *BinanceTradingKeyService) SaveTradingKey(
	executionContext context.Context, userID uint, writeDto BinanceTradingKeyWriteDto,
) (BinanceTradingKeyDto, error) {
	tradingKey, validationError := NewBinanceTradingKeyDomain(writeDto)
	if validationError != nil {
		return BinanceTradingKeyDto{}, validationError
	}

	credential := tradingKey.ToCredentialVo()

	sealedApiKey, sealApiKeyError := binanceTradingKeyService.secretSealProxy.Seal(credential.ApiKey)
	sealedSecretKey, sealSecretKeyError := binanceTradingKeyService.secretSealProxy.Seal(credential.SecretKey)
	if sealError := errors.Join(sealApiKeyError, sealSecretKeyError); sealError != nil {
		// Restated in this feature's words, since the shared sentinel names the Telegram bot key.
		if errors.Is(sealError, domainerror.ErrSecretSealUnavailable) {
			return BinanceTradingKeyDto{}, ErrBinanceTradingKeySealUnavailable
		}

		return BinanceTradingKeyDto{}, sealError
	}

	verification, verifyError := binanceTradingKeyService.tradingKeyVerificationProxy.VerifyTradingKey(
		executionContext, credential)
	if verifyError != nil {
		return BinanceTradingKeyDto{}, verifyError
	}

	tradableMarkets, refusal := NewBinanceTradingKeyVerificationDomain(verification).TradableMarkets()
	if refusal != nil {
		return BinanceTradingKeyDto{}, refusal
	}

	savedTradingKey, saveError := binanceTradingKeyService.binanceTradingKeyRepository.Replace(
		executionContext,
		tradingKey.ToEntity(userID, sealedApiKey, sealedSecretKey, tradableMarkets),
		tradableMarkets.UncoveredBotMarketDataKinds())
	if saveError != nil {
		return BinanceTradingKeyDto{}, saveError
	}

	return savedTradingKey.ToDto(), nil
}

// RemoveTradingKey also switches every one of the user's bots' auto order off; removing nothing is not a failure.
func (binanceTradingKeyService *BinanceTradingKeyService) RemoveTradingKey(
	executionContext context.Context, userID uint,
) error {
	return binanceTradingKeyService.binanceTradingKeyRepository.DeleteByUser(executionContext, userID)
}

type BinanceTradingKeyApplication struct {
	binanceTradingKeyService *BinanceTradingKeyService
}

func NewBinanceTradingKeyApplication(
	binanceTradingKeyService *BinanceTradingKeyService,
) *BinanceTradingKeyApplication {
	return &BinanceTradingKeyApplication{binanceTradingKeyService: binanceTradingKeyService}
}

func (binanceTradingKeyApplication *BinanceTradingKeyApplication) GetTradingKey(
	executionContext context.Context, userID uint,
) (BinanceTradingKeyDto, error) {
	return binanceTradingKeyApplication.binanceTradingKeyService.GetTradingKey(executionContext, userID)
}

func (binanceTradingKeyApplication *BinanceTradingKeyApplication) GetTradingKeyStatus(
	executionContext context.Context, userID uint,
) (BinanceTradingKeyStatusDto, error) {
	return binanceTradingKeyApplication.binanceTradingKeyService.GetTradingKeyStatus(
		executionContext, userID)
}

func (binanceTradingKeyApplication *BinanceTradingKeyApplication) SaveTradingKey(
	executionContext context.Context, userID uint, writeDto BinanceTradingKeyWriteDto,
) (BinanceTradingKeyDto, error) {
	return binanceTradingKeyApplication.binanceTradingKeyService.SaveTradingKey(
		executionContext, userID, writeDto)
}

func (binanceTradingKeyApplication *BinanceTradingKeyApplication) RemoveTradingKey(
	executionContext context.Context, userID uint,
) error {
	return binanceTradingKeyApplication.binanceTradingKeyService.RemoveTradingKey(executionContext, userID)
}

package binancetradingkey

import (
	"context"
	"errors"

	"github.com/CodeMachine0121/go-trading/internal/domainerror"
)

// BinanceTradingKeyUseCase is the application layer's only entry point for trading keys; nothing in it ever unseals
// one.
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

// Get returns the owner's view with the API key tail, or Configured=false when none is stored.
func (u *BinanceTradingKeyUseCase) Get(
	ctx context.Context, userID uint,
) (BinanceTradingKeyDto, error) {
	binanceTradingKey, err := u.binanceTradingKeyRepository.FindByUser(
		ctx, userID)
	if errors.Is(err, ErrBinanceTradingKeyNotConfigured) {
		return BinanceTradingKeyDto{Configured: false, TradableMarkets: []string{}}, nil
	}
	if err != nil {
		return BinanceTradingKeyDto{}, err
	}

	return binanceTradingKey.ToDto(), nil
}

// GetStatus returns only whether a key is stored and what it may trade, for readers such as connectors that must see no
// part of the key.
func (u *BinanceTradingKeyUseCase) GetStatus(
	ctx context.Context, userID uint,
) (BinanceTradingKeyStatusDto, error) {
	binanceTradingKey, err := u.binanceTradingKeyRepository.FindByUser(
		ctx, userID)
	if errors.Is(err, ErrBinanceTradingKeyNotConfigured) {
		return BinanceTradingKeyStatusDto{Configured: false, TradableMarkets: []string{}}, nil
	}
	if err != nil {
		return BinanceTradingKeyStatusDto{}, err
	}

	return binanceTradingKey.ToStatusDto(), nil
}

// Save seals before asking Binance so a system that cannot store safely refuses without a network round trip; any
// refusal leaves the stored key and every switch untouched.
func (u *BinanceTradingKeyUseCase) Save(
	ctx context.Context, userID uint, writeDto BinanceTradingKeyWriteDto,
) (BinanceTradingKeyDto, error) {
	tradingKey, err := NewBinanceTradingKeyDomain(writeDto)
	if err != nil {
		return BinanceTradingKeyDto{}, err
	}

	credential := tradingKey.ToCredentialVo()

	sealedApiKey, sealApiKeyError := u.secretSealProxy.Seal(credential.ApiKey)
	sealedSecretKey, sealSecretKeyError := u.secretSealProxy.Seal(credential.SecretKey)
	if sealError := errors.Join(sealApiKeyError, sealSecretKeyError); sealError != nil {
		// Restated in this feature's words, since the shared sentinel names the Telegram bot key.
		if errors.Is(sealError, domainerror.ErrSecretSealUnavailable) {
			return BinanceTradingKeyDto{}, ErrBinanceTradingKeySealUnavailable
		}

		return BinanceTradingKeyDto{}, sealError
	}

	verification, err := u.tradingKeyVerificationProxy.VerifyTradingKey(
		ctx, credential)
	if err != nil {
		return BinanceTradingKeyDto{}, err
	}

	tradableMarkets, refusal := NewBinanceTradingKeyVerificationDomain(verification).TradableMarkets()
	if refusal != nil {
		return BinanceTradingKeyDto{}, refusal
	}

	savedTradingKey, err := u.binanceTradingKeyRepository.Replace(
		ctx,
		tradingKey.ToEntity(userID, sealedApiKey, sealedSecretKey, tradableMarkets),
		tradableMarkets.UncoveredBotMarketDataKinds())
	if err != nil {
		return BinanceTradingKeyDto{}, err
	}

	return savedTradingKey.ToDto(), nil
}

// Remove also switches every one of the user's bots' auto order off; removing nothing is not a failure.
func (u *BinanceTradingKeyUseCase) Remove(
	ctx context.Context, userID uint,
) error {
	return u.binanceTradingKeyRepository.DeleteByUser(ctx, userID)
}

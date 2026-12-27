package binancetradingkey

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/domainerror"
)

const tradingKeyOwnerID = uint(7)

var tradingKeyConfiguredAt = time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)

type binanceTradingKeyUseCaseUnderTest struct {
	binanceTradingKeyUseCase    *BinanceTradingKeyUseCase
	binanceTradingKeyRepository *MockBinanceTradingKeyRepository
	secretSealProxy             *MockSecretSealProxy
	tradingKeyVerificationProxy *MockTradingKeyVerificationProxy
}

// newBinanceTradingKeyUseCaseUnderTest wires the real domain service and models, mocking only the store, the lock and Binance.
func newBinanceTradingKeyUseCaseUnderTest(t *testing.T) binanceTradingKeyUseCaseUnderTest {
	binanceTradingKeyRepository := NewMockBinanceTradingKeyRepository(t)
	secretSealProxy := NewMockSecretSealProxy(t)
	tradingKeyVerificationProxy := NewMockTradingKeyVerificationProxy(t)

	return binanceTradingKeyUseCaseUnderTest{
		binanceTradingKeyUseCase: NewBinanceTradingKeyUseCase(
			binanceTradingKeyRepository, secretSealProxy, tradingKeyVerificationProxy),
		binanceTradingKeyRepository: binanceTradingKeyRepository,
		secretSealProxy:             secretSealProxy,
		tradingKeyVerificationProxy: tradingKeyVerificationProxy,
	}
}

// expectSealing seals each string into a recognisable stand-in, so the stored row can be checked for plain text.
func (fixture binanceTradingKeyUseCaseUnderTest) expectSealing() {
	fixture.secretSealProxy.EXPECT().Seal(mock.Anything).
		RunAndReturn(func(plaintext string) (string, error) { return "sealed(" + plaintext + ")", nil }).Times(2)
}

func (fixture binanceTradingKeyUseCaseUnderTest) expectBinanceAnswers(verification TradingKeyVerificationVo) {
	fixture.tradingKeyVerificationProxy.EXPECT().
		VerifyTradingKey(mock.Anything, mock.Anything).
		Return(verification, nil).Once()
}

// expectReplaceHandingBackWhatWasStored records what was stored and which bot kinds were switched off.
func (fixture binanceTradingKeyUseCaseUnderTest) expectReplaceHandingBackWhatWasStored(
	stored *BinanceTradingKey, switchedOffKinds *[]string,
) {
	fixture.binanceTradingKeyRepository.EXPECT().
		Replace(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, binanceTradingKey BinanceTradingKey, uncoveredBotMarketDataKinds []string,
		) (BinanceTradingKey, error) {
			*stored = binanceTradingKey
			*switchedOffKinds = uncoveredBotMarketDataKinds
			binanceTradingKey.ID = 1
			binanceTradingKey.UpdatedAt = tradingKeyConfiguredAt

			return binanceTradingKey, nil
		}).Once()
}

func TestBinanceTradingKeyUseCaseSaveTradingKey(t *testing.T) {
	t.Run("a first key Binance accepts for spot is stored with its tail and markets", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.expectSealing()
		fixture.expectBinanceAnswers(TradingKeyVerificationVo{SpotTradingEnabled: true})
		stored := BinanceTradingKey{}
		switchedOffKinds := []string{}
		fixture.expectReplaceHandingBackWhatWasStored(&stored, &switchedOffKinds)

		binanceTradingKeyDto, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
			context.Background(), tradingKeyOwnerID,
			BinanceTradingKeyWriteDto{ApiKey: "the-api-key-a1b2", SecretKey: "the-secret-key"})

		require.NoError(t, err)
		assert.True(t, binanceTradingKeyDto.Configured)
		assert.Equal(t, "a1b2", binanceTradingKeyDto.ApiKeyTail)
		assert.Equal(t, []string{"spot"}, binanceTradingKeyDto.TradableMarkets)
		assert.Equal(t, tradingKeyConfiguredAt, binanceTradingKeyDto.ConfiguredAt)
		assert.Equal(t, tradingKeyOwnerID, stored.UserID)
		assert.Equal(t, "sealed(the-api-key-a1b2)", stored.SealedApiKey)
		assert.Equal(t, "sealed(the-secret-key)", stored.SealedSecretKey)
		assert.ElementsMatch(t, []string{"contractKCandle"}, switchedOffKinds)
	})

	t.Run("a key with both markets switches no bot off", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.expectSealing()
		fixture.expectBinanceAnswers(TradingKeyVerificationVo{SpotTradingEnabled: true, ContractTradingEnabled: true})
		stored := BinanceTradingKey{}
		switchedOffKinds := []string{"untouched"}
		fixture.expectReplaceHandingBackWhatWasStored(&stored, &switchedOffKinds)

		binanceTradingKeyDto, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
			context.Background(), tradingKeyOwnerID,
			BinanceTradingKeyWriteDto{ApiKey: "the-api-key-c3d4", SecretKey: "the-secret-key"})

		require.NoError(t, err)
		assert.Equal(t, []string{"spot", "contract"}, binanceTradingKeyDto.TradableMarkets)
		assert.Empty(t, switchedOffKinds)
	})

	t.Run("a contract-only key switches the spot bots off, old blank-kind ones included", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.expectSealing()
		fixture.expectBinanceAnswers(TradingKeyVerificationVo{ContractTradingEnabled: true})
		stored := BinanceTradingKey{}
		switchedOffKinds := []string{}
		fixture.expectReplaceHandingBackWhatWasStored(&stored, &switchedOffKinds)

		binanceTradingKeyDto, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
			context.Background(), tradingKeyOwnerID,
			BinanceTradingKeyWriteDto{ApiKey: "the-api-key-e5f6", SecretKey: "the-secret-key"})

		require.NoError(t, err)
		assert.Equal(t, []string{"contract"}, binanceTradingKeyDto.TradableMarkets)
		assert.ElementsMatch(t, []string{"kCandle", ""}, switchedOffKinds)
	})

	t.Run("Binance is asked with both strings trimmed", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.expectSealing()
		fixture.tradingKeyVerificationProxy.EXPECT().
			VerifyTradingKey(mock.Anything, TradingKeyCredentialVo{ApiKey: "the-api-key-a1b2", SecretKey: "the-secret-key"}).
			Return(TradingKeyVerificationVo{SpotTradingEnabled: true}, nil).Once()
		stored := BinanceTradingKey{}
		switchedOffKinds := []string{}
		fixture.expectReplaceHandingBackWhatWasStored(&stored, &switchedOffKinds)

		binanceTradingKeyDto, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
			context.Background(), tradingKeyOwnerID,
			BinanceTradingKeyWriteDto{ApiKey: "  the-api-key-a1b2 \n", SecretKey: "\tthe-secret-key  "})

		require.NoError(t, err)
		assert.Equal(t, "a1b2", binanceTradingKeyDto.ApiKeyTail)
		assert.Equal(t, "sealed(the-secret-key)", stored.SealedSecretKey)
	})

	// Neither blank string reaches Binance, the lock or the store: none of them is set up.
	t.Run("blank strings are refused before anything else is asked", func(t *testing.T) {
		testCases := []struct {
			name            string
			writeDto        BinanceTradingKeyWriteDto
			expectedMessage string
		}{
			{name: "blank API key", writeDto: BinanceTradingKeyWriteDto{ApiKey: "  ", SecretKey: "the-secret-key"}, expectedMessage: "必須給 API Key"},
			{name: "blank secret key", writeDto: BinanceTradingKeyWriteDto{ApiKey: "the-api-key", SecretKey: " "}, expectedMessage: "必須給 Secret Key"},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newBinanceTradingKeyUseCaseUnderTest(t)

				_, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
					context.Background(), tradingKeyOwnerID, testCase.writeDto)

				require.ErrorIs(t, err, ErrBinanceTradingKeyValidation)
				assert.Contains(t, err.Error(), testCase.expectedMessage)
			})
		}
	})

	t.Run("without a sealing key it refuses before asking Binance and stores nothing", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.secretSealProxy.EXPECT().Seal(mock.Anything).
			Return("", domainerror.ErrSecretSealUnavailable).Maybe()

		_, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
			context.Background(), tradingKeyOwnerID,
			BinanceTradingKeyWriteDto{ApiKey: "the-api-key", SecretKey: "the-secret-key"})

		require.ErrorIs(t, err, ErrBinanceTradingKeySealUnavailable)
		assert.Equal(t, "系統目前無法安全保存幣安交易金鑰", err.Error())
	})

	t.Run("a sealing fault other than a missing key is reported as itself", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		sealFault := errors.New("no randomness left")
		fixture.secretSealProxy.EXPECT().Seal(mock.Anything).Return("", sealFault).Maybe()

		_, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
			context.Background(), tradingKeyOwnerID,
			BinanceTradingKeyWriteDto{ApiKey: "the-api-key", SecretKey: "the-secret-key"})

		require.ErrorIs(t, err, sealFault)
		assert.NotErrorIs(t, err, ErrBinanceTradingKeySealUnavailable)
	})

	// The store is not set up to be written, so any write fails the test: the old key and every switch stay as they were.
	t.Run("every Binance refusal stores nothing and names its reason", func(t *testing.T) {
		testCases := []struct {
			name           string
			verification   TradingKeyVerificationVo
			expectedReason TradingKeyVerificationFailureVo
		}{
			{name: "key rejected", verification: TradingKeyVerificationVo{FailureReason: TradingKeyVerificationFailureKeyRejected}, expectedReason: TradingKeyVerificationFailureKeyRejected},
			{name: "unreachable", verification: TradingKeyVerificationVo{FailureReason: TradingKeyVerificationFailureUnreachable}, expectedReason: TradingKeyVerificationFailureUnreachable},
			{name: "timed out", verification: TradingKeyVerificationVo{FailureReason: TradingKeyVerificationFailureTimedOut}, expectedReason: TradingKeyVerificationFailureTimedOut},
			{name: "no trading permission", verification: TradingKeyVerificationVo{}, expectedReason: TradingKeyVerificationFailureNoTradingPermission},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				fixture := newBinanceTradingKeyUseCaseUnderTest(t)
				fixture.expectSealing()
				fixture.expectBinanceAnswers(testCase.verification)

				_, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
					context.Background(), tradingKeyOwnerID,
					BinanceTradingKeyWriteDto{ApiKey: "the-api-key-c3d4", SecretKey: "the-secret-key"})

				verificationError, isVerificationError := errors.AsType[BinanceTradingKeyVerificationError](err)
				require.True(t, isVerificationError)
				assert.Equal(t, testCase.expectedReason, verificationError.Reason)
			})
		}
	})

	t.Run("a local fault while asking Binance stores nothing", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.expectSealing()
		localFault := errors.New("cannot build the request")
		fixture.tradingKeyVerificationProxy.EXPECT().VerifyTradingKey(mock.Anything, mock.Anything).
			Return(TradingKeyVerificationVo{}, localFault).Once()

		_, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
			context.Background(), tradingKeyOwnerID,
			BinanceTradingKeyWriteDto{ApiKey: "the-api-key", SecretKey: "the-secret-key"})

		require.ErrorIs(t, err, localFault)
	})

	t.Run("a store failure is reported as itself", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.expectSealing()
		fixture.expectBinanceAnswers(TradingKeyVerificationVo{SpotTradingEnabled: true})
		storageFailure := errors.New("the database is not there")
		fixture.binanceTradingKeyRepository.EXPECT().Replace(mock.Anything, mock.Anything, mock.Anything).
			Return(BinanceTradingKey{}, storageFailure).Once()

		_, err := fixture.binanceTradingKeyUseCase.SaveTradingKey(
			context.Background(), tradingKeyOwnerID,
			BinanceTradingKeyWriteDto{ApiKey: "the-api-key", SecretKey: "the-secret-key"})

		require.ErrorIs(t, err, storageFailure)
	})
}

func aStoredBinanceTradingKeyOf(userID uint) BinanceTradingKey {
	return BinanceTradingKey{
		ID: 1, UserID: userID,
		SealedApiKey: "sealed-api", SealedSecretKey: "sealed-secret",
		ApiKeyTail: "a1b2", SpotTradingEnabled: true,
		UpdatedAt: tradingKeyConfiguredAt,
	}
}

// Reading never opens anything: the lock is not set up, so touching it fails the test.
func TestBinanceTradingKeyUseCaseReads(t *testing.T) {
	t.Run("the owner reads the tail, markets and time", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, tradingKeyOwnerID).
			Return(aStoredBinanceTradingKeyOf(tradingKeyOwnerID), nil).Once()

		binanceTradingKeyDto, err := fixture.binanceTradingKeyUseCase.GetTradingKey(
			context.Background(), tradingKeyOwnerID)

		require.NoError(t, err)
		assert.Equal(t, BinanceTradingKeyDto{
			Configured: true, ApiKeyTail: "a1b2", TradableMarkets: []string{"spot"},
			ConfiguredAt: tradingKeyConfiguredAt,
		}, binanceTradingKeyDto)
	})

	t.Run("never having stored one is not a failure", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, tradingKeyOwnerID).
			Return(BinanceTradingKey{}, ErrBinanceTradingKeyNotConfigured).Once()

		binanceTradingKeyDto, err := fixture.binanceTradingKeyUseCase.GetTradingKey(
			context.Background(), tradingKeyOwnerID)

		require.NoError(t, err)
		assert.False(t, binanceTradingKeyDto.Configured)
		assert.Empty(t, binanceTradingKeyDto.ApiKeyTail)
		assert.Equal(t, []string{}, binanceTradingKeyDto.TradableMarkets)
	})

	t.Run("the status shows markets and no part of the key", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, tradingKeyOwnerID).
			Return(aStoredBinanceTradingKeyOf(tradingKeyOwnerID), nil).Once()

		statusDto, err := fixture.binanceTradingKeyUseCase.GetTradingKeyStatus(
			context.Background(), tradingKeyOwnerID)

		require.NoError(t, err)
		assert.Equal(t, BinanceTradingKeyStatusDto{
			Configured: true, TradableMarkets: []string{"spot"}, ConfiguredAt: tradingKeyConfiguredAt,
		}, statusDto)
	})

	t.Run("the status of never having stored one is not a failure", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, tradingKeyOwnerID).
			Return(BinanceTradingKey{}, ErrBinanceTradingKeyNotConfigured).Once()

		statusDto, err := fixture.binanceTradingKeyUseCase.GetTradingKeyStatus(
			context.Background(), tradingKeyOwnerID)

		require.NoError(t, err)
		assert.False(t, statusDto.Configured)
		assert.Equal(t, []string{}, statusDto.TradableMarkets)
	})

	t.Run("storage failing is reported, not read as not configured", func(t *testing.T) {
		storageFailure := errors.New("the database is not there")
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.binanceTradingKeyRepository.EXPECT().FindOneByUser(mock.Anything, tradingKeyOwnerID).
			Return(BinanceTradingKey{}, storageFailure).Times(2)

		_, getError := fixture.binanceTradingKeyUseCase.GetTradingKey(context.Background(), tradingKeyOwnerID)
		_, statusError := fixture.binanceTradingKeyUseCase.GetTradingKeyStatus(context.Background(), tradingKeyOwnerID)

		require.ErrorIs(t, getError, storageFailure)
		require.ErrorIs(t, statusError, storageFailure)
	})
}

func TestBinanceTradingKeyUseCaseRemoveTradingKey(t *testing.T) {
	t.Run("removing asks the store to drop the key and switch every bot off", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		fixture.binanceTradingKeyRepository.EXPECT().DeleteByUser(mock.Anything, tradingKeyOwnerID).Return(nil).Once()

		require.NoError(t, fixture.binanceTradingKeyUseCase.RemoveTradingKey(
			context.Background(), tradingKeyOwnerID))
	})

	t.Run("a store failure is reported", func(t *testing.T) {
		fixture := newBinanceTradingKeyUseCaseUnderTest(t)
		storageFailure := errors.New("the database is not there")
		fixture.binanceTradingKeyRepository.EXPECT().DeleteByUser(mock.Anything, tradingKeyOwnerID).
			Return(storageFailure).Once()

		require.ErrorIs(t, fixture.binanceTradingKeyUseCase.RemoveTradingKey(
			context.Background(), tradingKeyOwnerID), storageFailure)
	})
}

package binancetradingkey

import "context"

//go:generate go tool mockgen -source=repository.go -destination=repository_mock.go -package=binancetradingkey -self_package=github.com/CodeMachine0121/go-trading/internal/binancetradingkey -mock_names=IBinanceTradingKeyRepository=MockBinanceTradingKeyRepository,ISecretSealProxy=MockSecretSealProxy,ITradingKeyVerificationProxy=MockTradingKeyVerificationProxy

// IBinanceTradingKeyRepository keys every method by user; both writes also switch auto order off in the same transaction, so no bot is ever left on without a key covering it.
type IBinanceTradingKeyRepository interface {
	// FindOneByUser returns ErrBinanceTradingKeyNotConfigured when none is stored.
	FindOneByUser(executionContext context.Context, userID uint) (BinanceTradingKey, error)
	// Replace upserts the key on the unique user index and switches auto order off on the owner's bots of the given kinds.
	Replace(
		executionContext context.Context,
		binanceTradingKey BinanceTradingKey,
		uncoveredBotMarketDataKinds []string,
	) (BinanceTradingKey, error)
	// DeleteByUser switches auto order off on every bot of the user and is a no-op for the key when none is stored.
	DeleteByUser(executionContext context.Context, userID uint) error
}

// ISecretSealProxy reversibly encrypts secrets such as bot tokens, unlike IPasswordProofProxy's one-way hashing.
// Without a key both methods return ErrSecretSealUnavailable; there is deliberately no fallback that stores a secret unencrypted.
type ISecretSealProxy interface {
	// Seal is randomized, so the same secret yields different results.
	Seal(plaintext string) (string, error)
	// Unseal errors on unreadable input rather than returning an empty token that would be sent as if real.
	Unseal(sealed string) (string, error)
}

// ITradingKeyVerificationProxy asks an exchange whether a trading key is accepted and what it may trade; Binance is currently the only implementation.
type ITradingKeyVerificationProxy interface {
	// VerifyTradingKey returns the exchange's refusal as a reason with a nil error; only local failures are errors, and none may carry either key string.
	VerifyTradingKey(
		executionContext context.Context, credential TradingKeyCredentialVo,
	) (TradingKeyVerificationVo, error)
}

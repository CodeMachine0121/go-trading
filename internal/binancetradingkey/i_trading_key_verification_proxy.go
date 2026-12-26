package binancetradingkey

import (
	"context"
)

//go:generate go tool mockgen -source=i_trading_key_verification_proxy.go -destination=i_trading_key_verification_proxy_mock.go -package=binancetradingkey -self_package=github.com/CodeMachine0121/go-trading/internal/binancetradingkey -mock_names=ITradingKeyVerificationProxy=MockTradingKeyVerificationProxy

// ITradingKeyVerificationProxy asks an exchange whether a trading key is accepted and what it may trade; Binance is currently the only implementation.
type ITradingKeyVerificationProxy interface {
	// VerifyTradingKey returns the exchange's refusal as a reason with a nil error; only local failures are errors, and none may carry either key string.
	VerifyTradingKey(
		executionContext context.Context, credential TradingKeyCredentialVo,
	) (TradingKeyVerificationVo, error)
}

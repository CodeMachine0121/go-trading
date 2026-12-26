package telegramdelivery

//go:generate go tool mockgen -source=i_bot_token_seal_proxy.go -destination=i_bot_token_seal_proxy_mock.go -package=telegramdelivery -self_package=github.com/CodeMachine0121/go-trading/internal/telegramdelivery -mock_names=IBotTokenSealProxy=MockBotTokenSealProxy

// IBotTokenSealProxy keeps the bot token of a delivery setting unreadable while it is stored.
// Without a key both methods return ErrSecretSealUnavailable; there is deliberately no fallback that stores a token unencrypted.
type IBotTokenSealProxy interface {
	// Seal is randomized, so the same token yields different results.
	Seal(plaintext string) (string, error)
	// Unseal errors on unreadable input rather than returning an empty token that would be sent as if real.
	Unseal(sealed string) (string, error)
}

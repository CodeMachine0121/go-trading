package user

//go:generate go tool mockgen -source=i_refresh_token_proxy.go -destination=i_refresh_token_proxy_mock.go -package=user -self_package=github.com/CodeMachine0121/go-trading/internal/user -mock_names=IRefreshTokenProxy=MockRefreshTokenProxy

// IRefreshTokenProxy is separate from IPasswordProofProxy because refresh tokens are random (no need for slow hashing) and must be findable by an unsalted, deterministic digest.
type IRefreshTokenProxy interface {
	// Mint returns the value to hand out together with the digest to store, since the value exists only now.
	Mint() (RefreshTokenVo, error)
	// DigestOf is deterministic so the session holding a token can be looked up.
	DigestOf(refreshToken string) string
}

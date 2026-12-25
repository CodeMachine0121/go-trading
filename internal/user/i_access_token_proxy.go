package user

//go:generate go tool mockgen -source=i_access_token_proxy.go -destination=i_access_token_proxy_mock.go -package=user -self_package=github.com/CodeMachine0121/go-trading/internal/user -mock_names=IAccessTokenProxy=MockAccessTokenProxy

// IAccessTokenProxy issues access tokens and reads them back.
type IAccessTokenProxy interface {
	// Issue signs the claims; the expiry is supplied because session length is a business rule, and the audience is written only when present.
	// With no signing key it returns ErrAccessTokenUnavailable rather than an unsigned token.
	Issue(claims AccessTokenClaimsVo) (AccessTokenVo, error)
	// ClaimsOf returns what a valid token asserts, audience included; any invalid token yields ErrAuthenticationRequired.
	ClaimsOf(accessToken string) (AccessTokenClaimsVo, error)
	// UserIdentifiedBy returns the token's user; missing, tampered, expired or foreign-key tokens all yield ErrAuthenticationRequired.
	UserIdentifiedBy(accessToken string) (uint, error)
}
